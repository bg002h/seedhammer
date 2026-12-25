package gui

import (
	"strings"
	"testing"

	"seedhammer.com/mk"
)

// sh-multisig-keyless-set-refused (F-580): Engrave Multisig -> Supply policy,
// given a key-less md1 (with or without its key cards), says why and names
// Wallet Policy, and Wallet Policy takes that set.
func TestFixShMultisigKeylessSet(t *testing.T) {
	if !strings.Contains(multisigKeylessSupplyText, "keys inside") {
		t.Error("keyless refusal does not require keys inside the policy card")
	}
	// One key card per slot, stubbed on the template: the set as named.
	keyed := loadVectorChunks(t, seatVector)
	tmpl, cards, address := seatFixture(t)
	var cardStrings []string
	for _, c := range cards {
		s, err := mk.Encode(c)
		if err != nil {
			t.Fatalf("mk.Encode: %v", err)
		}
		cardStrings = append(cardStrings, s...)
	}
	join := func(a, b []string) []string {
		return append(append([]string(nil), a...), b...)
	}

	const keyless = "This policy card has no keys, so a seed cannot be checked against it."
	const way = "To engrave this card and its key cards without a seed, use Wallet Policy."
	const exactlyOne = "Supply exactly one wallet-policy md1 (and no key cards)."
	for _, tc := range []struct {
		name    string
		records []string
		want    []string
	}{
		{"keyless alone", tmpl, []string{keyless, way}},
		{"keyless with key cards", join(tmpl, cardStrings), []string{keyless, way}},
		{"keyed reaches seed entry", keyed, []string{"Choose number of words"}},
		{"keyed with key cards", join(keyed, cardStrings), []string{exactlyOne}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pl := newPlatform()
			pl.display = sh2DisplaySize
			ctx := NewContext(pl)
			ctx.syswBundleSeeds = append([]string(nil), tc.records...)
			frame, quit := runUI(ctx, func() { supplyMultisigPolicyFlow(ctx, &descriptorTheme) })
			defer quit()
			if c, ok := pumpUntil(frame, "md1 descriptors: 1", 64); !ok {
				t.Fatalf("md1 never reached the gatherer: %q", c)
			}
			click(&ctx.Router, Button3)
			c, ok := pumpUntil(frame, tc.want[0], 64)
			if !ok {
				t.Fatalf("want %q, got %q", tc.want[0], c)
			}
			for _, w := range tc.want[1:] {
				if !uiContains(c, w) {
					t.Errorf("want %q, got %q", w, c)
				}
			}
		})
	}

	t.Run("the named way takes the set", func(t *testing.T) {
		g := &bundleGatherer{}
		for _, s := range join(tmpl, cardStrings) {
			g.offer(mdmkText(s))
		}
		md1, ok := walletPolicyMd1(g.cards)
		if !ok {
			t.Fatalf("Wallet Policy does not take %d cards", len(g.cards))
		}
		keyCards, err := walletPolicyKeyCards(g.cards)
		if err != nil || len(keyCards) != len(cards) {
			t.Fatalf("key cards: %d, %v", len(keyCards), err)
		}
		lines, err := walletPolicyConsentLines(md1, keyCards)
		if err != nil {
			t.Fatalf("Wallet Policy refuses the set: %v", err)
		}
		if all := strings.ReplaceAll(strings.Join(lines, ""), "\n", ""); !strings.Contains(all, address) {
			t.Errorf("Wallet Policy shows no address %s: %q", address, lines)
		}
	})

	t.Run("fits", func(t *testing.T) {
		assertModalBodyFits(t, "keyless supply", errorScreenBody, multisigKeylessSupplyText)
	})
}
