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

// A checksum-valid mt1 string too short for a header: its version is named
// first (R16), and one of version 1 is no mt1 string at all.
func TestVersioningShortString(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"mt1zv5azz4ktdn3s6", "mt1 version 2 is not one this release reads (it reads 1)"},
		{"mt1pws86zh5f9hsfr", errNotMT1.Error()},
	} {
		if _, err := ParseHeader(c.in); err == nil || err.Error() != c.want {
			t.Errorf("ParseHeader(%q): %v, want %q", c.in, err, c.want)
		}
		if err := versioningRead([]string{c.in}); err == nil || err.Error() != c.want {
			t.Errorf("Decode(%q): %v, want %q", c.in, err, c.want)
		}
	}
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
