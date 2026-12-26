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

// The rows are the Rust primary's (crates/me-cli/tests/vectors), vendored byte for
// byte. Bitcoin Core judged every input; "says" is the answer without the script an
// input spends.
const (
	sharedVectors    = "testdata/signed_shared_v1.json"
	sharedProvenance = "testdata/signed_shared_v1.provenance.json"
)

type sharedRow struct {
	From   string `json:"from"`
	Name   string `json:"name"`
	TxID   string `json:"txid"`
	Hex    string `json:"hex"`
	Inputs []struct {
		Kind string `json:"kind"`
		Form string `json:"form"`
		Core bool   `json:"core"`
		Says string `json:"says"`
	} `json:"inputs"`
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

func TestEverySharedRowGetsTheAnswerItShows(t *testing.T) {
	count := map[string]int{}
	// Where the answer is not Bitcoin Core's, by form.
	var missed, refused, seen []string
	stricter := 0
	for _, r := range vectorRows[sharedRow](t, sharedVectors, sharedProvenance) {
		count[r.From]++
		tx, err := ParseTx(unhexT(t, r.Hex))
		if err != nil {
			t.Errorf("%s: %v", r.Name, err)
			continue
		}
		if r.TxID != "" && tx.TxidDisplay != r.TxID {
			t.Errorf("%s: txid %s, node says %s", r.Name, tx.TxidDisplay, r.TxID)
		}
		if tx.EveryInputSigned != (len(tx.UnsignedInputs) == 0) {
			t.Errorf("%s: EveryInputSigned %t, unsigned inputs %v", r.Name, tx.EveryInputSigned, tx.UnsignedInputs)
		}
		for i, in := range r.Inputs {
			got := says(tx, i)
			// `me` and `mt` do not run the script yet, so the file calls two forms
			// signed that a script refuses: a multisig without its empty first item,
			// and a witness with an item over. Core refuses both.
			if got == "unsigned" && in.Says == "signed" && !in.Core &&
				(in.Form == "no_dummy" || in.Form == "p2wsh_item_too_many") {
				stricter++
			} else if got != in.Says {
				t.Errorf("%s input %d, %s %s: %s, want %s", r.Name, i, in.Kind, in.Form, got, in.Says)
			}
			form := r.From + " " + in.Form
			if r.From == "bare" {
				form = r.From
			}
			if got == "signed" && !in.Core {
				missed = append(missed, form)
			}
			if got == "unsigned" && in.Core {
				refused = append(refused, form)
			}
			seen = append(seen, r.From+" "+in.Kind+" "+in.Form)
		}
	}
	const want = "map[bare:149 core:200 keyless:3 kinds:15 lone_script:9 mix:160 multisig:46 rule:500]"
	if got := fmt.Sprint(count); got != want {
		t.Errorf("rows %s, want %s", got, want)
	}
	// No row that Core signed is among them.
	forms := func(l []string) string {
		slices.Sort(l)
		return strings.Join(slices.Compact(l), ", ")
	}
	if stricter != 36 {
		t.Errorf("%d inputs judged by their script alone, want 36", stricter)
	}
	// In a bare script nothing shows that the empty item is missing.
	if got, want := forms(missed), "rule no_dummy"; got != want {
		t.Errorf("called signed and not finished: %q, want %q", got, want)
	}
	if got, want := forms(refused), "bare, rule bare_branch_empty_last, rule bare_extra_empty, "+
		"rule bare_slots_last_filled, rule no_signature_needed"; got != want {
		t.Errorf("called unsigned and finished: %q, want %q", got, want)
	}
	// The file holds what this test is for.
	for _, row := range []string{
		"rule bare_multisig part_unpadded", "rule p2wpkh empty_signature",
		"rule p2pkh_uncompressed empty_signature", "rule p2wsh_timelock no_signature_needed",
		"rule p2sh_if_key no_signature_beside_script", "rule taproot_key_all signature_begins_04",
		"rule taproot_script_empty_item complete", "multisig p2sh_15of15 14", "multisig p2wsh_2of3 1",
		"core p2wsh_older all_keys_sequence_not_set", "core p2sh_p2wsh_decaying some_keys",
		"core p2wsh_hash_older all_keys", "core p2wsh_key_hash_older all_keys", "core p2sh_pkh no_key",
		"core taproot_multi_a some_keys",
	} {
		if !slices.Contains(seen, row) {
			t.Errorf("no input %s", row)
		}
	}
}

// oneItem is a witness of one item.
func oneItem(item string) string { return fmt.Sprintf("01%02x%s", len(item)/2, item) }

// One item alone is a taproot signature or a script. The scripts are as long as one,
// and an item with a hash type that BIP-341 does not have is no signature.
func TestAScriptWithNothingBesideItIsUnsigned(t *testing.T) {
	key, hash := "21"+strings.Repeat("02", 33), strings.Repeat("33", 20)
	for _, script := range []string{
		// or_d(pk(A),and_v(v:pkh(B),older(10)))
		key + "ac736476a914" + hash + "88ad5ab268",
		// and_v(and_v(v:pk(A),v:hash160(H)),older(10)), and the hash first
		key + "ad82012088a914" + hash + "885ab2",
		"82012088a914" + hash + "88" + key + "ad5ab2",
		// and_v(v:multi(1,A),hash160(H))
		"51" + key + "51af82012088a914" + hash + "87",
		// or_i(pkh(A),pkh(B)) and older(10), filled up to 65 bytes
		"6376a914" + hash + "88ac6776a914" + hash + "88ac68695ab2695161616161616161",
	} {
		if n := len(script) / 2; n != 64 && n != 65 {
			t.Fatalf("%d bytes", n)
		}
		wantUnsigned(t, script, oneInput(t, "00", oneItem(script)), []int{0})
	}
	// THE CONTROLS: BIP-340 test vector 1, bare and with each hash type, and a P2PK
	// scriptSig (block 170).
	schnorr := "6896bd60eeae296db48a229ff71dfe071bde413e6d43f917dc8dcf8c78de33418906d11ac976abccb20b091292bff4ea897efcb639ea871cfa95f6de339e4b0a"
	for _, end := range []string{"", "01", "02", "03", "81", "82", "83"} {
		wantUnsigned(t, "hash type "+end, oneInput(t, "00", oneItem(schnorr+end)), nil)
	}
	// 64 bytes that open like a script and push what no script of a wallet does: 28
	// bytes, 20 without a hash opcode, 20 after one and no comparison.
	for _, sig := range []string{
		key + "ac1c" + strings.Repeat("44", 28),
		key + "ac14" + strings.Repeat("44", 19) + "87" + strings.Repeat("51", 8),
		key + "aca914" + hash + strings.Repeat("51", 7),
	} {
		if len(sig) != 128 {
			t.Fatalf("%d", len(sig))
		}
		wantUnsigned(t, sig, oneInput(t, "00", oneItem(sig)), nil)
	}
	for _, end := range []string{"00", "04", "80", "84"} {
		wantUnsigned(t, "hash type "+end, oneInput(t, "00", oneItem(schnorr+end)), []int{0})
	}
	wantUnsigned(t, "P2PK", oneInput(t, "4847304402204e45e16932b8af514961a1d3a1a25fdf3f4f7732e9d624c6c61548ab5fb8cd410220181522ec8eca07de4860a4acdd12909d831cc56cbbac4622082221a8768d1d0901", ""), nil)
}

// Where a signature can stand in a witness: before the leaf script and the control
// block (taproot), before the script or the public key (version 0). An annex is
// passed over, and nothing at the end counts, whatever its length.
func TestASignatureCountsOnlyWhereOneCanStand(t *testing.T) {
	ones := func(first string, n int, last string) string { return first + strings.Repeat("11", n) + last }
	schnorr, control := strings.Repeat("07", 64), ones("c1", 32, "")
	// As long as a signature: a control block with one step, with a hash type.
	long, wideLeaf, wideAnnex := ones("c0", 63, "01"), strings.Repeat("08", 64), ones("50", 63, "")
	nested := "23220020" + strings.Repeat("33", 32)
	// pk(K) in a leaf and in version 0, and the leaf after a DROP.
	leaf, v0 := "20"+strings.Repeat("44", 32)+"ac", "2102"+strings.Repeat("44", 32)+"ac"
	for _, r := range []struct {
		scriptSig string
		signed    bool
		items     []string
	}{
		{"00", true, []string{schnorr, leaf, control}},
		{"00", true, []string{schnorr, leaf, long}},
		{"00", true, []string{schnorr, leaf, control, "50aa"}},
		{"00", true, []string{schnorr, "", "75" + leaf, control}},
		{"00", true, []string{schnorr, "50aa"}},
		{"00", false, []string{"aa", leaf, control}},
		{"00", false, []string{"aa", leaf, long}},
		{"00", false, []string{"aa", wideLeaf, control}},
		{"00", false, []string{"aa", wideLeaf, long, wideAnnex}},
		// A DER signature is none in taproot, a Schnorr one none in version 0.
		{"00", false, []string{sigItem, leaf, control}},
		{"00", false, []string{schnorr, v0}},
		{"00", true, []string{sigItem, v0}},
		{"00", false, []string{"", sigItem}},
		// Leaf versions that no version 0 item begins with: their rules are not known
		// here, so nothing vouches for them. And one that is none.
		{"00", false, []string{schnorr, leaf, ones("c4", 32, "")}},
		{"00", false, []string{schnorr, leaf, ones("66", 32, "")}},
		{"00", false, []string{schnorr, leaf, ones("52", 32, "")}},
		{"00", false, []string{schnorr, ones("c4", 32, "")}},
		{"00", false, []string{schnorr, leaf, "c1"}},
		{"00", false, []string{schnorr, leaf, "c0"}},
		{"00", true, []string{schnorr, leaf, ones("c0", 4128, "")}},
		{"00", false, []string{schnorr, leaf, ones("c0", 4160, "")}},
		// With a scriptSig the witness is of version 0.
		{nested, false, []string{schnorr}},
		{nested, false, []string{schnorr, leaf, control}},
		{nested, true, []string{sigItem, v0}},
	} {
		witness := fmt.Sprintf("%02x", len(r.items))
		for _, item := range r.items {
			if n := len(item) / 2; n < 0xfd {
				witness += fmt.Sprintf("%02x", n)
			} else {
				witness += fmt.Sprintf("fd%02x%02x", n%256, n/256)
			}
			witness += item
		}
		tx, err := ParseTx(oneInput(t, r.scriptSig, witness))
		if err != nil {
			t.Fatal(err)
		}
		if tx.EveryInputSigned != r.signed {
			t.Errorf("signed %t, want %t: scriptSig %s, %.100s", tx.EveryInputSigned, r.signed, r.scriptSig, witness)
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
		// OP_1 and OP_1NEGATE are one item each, so one is missing.
		{"000051", []int{0}},
		{"00004f", []int{0}},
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
// judged by its signature alone.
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

// An empty item where the signature belongs, then only a public key. The nil rows
// are the inputs this must not touch.
func TestAnEmptyItemAndAPublicKeyAloneIsUnsigned(t *testing.T) {
	short, long := "02"+strings.Repeat("11", 32), "04"+strings.Repeat("11", 64)
	wantUnsigned(t, "witness", oneInput(t, "00", "020021"+short), []int{0})
	wantUnsigned(t, "witness, long key", oneInput(t, "00", "020041"+long), []int{0})
	wantUnsigned(t, "scriptSig", oneInput(t, "230021"+short, ""), []int{0})
	// One item alone: a taproot signature of 65 bytes may begin with 04.
	wantUnsigned(t, "one item", oneInput(t, "00", "014104"+strings.Repeat("11", 63)+"01"), nil)
	// A signature in that place.
	wantUnsigned(t, "a signature", oneInput(t, "00", "0247"+sigItem+"21"+short), nil)
	// A script with a timelock branch asks for none, and holds none.
	wantUnsigned(t, "timelock branch", oneInput(t, "00", "02000451b27551"), []int{0})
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
	// Bytes that are no signature.
	for _, s := range []string{"020151", "0401510151", "0161"} {
		wantUnsigned(t, s, oneInput(t, s, ""), []int{0})
	}
}

func TestWitnessOfOnlyEmptyItemsIsUnsigned(t *testing.T) {
	for _, w := range onlyEmptyItems {
		wantUnsigned(t, w, oneInput(t, "00", w), []int{0})
	}
	wantUnsigned(t, "no signature", oneInput(t, "00", "0201510151"), []int{0})
}
