package backup

import (
	"testing"

	"seedhammer.com/font/constant"
)

// The TEST NETWORK row of a preimage plate is drawn, and the two rows of the top
// band stay inside it.
func TestHashlockTestNetworkRowStaysInTheTopBand(t *testing.T) {
	P := prodParams
	for _, pl := range []Hashlock{
		{Form: HashlockString, MS1: "ms10entrsqqqqqqqqqqqqqqqqqqqqqqqqqqqqcj9sxraq34v7f", Locator: []string{"hash  00000000..00000000", "policy  aad0e0e0"}},
		{Form: HashlockPhrase, Phrase: "correct horse battery staple", Method: "sha256", Locator: []string{"hash  00000000..00000000", "policy  aad0e0e0"}},
	} {
		pl.Font = constant.Font
		bands := func(test bool) (top, height int) {
			pl.TestNetwork = test
			e, err := EngraveHashlock(P, pl)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := h6BandInk(t, P, e)
			if b.Min.Y < P.F(outerMargin) || b.Max.Y > P.I(innerMargin) {
				t.Errorf("form %v, test network %v: top band ink %v leaves it", pl.Form, test, b)
			}
			return b.Max.Y, b.Max.Y - b.Min.Y
		}
		_, plain := bands(false)
		_, marked := bands(true)
		if marked <= plain {
			t.Errorf("form %v: the top band is %d high with the mark, %d without", pl.Form, marked, plain)
		}
	}
}
