package gui

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/mk"
)

// With no coin type in any slot the md1 card does not say its network, and the
// build flow's key cards decide. The flow hands that to the verify and to the
// restore document; both are driven here through the real screens.
func TestBuildFlowTestCardsReachTheVerifyAndTheRestoreDocument(t *testing.T) {
	var records []string
	for _, c := range []mk.Card{
		netCard(t, fixtureMasterA, "m/45'", "testnet"), // the operator's own slot
		netCard(t, originsLegal, "m/45'/0'", "testnet"),
	} {
		strs, err := mk.Encode(c)
		if err != nil {
			t.Fatal(err)
		}
		records = append(records, strs...)
	}
	synctest.Test(t, func(t *testing.T) {
		var verifyNet *chaincfg.Params
		calls := 0
		prev := multisigVerifyFn
		multisigVerifyFn = func(_ *Context, _ *Colors, _ bool, _ []int, _ []string, rec *verifyRecord) multisigVerifyResult {
			calls++
			verifyNet = rec.cardNet
			return verifyComplete
		}
		t.Cleanup(func() { multisigVerifyFn = prev })

		e := newEngraver()
		p := newPlatform()
		p.display = sh2DisplaySize
		p.engraver = e
		ctx := NewContext(p)
		ctx.sysw = sessionHolding(records...)
		frame, _, _, quit := runUITouchRaster(ctx, func() { buildMultisigPolicyFlow(ctx, &descriptorTheme) })
		defer quit()
		reach := func(want string) {
			t.Helper()
			if s, ok := pumpUntil(frame, want, 160); !ok {
				t.Fatalf("never reached %q: %q", want, s)
			}
		}
		next := func(want string) {
			t.Helper()
			reach(want)
			click(&ctx.Router, Button3)
			frame()
		}
		buildWalkParamPickers(t, ctx, frame) // wsh, n=2, k=1, @0, no fingerprints
		reach("key on a card?")
		click(&ctx.Router, Down, Button3) // YES, CHECK THE CARD
		frame()
		reach("mk1 keys: 2")
		click(&ctx.Router, Button3) // Done adding cards
		frame()
		next("Payload cards")
		next("Choose number of words")
		driveWords(&ctx.Router, fixtureMasterA)
		next("passphrase") // Skip
		next("Key sources")
		reach("Wallet tie:")
		readToEnd(&ctx.Router, frame)
		click(&ctx.Router, Button3)
		frame()
		next("Which md1?") // the full policy
		reach("EXPERIMENTAL")
		press(&ctx.Router, Button3)
		frame()
		time.Sleep(confirmDelay)
		frame()
		reach("What to engrave?")
		click(&ctx.Router, Down, Button3) // Watch-only
		frame()
		next("Plate Count")
		kitPastWarning(t, ctx, frame)
		s5EngraveEveryPlate(t, ctx, frame, e)
		next("Bundle engraved.")            // the ms1 reminder
		next("Verify the engraved plates?") // Verify now
		reach("Descriptor:")
		if calls != 1 || verifyNet != &chaincfg.TestNet3Params {
			t.Errorf("the verify ran %d time(s); test network handed over: %v", calls, verifyNet == &chaincfg.TestNet3Params)
		}
		for _, want := range []string{"tpub", "tb1q"} {
			if s, ok := composerPageUntil(t, ctx, frame, want, 16); !ok {
				t.Errorf("the restore document shows no %q: %q", want, s)
			}
		}
	})
}
