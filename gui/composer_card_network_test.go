package gui

import (
	"testing"
	"testing/synctest"

	"seedhammer.com/mk"
)

// A payload's mainnet mk1 card seated in a test-network wallet is refused as soon
// as every slot is seated, and its slot is asked again (network rule spec,
// amendment 4, B3; amendment 6, E2). In a wallet of both coin types, which is a
// mainnet wallet, the same card goes on to the key mapping.
func TestComposerRefusesAMainnetCardInATestWallet(t *testing.T) {
	const refusal = "The key card for slot @1 is for mainnet, and this wallet uses a test network."
	for _, c := range []struct {
		name, other string // the coin type of the key: record's path
		refused     bool
	}{{"test wallet", "1", true}, {"mixed wallet is mainnet", "0", false}} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newEngravedAwarePlatform()
				p.display = sh2DisplaySize
				ctx := NewContext(p)
				card, err := mk.Encode(netCard(t, originsLegal, "m/48'/1'/0'/2'", "mainnet"))
				if err != nil {
					t.Fatal(err)
				}
				ctx.sysw = composerSessionWith(append([]string{
					composerKeyRecordAt(t, originsUser, "m/48'/"+c.other+"'/0'/2'")}, card...), nil)
				frame, _, _, quit := runUITouchRaster(ctx, func() { composerFlow(ctx, &descriptorTheme) })
				defer quit()
				reach := func(want string) {
					t.Helper()
					if s, ok := pumpUntil(frame, want, 48); !ok {
						t.Fatalf("never reached %q: %q", want, s)
					}
				}
				fableStartWsh(t, ctx, frame)
				fableAddKeyedPath(t, ctx, frame, 0, 2, 2)
				fableDone(t, ctx, frame, 1)
				reach("Sorted keys, or your order?")
				click(&ctx.Router, Button3)
				reach("Wallet tie: needs every key")
				composerPageToEnd(t, ctx, frame)
				reach("Slot @0")
				click(&ctx.Router, Button3)
				reach("Slot @1")
				click(&ctx.Router, Button3)
				if !c.refused {
					reach("Key mapping")
					return
				}
				reach(refusal)
				click(&ctx.Router, Button3)
				reach("Leave unseated") // the slot's pick screen: asked again
			})
		})
	}
	assertModalBodyFits(t, "the composer's card refusal", errorScreenBody,
		cardNetworkRefusal("The key card for slot @31", true))
}
