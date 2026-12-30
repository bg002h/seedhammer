package gui

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"seedhammer.com/address"
	"seedhammer.com/md"
)

// TestKeyedCardsReadAsCoreDerivesThem reads stored keyed md1 cards, one wallet
// per form, with the parent fingerprint of each key known, not known (00000000)
// or another value.
//
// testdata/keyed_wallets.json is a sample of a random comparison of 360 wallets
// (keys from published BIP-39 test words, signet): each card there was the same
// bytes from this code and from md, the xpubs are the signers' own, and the
// addresses are the ones Bitcoin Core 31.1 derived from md's descriptor.
func TestKeyedCardsReadAsCoreDerivesThem(t *testing.T) {
	data, err := os.ReadFile("testdata/keyed_wallets.json")
	if err != nil {
		t.Fatal(err)
	}
	var wallets []struct {
		Form         string   `json:"form"`
		Card         []string `json:"card"`
		Xpubs        []string `json:"xpubs"`
		Fingerprints []string `json:"fingerprints"`
		Receive      []string `json:"receive"`
		Change       []string `json:"change"`
	}
	if err := json.Unmarshal(data, &wallets); err != nil {
		t.Fatal(err)
	}
	if len(wallets) == 0 {
		t.Fatal("no stored wallet")
	}
	for _, w := range wallets {
		t.Run(w.Form, func(t *testing.T) {
			tpl, keys, err := md.ExpandWalletPolicyChunks(w.Card)
			if err != nil {
				t.Fatal(err)
			}
			// An md1 does not record its keys' network.
			for i := range keys {
				keys[i].TestKey = true
			}
			bkeys, ok := expandedKeysToBip380(keys)
			if !ok {
				t.Fatal("the keys do not convert")
			}
			var xpubs, fps []string
			for i, k := range keys {
				xpubs = append(xpubs, bkeys[i].String())
				fp := ""
				if k.FingerprintPresent {
					fp = hex.EncodeToString(k.Fingerprint[:])
				}
				fps = append(fps, fp)
			}
			if !slices.Equal(xpubs, w.Xpubs) {
				t.Errorf("xpubs %q, want %q", xpubs, w.Xpubs)
			}
			if !slices.Equal(fps, w.Fingerprints) {
				t.Errorf("fingerprints %q, want %q", fps, w.Fingerprints)
			}
			var at func(uint32, bool) (string, error)
			if desc, st := expandedToDescriptor(tpl, keys); st == expandOK {
				at = func(i uint32, change bool) (string, error) {
					if change {
						return address.Change(desc, i)
					}
					return address.Receive(desc, i)
				}
			} else if at, ok = complexAddressSource(w.Card, keys); !ok {
				t.Fatal("no addresses for this card")
			}
			for chain, want := range [][]string{w.Receive, w.Change} {
				for i, a := range want {
					got, err := at(uint32(i), chain == 1)
					if err != nil {
						t.Fatal(err)
					}
					if got != a {
						t.Errorf("chain %d index %d: %s, want %s", chain, i, got, a)
					}
				}
			}
		})
	}
}
