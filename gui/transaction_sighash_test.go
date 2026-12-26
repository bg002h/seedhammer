package gui

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"seedhammer.com/mt"
)

// A signature with a hash type other than SIGHASH_ALL does not fix the whole
// payment. The review says so in the sense of `me sysw pack`, on every road a
// transaction comes in, and says nothing of a payment that is fixed.

func sighashWords(notAll ...mt.HashTypeInputs) string {
	c := txCandidate{confirmed: true}
	c.tx.TxidDisplay = strings.Repeat("ab", 32)
	c.tx.SighashNotAll = notAll
	return strings.Join(transactionReviewLines(c), "\n")
}

func TestTheReviewWarnsOfAHashTypeOtherThanAll(t *testing.T) {
	if got := sighashWords(); strings.Contains(got, "SIGHASH") || strings.Contains(got, "WARNING") {
		t.Errorf("a warning without a cause:\n%s", got)
	}
	const again = "If you did not choose that, sign the transaction again in your wallet with SIGHASH_ALL."
	for _, tc := range []struct {
		hashType byte
		inputs   []int
		want     []string
	}{
		{0x02, []int{1}, []string{
			"WARNING: Input 1 is signed with SIGHASH_NONE, not with SIGHASH_ALL.",
			"Others can change where the money goes, unless another signature in the transaction fixes the outputs."}},
		{0x03, []int{0, 2}, []string{
			"WARNING: Inputs 0 and 2 are signed with SIGHASH_SINGLE, not with SIGHASH_ALL.",
			"That fixes only the output with the same number as the input. Others can change or add other outputs, unless another signature in the transaction fixes them."}},
		{0x81, []int{0}, []string{
			"signed with SIGHASH_ALL|ANYONECANPAY, not",
			"Others can add or change other inputs, unless another signature in the transaction fixes them."}},
		{0x82, []int{0}, []string{
			"signed with SIGHASH_NONE|ANYONECANPAY, not",
			"Others can take the coin of that input and send it to themselves, unless another signature on the same input fixes the outputs."}},
		{0x83, []int{0}, []string{
			"signed with SIGHASH_SINGLE|ANYONECANPAY, not",
			"That fixes only the output with the same number as the input. Others can use the coin of that input in another transaction, unless another signature on the same input fixes all outputs."}},
		{0x04, []int{0}, []string{
			"signed with the undefined hash type 0x04, not",
			"That is no hash type of Bitcoin: no node will pass it on, and this device cannot say what others can change."}},
	} {
		got := sighashWords(mt.HashTypeInputs{HashType: tc.hashType, Inputs: tc.inputs})
		at := 0
		for _, want := range append(tc.want, again, strings.Repeat("ab", 8)) {
			i := strings.Index(got[at:], want)
			if i < 0 {
				t.Errorf("type %02x: %q is missing or not in its place:\n%s", tc.hashType, want, got)
				break
			}
			at += i
		}
		if !strings.Contains(got[:strings.Index(got, "WARNING")], "BEARER") {
			t.Errorf("type %02x: the bearer warning is no longer first:\n%s", tc.hashType, got)
		}
	}
	two := sighashWords(mt.HashTypeInputs{HashType: 2, Inputs: []int{0}}, mt.HashTypeInputs{HashType: 3, Inputs: []int{1}})
	if strings.Count(two, "WARNING") != 2 || strings.Count(two, again) != 1 {
		t.Errorf("two types: want two warnings and the way out once:\n%s", two)
	}
}

// scriptRowHex is the first transaction of package mt's vectors in which every
// input is finished (or, with unsigned, some input is not) and one has hash type h.
func scriptRowHex(t *testing.T, h int, unsigned bool) string {
	t.Helper()
	raw, err := os.ReadFile("../mt/testdata/signed_by_script_v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Vectors []struct {
			Hex    string `json:"hex"`
			Inputs []struct {
				Says   string `json:"says"`
				NotAll []int  `json:"not_all"`
			} `json:"inputs"`
		} `json:"vectors"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, v := range doc.Vectors {
		open, has := false, false
		for _, i := range v.Inputs {
			open = open || i.Says == "unsigned"
			has = has || len(i.NotAll) == 1 && i.NotAll[0] == h
		}
		if has && open == unsigned {
			return v.Hex
		}
	}
	t.Fatal("no such row")
	return ""
}

// The warning is drawn on the screen of the device, page by page, before the
// check mark is there.
func TestTheHashTypeWarningIsDrawnBeforeTheCheckMark(t *testing.T) {
	for _, tc := range []struct {
		hashType int
		unsigned bool
		name     string
	}{
		{2, false, "SIGHASH_NONE, not"}, {3, false, "SIGHASH_SINGLE, not"},
		{0x81, false, "SIGHASH_ALL|ANYONECANPAY, not"}, {0x82, false, "SIGHASH_NONE|ANYONECANPAY, not"},
		{0x83, false, "SIGHASH_SINGLE|ANYONECANPAY, not"}, {0x82, true, "SIGHASH_NONE|ANYONECANPAY, not"},
	} {
		func() {
			w := newTxWalk(t, "tx:"+scriptRowHex(t, tc.hashType, tc.unsigned))
			defer w.quit()
			w.until("Transaction")
			drawn, passed := "", false
			for range 8 {
				page, _ := w.frame()
				if passed = uiContains(page, "Choose plate kind"); passed {
					break
				}
				drawn += page
				w.confirm()
				if page, _ = w.frame(); uiContains(page, "Choose plate kind") {
					passed = true
					break
				}
				click(&w.ctx.Router, Button2)
			}
			if !passed {
				t.Fatalf("type %x: the check mark never counts", tc.hashType)
			}
			for _, want := range []string{tc.name, "If you did not choose that, sign the transaction again in your wallet with SIGHASH_ALL."} {
				if !uiContains(drawn, want) {
					t.Errorf("type %x, unsigned %v: %q is on no page", tc.hashType, tc.unsigned, want)
				}
			}
		}()
	}
}
