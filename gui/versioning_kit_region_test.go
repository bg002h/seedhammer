package gui

import (
	"os"
	"path/filepath"
	"testing"

	"seedhammer.com/sysw"
)

// TestVersioningKitRegionBuiltIn runs the journey's kit test on a region built
// here, so it runs in every job, with no environment from a person.
func TestVersioningKitRegionBuiltIn(t *testing.T) {
	var records []string
	records = append(records, vrRow(t, "mr1", "mr1-ok-two-chunks").Strings...)
	records = append(records, vrRow(t, "mk1", "mk1-ok-set").Strings...)
	out := filepath.Join(t.TempDir(), "cut.txt")
	t.Setenv("VERSIONING_REGION", plaintextRegion(t, records...).(sysw.FileReader).Path)
	t.Setenv("VERSIONING_OUT", out)
	TestVersioningJourneyRegion(t)
	b, err := os.ReadFile(out)
	if err != nil || len(b) == 0 {
		t.Fatalf("nothing was cut: %v", err)
	}
}
