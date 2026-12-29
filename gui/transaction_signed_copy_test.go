package gui

import (
	"strings"
	"testing"

	qr "github.com/seedhammer/kortschak-qr"
)

// The review, the plate and the last screen of a transaction carry the number
// that tells two signings of one payment apart.
func TestTheSignedCopyIsShownWhereTheTxidIs(t *testing.T) {
	const number = "SIGNED COPY D5717C03" // wtxid d5717c031917...
	c := txCandidate{tx: evenTx(t), strs: txEven, src: srcPayload, confirmed: true}
	if got := strings.Join(transactionReviewLines(c), "\n"); !strings.Contains(got, number+"\nThis number covers the signatures, which the txid may not. `mt inspect` prints it too: compare the two.\n") {
		t.Errorf("the review does not explain %s:\n%s", number, got)
	}
	if got := transactionLegend(c, 1, qr.M, true); !strings.Contains(got, "txid "+txEvenTxid+"\n"+number+"\n") {
		t.Errorf("the plate does not carry %s:\n%s", number, got)
	}
	for _, asQR := range []bool{true, false} {
		if got := strings.Join(transactionPostCutLines(c, asQR, 1), "\n"); !strings.Contains(got, "against TX 2DCF2B97,\nand SIGNED COPY against\nD5717C03.\n") {
			t.Errorf("the last screen does not name %s:\n%s", number, got)
		}
	}
	// A set that did not confirm has no signatures to count.
	c.confirmed = false
	if got := transactionLegend(c, 0, qr.M, false); strings.Contains(got, "SIGNED COPY") {
		t.Errorf("the plate of an unconfirmed set carries a number:\n%s", got)
	}
}
