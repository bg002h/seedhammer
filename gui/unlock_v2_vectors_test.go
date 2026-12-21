package gui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"seedhammer.com/seal"
)

// SH-4's second decoder of seal/testdata/seal_v2_vectors.json (SH-3 vendored
// it, byte-identical to mnemonic-engrave's). Like sealVectors above it pins the
// file's shape: the 21 names in order and blob_sha256 against blob_hex.

type v2TestVector struct {
	Name          string   `json:"name"`
	Passphrase    string   `json:"passphrase"`
	Password      string   `json:"password"`
	PwForm        int      `json:"pw_form"`
	Iterations    uint32   `json:"iterations"`
	SaltHex       string   `json:"salt_hex"`
	IVHex         string   `json:"iv_hex"`
	Public        []string `json:"public"`
	Secret        []string `json:"secret"`
	Titles        []string `json:"titles"`
	BlobHex       string   `json:"blob_hex"`
	BlobSHA256    string   `json:"blob_sha256"`
	PubhashSealed *string  `json:"pubhash_sealed"`
}

var v2VectorNames = []string{
	"V2-A", "V2-B", "V2-C", "V2-D",
	"N-count", "N-letter", "N-hot-letter", "N-magic", "N-two", "N-not-last",
	"N-title-set", "N-no-final-lf", "N-empty", "N-public-titles", "N-floor-599999",
	"N-share", "N-not-hex", "N-mnemonic", "N-v1-text", "N-device-letter", "N-id",
}

func v2Vectors(t *testing.T) []v2TestVector {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "seal", "testdata", "seal_v2_vectors.json"))
	if err != nil {
		t.Fatalf("read seal v2 vectors: %v", err)
	}
	var f struct {
		Vectors []v2TestVector `json:"vectors"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("parse seal v2 vectors: %v", err)
	}
	if len(f.Vectors) != len(v2VectorNames) {
		t.Fatalf("seal_v2_vectors.json has %d vectors, want %d", len(f.Vectors), len(v2VectorNames))
	}
	for i, want := range v2VectorNames {
		if f.Vectors[i].Name != want {
			t.Fatalf("v2 vector %d is %q, want %q", i, f.Vectors[i].Name, want)
		}
		b, err := hex.DecodeString(f.Vectors[i].BlobHex)
		if err != nil {
			t.Fatalf("v2 vector %s: blob_hex: %v", want, err)
		}
		sum := sha256.Sum256(b)
		if hex.EncodeToString(sum[:]) != f.Vectors[i].BlobSHA256 {
			t.Fatalf("v2 vector %s: blob_hex does not hash to blob_sha256", want)
		}
	}
	return f.Vectors
}

func v2Vector(t *testing.T, name string) v2TestVector {
	t.Helper()
	for _, v := range v2Vectors(t) {
		if v.Name == name {
			return v
		}
	}
	t.Fatalf("no v2 vector %q", name)
	return v2TestVector{}
}

func (v v2TestVector) blob(t *testing.T) []byte {
	t.Helper()
	return mustHexBytes(t, v.BlobHex)
}

// seedSecrets is the vector's encrypted section without its titles record.
func (v v2TestVector) seedSecrets() []string {
	if v.Titles != nil {
		return v.Secret[:len(v.Secret)-1]
	}
	return v.Secret
}

// sealOptsFor are the options that make sealBlobWith reproduce the vector.
func (v v2TestVector) sealOptsFor() []sealOpt {
	opts := []sealOpt{sealV2(byte(v.PwForm))}
	if v.Titles != nil {
		opts = append(opts, sealTitles(v.Titles...))
	}
	return opts
}

// unlockedV2 runs the real pipeline over a v2 blob headlessly (Inspect, the real
// 600,000-iteration KDF measured at 73 ms on the host, UnlockWithKey) and
// returns the payload in the state unlockSecretSession is called in. No fake
// key: plan section 7.
func unlockedV2(t *testing.T, blob []byte, password string) *seal.Payload {
	t.Helper()
	var o seal.Opener
	p, err := o.Inspect(blob)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	key := seal.DeriveKey(seal.NormalisePassphrase(password), p.Header.Salt[:], int(p.Header.Iterations))
	defer clear(key)
	if err := o.UnlockWithKey(blob, p, key); err != nil {
		t.Fatalf("UnlockWithKey: %v", err)
	}
	return p
}
