package mt

import (
	"encoding/hex"
	"strings"
	"testing"
)

// The numbers are those of the wtxids in mnemonic-transaction's mt1_v1.json, which
// `mt` prints as SIGNED COPY.
func TestSignedCopyIsTheStartOfTheWtxid(t *testing.T) {
	for _, c := range []struct {
		name string
		strs []string
		want string
	}{
		{"even", even, "D5717C03"},     // wtxid d5717c031917...
		{"uneven", uneven, "48300398"}, // wtxid 483003987d29...
	} {
		tx, err := Decode(c.strs)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := tx.SignedCopy(); got != c.want {
			t.Errorf("%s: SIGNED COPY %s, want %s", c.name, got, c.want)
		}
		// The same number is the start of the wtxid that the set number is taken from.
		if got, want := tx.SignedCopy(), strings.ToUpper(tx.WtxidDisplay[:8]); got != want {
			t.Errorf("%s: SIGNED COPY %s, the wtxid begins %s", c.name, got, want)
		}
		// Another signature is another number under the same txid.
		raw := append([]byte(nil), tx.Raw...)
		raw[len(raw)-40] ^= 1 // inside the last witness item
		other, err := ParseTx(raw)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if other.TxidDisplay != tx.TxidDisplay {
			t.Fatalf("%s: the changed byte is not in a witness", c.name)
		}
		if other.SignedCopy() == c.want {
			t.Errorf("%s: another witness kept the number %s", c.name, hex.EncodeToString(raw[:4]))
		}
	}
}
