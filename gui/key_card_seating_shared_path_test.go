package gui

import "testing"

// Two slots share the path: the testnet card is slot @1's, not slot @0's.
func TestKeyCardNetworkSharedPathNamesTheCard(t *testing.T) {
	a := netCard(t, originsUser, "m/48'/0'/0'/2'", "mainnet")
	b := netCard(t, originsLegal, "m/48'/0'/0'/2'", "testnet")
	_, tmpl := netWallet(t, a, b)
	_, err := walletPolicyConsentLines(tmpl, stubbed(t, tmpl, a, b))
	wantRefusal(t, err, "The key card with fingerprint "+b.Fingerprint+testNetworkRefusal)
}
