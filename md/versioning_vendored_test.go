package md

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"seedhammer.com/codex32"
)

// TestVersioningVendoredRustVectors is the md half: every vendored md-codec
// card, made again by the version 1 writer, is read, and its payload is the
// vendored bytes. The `me` half follows that repository's own new vectors.
func TestVersioningVendoredRustVectors(t *testing.T) {
	files, err := filepath.Glob("testdata/vectors/*.phrase.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 73 {
		t.Fatalf("%d vectors, want at least 73", len(files))
	}
	compared := 0
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".phrase.txt")
		t.Run(name, func(t *testing.T) {
			set := loadPhraseChunks(t, name)
			syms, err := codex32.MDDataSymbols(set[0])
			if err != nil {
				t.Fatal(err)
			}
			var d *descriptor
			if syms[1]>>4&1 == 1 {
				d, err = Reassemble(set)
			} else {
				b, n, uerr := unwrapString(set[0])
				if uerr != nil {
					t.Fatal(uerr)
				}
				d, err = decodePayload(b, n)
			}
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile(vectorPath(name, "bytes.hex"))
			if os.IsNotExist(err) {
				return // a phrase-only vector
			}
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := encodePayload(d)
			if err != nil {
				t.Fatal(err)
			}
			if h := hex.EncodeToString(got); h != strings.TrimSpace(string(want)) {
				t.Fatalf("payload %s, vendored %s", h, strings.TrimSpace(string(want)))
			}
			compared++
		})
	}
	if compared < 68 {
		t.Fatalf("%d payloads compared, want at least 68", compared)
	}
}
