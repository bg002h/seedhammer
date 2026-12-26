package mt

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// The vectors are the Rust primary's (crates/me-cli/tests/vectors), vendored
// byte for byte: one signed transaction of every input kind a node accepted,
// and the nested segwit ones with their witness taken out.
const (
	signedVectors    = "testdata/signed_inputs_v1.json"
	signedProvenance = "testdata/signed_inputs_v1.provenance.json"
)

type signedRow struct {
	Name           string `json:"name"`
	UnsignedInputs []int  `json:"unsigned_inputs"`
	TxID           string `json:"txid"`
	Hex            string `json:"hex"`
	// MtRefused is the input mt encode refused the transaction for; only the
	// files of gen-tx-signed-mix.py record it.
	MtRefused *int `json:"mt_refused_input"`
}

// signedRows reads the vendored file of one row a kind.
func signedRows(t *testing.T) []signedRow {
	t.Helper()
	return vectorRows[signedRow](t, signedVectors, signedProvenance)
}

// vectorRows reads a vendored vector file after checking it against its pin.
func vectorRows[Row any](t *testing.T, vectors, provenance string) []Row {
	t.Helper()
	raw, err := os.ReadFile(vectors)
	if err != nil {
		t.Fatal(err)
	}
	pinRaw, err := os.ReadFile(provenance)
	if err != nil {
		t.Fatalf("no provenance pin at %s: %v", provenance, err)
	}
	var pin struct {
		SHA256  string `json:"sha256"`
		Vectors int    `json:"vectors"`
		Commit  string `json:"commit"`
	}
	if err := json.Unmarshal(pinRaw, &pin); err != nil {
		t.Fatalf("parsing pin: %v", err)
	}
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != pin.SHA256 {
		t.Fatalf("vector sha256 %x, pin says %s", sum, pin.SHA256)
	}
	if len(pin.Commit) != 40 {
		t.Fatalf("pin commit %q is not a full SHA", pin.Commit)
	}
	var file struct {
		Vectors []Row `json:"vectors"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("parsing vectors: %v", err)
	}
	if len(file.Vectors) != pin.Vectors {
		t.Fatalf("%d vectors, pin says %d", len(file.Vectors), pin.Vectors)
	}
	return file.Vectors
}

func TestEveryKindOfSignedInputIsTaken(t *testing.T) {
	var taken []string
	for _, r := range signedRows(t) {
		if len(r.UnsignedInputs) != 0 {
			continue
		}
		taken = append(taken, r.Name)
		tx, err := ParseTx(unhexT(t, r.Hex))
		if err != nil {
			t.Errorf("%s: %v", r.Name, err)
			continue
		}
		if tx.TxidDisplay != r.TxID {
			t.Errorf("%s: txid %s, node says %s", r.Name, tx.TxidDisplay, r.TxID)
		}
		if !tx.EveryInputSigned || len(tx.UnsignedInputs) != 0 {
			t.Errorf("%s: a node accepted it, but unsigned inputs %v", r.Name, tx.UnsignedInputs)
		}
	}
	const want = "p2pkh p2sh_multisig p2wpkh p2wsh p2sh_p2wpkh p2sh_p2wsh taproot_key_path taproot_script_path bare_multisig"
	if got := strings.Join(taken, " "); got != want {
		t.Errorf("signed kinds %q, want %q", got, want)
	}
}

func TestNestedSegwitInputWithoutWitnessIsUnsigned(t *testing.T) {
	var stripped []string
	for _, r := range signedRows(t) {
		if !strings.HasSuffix(r.Name, "_witness_removed") {
			continue
		}
		stripped = append(stripped, r.Name)
		tx, err := ParseTx(unhexT(t, r.Hex))
		if err != nil {
			t.Errorf("%s: %v", r.Name, err)
			continue
		}
		if tx.TxidDisplay != r.TxID {
			t.Errorf("%s: txid %s, node says %s", r.Name, tx.TxidDisplay, r.TxID)
		}
		if tx.EveryInputSigned || !slices.Equal(tx.UnsignedInputs, r.UnsignedInputs) {
			t.Errorf("%s: unsigned inputs %v, want %v", r.Name, tx.UnsignedInputs, r.UnsignedInputs)
		}
	}
	const want = "p2sh_p2wpkh_witness_removed p2sh_p2wsh_witness_removed p2pkh_and_p2sh_p2wpkh_witness_removed"
	if got := strings.Join(stripped, " "); got != want {
		t.Errorf("stripped rows %q, want %q", got, want)
	}
}

// Multisig inputs with every number of signatures, in P2SH, P2WSH and
// P2SH-P2WSH, and mixed transactions with one half-signed input. A regtest node
// judged every input; the same file is the Rust primary's. An empty item that
// stands for a missing signature is not a signature.
func TestHalfSignedMultisigInputIsUnsigned(t *testing.T) {
	rows := vectorRows[signedRow](t, "testdata/signed_multisig_v1.json", "testdata/signed_multisig_v1.provenance.json")
	var names []string
	for _, r := range rows {
		names = append(names, r.Name)
		tx, err := ParseTx(unhexT(t, r.Hex))
		if err != nil {
			t.Errorf("%s: %v", r.Name, err)
			continue
		}
		if tx.TxidDisplay != r.TxID {
			t.Errorf("%s: txid %s, node says %s", r.Name, tx.TxidDisplay, r.TxID)
		}
		if !slices.Equal(tx.UnsignedInputs, r.UnsignedInputs) || tx.EveryInputSigned != (len(r.UnsignedInputs) == 0) {
			t.Errorf("%s: unsigned inputs %v, want %v", r.Name, tx.UnsignedInputs, r.UnsignedInputs)
		}
	}
	// The file holds what this test is for.
	for _, kind := range []string{"p2sh", "p2wsh", "p2sh_p2wsh"} {
		for _, row := range []string{
			"1of1_sigs1", "1of2_sigs1", "2of2_sigs1", "2of2_sigs2",
			"2of3_sigs1", "15of15_sigs14", "15of15_sigs15",
		} {
			if !slices.Contains(names, kind+"_"+row) {
				t.Errorf("no row %s_%s", kind, row)
			}
		}
	}
}

// The random comparison, kept: transactions of mixed input kinds with inputs
// left short or damaged. A regtest node judged every input, and mt encode every
// transaction when the file was made; the Rust primary reads the same file.
func TestRandomTransactionsAgreeWithBitcoinCoreAndMt(t *testing.T) {
	rows := vectorRows[signedRow](t, "testdata/signed_random_v1.json", "testdata/signed_random_v1.provenance.json")
	if len(rows) != 160 {
		t.Fatalf("%d rows, want 160", len(rows))
	}
	signed := 0
	for _, r := range rows {
		tx, err := ParseTx(unhexT(t, r.Hex))
		if err != nil {
			t.Errorf("%s: %v", r.Name, err)
			continue
		}
		if tx.TxidDisplay != r.TxID {
			t.Errorf("%s: txid %s, node says %s", r.Name, tx.TxidDisplay, r.TxID)
		}
		if !slices.Equal(tx.UnsignedInputs, r.UnsignedInputs) {
			t.Errorf("%s: unsigned inputs %v, want %v", r.Name, tx.UnsignedInputs, r.UnsignedInputs)
		}
		// What mt encode said: it refuses exactly the unsigned ones, and names
		// one of their unsigned inputs.
		switch {
		case r.MtRefused == nil && len(r.UnsignedInputs) != 0:
			t.Errorf("%s: mt took it", r.Name)
		case r.MtRefused != nil && !slices.Contains(r.UnsignedInputs, *r.MtRefused):
			t.Errorf("%s: mt names input %d", r.Name, *r.MtRefused)
		}
		if len(r.UnsignedInputs) == 0 {
			signed++
		}
	}
	if signed != 77 {
		t.Errorf("%d signed rows, want 77", signed)
	}
}

// ruleRow is a row of signed_rule_v1.json or bare_multisig_signed_v1.json.
type ruleRow struct {
	Name   string `json:"name"`
	Hex    string `json:"hex"`
	Inputs []struct {
		Kind string `json:"kind"`
		Form string `json:"form"`
		Core bool   `json:"core"`
		Says string `json:"says"`
	} `json:"inputs"`
	ScriptSigAlone string `json:"script_sig_alone"`
	Input          int    `json:"input"`
}

func says(tx Tx, input int) string {
	unknown := slices.ContainsFunc(tx.SignatureCountUnknown, func(h SignaturesHeld) bool { return h.Input == input })
	switch unsigned := slices.Contains(tx.UnsignedInputs, input); {
	case unsigned && unknown:
		return "both"
	case unsigned:
		return "unsigned"
	case unknown:
		return "unknown"
	}
	return "signed"
}

// Random transactions with inputs of every kind, finished and not, each judged
// by Bitcoin Core. "says" is the answer without the script an input spends; the
// Rust primary reads the same file.
func TestEveryKindOfInputGetsTheAnswerItShows(t *testing.T) {
	rows := vectorRows[ruleRow](t, "testdata/signed_rule_v1.json", "testdata/signed_rule_v1.provenance.json")
	if len(rows) != 500 {
		t.Fatalf("%d rows, want 500", len(rows))
	}
	// Where the answer is not Bitcoin Core's, by form.
	var missed, refused, seen []string
	for _, r := range rows {
		tx, err := ParseTx(unhexT(t, r.Hex))
		if err != nil {
			t.Errorf("%s: %v", r.Name, err)
			continue
		}
		for i, in := range r.Inputs {
			got := says(tx, i)
			if got != in.Says {
				t.Errorf("%s input %d, %s %s: %s, want %s", r.Name, i, in.Kind, in.Form, got, in.Says)
			}
			if got == "signed" && !in.Core {
				missed = append(missed, in.Form)
			}
			if got == "unsigned" && in.Core {
				refused = append(refused, in.Form)
			}
			seen = append(seen, in.Kind+" "+in.Form)
		}
	}
	forms := func(l []string) string {
		slices.Sort(l)
		return strings.Join(slices.Compact(l), " ")
	}
	if got, want := forms(missed), "no_dummy no_signature_beside_script p2wsh_item_too_many"; got != want {
		t.Errorf("called signed and not finished: %q, want %q", got, want)
	}
	if got, want := forms(refused), "bare_branch_empty_last bare_extra_empty bare_slots_last_filled"; got != want {
		t.Errorf("called unsigned and finished: %q, want %q", got, want)
	}
	// The file holds what this test is for.
	for _, row := range []string{
		"bare_multisig part_unpadded", "p2wpkh empty_signature", "p2pkh empty_signature",
		"p2pkh_uncompressed empty_signature", "p2sh_p2wpkh empty_signature", "p2wsh_timelock complete",
		"taproot_key_all signature_begins_04", "taproot_script_empty_item complete",
	} {
		if !slices.Contains(seen, row) {
			t.Errorf("no input %s", row)
		}
	}
}

// Bare inputs, and the scripts that look like one: the rows of mt encode.
func TestABareInputGetsTheAnswerMtGives(t *testing.T) {
	rows := vectorRows[ruleRow](t, "testdata/bare_multisig_signed_v1.json", "testdata/bare_multisig_signed_v1.provenance.json")
	if len(rows) != 149 {
		t.Fatalf("%d rows, want 149", len(rows))
	}
	word := map[string]string{"signed": "signed", "not_signed": "unsigned", "cannot_tell": "unknown"}
	for _, r := range rows {
		tx, err := ParseTx(unhexT(t, r.Hex))
		if err != nil {
			t.Errorf("%s: %v", r.Name, err)
			continue
		}
		for i := range tx.Inputs {
			want := "signed"
			if i == r.Input {
				want = word[r.ScriptSigAlone]
			}
			if got := says(tx, i); got != want {
				t.Errorf("%s input %d: %s, want %s", r.Name, i, got, want)
			}
		}
	}
}

// sigItem is 71 bytes with the shape of a DER signature and its hash type byte.
var sigItem = "30440220" + strings.Repeat("11", 32) + "0220" + strings.Repeat("22", 32) + "01"

func TestAnEmptyItemAmongTheLastKIsAMissingSignature(t *testing.T) {
	key := func(b string) string { return "21" + strings.Repeat(b, 33) }
	script := "52" + key("02") + key("03") + key("02") + "53ae"
	sig := "47" + sigItem
	for _, r := range []struct {
		items string
		want  []int
	}{
		{"00" + sig + "00" + sig, []int{0}},
		{"00" + sig + sig + "00", []int{0}},
		{"00" + sig + sig, nil},
		{"0000" + sig + sig, nil},
	} {
		body := r.items + "4c69" + script
		// 252 bytes is the longest script with a one-byte length.
		length := "%02x"
		if len(body)/2 > 252 {
			length = "fd%02x00"
		}
		raw := oneInput(t, fmt.Sprintf(length, len(body)/2)+body, "")
		wantUnsigned(t, r.items, raw, r.want)
	}
}

// Every push opcode counts, as mt reads them; an input with any other opcode is
// not judged.
func TestAScriptSigIsReadWithEveryPushOpcode(t *testing.T) {
	for _, op := range []string{"47", "4c47", "4d4700", "4e47000000"} {
		push := op + sigItem
		for items, want := range map[string]string{
			"00" + push:        "unknown",
			"00" + push + "00": "unsigned",
			// OP_1 and OP_1NEGATE are items with bytes in them, and no
			// signatures; OP_NOP is no push.
			"00" + push + "0051": "signed",
			"00" + push + "004f": "signed",
			"00" + push + "0061": "signed",
		} {
			tx, err := ParseTx(oneInput(t, fmt.Sprintf("%02x%s", len(items)/2, items), ""))
			if err != nil {
				t.Fatal(err)
			}
			if got := says(tx, 0); got != want {
				t.Errorf("%s: %s, want %s", items, got, want)
			}
		}
	}
}

// An empty item where the signature belongs, then only a public key. The nil
// rows are the inputs this must not touch.
func TestAnEmptyItemAndAPublicKeyAloneIsUnsigned(t *testing.T) {
	short, long := "02"+strings.Repeat("11", 32), "04"+strings.Repeat("11", 64)
	wantUnsigned(t, "witness", oneInput(t, "00", "020021"+short), []int{0})
	wantUnsigned(t, "witness, long key", oneInput(t, "00", "020041"+long), []int{0})
	wantUnsigned(t, "scriptSig", oneInput(t, "230021"+short, ""), []int{0})
	// One item alone: a taproot signature of 65 bytes may begin with 04.
	wantUnsigned(t, "one item", oneInput(t, "00", "0141"+long), nil)
	wantUnsigned(t, "timelock branch", oneInput(t, "00", "02000451b27551"), nil)
	wantUnsigned(t, "an item with bytes", oneInput(t, "00", "0300010121"+short), nil)
	wantUnsigned(t, "no key", oneInput(t, "00", "020021c0"+strings.Repeat("11", 32)), nil)
}

// oneInput is one input, one output, the given scriptSig (with its length byte)
// and, for a segwit transaction, the given witness stack (with its count).
func oneInput(t *testing.T, scriptSig, witness string) []byte {
	t.Helper()
	marker := ""
	if witness != "" {
		marker = "0001"
	}
	return unhexT(t, "02000000"+marker+"01"+strings.Repeat("11", 32)+"00000000"+scriptSig+
		"fdffffff01e803000000000000160014"+strings.Repeat("22", 20)+witness+"00000000")
}

// onlyEmptyItems is one, two and three items, every one empty: nothing in them
// can be a signature, whatever the script.
var onlyEmptyItems = []string{"0100", "020000", "03000000"}

func wantUnsigned(t *testing.T, name string, raw []byte, want []int) {
	t.Helper()
	tx, err := ParseTx(raw)
	if err != nil {
		t.Errorf("%s: %v", name, err)
		return
	}
	if !slices.Equal(tx.UnsignedInputs, want) {
		t.Errorf("%s: unsigned inputs %v, want %v", name, tx.UnsignedInputs, want)
	}
}

func TestScriptSigOfOnlyEmptyItemsIsUnsigned(t *testing.T) {
	for _, s := range onlyEmptyItems {
		wantUnsigned(t, s, oneInput(t, s, ""), []int{0})
	}
	// THE CONTROL: one item with a byte in it is left as it was.
	wantUnsigned(t, "control", oneInput(t, "020151", ""), nil)
}

func TestWitnessOfOnlyEmptyItemsIsUnsigned(t *testing.T) {
	for _, w := range onlyEmptyItems {
		wantUnsigned(t, w, oneInput(t, "00", w), []int{0})
	}
	wantUnsigned(t, "control", oneInput(t, "00", "010151"), nil)
}

// Bare multisig as the signer writes it with no key, and signed inputs with
// every item replaced by an empty one. The node refused each.
func TestVectorOfOnlyEmptyItemsIsUnsigned(t *testing.T) {
	var seen []string
	for _, r := range signedRows(t) {
		if len(r.UnsignedInputs) == 0 || strings.HasSuffix(r.Name, "_witness_removed") {
			continue
		}
		seen = append(seen, r.Name)
		wantUnsigned(t, r.Name, unhexT(t, r.Hex), r.UnsignedInputs)
	}
	const want = "bare_multisig_no_keys p2pkh_script_sig_of_empty_pushes p2wpkh_witness_of_empty_items"
	if got := strings.Join(seen, " "); got != want {
		t.Errorf("rows %q, want %q", got, want)
	}
}

// keylessMultisig is what Bitcoin Core 25 signrawtransactionwithkey returns
// ("complete": false) for a 2-of-3 with none of its keys: it writes the script
// and an empty place for each signature. Its testmempoolaccept refuses all
// three. The same rows are in the Rust primary's test (crates/me-cli/src/sysw/tx.rs).
var keylessMultisig = []struct{ name, hex string }{
	{"p2sh_multisig", "02000000016c56c71a4971f191e4df2fe1da8aafd64e61d538522249a406315bee3ac2cc1e010000006d00004c6952210320b84800ddac383c398d81511c191c71c4023587fad2cd4f3291c5edbbfa51772103bdf4c8bb63f0cb61539090c8c24c824a4a221172e0883b7e6552db3ac01fc84f2102348bb8c38be3c6f05767c5e6f88fd0a0f6235b2d74dc0fdd2072ff786d3098ca53aefdffffff0130d397000000000016001442007ee5ce162cfe3c01cfff56a260008d6b2a5600000000"},
	{"p2wsh", "020000000001016c56c71a4971f191e4df2fe1da8aafd64e61d538522249a406315bee3ac2cc1e0300000000fdffffff0130d397000000000016001442007ee5ce162cfe3c01cfff56a260008d6b2a5603000069522102558a588e4dbc1dbe46d457e3b2707d849224a39fada26acc6ecc23986593fe592103c7d8b39e3fa5a36156359228ada284710e3541820c14863ce04b7f1995bbe32621024d5145d0bd47a63a328cd1d2eb63f9a8e2c6df86beb45791a39e25d5abeb78ce53ae00000000"},
	{"p2sh_p2wsh", "020000000001016c56c71a4971f191e4df2fe1da8aafd64e61d538522249a406315bee3ac2cc1e06000000232200201db08fb6c738592b6801ac6e0609995eea6707d2c019e921a497d1e2567c3933fdffffff0130d397000000000016001442007ee5ce162cfe3c01cfff56a260008d6b2a5603000069522103d94cde6259ce76f49e736852e172e63e471a33be690ea6c509ffbb19ffe5ae252103f5b414ae18b3d838e5c7202d9d031e1af2bd3331736d0876cc2abf2269d3d10221027ee0cb50189ab566b1a801ff41064aadf900c8dddc35495684b0f76078745cd653ae00000000"},
}

func TestAMultisigScriptWithNoSignatureBesideItIsUnsigned(t *testing.T) {
	for _, r := range keylessMultisig {
		tx, err := ParseTx(unhexT(t, r.hex))
		if err != nil {
			t.Errorf("%s: %v", r.name, err)
			continue
		}
		if tx.EveryInputSigned || !slices.Equal(tx.UnsignedInputs, []int{0}) {
			t.Errorf("%s: unsigned inputs %v, want [0]", r.name, tx.UnsignedInputs)
		}
	}
	// The control: the same shape with a script that is no multisig. A timelock
	// branch is met by an empty item, so it stays as it was.
	other := strings.Replace(keylessMultisig[1].hex, "53ae00000000", "53ac00000000", 1)
	tx, err := ParseTx(unhexT(t, other))
	if err != nil {
		t.Fatal(err)
	}
	if !tx.EveryInputSigned {
		t.Errorf("a script that is no multisig: unsigned inputs %v", tx.UnsignedInputs)
	}
}
