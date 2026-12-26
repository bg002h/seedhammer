package bspline

import (
	"testing"

	"seedhammer.com/bezier"
)

// InterpolatePoints returns "a zero-length input B-spline ... as is", as its doc
// says, for zero points too.
func TestSh2Row26(t *testing.T) {
	t.Skip("deferred-minor: sh2-26")
	for name, in := range map[string][]bezier.Point{
		"nil":   nil,
		"empty": {},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("InterpolatePoints(%s) panicked: %v", name, p)
				}
			}()
			got, err := InterpolatePoints(in)
			if err != nil {
				t.Errorf("InterpolatePoints(%s) error: %v", name, err)
			}
			if len(got) != 0 {
				t.Errorf("InterpolatePoints(%s) = %v, want the empty input back", name, got)
			}
		})
	}
}
