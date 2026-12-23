package sysw

import (
	"errors"
	"os"
	"strings"
	"testing"

	"seedhammer.com/codex32"
)

// The limit is for one set id over all its chunk counts, and a string in upper
// case is the same string (R49).
func TestVersioningManySetsCounted(t *testing.T) {
	data, err := os.ReadFile("../testdata/version-rule.tsv")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(data), "\nmk1-ok-set\tmk1\tok\t")
	first, _, ok := strings.Cut(rest, ",")
	if !ok {
		t.Fatal("no row mk1-ok-set")
	}
	chunk := func(count, index, n int) string {
		syms, err := codex32.MKDataSymbols(first)
		if err != nil {
			t.Fatal(err)
		}
		syms = append([]byte{}, syms...)
		syms[6], syms[7], syms[10] = byte(count-1), byte(index), byte(n)
		sum, err := codex32.MKChecksumSymbols(syms, true)
		if err != nil {
			t.Fatal(err)
		}
		s := "mk1"
		for _, v := range append(syms, sum...) {
			s += string("qpzry9x8gf2tvdw0s3jn54khce6mua7l"[v])
		}
		return s
	}
	refused := func(records []string) (n int) {
		for _, err := range MDMKUnread(records) {
			var many *ManySetsError
			if errors.As(err, &many) {
				n++
			}
		}
		return n
	}
	var records []string
	for n := range 16 {
		records = append(records, chunk(2, 0, n), chunk(2, 1, n))
	}
	if n := refused(records); n != 0 {
		t.Errorf("256 sets: %d records refused, want 0", n)
	}
	if n := refused(append(records[:32:32], strings.ToUpper(records[0]))); n != 0 {
		t.Errorf("256 sets and a copy in upper case: %d records refused, want 0", n)
	}
	all := append(records[:32:32], chunk(3, 0, 0), chunk(3, 1, 0), chunk(3, 2, 0))
	if n := refused(all); n != len(all) {
		t.Errorf("256 sets of two strings and one of three: %d records refused, want %d", n, len(all))
	}

	// The same for mr1.
	const csid = 0x2624b
	var mr []string
	for n := range 16 {
		mr = append(mr, mrChunkStr(csid, 2, 0, []byte{byte(n)}), mrChunkStr(csid, 2, 1, []byte{byte(n)}))
	}
	if r := EvaluateKit(mr).Refusal; r.Reason == "" || r.Reason == MrManySets {
		t.Errorf("256 mr1 sets: kit refuses %q, want them read", r.Reason)
	}
	mr = append(mr, mrChunkStr(csid, 3, 0, []byte{0}), mrChunkStr(csid, 3, 1, []byte{0}), mrChunkStr(csid, 3, 2, []byte{0}))
	if r := EvaluateKit(mr).Refusal; r.Reason != MrManySets {
		t.Errorf("256 mr1 sets of two strings and one of three: kit refuses %q, want %q", r.Reason, MrManySets)
	}
}
