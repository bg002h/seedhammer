package gui

import (
	"encoding/hex"
	"fmt"
	"testing"

	"seedhammer.com/sysw"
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
		{"tab", "ab\tcd", "Character 3 (U+0009)"},
		// The constant face has this one; the screen does not.
		{"space mark", "a\x1fb", "Character 2 (U+001F)"},
	} {
		for _, road := range []string{"tag", "payload"} {
			t.Run(tc.name+" from "+road, func(t *testing.T) {
				built := 0
				freetextEngraveHook = func(Plate) { built++ }
				t.Cleanup(func() { freetextEngraveHook = nil })

				h := newPPHarness(t)
				done := false
				if road == "tag" {
					h.start(func() {
						engraveObjectFlow(h.ctx, &descriptorTheme, freeTextScan(tc.text))
						done = true
					})
				} else {
					h.ctx.sysw = sessionHolding(sysw.TextPrefix + hex.EncodeToString([]byte(tc.text)))
					h.start(func() {
						engraveTextFlow(h.ctx, &descriptorTheme)
						done = true
					})
					h.mustReach("Text from where?")
					h.tapNav(Button3) // FROM PAYLOAD
				}
				h.mustReach(tc.want + " of the record cannot be engraved, so the record was not used. Change the record.")
				// Dismissing it leaves the program.
				h.tapNav(Button3)
				for i := 0; i < 8 && !done; i++ {
					h.frame()
				}
				if !done {
					t.Errorf("the program did not leave; last frame %q", h.content)
				}
				if built != 0 {
					t.Errorf("%d plates were handed to the engraver", built)
				}
			})
		}
	}
	body := "Character 4090 (U+10FFFF) of the record cannot be engraved, so the record was not used. Change the record."
	assertModalBodyFits(t, body, errorScreenBody, body)
}

// Printable ASCII and newlines still reach the text screen whole.
func TestPayloadTextPrintableIsTaken(t *testing.T) {
	const text = " ~a\n\nb "
	h := newPPHarness(t)
	h.start(func() {
		engraveObjectFlow(h.ctx, &descriptorTheme, freeTextScan(text))
	})
	h.mustReach("Source")
	h.tapNav(Button3)
	ftPastQR(h, false)
	if got := ftKbd(h).Fragment; got != text {
		t.Errorf("the field holds %q, want the record %q", got, text)
	}
}

// The other payload text that reaches a plate is a `pass:` record. It is refused
// as it enters BIP-39 Password, before the keyboard that could not draw it.
func TestPayloadPassRuneTheFontLacksIsRefused(t *testing.T) {
	h := newPPHarness(t)
	h.start(func() {
		engravePassphraseFlowFrom(h.ctx, &descriptorTheme, []byte("h\u00e9llo"), srcNFC)
	})
	h.mustReach(ppUndrawableRecordSays)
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
