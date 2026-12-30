package mk

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// v01CorpusJSON is mnemonic-key's crates/mk-codec/src/test_vectors/v0.1.json at
// 5fb02fbe, the cards of version 1. A new copy changes the sum with it.
//
//go:embed testdata/v0.1.json
var v01CorpusJSON []byte

const v01CorpusSHA256 = "1e6f0f6a8c6ee8aa326211915eaca8dac3086a60134919cb2a846a6699e1fa87"

type v01Vector struct {
	Name     string  `json:"name"`
	Error    *string `json:"expected_error"`
	Expected struct {
		Bytecode string   `json:"canonical_bytecode_hex"`
		Strings  []string `json:"strings"`
	} `json:"expected"`
	Input struct {
		ChunkSetID  uint32   `json:"chunk_set_id"`
		Network     string   `json:"network"`
		Fingerprint string   `json:"origin_fingerprint"`
		Path        string   `json:"origin_path"`
		ShortPath   bool     `json:"short_path"`
		WalletTies  []string `json:"wallet_ties"`
		Xpub        string   `json:"xpub"`
		Strings     []string `json:"strings"`
	} `json:"input"`
}

func loadV01(t *testing.T) []v01Vector {
	t.Helper()
	if got := fmt.Sprintf("%x", sha256.Sum256(v01CorpusJSON)); got != v01CorpusSHA256 {
		t.Fatalf("testdata/v0.1.json has the sum %s, want %s", got, v01CorpusSHA256)
	}
	var c struct {
		Vectors []v01Vector `json:"vectors"`
	}
	if err := json.Unmarshal(v01CorpusJSON, &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Vectors) != 65 {
		t.Fatalf("%d vectors, want 65", len(c.Vectors))
	}
	return c.Vectors
}

func ties(t *testing.T, hexes ...string) [][4]byte {
	t.Helper()
	var out [][4]byte
	for _, h := range hexes {
		b, err := hex.DecodeString(h)
		if err != nil || len(b) != 4 {
			t.Fatalf("tie %q", h)
		}
		out = append(out, [4]byte(b))
	}
	return out
}

// Every card of mk-codec's corpus: read, written again byte for byte, and every
// refused one refused. Where the refusal is a sentence of the format, it is the
// same sentence.
func TestMkCodecCorpus(t *testing.T) {
	read, refused := 0, 0
	for _, v := range loadV01(t) {
		if v.Error != nil {
			refused++
			_, err := Decode(v.Input.Strings)
			if err == nil {
				t.Errorf("%s: read; want %q", v.Name, *v.Error)
			} else if strings.HasPrefix(*v.Error, "mk1") && err.Error() != *v.Error {
				t.Errorf("%s: %q, want %q", v.Name, err, *v.Error)
			}
			continue
		}
		read++
		card, err := Decode(v.Expected.Strings)
		if err != nil {
			t.Errorf("%s: %v", v.Name, err)
			continue
		}
		want := ties(t, v.Input.WalletTies...)
		if card.Xpub != v.Input.Xpub || card.Fingerprint != v.Input.Fingerprint || !slices.Equal(card.WalletTies, want) ||
			card.Path != strings.TrimSuffix(strings.ReplaceAll(v.Input.Path, "'", "h"), "/") || card.Network != v.Input.Network ||
			card.ShortPath != v.Input.ShortPath {
			t.Errorf("%s: read %+v", v.Name, card)
		}
		code, err := encodeBytecode(card)
		if err != nil || hex.EncodeToString(code) != v.Expected.Bytecode {
			t.Errorf("%s: written %x, %v", v.Name, code, err)
		}
		if strs, err := Encode(card); err == nil && top20(code) == v.Input.ChunkSetID && !slices.Equal(strs, v.Expected.Strings) {
			t.Errorf("%s: strings %q", v.Name, strs)
		}
	}
	if read != 27 || refused != 38 {
		t.Errorf("%d read and %d refused, want 27 and 38", read, refused)
	}
}

// The cards of the spec's section 3.5, and F3, F4: the bit alone says tied, and
// the writer sorts and drops a repeated tie.
func TestCardExampleTiedAndUntied(t *testing.T) {
	tied := []string{
		"mk1ppwh20pqpcqhevn7haeutks2z5zrtp70htq5swgaf7ltmkt8uxhhznqfjlfclnm8pdwwn5cpcpzqh0xrk63qadmjrsp4v3raepqeznq5p8ty",
		"mk1ppwh20pp36slxcz3j9hdrd5scw0p9288qcpm9q9axr8972ql9yv225mr4f6af738rhal2ncejetd2",
	}
	untied := []string{
		"mk1ppuvmvpqp3eutks2z5zrtp70htq5swgaf7ltmkt8uxhhznqfjlfclnm8pdwwn5cpcpzqh0xrk63qadmjrsp4dr4p7ds9zahurplhexyuxhvp",
		"mk1ppuvmvppj9hdrd5scw0p9288qcpm9q9axr8972ql9yv225mr4t3ndjh7fw7g5uljvvc08",
	}
	card, err := Decode(tied)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(card.WalletTies, ties(t, "7cb27ebf")) || card.Fingerprint != "73c5da0a" {
		t.Errorf("tied card read as %+v", card)
	}
	if got, err := Encode(card); err != nil || !slices.Equal(got, tied) {
		t.Errorf("tied card written as %q, %v", got, err)
	}
	card.WalletTies = nil
	if got, err := Encode(card); err != nil || !slices.Equal(got, untied) {
		t.Errorf("untied card written as %q, %v", got, err)
	}
	if card, err := Decode(untied); err != nil || len(card.WalletTies) != 0 {
		t.Errorf("untied card read as %+v, %v", card, err)
	}
	given := ties(t, "7cb27ebf", "4bb3aabd", "7cb27ebf")
	card.WalletTies = slices.Clone(given)
	code, err := encodeBytecode(card)
	if err != nil || hex.EncodeToString(code[:10]) != "0e024bb3aabd7cb27ebf" {
		t.Errorf("content begins %x, %v", code, err)
	}
	if !slices.Equal(card.WalletTies, given) {
		t.Error("the writer changed the caller's ties")
	}
	card.WalletTies = nil
	for i := range 256 {
		card.WalletTies = append(card.WalletTies, [4]byte{1, 2, 3, byte(i)})
	}
	if _, err := Encode(card); err == nil || err.Error() != "mk1: a card can name at most 255 wallets, not 256" {
		t.Errorf("256 ties: %v", err)
	}
	if _, err := Encode(Card{Xpub: card.Xpub, Path: card.Path, WalletTies: card.WalletTies[:255]}); err != nil {
		t.Errorf("255 ties: %v", err)
	}
}
