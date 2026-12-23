package sysw

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"seedhammer.com/md"
)

// A faulty set whose strings are each in a good card can be laid on no string:
// the whole list and the whole kit are refused (R49). No real strings make one,
// so the decoder is replaced: two good cards, and every mix of them faulty.
func TestVersioningUnlaidFault(t *testing.T) {
	data, err := os.ReadFile("../testdata/version-rule.tsv")
	if err != nil {
		t.Fatal(err)
	}
	row := func(id string) []string {
		for _, line := range strings.Split(string(data), "\n") {
			if f := strings.Split(line, "\t"); len(f) > 3 && f[0] == id {
				return strings.Split(f[3], ",")
			}
		}
		t.Fatalf("no row %s", id)
		return nil
	}
	first, mr := row("mk1-ok-set"), row("mr1-ok-single")
	other := row("md1-ok-pkh")

	real := decodeSet
	defer func() { decodeSet = real }()
	decodeSet = func(c card, set []string) error {
		if c.hrp != 'k' {
			return real(c, set)
		}
		if slices.Equal(set, first) || slices.Equal(set, vrSecondMK) {
			return nil
		}
		return &md.UnknownFieldError{Tag: 9}
	}
	records := slices.Concat(first, vrSecondMK, other)
	for i, err := range MDMKUnread(records) {
		var whole *ListFaultError
		var field *md.UnknownFieldError
		if !errors.As(err, &whole) || !errors.As(err, &field) {
			t.Errorf("record %d: %v, want the list's fault", i, err)
		}
	}
	kit := EvaluateKit(append(slices.Clone(records), mr...))
	var whole *ListFaultError
	if kit.Eligible || !errors.As(kit.Refusal.Detail.Err, &whole) {
		t.Errorf("kit: %+v, want the list's fault", kit.Refusal)
	}
}
