package mk

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"testing"
)

// csidCorpusJSON is a byte-for-byte VENDORED copy of the mnemonic-key
// extension corpus, embedded from mk/testdata/csid_ext_v0.1.json. The
// source of truth is the committed, shipped Rust artifact:
//
//	mnemonic-key/crates/mk-codec/src/test_vectors/csid_ext_v0.1.json
//
// (family_token "mk-codec 0.6", schema 1). This replaces the prior
// hand-transcribed literal table (go-mk-vector-corpus-ingestion followup,
// the F-425 "vendored seam" pattern): the test now reads the ACTUAL Rust
// corpus bytes instead of a manual copy that could silently drift if the
// Rust corpus changed underneath it.
//
// Re-vendoring (copying a newer csid_ext_v0.1.json over this file) is a
// DELIBERATE act: it MUST be paired with updating csidCorpusSHA256 below
// in the same change, or csidVendoredCorpusSHA256 test fails and flags the
// drift instead of silently picking up new content.
//
//go:embed testdata/csid_ext_v0.1.json
var csidCorpusJSON []byte

// csidCorpusSHA256 pins the vendored copy's SHA-256 (computed via
// `sha256sum mk/testdata/csid_ext_v0.1.json`). Any edit to the vendored
// file -- accidental or otherwise -- that isn't paired with updating this
// constant fails csidVendoredCorpusSHA256 below.
const csidCorpusSHA256 = "a9958903b765abedb0d523be3c1bfb615ffea7bbe1b494475a2c6abb2a3a8568"

// csidCorpusRow mirrors the fields of the Rust corpus's row schema that
// this test needs. Other fields present in the JSON (declared_csid,
// description, warning_text) are intentionally omitted -- Go's
// json.Unmarshal ignores unknown fields, so the struct only needs to
// name what it reads.
//
// Strings was added for the device-csid-warning cycle's Contract 1: the
// per-row chunk strings, needed to drive Decode(strings) -> DerivedChunkSetID,
// the HOST-SHAPE operand (top20 of the re-encoded, ALREADY-DECODED card),
// as opposed to top20 of the corpus's own canonical_bytecode_hex directly.
type csidCorpusRow struct {
	Name                  string   `json:"name"`
	CanonicalBytecodeHex  string   `json:"canonical_bytecode_hex"`
	DerivedCSID           string   `json:"derived_csid"` // 5 lowercase hex digits, zero-padded ({:05x})
	ExpectMismatchWarning bool     `json:"expect_mismatch_warning"`
	Strings               []string `json:"strings"`
}

// csidCorpus mirrors the top-level shape of the corpus JSON.
type csidCorpus struct {
	FamilyToken string          `json:"family_token"`
	Rows        []csidCorpusRow `json:"rows"`
	Schema      int             `json:"schema"`
}

// csidExtCleanRowCount is the corpus's own clean-row count (measured via
// `jq '[.rows[] | select(.expect_mismatch_warning == false)] | length'` on
// the vendored copy: 52 of 53 rows). Asserting the parsed row count
// against this constant, rather than just iterating whatever the corpus
// contains, makes a silently-dropped row (or an unexpectedly grown/shrunk
// corpus) fail the test instead of passing with different coverage.
const csidExtCleanRowCount = 52

// TestVendoredCorpusSHA256 is the SHA gate: it asserts the embedded bytes
// of mk/testdata/csid_ext_v0.1.json match the pinned csidCorpusSHA256, so
// an accidental or silent edit to the vendored copy fails loudly instead
// of quietly changing what TestChunkSetIDDerivationParity asserts.
func TestVendoredCorpusSHA256(t *testing.T) {
	got := fmt.Sprintf("%x", sha256.Sum256(csidCorpusJSON))
	if got != csidCorpusSHA256 {
		t.Fatalf("sha256(testdata/csid_ext_v0.1.json) = %s, want %s (pinned) -- the vendored copy changed; if this is a deliberate re-vendor from mnemonic-key/crates/mk-codec/src/test_vectors/csid_ext_v0.1.json, update csidCorpusSHA256 to match", got, csidCorpusSHA256)
	}
}

// TestDerivedChunkSetIDKeepsTheForm: one key, its path written out and in the
// short form, is two contents with two ids. The id that a card computes to is
// the one stamped on the strings it was read from, in both forms.
func TestDerivedChunkSetIDKeepsTheForm(t *testing.T) {
	long := []string{
		"mk1ppsdv9zqpcqhevn7haeutks2lcztpqyqsqygrqyqsqygpqyqsqyg8qyqsqyqgdv8e7avzjpe5atps4cfpcj6s2kca4q7g3p5gcrlyd58fxuw",
		"mk1ppsdv9zplesunlrnjptll5nqh65de99r8uezm0qrnv8x7mq3tu7rcgtc58kcfymtdkgfdkfztzyakqdlvrkhdmcg3gccxxwjx4y6jnqnjy3k",
		"mk1ppsdv9zztp0pcf66ts4cllgxt9",
	}
	short := []string{
		"mk1ppaxgypqpcqhevn7haeutks2rqzrtp70htq5swd82cv9wzgwyk5z4k8dg8j0ucwfl3eeq4ll6fsta2xujj3n7v3dhspekjm8q0vcqtpzjzyt",
		"mk1ppaxgypppehkcy2l8s7zz79pakzfx6mdjztdjgjc38dsr0mqa4mw7zy2x85eqnut84rlx9jkwczqc",
	}
	for _, c := range []struct {
		name    string
		strings []string
		want    string
	}{
		{"long E1", long, "83585"},
		{"short E1", short, "e9904"},
	} {
		card, err := Decode(c.strings)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		got, err := DerivedChunkSetID(card)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		hdr, err := ParseHeader(c.strings[0])
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if fmt.Sprintf("%05x", got) != c.want || fmt.Sprintf("%05x", hdr.ChunkSetID) != c.want {
			t.Errorf("%s: derived %05x, stamped %05x, want %s", c.name, got, hdr.ChunkSetID, c.want)
		}
	}
}

// TestChunkSetIDDerivationParity is the R4 cross-language tripwire: it
// guarantees seedhammer.com/mk's top20(bytecode) reproduces the SAME
// chunk_set_id the Rust mk-codec corpus pins, so the two implementations
// can never drift apart silently (the F-212 lesson -- Go and Rust once
// computed different WalletPolicyIds while every fork test stayed green).
//
// Do NOT "fix" a mismatch here by changing top20 in encode.go -- Rust
// leads; a genuine mismatch is a cross-language drift finding to report,
// not a Go-side bug to patch.
func TestChunkSetIDDerivationParity(t *testing.T) {
	var corpus csidCorpus
	if err := json.Unmarshal(csidCorpusJSON, &corpus); err != nil {
		t.Fatalf("json.Unmarshal(embedded corpus): %v", err)
	}

	var cleanRows []csidCorpusRow
	for _, row := range corpus.Rows {
		if !row.ExpectMismatchWarning {
			cleanRows = append(cleanRows, row)
		}
	}
	if len(cleanRows) != csidExtCleanRowCount {
		t.Fatalf("corpus has %d clean rows, want %d -- a row was dropped or the corpus grew", len(cleanRows), csidExtCleanRowCount)
	}

	sawLeadingZero := false
	for _, row := range cleanRows {
		row := row
		t.Run(row.Name, func(t *testing.T) {
			bytecode, err := hex.DecodeString(row.CanonicalBytecodeHex)
			if err != nil {
				t.Fatalf("hex.DecodeString(canonical_bytecode_hex): %v", err)
			}
			got := fmt.Sprintf("%05x", top20(bytecode))
			if got != row.DerivedCSID {
				t.Fatalf("top20(bytecode) = %s, want %s (corpus derived_csid)", got, row.DerivedCSID)
			}
			// device-csid-warning Contract 1: DerivedChunkSetID(Decode(strings))
			// reproduces the corpus's derived_csid too -- the HOST-SHAPE operand
			// (a comparison DERIVED CHUNK CARD's re-encode), not merely top20 of
			// the corpus's own already-canonical bytecode above. This is the exact
			// call the device's csid-mismatch warning makes.
			if len(row.Strings) == 0 {
				t.Fatalf("corpus row %s carries no strings -- Contract 1's parity extension has nothing to decode", row.Name)
			}
			card, err := Decode(row.Strings)
			if err != nil {
				t.Fatalf("Decode(row.Strings): %v", err)
			}
			derivedFromCard, err := DerivedChunkSetID(card)
			if err != nil {
				t.Fatalf("DerivedChunkSetID(decoded card): %v", err)
			}
			gotFromCard := fmt.Sprintf("%05x", derivedFromCard)
			if gotFromCard != row.DerivedCSID {
				t.Fatalf("DerivedChunkSetID(Decode(strings)) = %s, want %s (corpus derived_csid)",
					gotFromCard, row.DerivedCSID)
			}
		})
		if len(row.DerivedCSID) == 5 && row.DerivedCSID[0] == '0' {
			// derived id < 0x10000: exercises the {:05x} leading-zero
			// rendering path (r4 L1-I2), not just the raw value.
			sawLeadingZero = true
		}
	}
	if !sawLeadingZero {
		t.Fatalf("no clean row in the corpus has a derived_csid < 0x10000 -- the leading-zero rendering path ({:05x}) is no longer exercised")
	}
}
