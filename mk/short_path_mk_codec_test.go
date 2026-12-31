package mk

import (
	"crypto/sha256"
	"fmt"
	"testing"
)

// shortPathAnswersSHA256 is the sum of the answers that mk-codec at mnemonic-key
// 44898969 gives to the inputs of TestShortPathAgreesWithMkCodec. Rust leads:
// another sum here is a difference to report, not a constant to change.
const shortPathAnswersSHA256 = "767e2e9511686ab70c24c5348b865625380af6107c15da0d03aa49636cdfae89"

// TestShortPathAgreesWithMkCodec is the random comparison of the short form with
// mk-codec: 262144 random path fields are read (decode_path) and 262144 random
// paths near the tables are written (encode_short_path). One line for each
// input: the path field or the steps, then the answer, "-" for a refusal.
func TestShortPathAgreesWithMkCodec(t *testing.T) {
	sum := sha256.New()
	state := uint64(0xA5)
	next := func() uint64 { // SplitMix64
		state += 0x9E3779B97F4A7C15
		z := state
		z = (z ^ z>>30) * 0xBF58476D1CE4E5B9
		z = (z ^ z>>27) * 0x94D049BB133111EB
		return z ^ z>>31
	}
	for range 1 << 18 {
		// An indicator and 0 to 6 bytes of a number.
		r, number := next(), next()
		b := []byte{byte(r)}
		n := int(r >> 8 % 7)
		for i := range n {
			c := byte(number>>(8*i)) | 0x80
			if i == n-1 {
				c &= 0x7f
			}
			b = append(b, c)
		}
		rest := b
		path, err := decodePath(func(n int) ([]byte, error) {
			if n > len(rest) {
				return nil, errUnexpectedEnd
			}
			out := rest[:n]
			rest = rest[n:]
			return out, nil
		})
		if err != nil {
			fmt.Fprintf(sum, "%x -\n", b)
		} else {
			fmt.Fprintf(sum, "%x %d %d\n", b, path, len(rest))
		}

		// Three or four steps: known purposes and one that is not, coin types 0
		// to 2, accounts of every length, last steps 0 to 4, one step in 16 paths
		// not hardened.
		r = next()
		steps := []uint32{
			[]uint32{44, 45, 48, 49, 84, 86, 87, 270028}[r%8],
			uint32(r >> 8 % 3),
			uint32(next()) >> (1 + r>>16%31),
			uint32(r >> 24 % 5),
		}[:3+r>>32%2]
		for i := range steps {
			if r>>40%16 != 0 || r>>48%3 != uint64(i) {
				steps[i] |= hardenedBit
			}
		}
		if short, ok := encodeShortPath(steps); ok {
			fmt.Fprintf(sum, "%d %x\n", steps, short)
		} else {
			fmt.Fprintf(sum, "%d -\n", steps)
		}
	}
	if got := fmt.Sprintf("%x", sum.Sum(nil)); got != shortPathAnswersSHA256 {
		t.Errorf("the answers have the sum %s, want %s", got, shortPathAnswersSHA256)
	}
}
