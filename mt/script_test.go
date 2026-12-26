package mt

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ripemd160"
)

// The script an input spends is in the input (P2SH, P2WSH, a taproot leaf), so the
// number of signatures it needs is read from it. Every row is Bitcoin Core's own
// signer's, judged by Core.
func TestEveryInputIsJudgedByItsScript(t *testing.T) {
	file := scriptRows(t)
	kinds := map[string]map[bool]int{}
	for _, r := range file {
		checkScriptRow(t, r, kinds)
	}
	if len(kinds) < 45 {
		t.Errorf("only %d kinds of input", len(kinds))
	}
	for _, kind := range []string{
		"p2wsh_thresh", "p2wsh_thresh_3of4", "p2wsh_thresh_multi", "p2wsh_choice_or_i", "p2wsh_choice_or_d",
		"p2wsh_choice_three", "taproot_multi_a", "taproot_multi_a_3of5", "taproot_choice", "taproot_two_leaves",
	} {
		if kinds[kind][true] == 0 || kinds[kind][false] == 0 {
			t.Errorf("%s: %d finished rows and %d others, want both", kind, kinds[kind][true], kinds[kind][false])
		}
	}
}

func checkScriptRow(t *testing.T, r scriptRow, kinds map[string]map[bool]int) {
	t.Helper()
	tx, err := ParseTx(unhexT(t, r.Hex))
	if err != nil {
		t.Errorf("%s: %v", r.Name, err)
		return
	}
	if tx.TxidDisplay != r.TxID {
		t.Errorf("%s: txid %s, node says %s", r.Name, tx.TxidDisplay, r.TxID)
	}
	for i, in := range r.Inputs {
		if got := says(tx, i); got != in.Says {
			t.Errorf("%s input %d, %s %s: %s, want %s", r.Name, i, in.Kind, in.Form, got, in.Says)
		}
		if kinds[in.Kind] == nil {
			kinds[in.Kind] = map[bool]int{}
		}
		kinds[in.Kind][in.Core]++
	}
}

func hash160T(b []byte) []byte {
	s := sha256.Sum256(b)
	h := ripemd160.New()
	h.Write(s[:])
	return h.Sum(nil)
}

// asm writes a script: a word of hex digits is pushed, `=xx` is an opcode.
func asm(words string) string {
	out := ""
	for w := range strings.FieldsSeq(words) {
		if op, ok := strings.CutPrefix(w, "="); ok {
			out += op
			continue
		}
		out += fmt.Sprintf("%02x%s", len(w)/2, w)
	}
	return out
}

// The rows that no signer writes, one for each rule of a script that decides
// whether an input is finished. S is a signature, K a key, 0 an empty item.
func TestAScriptIsRunOnTheItemsBesideIt(t *testing.T) {
	const sig = "3006020101020101" + "01"
	keyA, keyB := "02"+strings.Repeat("a1", 32), "03"+strings.Repeat("b2", 32)
	xonly := strings.Repeat("c3", 32)
	schnorr := strings.Repeat("d4", 64)
	pre := strings.Repeat("e5", 32)
	sum := sha256.Sum256(unhexT(t, pre))
	digest := hex.EncodeToString(sum[:])
	hashA := hex.EncodeToString(hash160T(unhexT(t, keyA)))
	replace := strings.NewReplacer("HASHA", hashA, "SHA", digest, "PRE", pre, "S", sig, "KA", keyA, "KB", keyB, "KX", xonly, "T", schnorr)
	for _, tc := range []struct {
		name, items, script string
		tap, signed         bool
	}{
		{"pk", "S", "KA =ac", false, true},
		{"pk without", "0", "KA =ac", false, false},
		{"pkh", "S KA", "=76 =a9 HASHA =88 =ac", false, true},
		{"pkh, another key", "S KB", "=76 =a9 HASHA =88 =ac", false, false},
		{"an item too many", "S S", "KA =ac", false, false},
		{"multisig", "0 S S", "=52 KA KB =52 =ae", false, true},
		{"multisig, no dummy", "S S", "=52 KA KB =52 =ae", false, false},
		{"multisig, a dummy with a byte", "01 S S", "=52 KA KB =52 =ae", false, false},
		{"multisig, one empty", "0 S 0", "=52 KA KB =52 =ae", false, false},
		{"multisig, k above n", "0 S S S", "=53 KA KB =52 =ae", false, false},
		{"multisig verify", "0 S", "=51 KA =51 =af =51", false, true},
		{"what is no signature where one belongs", "PRE", "KA =ac", false, false},
		{"thresh 2 of 3", "S 0 S", "KA =ac =7c KB =ac =93 =7c KA =ac =93 =52 =87", false, true},
		{"thresh 2 of 3, one", "S 0 0", "KA =ac =7c KB =ac =93 =7c KA =ac =93 =52 =87", false, false},
		{"thresh with alt stack", "S S", "KA =ac =6b KB =ac =6c =93 =52 =87", false, true},
		{"branch one", "S 01", "=63 KA =ac =67 =53 =b2 =75 KB =ac =68", false, true},
		{"branch two", "S 0", "=63 KA =ac =67 =53 =b2 =75 KB =ac =68", false, true},
		{"a branch that is not 01", "S 02", "=63 KA =ac =67 =53 =b2 =75 KB =ac =68", false, false},
		{"notif", "S 0", "=64 KA =ac =67 KB =ad =51 =68", false, true},
		{"nested branches", "S 01 0", "=63 =6a =67 =63 KA =ac =67 =6a =68 =68", false, true},
		{"a branch without an end", "S 01", "=63 KA =ac", false, false},
		{"or_d", "S", "KA =ac =73 =64 =76 =a9 HASHA =88 =ad =53 =b2 =68", false, true},
		{"or_d, second", "S KA 0", "KB =ac =73 =64 =76 =a9 HASHA =88 =ad =53 =b2 =68", false, true},
		{"hashlock", "S PRE", "=82 20 =88 =a8 SHA =88 KA =ac", false, true},
		{"hashlock, another preimage", "S KA", "=a8 SHA =88 KA =ac", false, false},
		{"cltv", "S", "KA =ad 40420f =b1", false, true},
		{"0notequal and booland", "S S", "KA =ac =92 =7c KB =ac =9a", false, true},
		{"boolor", "0 S", "KA =ac =7c KB =ac =9b", false, true},
		{"numequal", "S", "KA =ac =51 =9c", false, true},
		{"return", "S", "KA =ad =6a", false, false},
		{"a disabled opcode", "S 01 01", "=7e =75 KA =ac", false, false},
		{"a push cut short", "S", "KA =ad =4b", false, false},
		{"checksigadd is taproot's", "S S", "KA =ac KB =ba =52 =87", false, false},
		{"leaf", "T", "KX =ac", true, true},
		{"leaf without", "0", "KX =ac", true, false},
		{"multi_a", "T 0 T", "KX =ac KX =ba KX =ba =52 =9c", true, true},
		{"multi_a, one", "0 0 T", "KX =ac KX =ba KX =ba =52 =9c", true, false},
		{"checkmultisig is not taproot's", "0 T", "=51 KX =51 =ae", true, false},
		{"an undefined opcode", "T", "KX =ad =bb", true, false},
	} {
		items, n := "", 0
		for f := range strings.FieldsSeq(replace.Replace(tc.items)) {
			if f == "0" {
				f = ""
			}
			items, n = items+fmt.Sprintf("%02x%s", len(f)/2, f), n+1
		}
		beside, script := items, asm(replace.Replace(tc.script))
		tail := []string{script}
		if tc.tap {
			tail = append(tail, "c0"+strings.Repeat("f6", 32))
		}
		for _, x := range tail {
			items, n = items+fmt.Sprintf("%02x%s", len(x)/2, x), n+1
		}
		want := []int{0}
		if tc.signed {
			want = nil
		}
		wantUnsigned(t, tc.name, oneInput(t, "00", fmt.Sprintf("%02x%s", n, items)), want)
		if tc.tap {
			continue
		}
		// The same script in P2SH, where every item is a push of the scriptSig.
		push := fmt.Sprintf("%02x", len(script)/2)
		if len(script)/2 > 75 {
			push = "4c" + push
		}
		scriptSig := beside + push + script
		if len(scriptSig)/2 > 252 {
			continue
		}
		switch tc.name {
		case "an item too many", "a branch that is not 01":
			want = nil // rules of a witness
		case "a push cut short":
			continue // no script, so what it is stands in the coin
		}
		wantUnsigned(t, "p2sh "+tc.name, oneInput(t, fmt.Sprintf("%02x%s", len(scriptSig)/2, scriptSig), ""), want)
	}
}

// More items than a stack holds are never finished, and are not all kept.
func TestAnInputWithTooManyItemsIsUnsigned(t *testing.T) {
	const sig = "09" + "3006020101020101" + "01"
	key := "02" + strings.Repeat("a1", 32)
	drops := func(n int) string {
		return "fd" + fmt.Sprintf("%02x%02x", (n+35)&255, (n+35)>>8) + strings.Repeat("75", n) + "21" + key + "ac"
	}
	for n, want := range map[int][]int{900: nil, 1200: {0}} {
		w := fmt.Sprintf("fd%02x%02x", (n+2)&255, (n+2)>>8) + sig + strings.Repeat("00", n) + drops(n)
		wantUnsigned(t, fmt.Sprint(n), oneInput(t, "00", w), want)
	}
}

// SIGNED_ROWS names a file of gen-signed-by-script.py, for a larger run.
func TestALargerRunOfSignedRows(t *testing.T) {
	path := os.Getenv("SIGNED_ROWS")
	if path == "" {
		t.Skip("SIGNED_ROWS is not set")
	}
	kinds := map[string]map[bool]int{}
	rows := readScriptRows(t, path)
	for _, r := range rows {
		checkScriptRow(t, r, kinds)
		tx, err := ParseTx(unhexT(t, r.Hex))
		if err != nil {
			t.Fatal(err)
		}
		for i, in := range r.Inputs {
			if got := notAll(tx, i); !slices.Equal(got, in.NotAll) {
				t.Errorf("%s input %d, %s %s: hash types %x, want %x", r.Name, i, in.Kind, in.Form, got, in.NotAll)
			}
		}
	}
	t.Logf("%d transactions, %d kinds: %v", len(rows), len(kinds), kinds)
}
