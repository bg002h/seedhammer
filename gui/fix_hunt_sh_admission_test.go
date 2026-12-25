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
		"md1pkygw3gqyzfdsssj5qqcy8pzrqhesksgqn34dqsp8r5m4n2uq90pudh6qvhd8qusvtqmcccqxyvqpf0gyj",
		"md1pkygw3g9rs62h702xp00nsr2eqd3v6vhn94qjqz6nvwqp6jw229udylxtp8fckj4kg2sqtrltuatyhd2qd",
		"md1pkygw3gtmdhfh33ycuycu3qu3pkfnaws90ydgw8077emx6mdzxnq5gkvhycxa63stvzrsj63zmmn4d3uhm",
		"md1pkygw3gd784qn4vjsq2audecz9szyxt2msjlmctfl6fwwpmfqkgsyf6a9dqvexrhd64tsu4t5ljzycqm4e",
		"md1pkygw3g39wp2scf4ay49dnfyfexla978rzqk6jtw6hmc23wcj7q3vxkk2mu688zd3d8mgne4dtvyw6sujj",
		"md1pkygw3ghzs97mj2pluyrwm4y5ervtufw6xvyc2myagsmnnzagr8w6ruw78sknd939mt60gekrys",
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
