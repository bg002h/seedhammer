package gui

import (
	"strings"
	"testing"

	"seedhammer.com/bip380"
	"seedhammer.com/md"
)

// sh-consent-restore-descriptor-not-admitted: the Wallet Policy consent and the
// multisig restore document take the whole admission of a scanned wallet. The
// card is that of TestFixCi3ShGatheredDescriptorRunsAdmission: two keys claim
// one fingerprint and path.
func TestFixHuntShConsentAndRestoreRunAdmission(t *testing.T) {
	chunks := []string{
		"md1pu55y3gqyzfdsssj5qqcy8pzrqhesksgqn34dqsp8r5m4n2uqd08uqqqqqqrd7sr9mfc8yrq5tsyrynmdzf33",
		"md1pu55y3gxcx73cd9tl84rqhhecp4vsxckdxtej6sfqpdfk8qqaf899z7xj0n9sn5utf2my9gqwxafpktnjasep",
		"md1pu55y3gtmdhfh33ycuycu3qu3pkfnaws90ydqqqqqqzr3mlhkwekkmg35c9z9n9exphw5vzc2dzj6k9e9htcj",
		"md1pu55y3g0qsulr6sf6kfgq9w7xuupzcpzr94dcf0au95layh8qa5stygzyawjksxvnpmka24c92sqx0g7dyy4r",
		"md1pu55y3g39wp2scf4ay5qqqqqqftv6fzwfhlf03ccs9k5jmk477z5tkyhsytp44jklx3ecnvgy2uqwwzjvu07d",
		"md1pu55y3ghf7m3gzlde9ql7zphd6j2v3k97yhdrxzv9djw5gdee3w5pnhdp780rctfksprunrlc446ssc",
	}
	const want = "Two different keys claim one fingerprint and path."
	if lines, err := walletPolicyConsentLines(chunks, nil); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Wallet Policy: %v, lines %q", err, lines)
	}
	tpl, keys, err := md.ExpandWalletPolicyChunks(chunks)
	if err != nil {
		t.Fatal(err)
	}
	lines, hasAddr, err := multisigRestoreLines(chunks, tpl, keys)
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.Join(lines, "\n")
	if hasAddr || !strings.Contains(doc, "Addresses unavailable: "+want) || strings.Contains(doc, "bc1") {
		t.Errorf("restore document, addresses %v:\n%s", hasAddr, doc)
	}
}

// What the scan door does with a bare tpub (decided 2026-12-24: it stays): it is
// a one-key wallet of the test network, pkh as for a bare xpub, and the door
// opens it.
func TestFixHuntShScanDoorTakesABareTpub(t *testing.T) {
	obj, err := scanOnce(t, fixShScanK)
	desc, ok := obj.(*bip380.Descriptor)
	if err != nil || !ok {
		t.Fatalf("scan = %T %v", obj, err)
	}
	if desc.Script != bip380.P2PKH || desc.Type != bip380.Singlesig || !descriptorOnTestNetwork(desc) {
		t.Errorf("read as %+v", desc)
	}
	fixCi3Scan(t, fixShScanK, "Script")
}
