package gui

import (
	"encoding/hex"
	"slices"
	"testing"

	"seedhammer.com/md"
	"seedhammer.com/mk"
	"seedhammer.com/seal"
)

// tiesOf are the ties of the new key cards of md1's wallet; md1 holds its keys, or
// is empty where they are not all known.
func tiesOf(t testing.TB, md1 []string) [][4]byte {
	t.Helper()
	if len(md1) == 0 {
		return nil
	}
	tie, err := md.WalletTie(md1)
	if err != nil {
		t.Fatalf("WalletTie: %v", err)
	}
	return [][4]byte{tie}
}

// tiedTo ties the cards to md1's wallet: the one of its keys, or, for a key-less
// md1, the one that the cards make. Cards that do not make it stay untied.
func tiedTo(t *testing.T, md1 []string, cards ...mk.Card) []mk.Card {
	t.Helper()
	tie, err := md.WalletTie(md1)
	if err != nil {
		if keys, serr := seatKeyCards(md1, cards); serr == nil {
			tie, err = md.WalletTieWithKeys(md1, keys)
		}
	}
	out := append([]mk.Card(nil), cards...)
	for i := range out {
		if out[i].WalletTies = nil; err == nil {
			out[i].WalletTies = [][4]byte{tie}
		}
	}
	return out
}

// cutTies are the ties that a run which cut md1 gave its key cards: none where
// md1 does not hold the keys.
func cutTies(md1 []string) [][4]byte {
	if tie, err := md.WalletTie(md1); err == nil {
		return [][4]byte{tie}
	}
	return nil
}

// strangersVector is a seal vector whose key cards name a wallet that is not that
// of the policy card beside them, sealed again under the vector's own passphrase,
// salt and IV. The vectors hold true ties, so they give no word of another wallet.
func strangersVector(t *testing.T, name string) sealTestVector {
	t.Helper()
	v := sealVector(t, name)
	v.Public = slices.Clone(v.Public)
	n := 0
	for _, c := range completeCards(v.Public...) {
		if c.kind != cardMK1 {
			continue
		}
		card, err := mk.Decode(c.strings)
		if err != nil {
			t.Fatal(err)
		}
		card.WalletTies = [][4]byte{{0x4b, 0xb3, 0xaa, 0xbd}}
		strs, err := mk.Encode(card)
		if err != nil || len(strs) != len(c.strings) {
			t.Fatalf("vector %s: %d strings for %d, %v", name, len(strs), len(c.strings), err)
		}
		for i, s := range c.strings {
			v.Public[slices.Index(v.Public, s)] = strs[i]
		}
		n++
	}
	if n == 0 {
		t.Fatalf("vector %s has no public key card", name)
	}
	var passphrase string
	if v.Passphrase != nil {
		passphrase = *v.Passphrase
	}
	var salt [seal.SaltLen]byte
	var iv [seal.IVLen]byte
	copy(salt[:], mustHexBytes(t, v.SaltHex))
	copy(iv[:], mustHexBytes(t, v.IVHex))
	v.BlobHex = hex.EncodeToString(sealBlobWith(t, v.Public, v.Secret, passphrase, v.Iterations, salt, iv))
	return v
}

// readToEnd pages a consent or review through its last page: Button3 goes on
// only then.
func readToEnd(r *EventRouter, frame func() (string, bool)) {
	click(r, Button2)
	first, _ := frame()
	for range 30 {
		click(r, Button2)
		if c, ok := frame(); !ok || c == first {
			return
		}
	}
}

// passTieNotes reads and leaves the screen for key cards that name another wallet.
func passTieNotes(t *testing.T, ctx *Context, frame func() (string, bool)) {
	t.Helper()
	if s, ok := pumpUntil(frame, "names another wallet. Compare the first two", 32); !ok {
		t.Fatalf("no word of the other wallet: %q", s)
	}
	readToEnd(&ctx.Router, frame)
	click(&ctx.Router, Button3)
}

// pastTieNotes is passTieNotes by touch: the checkmark is there on the last page.
func (h *unlockHarness) pastTieNotes() {
	h.t.Helper()
	h.mustReach("names another wallet. Compare the first two")
	for range 8 {
		if uiContains(h.content, "Change 1:") {
			break
		}
		h.tapNav(Button2)
		h.next("the next page of the notes")
	}
	h.tapNav(Button3)
}
