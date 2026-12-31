package gui

import (
	"strings"
	"testing"
	"testing/synctest"

	"seedhammer.com/md"
)

// TestKeyedCardTextsAreDrawnInFull: the texts about the keyed md1 are whole on
// the screen that shows them. The composer's sentence is taken at its longest,
// 32 slots of which none states a fingerprint.
func TestKeyedCardTextsAreDrawnInFull(t *testing.T) {
	st := &composerState{assigned: make([]composerAssignment, md.ComposeMaxSlots)}
	longest := composerNoFingerprintBody(st)
	build := buildReviewLines(md.MultisigWsh, "wallet tie: 7cb27ebf", nil, nil, false, nil, nil)
	var omitted []string
	for _, l := range build {
		if l == "Fingerprints OMITTED on every slot." ||
			strings.HasPrefix(l, "A signing device finds its own key by its fingerprint.") {
			omitted = append(omitted, l)
		}
	}
	if len(omitted) != 2 {
		t.Fatalf("the build review holds %q", omitted)
	}
	for _, tc := range []struct {
		what  string
		lines []string
		texts []string
	}{
		{"build review", build, omitted},
		{"composer review", []string{"This device cannot confirm a key was derived at the origin it declares.", "", longest}, []string{longest}},
	} {
		t.Run(tc.what, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newPlatform()
				p.display = sh2DisplaySize
				ctx := NewContext(p)
				frame, quit := runUI(ctx, func() {
					composerReadScreen(ctx, &descriptorTheme, "Policy Review", tc.lines)
				})
				defer quit()
				var pages []string
				for range 8 {
					got, ok := frame()
					if !ok {
						break
					}
					pages = append(pages, got)
					click(&ctx.Router, Button2)
				}
				for _, text := range tc.texts {
					best := 0
					for _, page := range pages {
						ok, drew, want := bodyDrawnFully(page, text)
						if ok {
							best = want
							break
						}
						best = max(best, drew)
					}
					if want := len(normalizeDrawn(text)); best != want {
						t.Errorf("no page draws the whole text (%d of %d): %q", best, want, text)
					}
				}
			})
		})
	}
	synctest.Test(t, func(t *testing.T) {
		assertModalBodyFits(t, "a card with field 0x02", errorScreenBody, (&md.UnknownFieldError{Tag: 2}).Error())
	})
}
