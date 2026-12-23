package mt

import (
	"fmt"
	"testing"

	"seedhammer.com/internal/versionrule"
)

func versioningRead(strs []string) error {
	_, err := Decode(strs)
	return err
}

// The device has no mt1 corrector, so a repair row checks only that the string
// is refused as given and that the corrected string is refused by name.
func versioningRow(r versionrule.Row) error {
	switch r.Result {
	case "ok":
		return versioningRead(r.Strings)
	case "version", "mismatch", "field", "kind", "reserved", "any":
		return r.Refused(versioningRead(r.Strings))
	case "repair":
		if versioningRead(r.Strings) == nil {
			return fmt.Errorf("read as given")
		}
		return r.Refused(versioningRead(r.Corrected))
	}
	return fmt.Errorf("unknown result %s", r.Result)
}

func TestVersioningVectors(t *testing.T) {
	rows, err := versionrule.Load("../testdata/version-rule.tsv", "mt1")
	if err != nil {
		t.Fatal(err)
	}
	wrong := 0
	for _, r := range rows {
		if err := versioningRow(r); err != nil {
			wrong++
			t.Errorf("%s: %v", r.ID, err)
		}
	}
	t.Logf("mt1: %d rows, %d wrong", len(rows), wrong)
}
