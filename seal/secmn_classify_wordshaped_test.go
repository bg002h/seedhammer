package seal

import (
	"testing"

	btcaddr "github.com/btcsuite/btcd/address/v2"
	"github.com/btcsuite/btcd/chaincfg/v2"

	"seedhammer.com/bip39"
	"seedhammer.com/codex32"
	"seedhammer.com/nonstandard"
)

// secmn batch F (sh-classify-refused-seed-string-copy). A word-shaped record
// that bip39.Parse refuses -- a bad checksum, an ambiguous abbreviation, an
// undefined word count -- is a near-seed. classify must refuse it as
// ClassUnknown WITHOUT the string(b) copy, which nothing can wipe.
var secmnWordShaped = []string{
	"abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon", // bad checksum
	"abs abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon bargain",     // ambiguous abbreviation (R1)
	"abandon abandon abandon abandon abandon abandon abandon abandon abandon",                         // 9 words (R3)
	"legal winner thank year wave sausage worth useful legal winner thank yellow yellow",              // 13 words
}

func TestSecmnClassifyWordShapedNoStringCopy(t *testing.T) {
	for _, rec := range secmnWordShaped {
		b := []byte(rec)
		if c := Classify(b); c != ClassUnknown {
			t.Fatalf("Classify(%q) = %v; want %v", rec, c, ClassUnknown)
		}
		// The two []byte engines classify runs before the guard are the floor;
		// anything above it is the string copy and the string engines.
		floor := testing.AllocsPerRun(50, func() {
			_, _ = bip39.Parse(b)
			_, _ = nonstandard.OutputDescriptor(b)
		})
		got := testing.AllocsPerRun(50, func() { _ = Classify(b) })
		if got != floor {
			t.Errorf("Classify(%q) allocated %v times; want %v (its []byte engines only, no string copy)", rec, got, floor)
		}
	}
}

// The guard is sound: every string engine below it refuses a record that has
// a space and no '1', so skipping them changes no classification.
func TestSecmnClassifyWordShapedGuardIsSound(t *testing.T) {
	for _, s := range append(secmnWordShaped, "ms a", "md q", "bc q", "x y") {
		if _, err := codex32.New(s); err == nil {
			t.Errorf("codex32.New(%q) accepted", s)
		}
		if codex32.ValidMD(s) || codex32.ValidMK(s) {
			t.Errorf("ValidMD/MK(%q) accepted", s)
		}
		for _, net := range []*chaincfg.Params{&chaincfg.MainNetParams, &chaincfg.TestNet3Params} {
			if _, err := btcaddr.DecodeAddress(s, net); err == nil {
				t.Errorf("DecodeAddress(%q, %s) accepted", s, net.Name)
			}
		}
	}
}
