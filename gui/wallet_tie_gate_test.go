package gui

import (
	"strings"
	"testing"

	"seedhammer.com/md"
)

// Each consent or notice that speaks of a card's wallet can run over several
// pages, and the word that matters can stand on the last one. Button3 on an
// earlier page does not go on.
func TestTieScreensAreReadToTheEnd(t *testing.T) {
	const vector = "keyed_compose_preset_kofn_recovery"
	th := &descriptorTheme
	keyed, keyless, untied := tieCards(t, vector, func(int, [4]byte) [][4]byte { return nil })
	_, _, strangers := tieCards(t, vector, func(int, [4]byte) [][4]byte { return [][4]byte{{0x4b, 0xb3, 0xaa, 0xbd}} })
	consent, err := consentOf(t, keyless, untied)
	if err != nil {
		t.Fatal(err)
	}
	p, _, _, self, cosigners := s5TraceB(t)
	assembled, slots, err := assembleBuildPolicy(p, self, cosigners)
	if err != nil {
		t.Fatal(err)
	}
	slotKeys, origins, err := buildSlotKeyStrings(assembled, self, cosigners)
	if err != nil {
		t.Fatal(err)
	}
	tmpl, err := md.StripToTemplate(assembled)
	if err != nil {
		t.Fatal(err)
	}
	run := withPolicy(keyless, untied...)

	for _, c := range []struct {
		name string
		show func(ctx *Context) bool
	}{
		{"Wallet Policy's consent", func(ctx *Context) bool {
			return walletPolicyConsentScreen(ctx, th, "Wallet Policy", strings.Split(consent, "\n"))
		}},
		{"the review of a run", func(ctx *Context) bool {
			return bundleReviewFlow(ctx, th, run, make([]bool, len(run)), checkRun(run).sure)
		}},
		{"the notes before a cut", func(ctx *Context) bool {
			return checkRunGate(ctx, th, "Engrave Bundle", withPolicy(keyed, strangers...))
		}},
		{"the Policy Review", func(ctx *Context) bool {
			return buildReviewFlow(ctx, th, p.Script, "wallet tie: 7cb27ebf", slots, slotKeys, p.IncludeFp, nil,
				heldSlotOrigins(p.SelfSlots, origins))
		}},
		{"the consent to a template plate", func(ctx *Context) bool {
			return templateConsentFlow(ctx, th, "wallet tie: 7cb27ebf", tmpl)
		}},
		{"the wallet tie screen", func(ctx *Context) bool {
			forward, _ := composerTieFlow(ctx, th, keyless, keyed, composerTieUnchanged)
			return forward
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			pl := newPlatform()
			if c.name != "the notes before a cut" { // four notes are one page there
				pl.display = sh2DisplaySize
			}
			ctx := NewContext(pl)
			done, went := false, false
			frame, quit := runUI(ctx, func() { went = c.show(ctx); done = true })
			defer quit()
			first, ok := frame()
			if !ok {
				t.Fatal("no screen")
			}
			click(&ctx.Router, Button3)
			if again, _ := frame(); done || again != first {
				t.Fatalf("Button3 on the first page went on (%v), from %q to %q", went, first, again)
			}
			pages := 1
			for ; pages < 20; pages++ {
				click(&ctx.Router, Button2)
				if next, _ := frame(); next == first {
					break
				}
			}
			if pages < 2 {
				t.Fatalf("one page only: %q", first)
			}
			click(&ctx.Router, Button3)
			if frame(); !done || !went {
				t.Errorf("after %d pages Button3 does not go on", pages)
			}
			t.Logf("%d pages", pages)
		})
	}
}

// The screen before an untied card is one page, and is held to confirm.
func TestUntiedCardScreensAreOnePage(t *testing.T) {
	for _, body := range []string{untiedCardBody, underivableWalletBody} {
		pl := newPlatform()
		pl.display = sh2DisplaySize
		ctx := NewContext(pl)
		done := false
		frame, quit := runUI(ctx, func() { untiedCardConfirm(ctx, &descriptorTheme, body); done = true })
		text, ok := frame()
		if !ok || !uiContains(text, body) || !uiContains(text, "Hold button to confirm.") {
			t.Errorf("%q does not draw all of %q", text, body)
		}
		click(&ctx.Router, Button3)
		if frame(); done {
			t.Errorf("a short press goes on from %q", body)
		}
		quit()
	}
}
