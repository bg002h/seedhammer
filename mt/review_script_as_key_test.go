package mt

import (
	"bytes"
	"crypto/sha256"
	"testing"
)

// TestAScriptOfTheLengthOfAKeyIsRun: a P2WSH script of 65 bytes whose first push is
// a lock of four bytes begins with 04, like an uncompressed key. With its three
// witness items it is a script and is run:
//
//	<time> CLTV DROP HASH160 <hash> EQUALVERIFY <key> CHECKSIG
func TestAScriptOfTheLengthOfAKeyIsRun(t *testing.T) {
	script := append([]byte{4, 0, 0xe1, 0xf5, 0x65, 0xb1, 0x75, 0xa9, 20}, make([]byte, 20)...)
	script = append(append(append(script, 0x88, 33, 2), bytes.Repeat([]byte{7}, 32)...), 0xac)
	preimage := bytes.Repeat([]byte{9}, 32)
	digest := sha256.Sum256(preimage)
	script = append(append(script[:9:9], ripemd(digest[:])...), script[29:]...)
	if len(script) != 65 {
		t.Fatalf("set-up: the script has %d bytes", len(script))
	}
	sig := append([]byte{0x30, 68, 2, 32}, bytes.Repeat([]byte{1}, 32)...)
	sig = append(append(append(sig, 2, 32), bytes.Repeat([]byte{1}, 32)...), 1)
	for _, tc := range []struct {
		name  string
		items [][]byte
		want  bool
	}{
		{"signed", [][]byte{sig, preimage, script}, true},
		{"without the signature", [][]byte{{}, preimage, script}, false},
	} {
		var s stackItems
		for _, i := range tc.items {
			s.push(i)
		}
		if got := s.witnessHolds(true); got != tc.want {
			t.Errorf("%s: signed = %v, want %v", tc.name, got, tc.want)
		}
	}
}
