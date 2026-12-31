package gui

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// THE tx: RECORD IS THE WHOLE QR PATH. `me tx` produces it, `me sysw pack`
// carries it, and the device is supposed to turn it into QR plates that any
// ordinary scanner reads back into broadcastable hex. It is the reason the
// feature exists.
//
// MEASURED BEFORE THIS FILE: it did not work at all. payloadTransactions built
// the candidate as `txCandidate{tx: tx, src: srcPayload}` and never set
// `confirmed`, whose ZERO VALUE is false. So a perfectly good signed
// transaction reached a review screen reading
//
//	UNCONFIRMED SET
//	Set 00000, 0 string(s).
//	This did not confirm as a transaction on this device. ...
//	The plate legend WILL be replaced with:
//	QR plates are unavailable: there are no transaction bytes.
//
// -- every sentence of it false -- and then transactionReviewAndEngrave found
// no TEXT (strs is nil for a tx: record) and no QR (!confirmed), so
// len(choices) == 0 and it RETURNED SILENTLY. The operator confirmed the
// review and landed back on the carousel with no screen and no explanation.
//
// Sixteen transaction tests passed throughout, because not one of them drove a
// tx: record past payloadTransactions.

// A signed tx: record is a CONFIRMED candidate: the device parsed it, derived
// its txid, and has its bytes.
func TestATxRecordIsAConfirmedCandidate(t *testing.T) {
	ctx := NewContext(newPlatform())
	ctx.sysw = sessionWith("tx:" + rawHexOf(t, evenTx(t)))
	cands, _ := payloadTransactions(ctx)
	if len(cands) != 1 {
		t.Fatalf("got %d candidates", len(cands))
	}
	c := cands[0]
	if !c.confirmed {
		t.Error("a signed tx: record must be confirmed -- the device parsed it and holds its bytes")
	}
	if c.problem != "" {
		t.Errorf("a confirmed candidate must not carry a refusal: %q", c.problem)
	}
	if c.tx.TxidDisplay != txEvenTxid {
		t.Errorf("txid %q", c.tx.TxidDisplay)
	}
}

// The review screen for a tx: record must be the CONFIRMED one -- the txid the
// operator compares, the size, the bearer warning -- and must not claim to be
// a set of strings that did not reassemble.
func TestATxRecordGetsTheConfirmedReviewScreen(t *testing.T) {
	ctx := NewContext(newPlatform())
	ctx.sysw = sessionWith("tx:" + rawHexOf(t, evenTx(t)))
	cands, _ := payloadTransactions(ctx)
	joined := strings.Join(transactionReviewLines(cands[0]), "\n")
	for _, forbidden := range []string{
		"UNCONFIRMED SET",
		"Set 00000",
		"0 string(s)",
		"QR plates are unavailable",
	} {
		if strings.Contains(joined, forbidden) {
			t.Errorf("the review screen for a signed transaction says %q:\n%s", forbidden, joined)
		}
	}
	if !strings.Contains(joined, txEvenTxid[:16]) {
		t.Error("must show the txid the operator compares against the host")
	}
	if !strings.Contains(joined, "BEARER") {
		t.Error("must carry the bearer warning")
	}
}

// CAN THE OPERATOR ACTUALLY DO THE THING? The plate kinds offered for a tx:
// record must include QR -- that is the ONLY thing a tx: record can become,
// and an empty choice list is what made the whole path inert.
func TestATxRecordOffersQRPlates(t *testing.T) {
	ctx := NewContext(newPlatform())
	ctx.sysw = sessionWith("tx:" + rawHexOf(t, evenTx(t)))
	cands, _ := payloadTransactions(ctx)
	got := transactionPlateKinds(cands[0])
	if len(got) == 0 {
		t.Fatal("no plate kind offered: the program returns silently and nothing is engraved")
	}
	if !contains(got, "QR PLATES") {
		t.Errorf("QR is the only form a tx: record can take; offered %v", got)
	}
	if contains(got, "TEXT PLATES") {
		t.Errorf("a tx: record carries no mt1 strings, so TEXT cannot be offered: %v", got)
	}
	// ...and the plan really builds.
	plates, _, _, err := planTransactionQRPlates(newPlatform(), cands[0])
	if err != nil || len(plates) == 0 {
		t.Fatalf("the offered choice must produce plates: %v", err)
	}
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

// ─── the signature predicate, on the tx: class, ON THE DEVICE ────────────────

// The 113-byte SIGNATURE-STRIPPED "even" transaction. Its txid is BYTE-FOR-BYTE
// the honest 222-byte one's, because stripping the witness is precisely the
// operation the txid is defined to ignore. Every other check on the device
// passes it: it is lowercase hex, it parses, sysw.Classify calls it ClassTx.
const txStrippedHex = "02000000017c8da925af70e49a12b0cea7b639df5037c87b7fa61f262b86ac32c47aa3ba1a0000000000fdffffff02404b4c0000000000160014c1de0dd435d1d4ad97ed1f51d63f91c800cc4eab3ea1b92901000000160014751097c299d6354fbb2c5a84512dd708f2902f5e60000000"

// G-P3.1's OTHER HALF. sysw.Classify requires only a structural parse, so an
// unsigned tx: record is ClassTx and reaches payloadTransactions: an older `me`
// packed one with a flag. It is refused, with the input named.
func TestAnUnsignedTxRecordIsRefused(t *testing.T) {
	c := payloadCandidateFor(t, []string{"tx:" + txStrippedHex})
	// The premise, asserted rather than assumed: nothing else can tell.
	if c.tx.TxidDisplay != txEvenTxid {
		t.Fatalf("premise broken: the stripped txid is %q, not the honest one -- "+
			"if they differed, the txid alone would catch this", c.tx.TxidDisplay)
	}
	const want = "Input 0 is not fully signed, so this is not engraved. An input that spends a pay-to-anchor output needs no signature: pack it with `me sysw pack --parent`. " +
		"Otherwise export the finished transaction from your wallet and pack it again."
	if c.confirmed || c.problem != want {
		t.Errorf("confirmed %v, %q", c.confirmed, c.problem)
	}
	w := newTxWalk(t, "tx:"+txStrippedHex)
	defer w.quit()
	w.refused(want)
}

// The refusal of a tx: record names every input that is not signed, not only the first.
func TestEveryUnsignedInputIsNamed(t *testing.T) {
	raw := "0200000003"
	for _, coin := range []string{"11", "22", "33"} {
		raw += strings.Repeat(coin, 32) + "00000000" + "00" + "fdffffff"
	}
	raw += "01" + "e803000000000000" + "160014" + strings.Repeat("44", 20) + "00000000"
	c := payloadCandidateFor(t, []string{"tx:" + raw})
	if c.confirmed || !strings.HasPrefix(c.problem, "Inputs 0, 1 and 2 are not fully signed, so this is not engraved.") {
		t.Errorf("confirmed %v, %q", c.confirmed, c.problem)
	}
}

// A half-signed multisig record is refused like one with no signature at all. The vectors are package mt's, judged by a node.
func TestAHalfSignedRecordIsRefused(t *testing.T) {
	raw, err := os.ReadFile("../mt/testdata/signed_shared_v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Vectors []struct{ Name, Hex string } `json:"vectors"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, v := range doc.Vectors {
		if v.Name != "p2wsh_2of3_sigs1" {
			continue
		}
		seen++
		c := payloadCandidateFor(t, []string{"tx:" + v.Hex})
		if c.confirmed || !strings.HasPrefix(c.problem, "Input 0 is not fully signed,") {
			t.Errorf("confirmed %v, %q", c.confirmed, c.problem)
		}
	}
	if seen != 1 {
		t.Fatalf("%d rows of that name, want 1", seen)
	}
}
