package gui

import (
	"fmt"
	"strings"
	"testing"

	"seedhammer.com/gui/widget"
)

// A choice screen has room for two lines under its rows, so its longest leads have
// two.
func TestLongLeadsFitUnderTheChoices(t *testing.T) {
	ctx := NewContext(newPlatform())
	for name, lead := range map[string]string{
		"recovered seed":      slip39RecoveredLead,
		"font":                ftFaceLead,
		"too long":            fmt.Sprintf(ftTooLongLead, 188, 88, 888),
		"chosen size":         ftChosenSizeLead,
		"unload, no digest":   syswReloadCost(&syswSession{sealed: true}),
		"unload, with digest": syswReloadCost(&syswSession{sealed: true, digestShown: true}),
		"unload, not sealed":  syswReloadCost(&syswSession{}),
	} {
		_, sz := widget.Labelw(&ctx.B, ctx.Styles.lead, sh2DisplaySize.X-2*8, descriptorTheme.Text, lead)
		if sz.Y > leadingSize {
			t.Errorf("%s: %d pixels high, and there are %d", name, sz.Y, leadingSize)
		}
	}
}

// A text that fits at a smaller size than the chosen one is refused with that
// remedy, not with the lines of the smallest size.
func TestATextTooLongForTheChosenSizeSaysSo(t *testing.T) {
	for _, tc := range []struct {
		qr      int // the row of the QR question
		size    int // the row of the size question: 0 is Auto-fit, 1 the largest
		letters int
		want    string
	}{
		{1, 1, 300, ftChosenSizeLead},
		{0, 1, 300, ftChosenSizeError},
		{1, 0, 900, "Without the QR about"},
		{0, 0, 1500, "at the smallest size. Shorten"},
	} {
		h, _ := startFT(t)
		h.mustReach("QRCode")
		ftChoose(h, "qr", tc.qr)
		h.mustReach("Font")
		ftChoose(h, "face", 0)
		h.mustReach("Size")
		ftChoose(h, "size", tc.size)
		h.mustReach("lines")
		ftSetText(h, strings.Repeat("a", tc.letters))
		ftOK(h)
		if !uiContains(h.content, tc.want) {
			t.Errorf("%+v: got %q", tc, h.content)
		}
	}
}
