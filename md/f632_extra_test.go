package md

import (
	"encoding/hex"
	"testing"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
)

// F-632: every private-key header must be refused, not only mainnet xprv.
func TestF632ParseExtendedKeyRefusesEveryPrivateHeader(t *testing.T) {
	seed, _ := hex.DecodeString("000102030405060708090a0b0c0d0e0f")
	for name, params := range map[string]*chaincfg.Params{
		"mainnet xprv": &chaincfg.MainNetParams,
		"testnet tprv": &chaincfg.TestNet3Params,
		"signet tprv":  &chaincfg.SigNetParams,
	} {
		master, err := hdkeychain.NewMaster(seed, params)
		if err != nil {
			t.Fatal(name, err)
		}
		if _, err := parseExtendedKey(master.String()); err == nil {
			t.Errorf("%s: parseExtendedKey accepted a private key", name)
		}
	}
}
