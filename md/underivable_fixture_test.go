package md

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const underivableFixture = "gap_wsh_raw_pkh"

// The keyed card that this device decodes and has no script for, since the
// emitter has an andor arm. A raw key hash is a place without a key: no tool of
// this constellation writes one, so the card is built here from its tree, on the
// keys of gap_wsh_andor.
//
// MD_REGEN_UNDERIVABLE=1 rewrites the file after an intentional change.
func TestTheUnderivableFixtureMatchesItsGenerator(t *testing.T) {
	d, err := Reassemble(vectorChunksFor(t, "gap_wsh_andor"))
	if err != nil {
		t.Fatal(err)
	}
	pair := func(tg tag, l, r node) node {
		return node{tag: tg, body: childrenBody{children: []node{l, r}}}
	}
	d.tree = node{tag: tagWsh, body: childrenBody{children: []node{
		pair(tagOrD, node{tag: tagPkK, body: keyArgBody{index: 0}},
			pair(tagOrI, node{tag: tagPkK, body: keyArgBody{index: 1}},
				node{tag: tagRawPkH, body: hash160Body{1, 2, 3}})),
	}}}
	strs, err := split(d)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "forkbuilt", underivableFixture+".md1.txt")
	want := strings.Join(strs, "\n") + "\n"
	if os.Getenv("MD_REGEN_UNDERIVABLE") == "1" {
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Errorf("%s is not what its tree makes: %v", path, err)
	}
	if _, err := WalletTie(strs); err != ErrWalletTieNoAddress {
		t.Errorf("the wallet has a tie or another error (%v): pick another fixture", err)
	}
}
