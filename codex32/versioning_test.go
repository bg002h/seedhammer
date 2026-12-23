package codex32

import (
	"fmt"
	"testing"

	"seedhammer.com/internal/versionrule"
)

// versioningRead reads an ms1 card by every reader the device has for one: a
// secret or a hashlock preimage. A refusal is DecodeMS1's.
func versioningRead(s string) error {
	c, err := New(s)
	if err != nil {
		return err
	}
	if _, err := DecodeMS1Preimage(c); err == nil {
		return nil
	}
	_, _, _, err = DecodeMS1(c)
	return err
}

// The device reads the kind from the first content byte and not from the id
// (see IsPreimage), so it reads the two strings whose id names the other kind,
// which the Rust readers refuse.
var idNotRead = map[string]bool{"ms1-id-entr-kind-3": true, "ms1-id-hash-kind-0": true}

func versioningRow(r versionrule.Row) error {
	if len(r.Strings) != 1 {
		return fmt.Errorf("%d strings", len(r.Strings))
	}
	if idNotRead[r.ID] {
		return versioningRead(r.Strings[0])
	}
	switch r.Result {
	case "repair":
		if versioningRead(r.Strings[0]) == nil {
			return fmt.Errorf("read as given")
		}
		return r.Refused(versioningRead(r.Corrected[0]))
	case "ok":
		return versioningRead(r.Strings[0])
	case "version", "mismatch", "field", "kind", "reserved", "any":
		return r.Refused(versioningRead(r.Strings[0]))
	}
	return fmt.Errorf("unknown result %s", r.Result)
}

func TestVersioningVectors(t *testing.T) {
	rows, err := versionrule.Load("../testdata/version-rule.tsv", "ms1")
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
	t.Logf("ms1: %d rows, %d wrong", len(rows), wrong)
}
