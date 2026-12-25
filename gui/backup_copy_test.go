package gui

import (
	"seedhammer.com/bip39"
	"strings"
	"testing"
)

func TestPassphraseFactsDoNotGroupOnFingerprint(t *testing.T) {
	a, b := bip39.New(make([]byte, 16)), bip39.New(make([]byte, 32))
	r := seedRegistry{seeds: []registeredSeed{
		{Label: "A", Mnemonic: a, MasterFP: 1}, {Label: "B", Mnemonic: b, MasterFP: 1},
		{Label: "C", Mnemonic: a, MasterFP: 1, Passphrase: "test"}, {Label: "D", Mnemonic: a, MasterFP: 1},
	}}
	if got := len(r.passphraseFacts()); got != 3 {
		t.Fatalf("groups %d, want 3", got)
	}
}
func TestCutPassphraseStillNeeded(t *testing.T) {
	for _, cut := range []bool{false, true} {
		if !strings.Contains(strings.Join(buildPassphraseInventoryLines(oneSeedPassphraseFact(true), cut), " "), "Without it, these plates do not reach the money.") {
			t.Errorf("missing warning cut=%v", cut)
		}
	}
}
