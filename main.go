// Command nak-nmc is a thin front-door for `nak` that resolves
// Namecoin `.bit` NIP-05 identifiers via ElectrumX before forwarding
// to the underlying binary.
//
// Usage:
//
//	nak-nmc <any nak args>          # transparent wrapper, execs nak
//	nak-nmc resolve <identifier>    # print the resolved hex pubkey
//
// Every argument is scanned for `.bit` identifiers (either bare, like
// `alice@example.bit`, or inside a `nostr:` URI). Matches are resolved
// to 64-character hex pubkeys via the Namecoin ElectrumX protocol and
// substituted inline before the exec.
package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip19"
	"github.com/mstrofnone/nak-nmc/internal/nip05nmc"
)

// dotBitRegex finds `.bit` NIP-05 identifiers inside a larger string.
// Accepts the standard NIP-05 local-part character set plus a trailing
// `.bit` suffix. Case-insensitive on the suffix only (local-parts are
// case-sensitive per spec, even if our resolver lowercases them).
var dotBitRegex = regexp.MustCompile(`(?i)(?:[A-Za-z0-9._-]+@)?[A-Za-z0-9][A-Za-z0-9-]*\.bit\b`)

func main() {
	if len(os.Args) >= 2 && os.Args[1] == "resolve" {
		runResolve(os.Args[2:])
		return
	}
	runWrapper(os.Args[1:])
}

// runResolve implements `nak-nmc resolve <identifier>`. Prints the
// resolved 64-char hex pubkey and exits 0, or writes an error to
// stderr and exits non-zero.
func runResolve(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: nak-nmc resolve <identifier>")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for _, id := range args {
		pp, err := resolveWithTransport(ctx, id)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nak-nmc: resolve %q: %v\n", id, err)
			os.Exit(1)
		}
		fmt.Println(hex.EncodeToString(pp.PublicKey[:]))
	}
}

// resolveWithTransport picks the ElectrumX server list based on the
// NAK_NMC_TRANSPORT environment variable:
//
//	tcp  — TCP+TLS only (the stable, production-proven path).
//	wss  — WebSocket-over-TLS only. Useful on networks that block
//	       the classic ElectrumX ports but allow outbound HTTPS/WSS.
//	auto — TCP+TLS first, fall back to WSS on transport failure.
//	       Definitive answers (name-not-found, name-expired) are NOT
//	       retried over WSS — the blockchain already spoke.
//
// The default when the env var is unset is "tcp": we don't want to
// silently change the resolution path for existing users.
func resolveWithTransport(ctx context.Context, id string) (*nostr.ProfilePointer, error) {
	switch strings.ToLower(os.Getenv("NAK_NMC_TRANSPORT")) {
	case "wss":
		return nip05nmc.QueryIdentifierWithServers(ctx, id, nip05nmc.DefaultElectrumXServersWSS)
	case "auto":
		pp, err := nip05nmc.QueryIdentifierWithServers(ctx, id, nip05nmc.DefaultElectrumXServers)
		if err == nil {
			return pp, nil
		}
		if errors.Is(err, nip05nmc.ErrNameNotFound) || errors.Is(err, nip05nmc.ErrNameExpired) {
			return nil, err
		}
		// Transport error on TCP+TLS — try WSS silently.
		return nip05nmc.QueryIdentifierWithServers(ctx, id, nip05nmc.DefaultElectrumXServersWSS)
	case "", "tcp":
		fallthrough
	default:
		return nip05nmc.QueryIdentifierWithServers(ctx, id, nip05nmc.DefaultElectrumXServers)
	}
}

// runWrapper substitutes `.bit` identifiers in args and execs `nak`.
func runWrapper(args []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	rewritten := make([]string, len(args))
	cache := map[string]string{}
	for i, a := range args {
		newArg, err := rewriteArg(ctx, a, cache)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nak-nmc: %v\n", err)
			os.Exit(1)
		}
		rewritten[i] = newArg
	}

	nakPath, err := exec.LookPath("nak")
	if err != nil {
		fmt.Fprintln(os.Stderr, "nak-nmc: `nak` not found in $PATH. Install it from https://github.com/fiatjaf/nak")
		os.Exit(127)
	}

	argv := append([]string{nakPath}, rewritten...)
	if err := syscall.Exec(nakPath, argv, os.Environ()); err != nil {
		fmt.Fprintf(os.Stderr, "nak-nmc: exec nak: %v\n", err)
		os.Exit(1)
	}
}

// rewriteArg walks a single argument looking for `.bit` identifiers,
// resolves each, and returns the substituted string. A leading NIP-21
// `nostr:` URI scheme is stripped because neither upstream `nak fetch`
// nor `nip19.Decode` accept that form directly — only the bare
// bech32 code works in all subcommands. The cache avoids redundant
// ElectrumX round-trips when the same identifier appears multiple
// times in one invocation.
func rewriteArg(ctx context.Context, arg string, cache map[string]string) (string, error) {
	if !strings.Contains(strings.ToLower(arg), ".bit") {
		return arg, nil
	}
	// Strip a leading `nostr:` prefix on the whole arg if present so
	// that the substituted npub is not wrapped in a URI scheme that
	// upstream nak's fetch path rejects.
	prefix := ""
	if len(arg) >= 6 && strings.EqualFold(arg[:6], "nostr:") {
		prefix = arg[:6] // preserve exact case for round-trip purity
		arg = arg[6:]
		_ = prefix       // intentionally dropped: see comment above
	}
	var firstErr error
	out := dotBitRegex.ReplaceAllStringFunc(arg, func(match string) string {
		if firstErr != nil {
			return match
		}
		if cached, ok := cache[match]; ok {
			return cached
		}
		pp, err := resolveWithTransport(ctx, match)
		if err != nil {
			if errors.Is(err, nip05nmc.ErrNameNotFound) {
				firstErr = fmt.Errorf("namecoin name not found for %q", match)
			} else if errors.Is(err, nip05nmc.ErrNameExpired) {
				firstErr = fmt.Errorf("namecoin name expired for %q", match)
			} else {
				firstErr = fmt.Errorf("resolve %q: %w", match, err)
			}
			return match
		}
		// Substitute the .bit identifier with its bech32 npub form.
		// Plain hex works for nip05nmc-patched binaries but not upstream
		// nak's fetch/decode paths, which require either a NIP-05
		// identifier or a nip19 code. npub is accepted by both.
		resolved := nip19.EncodeNpub(pp.PublicKey)
		cache[match] = resolved
		return resolved
	})
	if firstErr != nil {
		return "", firstErr
	}
	return out, nil
}
