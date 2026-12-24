package bip39

import (
	"errors"
	"testing"
)

// sh37-parsemnemonic-clear-unobserved: every ParseMnemonic error exit zeroes
// the word list it filled. Word 0 is a real word ("abandon"), so each row
// fills words that are not word 0 before it fails. The first eleven words are
// those of a published BIP-39 test vector.
func TestFixShParseMnemonicZeroesOnError(t *testing.T) {
	const eleven = "legal winner thank year wave sausage worth useful legal winner thank"
	for _, tc := range []struct {
		name     string
		input    string
		wantErr  string
		checksum bool
	}{
		{name: "non-letter", input: eleven + " yell0w", wantErr: "bip39: unknown word at position 12"},
		{name: "unknown word", input: eleven + " yellowish", wantErr: "bip39: unknown word at position 12"},
		{name: "bad checksum", input: eleven + " thank", wantErr: ErrInvalidChecksum.Error(), checksum: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var held Mnemonic
			parseWordsHook = func(m Mnemonic) { held = m }
			t.Cleanup(func() { parseWordsHook = nil })
			got, err := ParseMnemonic(tc.input)
			if err == nil || err.Error() != tc.wantErr || errors.Is(err, ErrInvalidChecksum) != tc.checksum {
				t.Fatalf("ParseMnemonic(%q) = (%v, %v); want error %q", tc.input, got, err, tc.wantErr)
			}
			if len(held) != 12 {
				t.Fatalf("parseWordsHook held %d words, want 12", len(held))
			}
			for i, w := range held {
				if w != 0 {
					t.Fatalf("word %d is still %q after %v", i, LabelFor(w), err)
				}
			}
		})
	}
}
