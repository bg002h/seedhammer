package backup

import (
	"fmt"
	"testing"

	"seedhammer.com/font/constant"
	"seedhammer.com/seal"
)

// GUARD (written green): the 59 plate titles of S1b 14.4 pass through
// TitleString unchanged and fit MaxTitleLen. It fails only if the font,
// MaxTitleLen or TitleString changes.
func TestSealedPlateTitlesSurviveTitleString(t *testing.T) {
	var titles []string
	for l := 'A'; l <= 'P'; l++ {
		titles = append(titles,
			fmt.Sprintf("SEED %c", l),
			fmt.Sprintf("HOT SEED %c", l),
			fmt.Sprintf("SEED %c: DEVICE", l))
	}
	for n := 1; n <= 9; n++ {
		titles = append(titles, fmt.Sprintf("ROOT %d: OFFLINE PC", n))
	}
	titles = append(titles, "ROOT: OFFLINE PC", "KEEP; DO NOT LOAD")
	if len(titles) != 59 {
		t.Fatalf("generated %d titles, want 59", len(titles))
	}
	for _, ti := range titles {
		if !seal.IsTitle(ti) {
			t.Errorf("seal rejects generated plate title %q", ti)
		}
		if got := TitleString(constant.Font, ti); got != ti {
			t.Errorf("TitleString(%q) = %q, want it unchanged", ti, got)
		}
		if len(ti) > MaxTitleLen {
			t.Errorf("title %q has %d characters, over MaxTitleLen %d", ti, len(ti), MaxTitleLen)
		}
	}
}
