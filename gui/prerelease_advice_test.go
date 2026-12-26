package gui

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	qr "github.com/seedhammer/kortschak-qr"

	"seedhammer.com/md"
	"seedhammer.com/txqr"
)

// The advice printed on a plate or after a cut is followed literally here
// (pre-release review 2026-12-25).

// txQRParts cuts data as txqr.EncodeSet does. A phone's scanner gives the bytes
// of ONE symbol and no more, so these parts are what the holder has in hand.
func txQRParts(data []byte, count int) [][]byte {
	return slices.Collect(slices.Chunk(data, (len(data)+count-1)/count))
}

// "Join the hex" gives the transaction back in ONE order only, so no text about
// a set of several QR codes may say that the order is free.
func TestSeveralTransactionQRsSayTheirOrder(t *testing.T) {
	tx := syntheticTx(t, 2400)
	c := txCandidate{tx: tx, confirmed: true}
	if _, err := txqr.EncodeSet(tx.Raw, 3, qr.M); err != nil {
		t.Fatal(err)
	}
	parts := txQRParts(tx.Raw, 3)
	if !bytes.Equal(slices.Concat(parts...), tx.Raw) {
		t.Fatal("premise: the parts in order are the transaction")
	}
	slices.Reverse(parts)
	if bytes.Equal(slices.Concat(parts...), tx.Raw) {
		t.Fatal("premise: the parts in another order are not")
	}
	for name, text := range map[string]string{
		"after the cut":              strings.Join(transactionPostCutLines(c, true, 3), " "),
		"legend beside a QR":         transactionLegend(c, 3, qr.M, true),
		"legend on a plate alone":    transactionLegend(c, 3, qr.M, false),
		"legend of an unsigned one":  transactionLegend(txCandidate{tx: tx, subst: legendUnsigned}, 3, qr.M, true),
		"legend of it, plate alone":  transactionLegend(txCandidate{tx: tx, subst: legendUnsigned}, 3, qr.M, false),
		"after the cut, an unsigned": strings.Join(transactionPostCutLines(txCandidate{tx: tx, subst: legendUnsigned}, true, 3), " "),
	} {
		low := strings.ToLower(text)
		if strings.Contains(low, "any order") || strings.Contains(low, "order does not matter") {
			t.Errorf("%s says the order is free: %q", name, text)
		}
		if !strings.Contains(low, "in plate order") {
			t.Errorf("%s does not say which order: %q", name, text)
		}
	}
}

// `mt verify` judges a SET: given one string of a good set it answers
// "REFUSED ... the set does not verify, chunk 2 of 9 is missing" (exit 2).
func TestTextPlatesAreVerifiedAsAWholeSet(t *testing.T) {
	ctx := NewContext(newPlatform())
	ctx.sysw = sessionWith(txEven...)
	cands, _ := payloadTransactions(ctx)
	got := strings.Join(transactionPostCutLines(cands[0], false, 1), " ")
	if strings.Contains(got, "one string") {
		t.Errorf("one string of a set does not verify: %q", got)
	}
	if !strings.Contains(got, "every string into `mt verify`") {
		t.Errorf("the whole set goes into `mt verify`: %q", got)
	}
	if !strings.Contains(got, "Order does not matter") {
		t.Errorf("mt1 strings carry their index, so their order is free: %q", got)
	}
}

// `ms hashlock --kind K --method M` alone is refused: "no source given" (exit 64).
func TestTheHashlockCheckNamesWhereThePhraseGoes(t *testing.T) {
	got := composerCopyHashlockReconcile("b867db87..edbc96cb", "hardened", 100, md.KindSha256)
	want := "run ms hashlock --kind sha256 --method hardened --hashlock-phrase-stdin with this phrase"
	if !strings.Contains(got, want) {
		t.Errorf("the printed command has no source for the phrase: %q", got)
	}
}
