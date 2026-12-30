package mt

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

// anchorPair is a payment that spends a pay-to-anchor output, and its parent, which
// Bitcoin Core accepted as a package. me-cli and mt-cli hold copies of the file.
type anchorPair struct {
	Payment string
	Strings []string
	Parent  string
	Bare    string `json:"parent_without_witness"`
}

func readAnchorPair(t *testing.T) anchorPair {
	t.Helper()
	raw, err := os.ReadFile("testdata/anchor_parent_v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var p anchorPair
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAParentProvesTheSpendOfItsAnchor(t *testing.T) {
	p := readAnchorPair(t)
	if _, err := Decode(p.Strings); !errors.Is(err, ErrUnsignedInputs) {
		t.Fatalf("without the parent: %v", err)
	}
	parents := Parents{}
	if err := parents.Add(unhex(t, p.Bare)); err != nil {
		t.Fatal(err)
	}
	tx, err := DecodeWith(p.Strings, parents)
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(tx.Raw) != p.Payment || !tx.EveryInputSigned || len(tx.UnsignedInputs) != 0 {
		t.Errorf("unsigned inputs %v of %x", tx.UnsignedInputs, tx.Raw)
	}
}

func TestAParentProvesNothingElse(t *testing.T) {
	p := readAnchorPair(t)
	payment := unhex(t, p.Payment)
	settled := func(raw []byte, parent string) []int {
		t.Helper()
		tx, err := ParseTx(raw)
		if err != nil {
			t.Fatal(err)
		}
		parents := Parents{}
		if err := parents.Add(unhex(t, parent)); err != nil {
			t.Fatal(err)
		}
		parents.Settle(&tx)
		if tx.EveryInputSigned != (len(tx.UnsignedInputs) == 0) {
			t.Errorf("EveryInputSigned %t, unsigned inputs %v", tx.EveryInputSigned, tx.UnsignedInputs)
		}
		return tx.UnsignedInputs
	}
	// The segwit input beside the anchor, without its witness.
	bare, _ := unsignedForm(t, payment)
	if got := settled(bare, p.Bare); !slices.Equal(got, []int{1}) {
		t.Errorf("a stripped payment: unsigned inputs %v, want [1]", got)
	}
	// The other output of the parent, which is no anchor. The input's outpoint stands
	// after version, marker, flag and the number of inputs.
	other := slices.Clone(payment)
	if other[7+32] != 1 {
		t.Fatalf("the payment spends output %d", other[7+32])
	}
	other[7+32] = 0
	if got := settled(other, p.Bare); !slices.Equal(got, []int{0}) {
		t.Errorf("another output: unsigned inputs %v, want [0]", got)
	}
	// A parent with another amount is another transaction.
	const anchor = "0000000000000000" + "0451024e73"
	if strings.Count(p.Bare, anchor) != 1 {
		t.Fatal("the parent has no anchor of 0 sat")
	}
	changed := strings.Replace(p.Bare, anchor, "01"+anchor[2:], 1)
	if got := settled(payment, changed); !slices.Equal(got, []int{0}) {
		t.Errorf("a changed parent: unsigned inputs %v, want [0]", got)
	}
}

// Only an input with nothing in it spends an anchor: a witness program takes no
// scriptSig (BIP-141), and a node passes on no pay-to-anchor input with a witness. And
// an output is an anchor only if its script is these four bytes and no more.
func TestAnAnchorIsSpentByAnEmptyInputOnly(t *testing.T) {
	p := readAnchorPair(t)
	parents := Parents{}
	if err := parents.Add(unhex(t, p.Bare)); err != nil {
		t.Fatal(err)
	}
	// The outpoint and the sequence of the anchor's input, and one output.
	outpoint, sequence, output := p.Payment[14:14+72], p.Payment[14+74:14+82], p.Payment[14+164:14+164+64]
	for name, tc := range map[string]struct {
		raw  string
		want []int
	}{
		"nothing":     {"0300000001" + outpoint + "00" + sequence + output + "00000000", nil},
		"a scriptSig": {"0300000001" + outpoint + "0100" + sequence + output + "00000000", []int{0}},
		"a witness":   {"03000000000101" + outpoint + "00" + sequence + output + "010100" + "00000000", []int{0}},
	} {
		tx, err := ParseTx(unhex(t, tc.raw))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		parents.Settle(&tx)
		if !slices.Equal(tx.UnsignedInputs, tc.want) {
			t.Errorf("%s: unsigned inputs %v, want %v", name, tx.UnsignedInputs, tc.want)
		}
	}
	tx, err := ParseTx(unhex(t, strings.Replace(p.Bare, "0451024e73", "0551024e7300", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if len(tx.AnchorOutputs) != 0 {
		t.Errorf("a script of five bytes is taken for an anchor: outputs %v", tx.AnchorOutputs)
	}
}

// No node takes a transaction that names one output twice.
func TestOneAnchorSettlesOneInput(t *testing.T) {
	p := readAnchorPair(t)
	parents := Parents{}
	if err := parents.Add(unhex(t, p.Bare)); err != nil {
		t.Fatal(err)
	}
	// Version, two inputs, one output, lock time.
	anchor, output := p.Payment[14:14+82], p.Payment[14+164:14+164+64]
	for inputs, want := range map[string][]int{
		"01" + anchor:          nil,
		"02" + anchor + anchor: {1},
	} {
		tx, err := ParseTx(unhex(t, "03000000"+inputs+output+"00000000"))
		if err != nil {
			t.Fatal(err)
		}
		parents.Settle(&tx)
		if !slices.Equal(tx.UnsignedInputs, want) {
			t.Errorf("%s: unsigned inputs %v, want %v", inputs, tx.UnsignedInputs, want)
		}
	}
}

// A count that the bytes cannot hold is refused before anything is allocated for it.
func TestAFalseInputCountTakesNoMemory(t *testing.T) {
	raw := make([]byte, 16_363)
	raw[0] = 2
	raw[4], raw[5], raw[6] = 0xfd, 0x80, 0x3e // 16,000 inputs, fewer than the bytes that follow
	n := testing.AllocsPerRun(10, func() {
		if _, err := ParseTx(raw); err == nil {
			t.Fatal("taken")
		}
	})
	if n != 0 {
		t.Errorf("%v allocations", n)
	}
}

func TestAParentGoesWithoutWitnesses(t *testing.T) {
	p := readAnchorPair(t)
	for _, raw := range [][]byte{unhex(t, p.Parent), unhex(t, p.Bare)[1:], nil} {
		parents := Parents{}
		if err := parents.Add(raw); err == nil || len(parents) != 0 {
			t.Errorf("%x: taken", raw)
		}
	}
}
