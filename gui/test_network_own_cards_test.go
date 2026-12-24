package gui

import (
	"strings"
	"testing"

	"seedhammer.com/mk"
)

// A key card counts for an md1 only when it carries that md1's stub or holds one
// of its keys (network rule spec, amendment 6, E1).

// A mainnet wallet with no coin type, gathered with a test key card of another
// wallet, stays a mainnet wallet: the card is refused and no plate of the wallet
// is marked.
func TestKeyCardOfAnotherWalletDoesNotMakeATestWallet(t *testing.T) {
	a, b := netCard(t, originsUser, "m/45'", "mainnet"), netCard(t, originsLegal, "m/45'/0'", "mainnet")
	full, _ := netWallet(t, a, b)
	stray := netCard(t, originsLegal, "m/48'/1'/7'/2'", "testnet") // stub 01020304

	lines, err := walletPolicyConsentLines(full, nil)
	if err != nil || addressKind(strings.Join(lines, "\n")) != "bc1" {
		t.Fatalf("the wallet alone: %v %q", err, lines)
	}
	const refusal = "The key card with fingerprint b8688df1 is for a test network, and this wallet uses mainnet."
	lines, err = walletPolicyConsentLines(full, []mk.Card{stray})
	if err == nil {
		t.Errorf("with the stray test card: accepted, addresses %s", addressKind(strings.Join(lines, "\n")))
	} else {
		wantRefusal(t, err, refusal)
	}
	assertModalBodyFits(t, "the stray card", errorScreenBody, refusal)

	strs, err := mk.Encode(stray)
	if err != nil {
		t.Fatal(err)
	}
	// The md1 in both forms: the chunk set, and one standalone string,
	// `md encode "wpkh(@0/<0;1>/*)" --path "m/45'"` (md 0.25.0).
	for name, md1 := range map[string][]string{
		"chunks":     full,
		"standalone": {"md1pqqmtvqqcq63gyp9f5nuc8u"},
	} {
		test, err := testNetworkCards([]bundleCard{{kind: cardMD1, strings: md1}, {kind: cardMK1, strings: strs}})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if test[0] {
			t.Errorf("%s: the mainnet wallet's md1 plate is marked TEST NETWORK", name)
		}
		if !test[1] {
			t.Errorf("%s: the test card is not marked", name)
		}
	}
}

// A card that holds one of the wallet's keys is its own, whatever its stub.
func TestKeyCardOfTheWalletByItsKey(t *testing.T) {
	a, b := netCard(t, originsUser, "m/45'", "testnet"), netCard(t, originsLegal, "m/45'/0'", "testnet")
	full, _ := netWallet(t, a, b)
	lines, err := walletPolicyConsentLines(full, []mk.Card{a}) // stub 01020304
	if err != nil || addressKind(strings.Join(lines, "\n")) != "tb1" {
		t.Errorf("consent: %v %q", err, lines)
	}
	strs, err := mk.Encode(a)
	if err != nil {
		t.Fatal(err)
	}
	test, err := testNetworkCards([]bundleCard{{kind: cardMD1, strings: full}, {kind: cardMK1, strings: strs}})
	if err != nil {
		t.Fatal(err)
	}
	if !test[0] || !test[1] {
		t.Errorf("marks %v, want both", test)
	}
}
