package gui

import (
	"errors"
	"strings"
	"testing"
)

// Nothing in a tag that is too large is read as a card, up to its last byte.
func TestTheRestOfALargeTagIsNotACard(t *testing.T) {
	sc := new(scanner)
	// The words stand after the first three reads, so a scanner that forgets the
	// tag's size too early reads them as a tag of their own.
	const buffer = 8 * 1024
	tag := strings.NewReader(strings.Repeat(" ", 3*buffer) + abandonAboutPhrase())
	for i := range 100 {
		obj, err := sc.Scan(tag)
		if obj != nil {
			t.Fatalf("read %d of a large tag gave %v", i, obj)
		}
		if !errors.Is(err, errScanOverflow) {
			t.Fatalf("read %d of a large tag: %v", i, err)
		}
		if tag.Len() == 0 {
			break
		}
	}
	if _, err := sc.Scan(tag); !errors.Is(err, errScanOverflow) {
		t.Fatalf("the end of a large tag: %v", err)
	}
	if len(sc.buf) != buffer {
		t.Fatalf("the buffer is %d bytes, and the test is made for %d", len(sc.buf), buffer)
	}
}
