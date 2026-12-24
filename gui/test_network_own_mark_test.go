package gui

import (
	"slices"
	"testing"

	"seedhammer.com/mk"
)

// ownMarkRun is the marks of a run of one md1 and the given key cards.
func ownMarkRun(t *testing.T, md1 []string, cards ...mk.Card) []bool {
	t.Helper()
	run := []bundleCard{{kind: cardMD1, strings: md1}}
	for _, c := range cards {
		strs, err := mk.Encode(c)
		if err != nil {
			t.Fatal(err)
		}
		run = append(run, bundleCard{kind: cardMK1, strings: strs})
	}
	test, err := testNetworkCards(run)
	if err != nil {
		t.Fatal(err)
	}
	return test
}

// An md1 with no coin type is marked by its OWN key cards only (network rule
// spec, amendment 6, E1): a mainnet card of another wallet does not take the
// mark off a test wallet's plate. The full-policy road then checks every card of
// the run against that result, so it refuses the stranger.
func TestStrangersMainnetCardKeepsTheTestWalletsMark(t *testing.T) {
	a, b := netCard(t, originsUser, "m/45'", "testnet"), netCard(t, originsLegal, "m/45'/0'", "testnet")
	full, _ := netWallet(t, a, b)
	stray := netCard(t, originsLegal, "m/48'/0'/7'/2'", "mainnet") // stub 01020304

	got, want := ownMarkRun(t, full, a, b, stray), []bool{true, true, true, false}
	if !slices.Equal(got, want) {
		t.Errorf("marks %v, want %v (md1, own, own, stranger)", got, want)
	}
	if _, err := walletPolicyConsentLines(full, []mk.Card{a, b, stray}); err == nil {
		t.Error("the full-policy road took a mainnet card in a test wallet")
	}
}

// The mirror: a test card of another wallet does not mark a mainnet wallet's md1.
func TestStrangersTestCardDoesNotMarkTheMainnetWallet(t *testing.T) {
	a, b := netCard(t, originsUser, "m/45'", "mainnet"), netCard(t, originsLegal, "m/45'/0'", "mainnet")
	full, _ := netWallet(t, a, b)
	stray := netCard(t, originsLegal, "m/48'/1'/7'/2'", "testnet")

	got, want := ownMarkRun(t, full, a, b, stray), []bool{false, false, false, true}
	if !slices.Equal(got, want) {
		t.Errorf("marks %v, want %v (md1, own, own, stranger)", got, want)
	}
}

// Own cards of both networks: the md1 is not marked, because not every own card
// is a test card, and the full-policy road refuses the set.
func TestOwnCardsOfBothNetworksLeaveTheMd1Unmarked(t *testing.T) {
	a, b := netCard(t, originsUser, "m/45'", "testnet"), netCard(t, originsLegal, "m/45'/0'", "mainnet")
	full, _ := netWallet(t, a, b)

	got, want := ownMarkRun(t, full, a, b), []bool{false, true, false}
	if !slices.Equal(got, want) {
		t.Errorf("marks %v, want %v (md1, test card, mainnet card)", got, want)
	}
	_, err := walletPolicyConsentLines(full, []mk.Card{a, b})
	if err == nil {
		t.Fatal("the full-policy road took own cards of both networks")
	}
	wantRefusal(t, err, "The key card for slot @1 is for mainnet, and this wallet uses a test network.")
}
