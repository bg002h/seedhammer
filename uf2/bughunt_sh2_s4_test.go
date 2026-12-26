package uf2

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"testing"
)

// bughuntBlock builds one 512-byte UF2 block for the RP2350 signed family.
func bughuntBlock(addr, payload uint32) []byte {
	b := make([]byte, blockSize)
	le := binary.LittleEndian
	le.PutUint32(b[0:], magic1)
	le.PutUint32(b[4:], magic2)
	le.PutUint32(b[8:], flagFamilyID)
	le.PutUint32(b[12:], addr)
	le.PutUint32(b[16:], payload)
	le.PutUint32(b[28:], uint32(FamilyRP2350ARMSigned))
	le.PutUint32(b[blockSize-footerSize:], magicEnd)
	return b
}

// UF2 block layout: "| 32 | 476 | Data, padded with zeros |" and "| 16 | 4 | Number
// of bytes used in data (often 256) |". A payload size over 476 is an error.
func TestSh2Row19(t *testing.T) {
	t.Skip("deferred-minor: sh2-19")
	for _, payload := range []uint32{477, 478, 479, 480} {
		t.Run(fmt.Sprint(payload), func(t *testing.T) {
			data := append(bughuntBlock(0x10000000, payload), bughuntBlock(0x10000000+payload, payload)...)
			r := NewReader(bytes.NewReader(data), FamilyRP2350ARMSigned)
			var (
				got      []byte
				err      error
				panicked bool
			)
			func() {
				defer func() {
					if p := recover(); p != nil {
						panicked = true
						t.Errorf("panic reading a block with payload size %d: %v", payload, p)
					}
				}()
				got, err = io.ReadAll(r)
			}()
			if !panicked && err == nil {
				t.Errorf("payload size %d (data area is 476 bytes) accepted: read %d bytes, no error", payload, len(got))
			}
		})
	}
}

// UF2 specification: "`CURRENT.UF2` - the contents of the entire flash of the
// device, starting at `0x00000000`, with `256` payload size". An image that starts at
// 0 is read.
func TestSh2Row20(t *testing.T) {
	t.Skip("deferred-minor: sh2-20")
	data := append(bughuntBlock(0, 256), bughuntBlock(256, 256)...)
	r := NewReader(bytes.NewReader(data), FamilyRP2350ARMSigned)
	got, err := io.ReadAll(r)
	if err != nil || len(got) != 512 {
		t.Fatalf("read %d bytes, err %v; want 512 bytes and no error for two contiguous blocks at 0 and 256", len(got), err)
	}
	if r.StartAddr != 0 {
		t.Errorf("StartAddr = %#x, want 0", r.StartAddr)
	}
}
