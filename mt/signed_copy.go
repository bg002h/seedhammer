package mt

import (
	"crypto/sha256"
	"fmt"
)

// SignedCopy is the number that `mt` prints as SIGNED COPY: the first eight
// digits of the wtxid, the id over every byte of the transaction, its signatures
// included (BIP-141). Two signings of one payment have the same txid and
// different numbers here. Without a witness it is the start of the txid.
func (t Tx) SignedCopy() string {
	h := sha256.Sum256(t.Raw)
	h = sha256.Sum256(h[:])
	return fmt.Sprintf("%X", []byte{h[31], h[30], h[29], h[28]})
}
