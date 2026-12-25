package gui

import (
	"slices"
	"testing"

	"seedhammer.com/md"
	"seedhammer.com/mk"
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

// tiedRecords are records whose key cards name the wallet that they make with the
// key-less md1 beside them. The vendored vectors still hold a policy id there.
func tiedRecords(t *testing.T, records []string) []string {
	t.Helper()
	g := &bundleGatherer{}
	for _, s := range records {
		g.offer(mdmkText(s))
	}
	md1, _ := walletPolicyMd1(g.cards)
	cards, _, err := walletPolicyKeyCards(g.cards)
	if err != nil {
		t.Fatal(err)
	}
	out := slices.Clone(records)
	for i, c := range tiedTo(t, md1, cards...) {
		strs, err := mk.Encode(c)
		if err != nil || len(c.WalletTies) != 1 {
			t.Fatalf("card %d: %v, ties %x", i, err, c.WalletTies)
		}
		old, err := mk.Encode(cards[i])
		if err != nil {
			t.Fatal(err)
		}
		for n, s := range old {
			at := slices.Index(out, s)
			if at < 0 || len(old) != len(strs) {
				t.Fatalf("card %d is not a card of the records", i)
			}
			out[at] = strs[n]
		}
	}
	return out
}

// passTieNotes reads and leaves the screen for key cards that name another wallet.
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
