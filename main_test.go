package main

import (
	"testing"
)

func TestDotBitRegexMatches(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"testls.bit", []string{"testls.bit"}},
		{"m@testls.bit", []string{"m@testls.bit"}},
		{"nostr:m@testls.bit", []string{"m@testls.bit"}},
		{"no match here", nil},
		{"npub1abcdef", nil},
		{"example.com", nil},
		{"HELLO@EXAMPLE.BIT", []string{"HELLO@EXAMPLE.BIT"}},
		{"prefix testls.bit suffix", []string{"testls.bit"}},
	}
	for _, tc := range cases {
		got := dotBitRegex.FindAllString(tc.in, -1)
		if len(got) != len(tc.want) {
			t.Errorf("%q: matches = %v, want %v", tc.in, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%q: matches[%d] = %q, want %q", tc.in, i, got[i], tc.want[i])
			}
		}
	}
}
