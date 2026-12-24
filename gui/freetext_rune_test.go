package gui

import (
	"fmt"
	"testing"
)

// F-706: a `text:` record arrives from a payload or a tag, so it can carry a
// character the plate face has no glyph for. engrave.String panics on such a
// character, so it must be refused before a plate is built.

func TestPayloadTextRuneTheFontLacksIsRefused(t *testing.T) {
	for _, tc := range []struct {
		name, text, want string
	}{
		{"accented", "h\u00e9llo", "Character 2 (U+00E9)"},
		{"no-break space", "ab\u00a0cd", "Character 3 (U+00A0)"},
		{"zero-width space", "abc\u200b", "Character 4 (U+200B)"},
		{"carriage return", "ab\r\ncd", "Character 3 (U+000D)"},
		// A newline counts as one character.
		{"second line", "ab\ncd\u00e9", "Character 6 (U+00E9)"},
		{"not UTF-8", "a\xffb", "Character 2 (U+FFFD)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			built := 0
			freetextEngraveHook = func(Plate) { built++ }
			t.Cleanup(func() { freetextEngraveHook = nil })

			h := newPPHarness(t)
			h.start(func() {
				engraveTextFlowFrom(h.ctx, &descriptorTheme, tc.text, srcNFC)
			})
			h.mustReach("Source")
			h.tapNav(Button3)
			ftPastQR(h, false)
			ftOK(h)
			// Today the flow goes on to the title, footer and confirm screens
			// and panics at the engrave step.
			if !h.pump(8, tc.want) {
				ftOK(h) // title
				ftOK(h) // footer
				h.mustReach("Confirm")
				ftOK(h) // engrave
				t.Fatalf("never showed %q; last frame %q", tc.want, h.content)
			}
			if !uiContains(h.content, "not in the plate font") {
				t.Errorf("the refusal does not say why: %q", h.content)
			}
			// Dismissing it stays on the text step, record intact.
			h.tapNav(Button3)
			h.mustReach("lines")
			if got := ftKbd(h).Fragment; got != tc.text {
				t.Errorf("the field holds %q, want the record %q", got, tc.text)
			}
			if built != 0 {
				t.Errorf("%d plates were handed to the engraver", built)
			}
		})
	}
}

// The other payload text that reaches a plate is a `pass:` record. The keyboard
// step stops it before any plate is built.
func TestPayloadPassRuneTheFontLacksIsRefused(t *testing.T) {
	h := newPPHarness(t)
	h.start(func() {
		engravePassphraseFlowFrom(h.ctx, &descriptorTheme, []byte("h\u00e9llo"), srcNFC)
	})
	h.mustReach("Source")
	h.tapNav(Button3)
	h.mustReach("/100")
	h.tapWidget("ok")
	h.mustReach("only engrave printable ASCII")
}

// The plate builder itself returns an error rather than panicking, whatever
// route reaches it, and it judges each block by the face that block is cut in.
func TestFreeTextPlateBuildRefusesMissingRune(t *testing.T) {
	P := newPlatform().EngraverParams()
	for i, plan := range []*ftPlan{&ftPlanSH, &ftPlanConst} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			if _, err := ftBuildPlate(P, plan, "h\u00e9llo", "", "", false, 0, 1); err == nil {
				t.Fatal("a plate was built from a character the face lacks")
			}
		})
	}
	// U+001F is the visible-space mark of the constant face only.
	if _, err := ftBuildPlate(P, &ftPlanSH, "a\x1fb", "", "", false, 0, 1); err == nil {
		t.Error("font/sh has no U+001F, yet the plate was built")
	}
	if _, err := ftBuildPlate(P, &ftPlanConst, "a\x1fb", "", "", false, 0, 1); err != nil {
		t.Errorf("font/constant has U+001F: %v", err)
	}
}
