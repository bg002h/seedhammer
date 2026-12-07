package md

import (
	"encoding/hex"
	"testing"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
)

// F-632: the F-630 gate reads only public material, so an extended key that
// carries a private key is refused by the parser every gate clause goes through.
// BIP-32 test vector 1's master (a published test seed, never a real one).
func TestF632ParseExtendedKeyRefusesAPrivateKey(t *testing.T) {
	seed, _ := hex.DecodeString("000102030405060708090a0b0c0d0e0f")
	master, err := hdkeychain.NewMaster(seed, &chaincfg.MainNetParams)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseExtendedKey(master.String()); err == nil {
		t.Errorf("parseExtendedKey accepted an xprv; the gate must read public keys only")
	}
	pub, err := master.Neuter()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseExtendedKey(pub.String()); err != nil {
		t.Errorf("parseExtendedKey refused the matching xpub: %v", err)
	}
}
