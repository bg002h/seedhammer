package gui

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"seedhammer.com/backup"
	"seedhammer.com/sysw"
)

// The Hashlock plates flow reads a payload md1 that is one unchunked string.
// The ids are the host's (md 0.25.0 `md inspect`): the first four bytes of the
// Template-ID for a key-less card. A keyed card never fits one string.
func TestFixShHashlockPlateStubOneString(t *testing.T) {
	const (
		// wsh(and_v(v:pk(@0/<0;1>/*),sha256(<digest of hashlockAnchorPhrase>)))
		locked = "md1pqztvyyy4qqxpye55ahpnahp650x7vq2rn2tx65jsh245fhqecwa7sj90f4nvldmdujm9sksdatd7ausymmywlnakdqf"
		single = "md1pqztvyyy4qqxqqksdatd7aurr8jf3e5vd79u"      // wpkh(@0/<0;1>/*)
		multi  = "md1pqjtvyyy4qqxppcgsc95gm6kmamcscux5qnkahepd" // 2-of-3 wsh sortedmulti
	)
	keyed := []string{ // wpkh(@0/<0;1>/*) with its xpub
		"md1plh5tsgqyq802gggqpsq652qqqqqqqjjn5z4jrwwujkrfcn5j59s3jnsrcrhnlagpftrf9aq6svd6k9r8m7my",
		"md1plh5tsg9nc3m9fy8uqfc85cha4npxa2dk8vwpj7gx74hwqxqdp083jehp5tdrfa0n5zdfkhpxvuptweywsq",
	}
	for _, tc := range []struct {
		name string
		md1  []string
		want string // the plate's stub row; empty for no row
	}{
		{"one-string, hashlock in it", []string{locked}, "template id starts: f3cd311a"},
		// A policy that does not hold the plate's digest names no wallet: the
		// steel would name a wallet this preimage does not open
		// (sh-hashlock-plate-stub-unrelated-policy).
		{"one-string, single-sig", []string{single}, ""},
		{"one-string, multisig", []string{multi}, ""},
		{"keyed, chunked, no hashlock", keyed, ""},
		{"two one-string policies", []string{locked, single}, ""},
		{"the same one-string twice", []string{single, single}, ""},
		{"one-string and a keyed set", append([]string{single}, keyed...), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const phrase = hashlockAnchorPhrase
				s := composerSessionWith(tc.md1,
					[]string{composerTestPhraseRecord(sysw.HashlockSHA256, phrase)})
				var built []backup.Hashlock
				composerHashlockPlateBuiltHook = func(d backup.Hashlock) { built = append(built, d) }
				t.Cleanup(func() { composerHashlockPlateBuiltHook = nil })

				p := newEngravedAwarePlatform()
				p.engraver = newEngraver()
				p.display = sh2DisplaySize
				ctx := NewContext(p)
				ctx.sysw = s
				frame, drawer, quit := runUITouch(ctx, func() { composerHashlockPlatesFlow(ctx, &descriptorTheme) })
				defer quit()
				if c, ok := pumpUntil(frame, "derive to see the digest", 24); !ok {
					t.Fatalf("no list: %q", c)
				}
				pts := plateHitPoints(ctx, drawer())
				tap(&ctx.Router, drawer(), pts[0])
				frame()
				click(&ctx.Router, Button3)
				// A payload that holds md1 and gives the plate no stub says so.
				if tc.want == "" {
					says := "holds a hash of this preimage" // no md1 here holds it
					if slices.Contains(tc.md1, locked) {
						says = "This plate names no wallet"
					}
					if c, ok := pumpUntil(frame, says, 24); !ok {
						t.Fatalf("the missing stub is not said: %q", c)
					}
					click(&ctx.Router, Button3)
				}
				if c, ok := pumpUntil(frame, "do not cut this preimage", 24); !ok {
					t.Fatalf("no form pick: %q", c)
				}
				pts = plateHitPoints(ctx, drawer())
				tap(&ctx.Router, drawer(), pts[1])
				frame()
				click(&ctx.Router, Button3)
				if c, ok := pumpUntil(frame, "Engrave Plate", 32); !ok {
					t.Fatalf("no engrave screen: %q", c)
				}
				if len(built) != 1 {
					t.Fatalf("built %d plates", len(built))
				}
				rows := built[0].Locator
				t.Logf("locator: %q", rows)
				names := slices.DeleteFunc(slices.Clone(rows), func(r string) bool {
					return !strings.HasPrefix(r, "template id") && !strings.HasPrefix(r, "wallet tie")
				})
				var want []string
				if tc.want != "" {
					want = []string{tc.want}
				}
				if !slices.Equal(names, want) {
					t.Errorf("wallet rows = %q, want %q", names, want)
				}
				click(&ctx.Router, Button1)
			})
		})
	}
}
