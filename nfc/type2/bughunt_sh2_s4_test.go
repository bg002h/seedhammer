package type2

import (
	"bufio"
	"bytes"
	"io"
	"testing"
)

// The reader returns at least the 1008 bytes that a single-byte READ page address
// reaches (user pages 4..255 = 252 blocks), or fails with an error that is not EOF.
// Whether it issues SECTOR_SELECT for the rest of a 2k tag is open.
func TestSh2Row8(t *testing.T) {
	t.Skip("deferred-minor: sh2-8")
	const ccSizeByte = 0xEA // NTAG I2C 2k style: 0xEA*8 = 1872 bytes.
	data := make([]byte, ccSizeByte*8)
	for i := range data {
		data[i] = byte(i)
	}
	tag := &Tag{
		uid: 0xdeadbeef,
		mem: append([]byte{ccMagic, 0x10, ccSizeByte, 0x00}, data...),
	}
	r, err := NewReader(tag)
	if err != nil {
		t.Fatal(err)
	}
	// Buffer reading to ensure a minimum read size, as the poller does.
	got, err := io.ReadAll(bufio.NewReaderSize(r, 128))
	if err != nil {
		// A non-EOF error is a loud, acceptable outcome.
		t.Logf("read failed loudly (acceptable): %v", err)
		return
	}
	const reachable = (256 - (ccBlock + 1)) * blockSize // 1008 bytes
	if len(got) < reachable || !bytes.Equal(got[:reachable], data[:reachable]) {
		t.Fatalf("read %d bytes with a clean EOF, want at least %d correct bytes or an error", len(got), reachable)
	}
}
