//go:build !tinygo

package sysw

import (
	"bytes"
	"os"
)

// BytesReader serves a region held in memory, padded or not: cmd/emu's page
// hands it a file's bytes, and a browser has no os.Open for FileReader.
type BytesReader struct{ Data []byte }

var _ Reader = BytesReader{}

func (r BytesReader) Probe() bool { return hasMagic(r.Data) }

// Read returns a copy of the container, without the region's padding.
func (r BytesReader) Read() ([]byte, error) {
	b := r.Data[:clampRegion(len(r.Data))]
	if !hasMagic(b) {
		return nil, ErrBadMagic
	}
	n, err := boundBlob(b)
	if err != nil {
		return nil, err
	}
	return bytes.Clone(b[:n]), nil
}

// FileReader is the host stand-in for XIPReader, so flows are testable off the
// device. It reads at most RegionLen, matching what the device sees.
type FileReader struct{ Path string }

var _ Reader = FileReader{}

func (r FileReader) Probe() bool {
	f, err := os.Open(r.Path)
	if err != nil {
		return false
	}
	defer f.Close()
	var head [8]byte
	n, _ := f.Read(head[:])
	return hasMagic(head[:n])
}

func (r FileReader) Read() ([]byte, error) {
	b, err := os.ReadFile(r.Path)
	if err != nil {
		return nil, err
	}
	b = b[:clampRegion(len(b))]
	if !hasMagic(b) {
		return nil, ErrBadMagic
	}
	n, err := boundBlob(b)
	if err != nil {
		return nil, err
	}
	return b[:n], nil
}
