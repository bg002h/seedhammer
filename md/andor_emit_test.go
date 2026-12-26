package md

import (
	"encoding/hex"
	"os"
	"strings"
	"testing"

	btcaddr "github.com/btcsuite/btcd/address/v2"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"github.com/btcsuite/btcd/txscript/v2"
)

// `md compile` writes andor for the plainest recovery wallets, so a device that
// cannot derive it can compare no key card of theirs. The ties and the addresses
// are md's; Bitcoin Core derived the same addresses (testdata/andor_vectors.tsv).
func TestAndOrWalletsHaveMdsTieAndScripts(t *testing.T) {
	raw, err := os.ReadFile("testdata/andor_vectors.tsv")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			t.Fatalf("%q has %d columns", line, len(f))
		}
		n++
		md1 := strings.Fields(f[3])
		tie, err := WalletTie(md1)
		if err != nil || hex.EncodeToString(tie[:]) != f[1] {
			t.Errorf("%s: tie %x, %v; md says %s", f[0], tie, err, f[1])
		}
		d, err := Reassemble(md1)
		if err != nil {
			t.Fatal(err)
		}
		pre, err := walletTiePreimage(d, nil)
		if err != nil {
			continue
		}
		// The scripts that are hashed are those of index 0 in each alternative.
		at := len(walletTieDomain) + 1
		for alt, addr := range []string{strings.Fields(f[2])[0], strings.Fields(f[2])[2]} {
			a, err := btcaddr.DecodeAddress(addr, &chaincfg.TestNet3Params)
			if err != nil {
				t.Fatal(err)
			}
			want, err := txscript.PayToAddrScript(a)
			if err != nil {
				t.Fatal(err)
			}
			got := pre[at+1 : at+1+int(pre[at])]
			if string(got) != string(want) {
				t.Errorf("%s: script of alternative %d is %x, want %x", f[0], alt, got, want)
			}
			at += 1 + len(got)
		}
	}
	if n < 11 {
		t.Errorf("only %d wallets were compared", n)
	}
}
