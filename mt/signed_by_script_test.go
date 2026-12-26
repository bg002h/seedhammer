package mt

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// signed_by_script_v1.json is written by scripts/gen-signed-by-script.py: Bitcoin
// Core signed every row, whole or with signatures missing, and judged every input.
type scriptRow struct {
	Name   string `json:"name"`
	TxID   string `json:"txid"`
	Hex    string `json:"hex"`
	Inputs []struct {
		Kind   string `json:"kind"`
		Form   string `json:"form"`
		Core   bool   `json:"core"`
		Says   string `json:"says"`
		NotAll []int  `json:"not_all"`
	} `json:"inputs"`
}

func scriptRows(t *testing.T) []scriptRow {
	t.Helper()
	rows := readScriptRows(t, "testdata/signed_by_script_v1.json")
	if len(rows) != 250 {
		t.Fatalf("%d rows, want 250", len(rows))
	}
	return rows
}

func readScriptRows(t *testing.T, path string) []scriptRow {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Vectors []scriptRow `json:"vectors"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	return file.Vectors
}

// notAll is what the parser says of the hash types of one input.
func notAll(tx Tx, input int) []int {
	types := []int{}
	for _, s := range tx.SighashNotAll {
		if slices.Contains(s.Inputs, input) {
			types = append(types, int(s.HashType))
		}
	}
	return types
}

func TestTheHashTypesOtherThanAllAreNamed(t *testing.T) {
	seen := map[int]int{}
	for _, r := range scriptRows(t) {
		tx, err := ParseTx(unhexT(t, r.Hex))
		if err != nil {
			t.Errorf("%s: %v", r.Name, err)
			continue
		}
		if !slices.IsSortedFunc(tx.SighashNotAll, func(a, b HashTypeInputs) int { return int(a.HashType) - int(b.HashType) }) {
			t.Errorf("%s: the hash types are not in order: %v", r.Name, tx.SighashNotAll)
		}
		for i, in := range r.Inputs {
			if got := notAll(tx, i); !slices.Equal(got, in.NotAll) {
				t.Errorf("%s input %d, %s %s: hash types %x, want %x", r.Name, i, in.Kind, in.Form, got, in.NotAll)
			}
			for _, h := range in.NotAll {
				seen[h]++
			}
		}
	}
	for _, h := range []int{2, 3, 0x81, 0x82, 0x83} {
		if seen[h] < 10 {
			t.Errorf("only %d inputs with hash type %x", seen[h], h)
		}
	}
}

// What only looks like a signature gets no warning, and an undefined type does.
func TestOnlyASignatureHasAHashType(t *testing.T) {
	number := "0220" + strings.Repeat("11", 32)
	der := func(hashType string) string { return "3044" + number + number + hashType }
	key := "21" + "02" + strings.Repeat("33", 32)
	schnorr := strings.Repeat("44", 64)
	item := func(s string) string {
		return string("0123456789abcdef"[len(s)/2>>4]) + string("0123456789abcdef"[len(s)/2&15]) + s
	}
	control := "c0" + strings.Repeat("55", 32)
	leaf := "20" + strings.Repeat("66", 32) + "ac"
	for name, tc := range map[string]struct {
		scriptSig, witness string
		want               []int
	}{
		"p2pkh ALL":             {item(item(der("01")) + key), "", nil},
		"p2pkh NONE":            {item(item(der("02")) + key), "", []int{2}},
		"p2wpkh undefined type": {"00", "02" + item(der("04")) + key, []int{4}},
		"taproot default":       {"00", "01" + item(schnorr), nil},
		"taproot ALL":           {"00", "01" + item(schnorr+"01"), nil},
		"taproot SINGLE":        {"00", "01" + item(schnorr+"03"), []int{3}},
		"taproot leaf":          {"00", "03" + item(schnorr+"81") + item(leaf) + item(control), []int{0x81}},
		// 32 bytes that begin like a signature and do not hold its two numbers.
		"a preimage": {"00", "03" + item(der("01")) + item("301d"+strings.Repeat("77", 29)+"02") +
			item("a820"+strings.Repeat("88", 32)+"88"+key+"ac"), nil},
	} {
		tx, err := ParseTx(oneInput(t, tc.scriptSig, tc.witness))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := notAll(tx, 0); !slices.Equal(got, tc.want) {
			t.Errorf("%s: hash types %x, want %x", name, got, tc.want)
		}
	}
}
