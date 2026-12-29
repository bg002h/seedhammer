package gui

import (
	"testing"

	"seedhammer.com/bezier"
	"seedhammer.com/bspline"
)

// No QR plate has ink within 5 mm of a corner in both directions, where a plate
// may have a hole.
func TestQRPlatesKeepClearOfTheCorners(t *testing.T) {
	pl := newPlatform()
	mm := pl.EngraverParams().Millimeter
	dims := SquarePlate.Dims(mm)
	for _, n := range []int{100, 222, 600, 1000, 1700, 2500, 3200} {
		plates, _, _, err := planTransactionQRPlates(pl, txCandidate{tx: syntheticTx(t, n-64), confirmed: true})
		if err != nil {
			t.Fatalf("%d bytes: %v", n, err)
		}
		for i, p := range plates {
			cut := 0
			var seg bspline.Segment
			for k := range p.Spline {
				c, _, engrave := seg.Knot(k)
				if !engrave {
					continue
				}
				cut++
				for _, pt := range []bezier.Point{c.C0, c.C3} {
					if (pt.X < 5*mm || pt.X > dims.X-5*mm) && (pt.Y < 5*mm || pt.Y > dims.Y-5*mm) {
						t.Fatalf("%d bytes, plate %d: ink at (%.1f, %.1f) mm", n, i+1, float64(pt.X)/float64(mm), float64(pt.Y)/float64(mm))
					}
				}
			}
			if cut == 0 {
				t.Fatalf("%d bytes, plate %d: no ink", n, i+1)
			}
		}
	}
}
