package mt

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
}

// signedRows reads the vendored file after checking it against its pin.
func signedRows(t *testing.T) []signedRow {
	t.Helper()
	raw, err := os.ReadFile(signedVectors)
	if err != nil {
		t.Fatal(err)
	}
	pinRaw, err := os.ReadFile(signedProvenance)
	if err != nil {
		t.Fatalf("no provenance pin at %s: %v", signedProvenance, err)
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
		Vectors []signedRow `json:"vectors"`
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
	const want = "p2pkh p2sh_multisig p2wpkh p2wsh p2sh_p2wpkh p2sh_p2wsh taproot_key_path taproot_script_path"
	if got := strings.Join(taken, " "); got != want {
		t.Errorf("signed kinds %q, want %q", got, want)
	}
}

func TestNestedSegwitInputWithoutWitnessIsUnsigned(t *testing.T) {
	var stripped []string
	for _, r := range signedRows(t) {
		if len(r.UnsignedInputs) == 0 {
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
