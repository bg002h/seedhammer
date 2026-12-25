package gui

import (
	"testing"
	"testing/synctest"
)

// The key card of a wallet with a passphrase asks the words plate's question
// (f205-passphrase-fingerprint-on-words-only-plate, second half).
func TestFixHuntShKeyCardAsksForThePassphraseNote(t *testing.T) {
	const asks = "The words alone do not lead to this key"
	for _, tc := range []struct {
		name   string
		pp     string
		answer []Button
		title  string
	}{
		{"yes stands first", "TREZOR", []Button{Button3}, "PASSPHRASE NEEDED"},
		{"no", "TREZOR", []Button{Down, Button3}, ""},
		{"back returns to the path", "TREZOR", []Button{Button1}, ""},
		{"no passphrase", "", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				marks := plateMarks(t)
				ctx := NewContext(typedPPPlatform())
				frame, quit := runUI(ctx, func() { deriveXpubFlow(ctx, &descriptorTheme) })
				defer quit()
				until := func(want string) {
					t.Helper()
					if c, ok := pumpUntil(frame, want, 240); !ok {
						t.Fatalf("no %q; got %q", want, c)
					}
				}
				typedPPSeed(ctx, frame)
				if tc.pp != "" {
					typedPPAnswer(t, ctx, frame, tc.pp)
				} else {
					until(ppQuestion)
					click(&ctx.Router, Button3)
				}
				until("Script type")
				click(&ctx.Router, Button3)
				until("Network")
				click(&ctx.Router, Button3)
				until("Verify Xpub")
				click(&ctx.Router, Button3)
				if tc.answer != nil {
					until(asks)
					click(&ctx.Router, tc.answer...)
				}
				if tc.answer != nil && tc.answer[0] == Button1 {
					until("Script type")
					return
				}
				until("This card names no wallet.")
				fableHold(ctx, frame)
				until("Choose engraving")
				if len(*marks) != 1 || (*marks)[0] != [2]string{tc.title, ""} {
					t.Errorf("marks %q, want the title %q", *marks, tc.title)
				}
			})
		})
	}
}

// The line fits each plate form of a key card, and the test-network mark with it.
func TestFixHuntShKeyCardNoteFits(t *testing.T) {
	for _, s := range fixHuntBundle(t, "TREZOR").MK1 {
		bare, _, err := validateMdmk(newPlatform(), s, "", "")
		if err != nil {
			t.Fatal(err)
		}
		title, footer := testNetworkMark(passphraseNeededLine, "")
		for _, m := range [][2]string{{passphraseNeededLine, ""}, {title, footer}} {
			if got, _, err := validateMdmk(newPlatform(), s, m[0], m[1]); err != nil || len(got) != len(bare) {
				t.Errorf("%q: %q %v, want %q", m, got, err, bare)
			}
		}
	}
}
