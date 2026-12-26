package gui

import (
	"slices"
	"testing"

	"seedhammer.com/bundle"
	"seedhammer.com/gui/widget"
	"seedhammer.com/mk"
)

// F3 of the promise hunt of 2026-12-24: the key card of another wallet is not
// "verified" with a policy, is named, and is not engraved without a yes.

func fixHuntCards(t *testing.T, sets ...[]string) []bundleCard {
	t.Helper()
	g := &bundleGatherer{}
	for _, s := range slices.Concat(sets...) {
		g.offer(mdmkText(s))
	}
	if len(g.cards) != len(sets) {
		t.Fatalf("%d cards, want %d", len(g.cards), len(sets))
	}
	return g.cards
}

func TestFixHuntShForeignKeyCards(t *testing.T) {
	good, other := fixHuntBundle(t, ""), fixHuntBundle(t, "another") // 73c5da0a, 5d2fe437
	template := func(b bundle.Bundle) bundle.Bundle {
		t.Helper()
		out, err := templateizeBundle(b)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	goodT := template(good)
	card, err := mk.Decode(other.MK1)
	if err != nil {
		t.Fatal(err)
	}
	card.WalletTies = tiesOf(t, good.MD1)
	claims, err := mk.Encode(card)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		sets [][]string
		want []bool
	}{
		{"its own card", [][]string{good.MD1, good.MK1}, []bool{false, false}},
		{"another wallet's", [][]string{good.MD1, other.MK1}, []bool{false, true}},
		{"another key that names this wallet", [][]string{good.MD1, claims}, []bool{false, true}},
		{"a template and its card", [][]string{goodT.MD1, goodT.MK1}, []bool{false, false}},
		// It fits the template's one slot: the run is refused (checkRun), not asked.
		{"a template and another card", [][]string{goodT.MD1, other.MK1}, []bool{false, false}},
		{"no policy", [][]string{good.MK1, other.MK1}, []bool{false, false}},
		{"two policies", [][]string{good.MD1, other.MD1, other.MK1}, []bool{false, false, false}},
	} {
		got, err := foreignKeyCards(fixHuntCards(t, tc.sets...))
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v %v, want %v", tc.name, got, err, tc.want)
		}
	}
}

func TestFixHuntShForeignKeyCardIsAsked(t *testing.T) {
	good, other := fixHuntBundle(t, ""), fixHuntBundle(t, "another")
	const question = "Key card 2 (fp 5d2fe437) is not of this wallet policy"
	for _, door := range []string{"bundle", "policy"} {
		for _, tc := range []struct {
			name    string
			mk1     []string
			answer  []Button
			reaches string
		}{
			{"left out by default", other.MK1, []Button{Button3}, "Card 1 of 1"},
			{"engraved after a yes", other.MK1, []Button{Down, Button3}, "Card 1 of 2"},
			{"back to the review", other.MK1, []Button{Button1}, "1 cards verified"},
			{"its own card is not asked about", good.MK1, nil, "Card 1 of 2"},
		} {
			t.Run(door+"/"+tc.name, func(t *testing.T) {
				p := newPlatform()
				p.display = sh2DisplaySize
				ctx := NewContext(p)
				cards := slices.Concat(good.MD1, tc.mk1)
				if door == "bundle" {
					ctx.syswBundleSeeds = cards
				} else {
					ctx.sysw = composerSessionWith(cards, nil)
				}
				frame, quit := runUI(ctx, func() {
					if door == "bundle" {
						bundleFlow(ctx, &descriptorTheme)
					} else {
						walletPolicyFlow(ctx, &descriptorTheme)
					}
				})
				defer quit()
				until := func(want string) string {
					t.Helper()
					c, ok := pumpUntil(frame, want, 96)
					if !ok {
						t.Fatalf("no %q; got %q", want, c)
					}
					return c
				}
				if door == "policy" {
					// The refugium build scans no cards, so it has neither the
					// first row nor the second question.
					scans := uiContains(until("From payload"), "Scan cards")
					if scans {
						click(&ctx.Router, Down)
					}
					click(&ctx.Router, Button3)
					if scans {
						until("Cards from where?")
						click(&ctx.Router, Button3)
					}
				}
				until("mk1 keys:")
				click(&ctx.Router, Button3)
				if door == "policy" {
					until("Policy-ID")
					readToEnd(&ctx.Router, frame)
					click(&ctx.Router, Button3)
				}
				review := until("cards verified")
				if tc.answer == nil {
					if !uiContains(review, "2 cards verified") || uiContains(review, "NOT of this wallet policy") {
						t.Errorf("review %q", review)
					}
				} else {
					if !uiContains(review, "1 cards verified") {
						t.Errorf("the other wallet's card is counted: %q", review)
					}
					if !uiContains(review, "NOT of this wallet policy") || !uiContains(review, "5d2fe437") {
						t.Errorf("the other wallet's card is not named: %q", review)
					}
				}
				readToEnd(&ctx.Router, frame)
				click(&ctx.Router, Button3)
				if tc.answer != nil {
					until(question)
					click(&ctx.Router, tc.answer...)
				}
				until(tc.reaches)
			})
		}
	}
}

// The leads that this change adds stay in the lead's band.
func TestFixHuntShLeadsFit(t *testing.T) {
	ctx := NewContext(newPlatform())
	other := fixHuntCards(t, fixHuntBundle(t, "another").MK1)[0]
	for _, lead := range []string{foreignKeyCardLead(99, other), passphraseNoteKeyLead, passphraseNoteWordsLead} {
		if _, sz := widget.Labelw(&ctx.B, ctx.Styles.lead, sh2DisplaySize.X-2*8, descriptorTheme.Text, lead); sz.Y > leadingSize {
			t.Errorf("%q is %d high, the band is %d", lead, sz.Y, leadingSize)
		}
	}
}
