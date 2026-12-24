package gui

import (
	"fmt"
	"testing"
	"time"
)

// sh-bundle-capture-no-chunk-progress (F-583): a scanned chunk of a card that
// is not yet complete changes the gather screen, with the count.
func TestFixShBundleCaptureChunkProgress(t *testing.T) {
	skipUnderRefugium(t, refugiumSkipNFC)
	for _, tc := range []struct {
		name  string
		chunk []string
	}{
		{"md1", md1CardA(t)},
		{"mk1", mk1CardA(t)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if len(tc.chunk) < 2 {
				t.Fatalf("fixture has %d chunks, want at least 2", len(tc.chunk))
			}
			p := newPlatform()
			p.display = sh2DisplaySize
			p.nfc = nfcTag(tc.chunk[0])
			ctx := NewContext(p)
			frame, quit := runUI(ctx, func() { bundleGatherFlow(ctx, &descriptorTheme, "Engrave Bundle") })
			defer quit()
			want := fmt.Sprintf("Captured 1 of %d.", len(tc.chunk))
			var last string
			for i := 0; i < 500; i++ {
				c, ok := frame()
				if !ok {
					break
				}
				last = c
				if uiContains(c, want) {
					break
				}
				time.Sleep(2 * time.Millisecond)
			}
			if !uiContains(last, want) || !uiContains(last, "Scan the next chunk.") {
				t.Fatalf("after chunk 1 of %d the screen shows %q", len(tc.chunk), last)
			}
		})
	}
}

// The count follows the card of the chunk just offered, and a machine with no
// reader is not told to scan.
func TestFixShBundleChunkProgressFeedback(t *testing.T) {
	md, mk := md1CardA(t), mk1CardA(t)
	g := &bundleGatherer{}
	s := &bundleGatherScreen{g: g, hasReader: true}
	want := func(rec, text string) {
		t.Helper()
		if got := s.feedback(g.offer(mdmkText(rec))); got != text {
			t.Errorf("feedback %q, want %q", got, text)
		}
	}
	want(md[0], fmt.Sprintf("Captured 1 of %d. Scan the next chunk.", len(md)))
	want(mk[0], fmt.Sprintf("Captured 1 of %d. Scan the next chunk.", len(mk)))
	for i := 1; i < len(md)-1; i++ {
		want(md[i], fmt.Sprintf("Captured %d of %d. Scan the next chunk.", i+1, len(md)))
	}
	want(md[len(md)-1], "Card added.")

	g = &bundleGatherer{}
	s = &bundleGatherScreen{g: g}
	want(md[0], fmt.Sprintf("Captured 1 of %d.", len(md)))
}
