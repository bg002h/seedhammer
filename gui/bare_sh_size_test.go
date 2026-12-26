package gui

import (
	"strings"
	"testing"

	"seedhammer.com/md"
	"seedhammer.com/sysw"
)

// TestBareShCardOver520BytesOnEveryRoad: a bare sh() script is one stack element,
// and one of 521 bytes can never be spent (md/testdata/bare_sh_520.tsv, judged by
// Bitcoin Core). Every road says so and none cuts a plate; 520 is read.
func TestBareShCardOver520BytesOnEveryRoad(t *testing.T) {
	const says = "This md1 is a script of more than 520 bytes, so money sent to it can never be spent."
	for _, tc := range []struct {
		card    string
		refused bool
	}{
		{"bare_sh_520", false},
		{"bare_sh_521", true},
		{"bare_sh_689", true}, // in one string
	} {
		t.Run(tc.card, func(t *testing.T) {
			card := forkBuiltChunks(t, tc.card)
			check := func(road, text string) {
				if got := uiContains(strings.ReplaceAll(text, " ", ""), says); got != tc.refused {
					t.Errorf("%s: refused = %v, want %v: %q", road, got, tc.refused, text)
				}
			}
			said := func(err error) string {
				if err != nil {
					return unreadCardOr(err, "not read")
				}
				return ""
			}
			_, err := md.DecodeChunks(card)
			check("the card", said(err))
			if len(card) == 1 {
				text, _ := unreadString(card[0])
				check("one string", text)
			}
			check("a payload", said(sysw.MDMKUnread(card)[0]))
			lines, err := walletPolicyConsentLines(card, nil)
			if err != nil {
				lines = []string{err.Error()}
			}
			check("Engrave Wallet Policy", strings.Join(lines, "\n"))

			g, st := &bundleGatherer{}, bundleDropped
			for _, s := range card {
				st = g.offer(mdmkText(s))
			}
			if got := st == bundleUnread; got != tc.refused {
				t.Errorf("the bundle gather answers %v, want refused = %v", st, tc.refused)
			}

			roads := map[string]func(*Context){
				"Inspect": func(ctx *Context) { gatheredDescriptorFlow(ctx, &descriptorTheme, card) },
			}
			if len(card) == 1 {
				roads["one string's menu"] = func(ctx *Context) { mdmkFlow(ctx, &descriptorTheme, mdmkText(card[0])) }
			}
			for road, flow := range roads {
				ctx := NewContext(newPlatform())
				frame, quit := runUI(ctx, func() { flow(ctx) })
				seen, _ := pumpUntil(frame, says, 8)
				quit()
				check(road, seen)
			}
		})
	}
}
