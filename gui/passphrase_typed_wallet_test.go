package gui

import (
	"testing"
	"testing/synctest"
)

// A passphrase typed on the device makes the same wallet in every build. The
// words are the public BIP-39 test vector "abandon ... about" with passphrase
// TREZOR, BIP-84 (mainnet).
const (
	typedPassphraseFingerprint = "b4e3f5ed"
	typedPassphraseAddress     = "bc1qv5rmq0kt9yz3pm36wvzct7p3x6mtgehjul0feu"
)

func TestTypedPassphraseWalletIsTheSameInEveryBuild(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngraver()
		p := newPlatform()
		p.display = sh2DisplaySize
		p.engraver = e
		ctx := NewContext(p)
		frame, quit := runUI(ctx, func() { engraveSingleSigFlow(ctx, &descriptorTheme) })
		defer quit()
		frame()
		click(&ctx.Router, Button3) // 12 WORDS
		frame()
		driveWords(&ctx.Router, abandonAboutPhrase())
		step := func(want string) {
			t.Helper()
			if c, ok := pumpUntil(frame, want, 160); !ok {
				t.Fatalf("did not reach %q; got %q", want, c)
			}
		}
		step("Wallet Type")
		click(&ctx.Router, Button3) // BIP-84
		step("passphrase")
		click(&ctx.Router, Down) // Add passphrase
		frame()
		click(&ctx.Router, Button3)
		step("Enter Passphrase")
		runes(&ctx.Router, "TREZOR")
		click(&ctx.Router, Button3)
		step("Engrave Mode")
		click(&ctx.Router, Down) // Watch-only
		frame()
		click(&ctx.Router, Button3)
		step("Engrave wallet policy")
		click(&ctx.Router, Button3) // Full policy md1
		step("Plates To Cut")
		click(&ctx.Router, Button3)
		frame()
		plates := 0
		for {
			if _, ok := pumpUntil(frame, "Choose engraving", 96); !ok {
				break
			}
			click(&ctx.Router, Button3)
			frame()
			s5EngraveOnePlate(t, ctx, frame, e)
			if plates++; plates > 24 {
				t.Fatal("the engrave loop did not terminate")
			}
		}
		if _, ok := pumpUntil(frame, "Verify the engraved plates?", 32); !ok {
			click(&ctx.Router, Button3) // dismiss the ms1 reminder
			frame()
			step("Verify the engraved plates?")
		}
		click(&ctx.Router, Down) // Skip
		frame()
		click(&ctx.Router, Button3)
		step("Passphrase Plate")
		click(&ctx.Router, Button3) // Skip
		frame()
		doc := s6aRestoreDocPages(t, ctx, frame)
		for _, want := range []string{typedPassphraseFingerprint, typedPassphraseAddress} {
			if !uiContains(doc, want) {
				t.Errorf("the restore document does not show %q:\n%s", want, doc)
			}
		}
	})
}
