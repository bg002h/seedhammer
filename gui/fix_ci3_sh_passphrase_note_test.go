package gui

import (
	"testing"
	"testing/synctest"

	"seedhammer.com/bip39"
)

// A words plate that carries the fingerprint of the wallet WITH a passphrase
// asks first whether it shall say that a passphrase is needed
// (f205-passphrase-fingerprint-on-words-only-plate, Brian 2026-12-24).
func TestFixCi3ShPassphraseNoteAsked(t *testing.T) {
	const bare, withPP = 0x73C5DA0A, 0xB4E3F5ED
	for _, tc := range []struct {
		name  string
		clk   []Button // after the fingerprint choice screen is up
		title string
		mfp   uint32
		asked bool
	}{
		{"yes stands first", []Button{Down, Button3, Button3}, "PASSPHRASE NEEDED", withPP, true},
		{"no", []Button{Down, Button3, Down, Button3}, "", withPP, true},
		{"back returns to the fingerprints", []Button{Down, Button3, Button1, Button3}, "", bare, true},
		{"the words' own fingerprint", []Button{Button3}, "", bare, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var titles []string
			var mfps []uint32
			seedPlateHook = func(title string, mfp uint32) {
				titles, mfps = append(titles, title), append(mfps, mfp)
			}
			t.Cleanup(func() { seedPlateHook = nil })
			synctest.Test(t, func(t *testing.T) {
				ctx := NewContext(typedPPPlatform())
				m := typedPPMnemonic(t)
				frame, quit := runUI(ctx, func() { backupWalletFlow(ctx, &descriptorTheme, m) })
				defer quit()
				frame()
				click(&ctx.Router, Button3) // confirm seed
				typedPPAnswer(t, ctx, frame, "TREZOR")
				if c, ok := pumpUntil(frame, "B4E3F5ED", 32); !ok {
					t.Fatalf("no fingerprint choice: %q", c)
				}
				asked := false
				for _, b := range tc.clk {
					click(&ctx.Router, b)
					for range 3 {
						c, ok := frame()
						if !ok {
							break
						}
						asked = asked || uiContains(c, "These words alone do not open that wallet")
					}
				}
				for range 8 {
					if _, ok := frame(); !ok {
						break
					}
				}
				if asked != tc.asked {
					t.Errorf("asked = %v, want %v", asked, tc.asked)
				}
			})
			if len(titles) != 1 || titles[0] != tc.title || mfps[0] != tc.mfp {
				t.Errorf("plates = %q %08X, want one, %q %08X", titles, mfps, tc.title, tc.mfp)
			}
		})
	}
}

// The line fits the plate at every word count, with the longest words.
func TestFixCi3ShPassphraseNoteFitsEveryWordCount(t *testing.T) {
	var long bip39.Word
	for w := range bip39.Word(2048) {
		if len(bip39.LabelFor(w)) == bip39.LongestWord {
			long = w
			break
		}
	}
	params := newPlatform().EngraverParams()
	for _, n := range []int{12, 15, 18, 21, 24} {
		m := make(bip39.Mnemonic, n)
		for i := range m {
			m[i] = long
		}
		m = m.FixChecksum() // only the last word may be shorter
		with, err := engraveSeedTitled(params, m, 0xB4E3F5ED, passphraseNeededLine)
		if err != nil {
			t.Errorf("%d words: %v", n, err)
			continue
		}
		without, err := engraveSeed(params, m, 0xB4E3F5ED)
		if err != nil {
			t.Fatal(err)
		}
		if with.Duration <= without.Duration {
			t.Errorf("%d words: the plate with the line cuts no more than the plate without", n)
		}
	}
}
