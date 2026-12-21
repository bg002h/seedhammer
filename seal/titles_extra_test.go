package seal

import (
	"bytes"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"seedhammer.com/codex32"
)

// ms1 entr string whose entropy is `n` bytes of `fill`, with byte `at` set to `b`.
func ms1WithByte(t *testing.T, n, at int, b byte) string {
	t.Helper()
	data := append([]byte{0x00}, make([]byte, n)...)
	data[1+at] = b
	s, err := codex32.NewSeed("ms", 0, "entr", 's', data)
	if err != nil {
		t.Fatal(err)
	}
	return s.String()
}

// The vendored letter vectors have equal nibbles (0x00, 0x11 ... 0x66, 0xff), so
// they cannot tell the top nibble from the bottom one or the first byte from
// another.
func TestMS1LetterNibbleAndByteAreAsymmetric(t *testing.T) {
	for _, c := range []struct {
		name string
		rec  string
		want rune
	}{
		{"0x10 first", ms1WithByte(t, 16, 0, 0x10), 'B'},
		{"0x01 first", ms1WithByte(t, 16, 0, 0x01), 'A'},
		{"0xf0 first", ms1WithByte(t, 32, 0, 0xf0), 'P'},
		{"0x0f first", ms1WithByte(t, 32, 0, 0x0f), 'A'},
		{"0x70 last only", ms1WithByte(t, 16, 15, 0x70), 'A'},
	} {
		if l, ok := ms1Letter([]byte(c.rec)); !ok || l != c.want {
			t.Errorf("%s: ms1Letter = %q, %v, want %q", c.name, l, ok, c.want)
		}
	}
}

func TestV2TitlesRecordShapesAreCheck3Or6(t *testing.T) {
	const words = "beef beef beef beef beef beef"
	a16 := v2Named(t, "V2-A").Secret[0]
	b := v2Named(t, "V2-B").Secret
	blk := func(s string) string { return "text:" + hex.EncodeToString([]byte(s)) }
	magic := "refugium-plates 2\n"
	for _, c := range []struct {
		name   string
		secret []string
		check  int
		line   int
		index  int
	}{
		{"empty digits", []string{a16, "text:"}, 3, 0, 0},
		{"odd digit count", []string{a16, blk(magic+"title SEED A\n") + "0"}, 3, 0, 0},
		{"upper-case hex", []string{a16, "text:" + strings.ToUpper(hex.EncodeToString([]byte(magic+"title SEED A\n")))}, 3, 0, 0},
		{"not UTF-8", []string{a16, "text:" + hex.EncodeToString([]byte(magic+"title SEED A\n\xff\n"))}, 3, 0, 0},
		{"bare title, no `title ` word", []string{a16, blk(magic + "SEED A\n")}, 6, 2, 0},
		{"second seed record mistitled", []string{b[0], b[1], blk(magic + "title SEED A\ntitle SEED C\n")}, 10, 0, 1},
		{"second seed record not ms1", []string{b[0], "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about", blk(magic + "title SEED A\ntitle SEED A\n")}, 8, 0, 1},
	} {
		blob := sealSpecForTest(t, sealSpec{Version: VersionV2, PwForm: 0, Secret: c.secret, Words: words,
			Salt: bytes.Repeat([]byte{0xbe, 0xef}, 8), IV: bytes.Repeat([]byte{0xbe, 0xef}, 6), Iterations: 100000})
		_, err := Opener{}.Open(blob, words)
		var te *TitlesError
		if !errors.As(err, &te) {
			t.Errorf("%s: got %v, want a *TitlesError", c.name, err)
			continue
		}
		if te.Check != c.check || te.Line != c.line || te.Index != c.index {
			t.Errorf("%s: %+v, want check %d line %d index %d", c.name, *te, c.check, c.line, c.index)
		}
	}
}

func TestV2UpperCaseTextPrefixIsNotATitlesRecord(t *testing.T) {
	const words = "beef beef beef beef beef beef"
	a16 := v2Named(t, "V2-A").Secret[0]
	rec := "TEXT:" + hex.EncodeToString([]byte("refugium-plates 2\ntitle SEED A\n"))
	blob := sealSpecForTest(t, sealSpec{Version: VersionV2, PwForm: 0, Secret: []string{a16, rec}, Words: words,
		Salt: bytes.Repeat([]byte{0xbe, 0xef}, 8), IV: bytes.Repeat([]byte{0xbe, 0xef}, 6), Iterations: 100000})
	p, err := Opener{}.Open(blob, words)
	if err == nil || p != nil {
		t.Fatalf("an upper-case TEXT: record opened: %v", err)
	}
	var te *TitlesError
	if errors.As(err, &te) {
		t.Errorf("an upper-case TEXT: record was read as a titles record: %v", err)
	}
}
