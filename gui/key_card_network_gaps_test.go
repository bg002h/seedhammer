package gui

import (
	"testing"

	"seedhammer.com/bip32"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

func TestHasMainnetCoinType(t *testing.T) {
	for path, want := range map[string]bool{
		"m/44'/0'/0'": true, "m/48'/0'/0'/2'": true, "m/49'/0'/0'": true,
		"m/84'/0'/0'": true, "m/86'/0'/0'": true, "m/87'/0'/0'": true,
		"m/270028'/0'/0'": true, "m/270028'/1'/0'": false,
		"m/48'/1'/0'/2'": false, "m/48'/2'/0'/2'": false, "m/48'/0/0'/2'": false,
		"m/45'/0'": false, "m/48'": false, "m": false,
	} {
		p, err := bip32.ParsePath(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := hasMainnetCoinType(p); got != want {
			t.Errorf("%s: %v, want %v", path, got, want)
		}
	}
}

// The refused card is the second supplied one.
func TestKeyCardNetworkAtBuildSecondCard(t *testing.T) {
	p := buildPolicyParams{Script: md.MultisigWsh, N: 2, K: 2, SelfSlots: []int{0}, SelfFromCard: true}
	_, _, _, err := assembleBuildPolicy(p, nil, []mk.Card{
		netCard(t, originsUser, "m/48'/0'/0'/2'", "mainnet"),
		netCard(t, originsLegal, "m/48'/1'/0'/2'", "testnet"),
	})
	assertBuildNetworkRefusal(t, err, p, buildCosignerOrigins(p, []int{0, 1}),
		"The key card for slot @1 (payload card 2)"+testNetworkRefusal)
}
