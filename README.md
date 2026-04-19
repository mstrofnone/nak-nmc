# nak-nmc

A tiny front-door for [`nak`](https://github.com/fiatjaf/nak) that resolves
Namecoin `.bit` [NIP-05](https://github.com/nostr-protocol/nips/blob/master/05.md)
identifiers via ElectrumX before forwarding every other flag
straight through. Drop it in as an alias and all the usual `nak`
subcommands (`fetch`, `decode`, `event`, `req`, …) suddenly speak
Namecoin.

## Why?

NIP-05 verification is DNS-and-HTTPS based today, which means any
DNS registrar or CA can unilaterally break your handle. Namecoin is
a decentralised name system on its own blockchain, and this pattern
already ships in production on [Amethyst (Android, PR #1937)](https://github.com/vitorpamplona/amethyst/pull/1937)
and [Nostur (iOS, PR #60)](https://github.com/nostur-com/nostur-ios-public/pull/60).

`nak-nmc` brings it to the terminal. No patch to upstream `nak`
required — it's a ~100-line wrapper that rewrites identifiers before
`syscall.Exec`-ing to the `nak` binary.

## Install

```sh
go install github.com/mstrofnone/nak-nmc@latest
```

Optionally alias `nak` to `nak-nmc` so the feature is invisible:

```sh
alias nak=nak-nmc
```

Requires `nak` to already be on your `$PATH`.

## Usage

Transparent wrapper — any `.bit` identifier in any argument is
resolved before exec:

```sh
$ nak-nmc fetch nostr:m@testls.bit | jq -r .pubkey | head -1
6cdebccabda1dfa058ab85352a79509b592b2bdfa0370325e28ec1cb4f18667d

$ nak-nmc decode testls.bit
{
  "pubkey": "460c25e682fda7832b52d1f22d3d22b3176d972f60dcdc3212ed8c92ef85065c",
  ...
}

$ nak-nmc event --tag p=alice@example.bit -c 'hi'
```

Or use the explicit `resolve` subcommand when you just want the
hex pubkey:

```sh
$ nak-nmc resolve testls.bit
460c25e682fda7832b52d1f22d3d22b3176d972f60dcdc3212ed8c92ef85065c

$ nak key encode npub $(nak-nmc resolve testls.bit)
npub1gcrp9u6p0m60qk49r0j9k0f9tx96mvh0vrwdcvsjak3jthuzsvhqv2k3w4
```

## Accepted identifier shapes

- `example.bit` → root pubkey of the `d/example` record
- `alice@example.bit` → `alice` entry in `d/example`'s `nostr.names`
- `d/example`, `id/alice` → direct namespace references
- Any of the above inside a `nostr:` URI

## Resolution strategy

1. Build the canonical Namecoin name-index script.
2. Compute the Electrum scripthash (reversed SHA-256, hex).
3. Query `blockchain.scripthash.get_history` over TLS.
4. Fetch the latest transaction, parse the `NAME_UPDATE` output.
5. Pull the `nostr` field out of the value JSON.

Queries fall back across the three public Namecoin ElectrumX
servers (`electrumx.testls.space`, `nmc2.bitcoins.sk`,
`46.229.238.187`). All three serve self-signed certificates; we
pin their PEM blobs verbatim from the Amethyst reference and
accept either a system-trust match, a pinned-pool match, or a
raw SHA-256 fingerprint match.

## Transport selection (`NAK_NMC_TRANSPORT`)

Since `v0.2.0`, `nak-nmc` speaks **WebSocket-over-TLS (WSS)** in
addition to the traditional TCP+TLS Electrum transport. Control it
with the `NAK_NMC_TRANSPORT` environment variable:

| Value  | Behaviour                                                                  |
| ------ | -------------------------------------------------------------------------- |
| unset  | TCP+TLS only (default; unchanged from v0.1.x).                             |
| `tcp`  | Same as unset — TCP+TLS only.                                              |
| `wss`  | WSS only. Uses the ports 500**04** / 570**04** endpoints.                  |
| `auto` | Try TCP+TLS first, silently fall back to WSS on transport failure.         |

Definitive answers (name-not-found, name-expired) are never retried
over the alternate transport — the blockchain already answered.

```sh
# Classic TCP+TLS
$ nak-nmc resolve testls.bit

# Force WSS (useful behind corporate proxies that block ElectrumX ports)
$ NAK_NMC_TRANSPORT=wss nak-nmc resolve testls.bit

# Resilience mode: TCP first, WSS as backup
$ NAK_NMC_TRANSPORT=auto nak-nmc resolve testls.bit
```

Same public operators, same pinned certificates, same JSON-RPC —
only the framing differs.

## Upstream status

There's also [an upstream PR to `fiatjaf/nak`](https://github.com/fiatjaf/nak/pulls)
that integrates this code directly. Whether that lands or not,
`nak-nmc` ships the feature today.

## License

MIT. The `internal/nip05nmc/` package carries the attribution
header from the Amethyst Kotlin reference that it's a direct port
of.
