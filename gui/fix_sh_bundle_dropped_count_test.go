package gui

import (
	"testing"
	"time"
)

// F-583: after Done drops a half-scanned card, the gather screen no longer
// shows that card's chunk count.
func TestFixShBundleDroppedCardClearsCount(t *testing.T) {
	skipUnderRefugium(t, refugiumSkipNFC)
	p := newPlatform()
	p.display = sh2DisplaySize
	p.nfc = nfcTag(md1CardA(t)[0])
	ctx := NewContext(p)
	frame, quit := runUI(ctx, func() { bundleGatherFlow(ctx, &descriptorTheme, "Engrave Bundle") })
	defer quit()
	var c string
	for i := 0; i < 500 && !uiContains(c, "Captured 1 of"); i++ {
		c, _ = frame()
		time.Sleep(2 * time.Millisecond)
	}
	click(&ctx.Router, Button3)
	if c, ok := pumpUntil(frame, "Dropped an incomplete card", 64); !ok {
		t.Fatalf("no drop notice: %q", c)
	}
	click(&ctx.Router, Button3)
	for i := 0; i < 16; i++ {
		c, _ = frame()
	}
	if !uiContains(c, "md1 descriptors: 0") {
		t.Fatalf("not back on the gather screen: %q", c)
	}
	if uiContains(c, "Captured 1 of") {
		t.Errorf("the dropped card's count is still on screen: %q", c)
	}
}
