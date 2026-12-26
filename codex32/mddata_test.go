package codex32

import "testing"

func TestMDDataSymbols(t *testing.T) {
	// wpkh_basic phrase (single-string md1), verbatim from md-codec tests/vectors/wpkh_basic.phrase.txt
	const s = "md1pqqgqpsqw3qj3kpgceney"
	syms, err := MDDataSymbols(s)
	if err != nil {
		t.Fatalf("MDDataSymbols(valid md1): %v", err)
	}
	for i, v := range syms {
		if v >= 32 {
			t.Fatalf("symbol %d = %d not 5-bit", i, v)
		}
	}
	_, data := splitHRP(s)
	if want := len(data) - mdmkShortSyms; len(syms) != want { // 13-sym checksum stripped
		t.Fatalf("len(syms)=%d want %d", len(syms), want)
	}
	// Single-payload header: the version (1) fills the first symbol and the
	// chunk flag, bit 4 of the second, is 0.
	if syms[0] != 1 || syms[1]&0x10 != 0 {
		t.Fatalf("single-string md1 header = %05b %05b, want version 1 and chunk flag 0", syms[0], syms[1])
	}
	if _, err := MDDataSymbols("mk1ppzg69ppsnz4v7cjv3qfjhf76k4t5pt96u0psdrqfqvll8qh7h5athg83uwje5l4wv2xvcs55r3l5"); err == nil {
		t.Fatal("MDDataSymbols(mk1): want error")
	}
	if _, err := MDDataSymbols("not bech32"); err == nil {
		t.Fatal("MDDataSymbols(garbage): want error")
	}
}
