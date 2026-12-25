package gui

import (
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// The recovery wallets that `md compile` writes with andor: their key cards are
// compared, and the addresses are md's (md/testdata/andor_vectors.tsv).
func TestAndOrWalletsAreComparedOnEveryPath(t *testing.T) {
	raw, err := os.ReadFile("../md/testdata/andor_vectors.tsv")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		keyed, addrs := strings.Fields(f[3]), strings.Fields(f[2])
		n++
		_, keys, err := md.ExpandWalletPolicyChunks(keyed)
		if err != nil {
			t.Fatal(err)
		}
		at, ok := complexAddressSource(keyed, keys)
		shown := !strings.HasPrefix(f[0], "sh(") // no miniscript wallet in sh(wsh()) has an address on this device
		if ok != shown {
			t.Errorf("%s: address %v, want %v", f[0], ok, shown)
			continue
		}
		for i, want := range addrs {
			if !shown {
				break
			}
			if got, err := at(uint32(i%2), i >= 2); err != nil || got != want {
				t.Errorf("%s, address %d: %s, %v; want %s", f[0], i, got, err, want)
			}
		}

		// The key-less card with key cards of the wallet.
		keyless, err := md.StripToTemplate(keyed)
		if err != nil {
			t.Fatal(err)
		}
		var tie [4]byte
		hex.Decode(tie[:], []byte(f[1]))
		var cards []bundleCard
		for _, k := range keys {
			strs, err := mk.Encode(mk.Card{Path: k.OriginPath.String(), Fingerprint: fmt.Sprintf("%x", k.Fingerprint),
				Xpub: hdkeychain.NewExtendedKey([]byte{0x04, 0x35, 0x87, 0xcf}, k.Xpub[32:], k.Xpub[:32], []byte{1, 2, 3, 4},
					uint8(len(k.OriginPath)), k.OriginPath[len(k.OriginPath)-1], false).String(), WalletTies: [][4]byte{tie}})
			if err != nil {
				t.Fatal(err)
			}
			cards = append(cards, bundleCard{kind: cardMK1, label: "mk1 key", strings: strs})
		}
		text, err := consentOf(t, keyless, cards)
		if err != nil || !strings.Contains(text, "Key cards name this wallet: "+f[1]) || strings.Contains(text, addrs[0]) != shown {
			t.Errorf("%s: %v\n%s", f[0], err, text)
		}
		run := checkRun(withPolicy(keyless, cards...))
		if run.refusal != "" || len(run.notes) != 0 || slices.Contains(run.sure[1:], false) {
			t.Errorf("%s, the engraving paths: %+v", f[0], run)
		}
	}
	if n < 11 {
		t.Errorf("only %d wallets were compared", n)
	}
}
