//go:build refugium

package gui

import (
	"bytes"
	"testing"

	"seedhammer.com/engrave"
)

// Back on a sealed record's "ms1 plate" question returns to "Cut this plate"
// with the record still there.
func TestRefugiumSealedMS1PlateChoiceBackKeepsTheRecord(t *testing.T) {
	p := unlockedPayload(t, "F")
	first := firstSecretIdx(t, p)
	h := runSecretSession(t, p)
	h.mustReach("SECRET seed material")
	h.choose(0) // Cut this plate
	h.mustReach("ms1 plate")
	h.tapNav(Button1)
	h.mustReach("Cut this plate")
	if allZeroBytes(p.Secret[first].Record) {
		t.Fatal("Back on the plate question wiped the record")
	}
	h.choose(0)
	h.mustReach("ms1 plate")
}

// TEXT ONLY on a sealed ms1 record cuts the text-only plate: no QR of the words.
func TestRefugiumSealedMS1TextOnlyPick(t *testing.T) {
	v := ms1QRVectorByName(t, "seedsigner-tv4")
	s := mustCodex32(t, v.MS1)
	var got engrave.Engraving
	unlockPlanHook = func(e engrave.Engraving) { got = e }
	t.Cleanup(func() { unlockPlanHook = nil })
	ctx := NewContext(newPlatform())
	frame, quit := runUI(ctx, func() { unlockEngraveCodex32(ctx, &descriptorTheme, []byte(v.MS1), "") })
	defer quit()
	if c, ok := pumpUntil(frame, "ms1 plate", 8); !ok {
		t.Fatalf("no choice: %q", c)
	}
	click(&ctx.Router, Down) // TEXT ONLY
	frame()
	click(&ctx.Router, Button3)
	frame()
	id, _, _ := s.Split()
	if got == nil || !bytes.Equal(planBytes(t, got), textOnlyWant(t, s, id)) {
		t.Fatal("TEXT ONLY did not plan the text-only plate")
	}
}
