package gui

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"

	qr "github.com/seedhammer/kortschak-qr"
	"seedhammer.com/font/sh"
	"seedhammer.com/gui/assets"
	"seedhammer.com/gui/widget"
	"seedhammer.com/mt"
)

// A bare multisig input holds its signatures and not how many are needed: the
// script is in the coin. The device cannot count what is missing, so it says so
// on the review screen and on the plate, on every road a transaction comes in.

// bareHalfSigned is the row of package mt's vectors that these tests use: a
// 2-of-2 with one signature, which a node refuses and which nothing in the
// transaction itself shows to be half-signed.
const bareHalfSigned = "bare_2_of_2_one_signature_no_padding"

// mtBareHalfSigned is that transaction as `mt encode` writes it.
var mtBareHalfSigned = []string{
	"mt1p8ywhqqrqqqqgqqqqqpxzezra3m5jhfalaketqp8phk36csuneqrr9a2m5gj3ecjdjhqplsqqqrs6qjff9yvnnc",
	"mt1p8ywhqqrqqpqqqyjqz8xpzqygrsm9x5kn9d7075s7lhn9dax23p9nt4ylx96rgs783686zcmscvmyqpemqs2duw",
	"mt1p8ywhqqrqqzenzsygznhk74zkptajeddte7f5ldpse6cwdfrqaz7fus8vqf0ndggsf6vyqlmlcwj3m53t22g027",
	"mt1p8ywhqqrqqrlllsryzlqyqqqqqqqqtqq9yyvgnwqc7040rk7h3chjak4rpx0c3zvmsqqqqqq2ql949t3v0mr4",
}

// sharedRowHex is a transaction of the vectors that mt and me share.
func sharedRowHex(t *testing.T, name string) string {
	t.Helper()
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
	for _, v := range doc.Vectors {
		if v.Name == name {
			return v.Hex
		}
	}
	t.Fatalf("no row %s", name)
	return ""
}

// signatureCountRoads are the three ways a transaction reaches the review.
func signatureCountRoads(t *testing.T) map[string]txCandidate {
	return map[string]txCandidate{
		"mt1 set of the payload": payloadCandidateFor(t, mtBareHalfSigned),
		"scanned mt1 set":        gatherCandidateFor(t, mtBareHalfSigned),
		"tx: record":             payloadCandidateFor(t, []string{"tx:" + sharedRowHex(t, bareHalfSigned)}),
	}
}

func TestTheReviewSaysThatSignaturesMayBeMissing(t *testing.T) {
	for road, c := range signatureCountRoads(t) {
		t.Run(road, func(t *testing.T) {
			// A warning, not a refusal: a finished 1-of-2 looks the same.
			if !c.confirmed || len(c.unsigned) != 0 {
				t.Fatalf("want a confirmed candidate, got %+v", c)
			}
			joined := strings.Join(transactionReviewLines(c), "\n")
			for _, want := range []string{
				"\nInput 0 holds 1 signature.\nThis device cannot tell if\nmore are needed.\n",
				"\nThe plate will also say:\nMAY BE HALF-SIGNED - CHECK WITH mt inspect",
			} {
				if !strings.Contains(joined, want) {
					t.Errorf("the screen never says %q:\n%s", want, joined)
				}
			}
		})
	}
}

func TestThePlateSaysThatSignaturesMayBeMissing(t *testing.T) {
	for road, c := range signatureCountRoads(t) {
		t.Run(road, func(t *testing.T) {
			for _, hasQR := range []bool{true, false} {
				legend := transactionLegend(c, 1, qr.M, hasQR)
				if !strings.HasPrefix(legend, "MAY BE HALF-SIGNED - CHECK WITH mt inspect\n") {
					t.Errorf("the legend does not begin with the reserve:\n%s", legend)
				}
				if strings.Contains(legend, "raw signed") {
					t.Errorf("the legend calls the transaction signed:\n%s", legend)
				}
				if !strings.Contains(legend, "check it, then broadcast") {
					t.Errorf("the legend sends the reader to broadcast unchecked:\n%s", legend)
				}
			}
			if _, _, _, err := planTransactionQRPlates(newPlatform(), c); err != nil {
				t.Errorf("no QR plates: %v", err)
			}
			if len(c.strs) == 0 {
				return
			}
			// The strings alone claim nothing, and the plate outlives the screen.
			silent := c
			silent.tx.SignatureCountUnknown = nil
			with, _, err := planTransactionTextPlates(newPlatform(), c)
			if err != nil {
				t.Fatal(err)
			}
			without, _, err := planTransactionTextPlates(newPlatform(), silent)
			if err != nil {
				t.Fatal(err)
			}
			if len(with) != 1 || len(without) != 1 || with[0].Duration <= without[0].Duration {
				t.Error("the text plate does not carry the reserve")
			}
		})
	}
}

// The operator meets the reserve, whole, on the page they start from, beside
// the bearer warning, and cannot continue before the last page was shown.
func TestTheReviewShowsMissingSignaturesBeforeContinue(t *testing.T) {
	for road, c := range signatureCountRoads(t) {
		t.Run(road, func(t *testing.T) {
			p := newEngravedAwarePlatform()
			p.display = sh2DisplaySize
			ctx := NewContext(p)
			frame, quit := runUI(ctx, func() { transactionReviewAndEngrave(ctx, &descriptorTheme, c) })
			defer quit()
			first, ok := pumpUntil(frame, "Engrave this transaction?", 64)
			if !ok {
				t.Fatalf("no review: %q", first)
			}
			for _, want := range []string{"plates can broadcast it.", "Input 0 holds 1 signature.", "This device cannot tell if", "more are needed."} {
				if !uiContains(first, want) {
					t.Errorf("page one does not say %q: %q", want, first)
				}
			}
			click(&ctx.Router, Button3)
			if got, ok := pumpUntil(frame, "Choose plate kind", 8); ok {
				t.Fatalf("continued from page one: %q", got)
			}
			pages := reviewPages(t, ctx, frame, first)
			if !drawnOnOnePage(pages, "MAY BE HALF-SIGNED - CHECK WITH mt inspect") {
				t.Errorf("no page shows what the plate will say: %q", pages)
			}
			click(&ctx.Router, Button3)
			if got, ok := pumpUntil(frame, "Choose plate kind", 64); !ok {
				t.Fatalf("cannot continue after the last page: %q", got)
			}
		})
	}
}

// A centred line wider than the panel less two buttons runs under them.
func TestTheSignatureCountTextClearsTheButtons(t *testing.T) {
	ctx := NewContext(newPlatform())
	limit := sh2DisplaySize.X - 2*assets.NavBtnPrimary.Bounds().Dx()
	lines := signatureCountLines([]mt.SignaturesHeld{{Input: 10, Held: 2}})
	for _, line := range append(lines, "The plate will also say:", legendCountUnknown) {
		_, sz := widget.Labelw(&ctx.B, ctx.Styles.body, 4*sh2DisplaySize.X, descriptorTheme.Text, line)
		if sz.X > limit {
			t.Errorf("%q is %d px wide, the buttons leave %d", line, sz.X, limit)
		}
	}
}

func TestTheReviewNamesEveryInputOfUnknownCount(t *testing.T) {
	c := payloadCandidateFor(t, mtBareHalfSigned)
	c.tx.SignatureCountUnknown = []mt.SignaturesHeld{{Input: 0, Held: 1}, {Input: 1, Held: 2}, {Input: 3, Held: 1}, {Input: 4, Held: 1}}
	joined := strings.Join(transactionReviewLines(c), "\n")
	want := "\nInputs 0, 3 and 4 hold 1 signature each.\nInput 1 holds 2 signatures.\nThis device cannot tell if\nmore are needed.\n"
	if !strings.Contains(joined, want) {
		t.Errorf("want %q in:\n%s", want, joined)
	}
}

// An input that is not fully signed keeps its own screen and legend, also
// beside one whose count is unknown.
func TestAnUnsignedInputOutranksAnUnknownCount(t *testing.T) {
	c := payloadCandidateFor(t, []string{"tx:" + txStrippedHex})
	c.tx.SignatureCountUnknown = []mt.SignaturesHeld{{Input: 1, Held: 1}}
	legend := transactionLegend(c, 1, qr.M, true)
	if !strings.HasPrefix(legend, legendUnsigned+"\n") || strings.Contains(legend, "broadcast") {
		t.Errorf("the unsigned legend is not kept:\n%s", legend)
	}
	if !strings.Contains(legend, "NOT BROADCASTABLE") || strings.Contains(legend, legendCountUnknown) {
		t.Errorf("the reserve stands beside or in place of the worse legend:\n%s", legend)
	}
}

func TestASignedTransactionCarriesNoReserve(t *testing.T) {
	c := payloadCandidateFor(t, txEven)
	text := strings.Join(transactionReviewLines(c), "\n") + "\n" + transactionLegend(c, 1, qr.M, true)
	for _, never := range []string{"HALF-SIGNED", "cannot tell", "holds"} {
		if strings.Contains(text, never) {
			t.Errorf("a signed transaction gets %q:\n%s", never, text)
		}
	}
	if !strings.Contains(text, "raw signed bitcoin tx") {
		t.Errorf("a signed transaction lost its legend:\n%s", text)
	}
}

func TestTheSignatureCountVectorsAreOneTransaction(t *testing.T) {
	tx, err := mt.Decode(mtBareHalfSigned)
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(tx.Raw) != sharedRowHex(t, bareHalfSigned) {
		t.Error("the mt1 strings and the shared row are two transactions")
	}
	for _, r := range transactionLegend(txCandidate{tx: tx, confirmed: true}, 3, qr.M, true) {
		if _, _, ok := sh.Font.Decode(r); r != '\n' && !ok {
			t.Errorf("rune %q has no glyph in font/sh", r)
		}
	}
}
