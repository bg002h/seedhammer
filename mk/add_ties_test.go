package mk

import (
	"slices"
	"testing"
)

// The journey's cosigner @0 at m/48'/0'/0'/2' (BIP-39 "abandon" mnemonic).
const composeTestXpub = "xpub6DkFAXWQ2dHxq2vatrt9qyA3bXYU4ToWQwCHbf5XB2mSTexcHZCeKS1VZYcPoBd5X8yVcbXFHJR9R8UCVpt82VX1VhR28mCyxUFL4r6KFrf"

// D3: a card keeps the wallets it names and gains the new one, once, and reads
// back so.
func TestAddTiesKeepsTheCardsOwn(t *testing.T) {
	own, added := [4]byte{0xde, 0xad, 0xbe, 0xef}, [4]byte{1, 2, 3, 4}
	card := Card{Network: "mainnet", Path: "m/48'/0'/0'/2'", Fingerprint: "73c5da0a", WalletTies: [][4]byte{own}, Xpub: composeTestXpub}
	got := AddTies(card, added, own, added)
	if want := [][4]byte{added, own}; !slices.Equal(got.WalletTies, want) {
		t.Fatalf("ties = %x, want %x", got.WalletTies, want)
	}
	if !slices.Equal(card.WalletTies, [][4]byte{own}) {
		t.Fatalf("the input changed: %x", card.WalletTies)
	}
	strs, err := Encode(got)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	back, err := Decode(strs)
	if err != nil || !slices.Equal(back.WalletTies, got.WalletTies) || back.Xpub != composeTestXpub || back.Fingerprint != "73c5da0a" {
		t.Fatalf("round trip: %+v, %v", back, err)
	}
	if none := AddTies(Card{}); len(none.WalletTies) != 0 {
		t.Errorf("an untied card gained %x", none.WalletTies)
	}
}

// AddTies must not write into its input's backing array: the input has spare
// capacity, and an append through it afterwards must not change the result.
func TestAddTiesDoesNotShareTheInputsBackingArray(t *testing.T) {
	own := make([][4]byte, 1, 4)
	own[0] = [4]byte{0xde}
	got := AddTies(Card{WalletTies: own}, [4]byte{0xff})
	_ = append(own, [4]byte{9})
	if want := [][4]byte{{0xde}, {0xff}}; !slices.Equal(got.WalletTies, want) {
		t.Errorf("ties = %x, want %x", got.WalletTies, want)
	}
}
