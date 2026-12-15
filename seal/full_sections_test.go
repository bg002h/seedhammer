package seal

import (
	"bytes"
	"runtime"
	"testing"
)

// Host-only workload for sh-seal-open-heap-device-measure. A byte-legal,
// decodable md1 in each position, not a header-only placeholder.
func TestFullSectionsInspectUnlockAndWipe(t *testing.T) {
	const card = "md1yqqqq2wy43c0uqcl29"
	rows := make([]string, 372)
	for i := range rows {
		rows[i] = card
	}
	blob := sealForTest(t, rows, rows, "fixture", nil, nil, MinIterations)
	var before, inspected, unlocked runtime.MemStats
	runtime.ReadMemStats(&before)
	var o Opener
	p, err := o.Inspect(blob)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Wipe()
	runtime.ReadMemStats(&inspected)
	if err := o.Unlock(blob, p, "fixture"); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&unlocked)
	if len(p.Public) != len(rows) || len(p.Secret) != len(rows) {
		t.Fatal("record count changed")
	}
	refs := make([][]byte, 0, len(rows)*2)
	for _, section := range [][]AdmittedRecord{p.Public, p.Secret} {
		for _, r := range section {
			if r.Class != ClassMDMK || string(r.Record) != card {
				t.Fatal("card changed")
			}
			refs = append(refs, r.Record)
		}
	}
	p.Wipe()
	for _, b := range refs {
		if !bytes.Equal(b, make([]byte, len(card))) {
			t.Fatal("record still populated after wipe")
		}
	}
	t.Logf("host %s: %d cards, total allocated bytes, Inspect %d, Unlock %d (not peak or device memory)", runtime.GOARCH, len(refs), inspected.TotalAlloc-before.TotalAlloc, unlocked.TotalAlloc-inspected.TotalAlloc)
}
