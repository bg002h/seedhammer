//go:build !tinygo

// The build tag is EXPLICIT and must stay that way. Go derives implicit build
// constraints only from _GOOS/_GOARCH filename suffixes, and "_host" is
// neither — without the tag the firmware build compiles this body AND
// read_tinygo.go's and fails on redeclaration. Host `go test` would stay green
// and the break would surface only at flash time.

package seal

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
)

// BytesReader serves a payload region held in memory, padded or not: cmd/emu's
// page hands it a file's bytes, and a browser has no os.Open for FileReader.
// Read bounds and trims through the helpers the device's reader uses.
type BytesReader struct{ Data []byte }

var _ Reader = BytesReader{}

func (r BytesReader) Probe() bool { return hasMagic(r.Data) }

// Read returns a copy of the blob, without the region's padding.
func (r BytesReader) Read() ([]byte, error) {
	b := r.Data[:clampRegion(len(r.Data))]
	if !hasMagic(b) {
		return nil, ErrNoPayload
	}
	n, err := boundBlob(b)
	if err != nil {
		return nil, err
	}
	return bytes.Clone(b[:n]), nil
}

// FileReader is the host stand-in for the XIP read: it serves the payload
// region out of a file, so `go test` can drive the whole pipeline from
// testdata/vectors.json without any hardware.
type FileReader struct {
	Path string
}

var _ Reader = FileReader{}

// Probe reads only the magic, matching XIPReader.Probe's cost profile as
// closely as a file can. An absent or unreadable file is "no payload" (§6.1) —
// never an error, because on the device the two are indistinguishable.
func (r FileReader) Probe() bool {
	f, err := os.Open(r.Path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, len(Magic))
	if _, err := io.ReadFull(f, buf); err != nil {
		return false
	}
	return hasMagic(buf)
}

// Read returns at most RegionLen bytes, matching what the device sees. A
// region that is absent, unreadable, or does not begin with MNEMBLOB is
// ErrNoPayload (§6.1) — never (nil, nil).
func (r FileReader) Read() ([]byte, error) {
	f, err := os.Open(r.Path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// On the device an unprogrammed region and an absent one are
			// indistinguishable, so they must be indistinguishable here too.
			return nil, ErrNoPayload
		}
		return nil, err
	}
	defer f.Close()

	// One byte MORE than the region, deliberately: it makes clampRegion the
	// thing that bounds the result rather than the buffer size. Sized at
	// exactly RegionLen the clamp is decorative here — measured, by deleting
	// it: TestFileReaderNeverReturnsMoreThanTheRegion still passed, because
	// io.ReadFull could not overfill the buffer anyway. With the extra byte
	// that mutant is caught.
	buf := make([]byte, RegionLen+1)
	// A region shorter than 64 KiB is normal, not an error — the device reads
	// a fixed window and the blob simply ends earlier.
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	// Bound by the region, exactly as read_tinygo.go does, and via the same
	// untagged helper — this call is what the unbounded-read mutant has to
	// survive.
	buf = buf[:clampRegion(n)]
	if !hasMagic(buf) {
		return nil, ErrNoPayload
	}
	// Same trim as XIPReader, through the same untagged helper, so host and
	// device return the SAME length. Without this every host test would
	// exercise a 65,536-byte blob while the device saw <= 1,421.
	total, err := boundBlob(buf)
	if err != nil {
		return nil, err
	}
	return buf[:total], nil
}
