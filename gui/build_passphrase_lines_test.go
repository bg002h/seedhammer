package gui

import (
	"strings"
	"testing"
)

// With several seeds one passphrase may not be needed, so the document says "may".
func TestBuildDocumentOfSeveralSeedsSaysMay(t *testing.T) {
	a := seedPassphraseFact{Label: "your seed for @0", MasterFP: 1, Uses: true}
	b := seedPassphraseFact{Label: "your seed for @1", MasterFP: 2}
	const never = "Without it, these plates do not reach the money."
	if got := strings.Join(buildPassphraseInventoryLines([]seedPassphraseFact{a}, false), "\n"); !strings.Contains(got, never) {
		t.Errorf("one seed: %s", got)
	}
	got := strings.Join(buildPassphraseInventoryLines([]seedPassphraseFact{a, b}, false), "\n")
	if strings.Contains(got, never) || !strings.Contains(got, composerCopyPassphraseWithout()) {
		t.Errorf("two seeds: %s", got)
	}
}
