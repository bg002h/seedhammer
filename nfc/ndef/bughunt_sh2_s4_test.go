package ndef

import (
	"bytes"
	"io"
	"testing"
)

// A Text or URI record gives only what its own payload holds. NFC Forum Text RTD
// Table 2 makes "Status byte" (offset 0, 1 byte) the first field of the payload, and
// URI RTD Table 2 the "URI identifier code", so a payload of length 0 is not valid;
// the "rtd-valid-minimal" subtest has the shortest valid forms. Whether the reader
// reports an error, skips the record or treats it as empty is open.
func TestSh2Row18(t *testing.T) {
	t.Skip("deferred-minor: sh2-18")
	// A well-formed record 2 (a middle record with a 32-bit payload length)
	// whose flags byte, 0x01, is the URI identifier code for "http://www.".
	record2 := []byte{0x01, 1, 0, 0, 0, 3, 'T', 0x00, 'h', 'i'}
	record3 := []byte{0x51, 1, 3, 'T', 0x00, 'y', 'o'}

	t.Run("rtd-valid-minimal", func(t *testing.T) {
		for _, typ := range []byte{'T', 'U'} {
			// Payload: just the status byte / identifier code (0x00).
			msg := []byte{0x91, 1, 1, typ, 0x00}
			msg = append(msg, 0x51, 1, 3, 'T', 0x00, 'h', 'i')
			// A record without content is invisible: the next record's
			// text follows without an end-of-record marker in between.
			got, err := io.ReadAll(NewRecordReader(bytes.NewReader(msg)))
			if err != nil || string(got) != "hi" {
				t.Errorf("%c record with only its first byte, then \"hi\": got %q, %v; want \"hi\"", typ, got, err)
			}
		}
	})

	t.Run("zero-length", func(t *testing.T) {
		for _, typ := range []byte{'T', 'U'} {
			msg := []byte{0x91, 1, 0, typ}
			msg = append(msg, record2...)
			msg = append(msg, record3...)
			r := NewRecordReader(bytes.NewReader(msg))
			got, err := io.ReadAll(r)
			// Acceptable: nothing (error, or end of record), or record
			// 2's own text if the empty record is skipped.
			if g := string(got); g != "" && g != "hi" {
				t.Errorf("zero-length %c record produced %q (err %v), want nothing or record 2's text \"hi\"; the extra bytes come from record 2's flags byte", typ, got, err)
			}
		}
	})
}
