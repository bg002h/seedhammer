package md

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"seedhammer.com/codex32"
	"seedhammer.com/internal/versionrule"
)

// versioningRead reads an md1 card the way the device does: one string by
// Decode, a set (or a lone chunk) by Reassemble.
func versioningRead(strs []string) error {
	if len(strs) == 1 {
		_, err := Decode(strs[0])
		if !errors.Is(err, ErrChunkedUnsupported) {
			return err
		}
	}
	_, err := Reassemble(strs)
	return err
}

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
		var got []string
		for _, s := range r.Strings {
			if !codex32.ValidMD(s) {
				c, ok := codex32.Correct(s)
				if !ok {
					return fmt.Errorf("no correction of %s", s)
				}
				s = c.Corrected
			}
			got = append(got, s)
		}
		if !slices.Equal(got, r.Corrected) {
			return fmt.Errorf("corrects to %v", got)
		}
		return r.Refused(versioningRead(r.Corrected))
	}
	return fmt.Errorf("unknown result %s", r.Result)
}

func TestVersioningVectors(t *testing.T) {
	rows, err := versionrule.Load("../testdata/version-rule.tsv", "md1")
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
	t.Logf("md1: %d rows, %d wrong", len(rows), wrong)
}
