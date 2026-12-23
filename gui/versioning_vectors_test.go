package gui

import (
	"fmt"
	"strings"
	"testing"

	"seedhammer.com/internal/versionrule"
	"seedhammer.com/sysw"
)

// versioningMrRead is what the device says about an mr1 card: the kit verdict
// of a payload holding its strings, as the kit screen words it.
func versioningMrRead(strs []string) error {
	kit := sysw.EvaluateKit(strs)
	if kit.Eligible {
		return nil
	}
	text := kitSentence(kit.Refusal, strs)
	// The device's usual beginning, and nothing after the codec's text.
	for i := range strs {
		if rest, ok := strings.CutPrefix(text, fmt.Sprintf("Record %d of this payload: ", i+1)); ok {
			text = rest
		}
	}
	return fmt.Errorf("%s", text)
}

// The device has no mr1 corrector, so a repair row checks only that the string
// is refused as given and that the corrected string is refused by name.
func versioningMrRow(r versionrule.Row) error {
	switch r.Result {
	case "ok":
		return versioningMrRead(r.Strings)
	case "version", "mismatch", "field", "kind", "reserved", "any":
		return r.Refused(versioningMrRead(r.Strings))
	case "repair":
		if versioningMrRead(r.Strings) == nil {
			return fmt.Errorf("read as given")
		}
		return r.Refused(versioningMrRead(r.Corrected))
	}
	return fmt.Errorf("unknown result %s", r.Result)
}

func TestVersioningVectors(t *testing.T) {
	rows, err := versionrule.Load("../testdata/version-rule.tsv", "mr1")
	if err != nil {
		t.Fatal(err)
	}
	wrong := 0
	for _, r := range rows {
		if err := versioningMrRow(r); err != nil {
			wrong++
			t.Errorf("%s: %v", r.ID, err)
		}
	}
	t.Logf("mr1: %d rows, %d wrong", len(rows), wrong)
}
