package gui

import (
	"bytes"
	"slices"
	"testing"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"seedhammer.com/bip32"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// composerCardFixture is a two-slot wsh policy with REAL xpubs seated: the
// smallest composition that can be minted into cards and seated back.
//
// Both slots carry master fingerprint 73c5da0a at DIFFERENT accounts, which is
// C5's normal case (one person in two paths holds two accounts) and is the
// case §4f's invariant permits -- distinct origins, so no fingerprint
// ambiguity arises.
func composerCardFixture(t *testing.T) (st *composerState, template, keyed []string) {
	t.Helper()
	list := md.PathList{Wrapper: md.ComposeWsh, Paths: []md.SpendPath{
		{Keys: &md.KeySet{K: 2, N: 2, Sorted: true}},
	}}
	xpubs := []string{composerTestXpubA, composerTestXpubB}
	fp := [4]byte{0x73, 0xc5, 0xda, 0x0a}

	declared := make([]*md.SlotOrigin, len(xpubs))
	st = &composerState{list: list, reg: &seedRegistry{}}
	st.assigned = make([]composerAssignment, len(xpubs))
	st.sources = make([]composerSource, len(xpubs))
	pub := map[uint8][65]byte{}
	fps := map[uint8][4]byte{}
	for i, x := range xpubs {
		origin := composerTestOrigin(2, uint32(i))
		declared[i] = &md.SlotOrigin{Origin: origin, Fingerprint: fp, FpPresent: true}
		st.sources[i] = composerSource{kind: composerSourceKey, seedID: -1, xpub: x}
		st.assigned[i] = composerAssignment{
			src: i, account: uint32(i), origin: origin,
			fingerprint: fp, fpPresent: true, xpub: x,
		}
		cc, pk, _, err := decodeXpubBytes(x)
		if err != nil {
			t.Fatalf("decodeXpubBytes(%s): %v", x[:12], err)
		}
		var b [65]byte
		copy(b[0:32], cc[:])
		copy(b[32:65], pk[:])
		pub[uint8(i)] = b
		fps[uint8(i)] = fp
	}

	// COMPOSED TWICE, NOT COPIED. md.Composed's doc is explicit: a copy shares
	// the underlying descriptor, so Bind on one keys them both -- and a
	// "template" that had been keyed by its own policy would make every
	// assertion below tautological.
	ct, err := md.ComposeWith(list, declared)
	if err != nil {
		t.Fatalf("md.ComposeWith (template): %v", err)
	}
	if template, err = ct.Chunks(); err != nil {
		t.Fatal(err)
	}
	ck, err := md.ComposeWith(list, declared)
	if err != nil {
		t.Fatalf("md.ComposeWith (keyed): %v", err)
	}
	if err := ck.Bind(pub, fps); err != nil {
		t.Fatalf("Bind: %v", err)
	}
	if keyed, err = ck.Chunks(); err != nil {
		t.Fatal(err)
	}
	return st, template, keyed
}

// TestComposerMintCardNamesTheWalletAndRoundTrips is §7d's minting rule: a
// key: record is MINTED as an mk1 carrying the fingerprint, the origin, the
// xpub and the wallet's tie, and mk.Encode is deterministic so a re-mint is exact.
func TestComposerMintCardNamesTheWalletAndRoundTrips(t *testing.T) {
	st, template, keyed := composerCardFixture(t)
	strs, err := composerMintCard(st, 0, template, tiesOf(t, keyed), false)
	if err != nil {
		t.Fatalf("composerMintCard: %v", err)
	}
	card, err := mk.Decode(strs)
	if err != nil {
		t.Fatalf("the minted card does not decode: %v", err)
	}
	if card.Xpub != composerTestXpubA {
		t.Errorf("the card carries xpub %q, want the seated one", card.Xpub)
	}
	if card.Fingerprint != "73c5da0a" {
		t.Errorf("the card carries fingerprint %q, want 73c5da0a", card.Fingerprint)
	}
	// THE PATH IS COMPARED STRUCTURALLY, NOT AS A STRING, and that is the
	// lesson slotMatchesCard states in its own comment
	// (gui/key_card_seating.go:130-137): mk's codec round-trips the origin and
	// Decode renders it `m/48h/0h/0h/2h` where composerOriginText wrote
	// `m/48'/0'/0'/2'`. The same path in two notations. A string comparison
	// here would fail on a correct card, and a string comparison in the
	// seating would refuse every card while looking like corruption.
	gotPath, err := bip32.ParsePath(card.Path)
	if err != nil {
		t.Fatalf("the card's declared path %q does not parse: %v", card.Path, err)
	}
	wantPath := make(bip32.Path, 0, 4)
	for _, c := range composerTestOrigin(2, 0) {
		v := c.Value
		if c.Hardened {
			v += hdkeychain.HardenedKeyStart
		}
		wantPath = append(wantPath, v)
	}
	if len(gotPath) != len(wantPath) {
		t.Fatalf("the card declares %d components, want %d", len(gotPath), len(wantPath))
	}
	for i := range gotPath {
		if gotPath[i] != wantPath[i] {
			t.Errorf("the card declares %v, want %v (component %d)", gotPath, wantPath, i)
		}
	}
	if !slices.Equal(card.WalletTies, tiesOf(t, keyed)) {
		t.Errorf("the card names %x, want %x", card.WalletTies, tiesOf(t, keyed))
	}
}

// A card cut before every slot has its key names no wallet, and a payload card
// keeps the wallets it names.
func TestComposerMintCardBeforeAllKeysNamesNoWallet(t *testing.T) {
	st, template, _ := composerCardFixture(t)
	mint := func(ties [][4]byte, untied bool) [][4]byte {
		t.Helper()
		strs, err := composerMintCard(st, 0, template, ties, untied)
		if err != nil {
			t.Fatal(err)
		}
		card, err := mk.Decode(strs)
		if err != nil {
			t.Fatal(err)
		}
		return card.WalletTies
	}
	if got := mint(nil, false); len(got) != 0 {
		t.Errorf("names %x", got)
	}
	own := [][4]byte{{1, 2, 3, 4}}
	st.sources[0] = composerSource{kind: composerSourceCard, seedID: -1, xpub: composerTestXpubA, card: mk.Card{
		Network: "mainnet", Path: "m/48'/0'/0'/2'", Fingerprint: "73c5da0a", WalletTies: own, Xpub: composerTestXpubA}}
	if got := mint(nil, false); !slices.Equal(got, own) {
		t.Errorf("a payload card's ties became %x, want %x", got, own)
	}
	// D4: the holder was told that the card names no wallet.
	if got := mint(nil, true); len(got) != 0 {
		t.Errorf("an untied card names %x", got)
	}
}

// TestComposerReMintKeepsTheCardsOwnTies is D3: a payload card stays tied to the
// wallets it names, and gains the composed one, once.
func TestComposerReMintKeepsTheCardsOwnTies(t *testing.T) {
	st, template, keyed := composerCardFixture(t)
	prior := [][4]byte{{5, 6, 7, 8}, {1, 2, 3, 4}}
	own := tiesOf(t, keyed)
	st.sources[0] = composerSource{
		kind: composerSourceCard, seedID: -1, xpub: composerTestXpubA,
		card: mk.Card{
			Network: "mainnet", Path: "m/48'/0'/0'/2'",
			Fingerprint: "73c5da0a", WalletTies: prior, Xpub: composerTestXpubA,
		},
	}
	for range 2 {
		strs, err := composerMintCard(st, 0, template, own, false)
		if err != nil {
			t.Fatalf("composerMintCard: %v", err)
		}
		card, err := mk.Decode(strs)
		if err != nil {
			t.Fatal(err)
		}
		want := append(slices.Clone(prior), own...)
		slices.SortFunc(want, func(a, b [4]byte) int { return bytes.Compare(a[:], b[:]) })
		if !slices.Equal(card.WalletTies, want) {
			t.Fatalf("ties %x, want %x", card.WalletTies, want)
		}
		st.sources[0].card = card // once more, from the new card
	}
}

// TestComposerReMintKeepsTheShortPath: a payload card that has its path in the
// short form is made again in the short form, when the path it is made at has
// one. A path of the standard table has none, and is written as before; a card
// with its path written out stays so.
func TestComposerReMintKeepsTheShortPath(t *testing.T) {
	for _, c := range []struct {
		name      string
		account   uint32
		short     bool
		wantPath  string
		wantShort bool
	}{
		{"short card, path with a short form", 1, true, "m/48h/0h/1h/2h", true},
		{"short card, path of the standard table", 0, true, "m/48h/0h/0h/2h", false},
		{"long card, path with a short form", 1, false, "m/48h/0h/1h/2h", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			st, template, keyed := composerCardFixture(t)
			origin := composerTestOrigin(2, c.account)
			st.sources[0] = composerSource{
				kind: composerSourceCard, seedID: -1, xpub: composerTestXpubA,
				card: mk.Card{
					Network: "mainnet", Path: composerOriginText(origin), ShortPath: c.short,
					Fingerprint: "73c5da0a", Xpub: composerTestXpubA,
				},
			}
			st.assigned[0].origin = origin
			strs, err := composerMintCard(st, 0, template, tiesOf(t, keyed), false)
			if err != nil {
				t.Fatalf("composerMintCard: %v", err)
			}
			card, err := mk.Decode(strs)
			if err != nil {
				t.Fatalf("the minted card does not decode: %v", err)
			}
			if card.Path != c.wantPath || card.ShortPath != c.wantShort {
				t.Errorf("the card has path %s, short %v; want %s, short %v", card.Path, card.ShortPath, c.wantPath, c.wantShort)
			}
		})
	}
}

// TestComposerMintCardsSkipsUnseatedSlotsAndNamesTheRest: an unseated slot has
// no card, and a refusal to mint one is what keeps the census honest about how
// many plates a partially seated composition cuts.
func TestComposerMintCardsSkipsUnseatedSlotsAndNamesTheRest(t *testing.T) {
	st, template, keyed := composerCardFixture(t)
	st.assigned[1].src = -1
	cards, err := composerMintCards(st, template, tiesOf(t, keyed), false)
	if err != nil {
		t.Fatalf("composerMintCards: %v", err)
	}
	if len(cards) != 1 {
		t.Fatalf("one seated slot of two produced %d card(s), want 1", len(cards))
	}
	if cards[0].kind != cardMK1 {
		t.Errorf("the minted card is kind %v, want cardMK1", cards[0].kind)
	}
	if cards[0].label != "mk1 key @0" {
		t.Errorf("the card is labelled %q, want \"mk1 key @0\"", cards[0].label)
	}
	if _, err := composerMintCard(st, 1, template, tiesOf(t, keyed), false); err == nil {
		t.Error("minting an UNSEATED slot succeeded; a card for a slot holding no key " +
			"is a plate that vouches for a wallet nobody composed")
	}
}

// TestComposerReMintCarriesTheSourceCardsIdentityFields is review r0 N-1.
//
// The re-mint path starts from src.card and adds ties.
// TestComposerReMintKeepsTheCardsOwnTies asserts the ties -- and nothing asserted the identity
// fields the plate actually carries, so `card.Fingerprint = "00000000"`
// survived the whole ^TestComposer suite. The code is right by construction
// (a.fingerprint and a.xpub come from src at seating, so they agree with
// src.card); the assertion was missing, which is the difference between a
// property that holds and a property that is held.
func TestComposerReMintCarriesTheSourceCardsIdentityFields(t *testing.T) {
	st, template, keyed := composerCardFixture(t)
	src := composerSource{
		kind: composerSourceCard, seedID: -1, xpub: composerTestXpubA,
		card: mk.Card{
			Network: "mainnet", Path: "m/48'/0'/0'/2'",
			Fingerprint: "73c5da0a", WalletTies: [][4]byte{{1, 2, 3, 4}},
			Xpub: composerTestXpubA,
		},
	}
	st.sources[0] = src
	strs, err := composerMintCard(st, 0, template, tiesOf(t, keyed), false)
	if err != nil {
		t.Fatalf("composerMintCard: %v", err)
	}
	card, err := mk.Decode(strs)
	if err != nil {
		t.Fatal(err)
	}
	if card.Fingerprint != src.card.Fingerprint {
		t.Errorf("the re-minted card carries fingerprint %q, the source card carries %q -- "+
			"the plate would name a key the operator does not hold",
			card.Fingerprint, src.card.Fingerprint)
	}
	if card.Xpub != src.card.Xpub {
		t.Errorf("the re-minted card carries a different xpub than its source, so the "+
			"plate would seat into a wallet it cannot spend from:\n got:  %s\n want: %s",
			card.Xpub, src.card.Xpub)
	}
	if card.Network != src.card.Network {
		t.Errorf("the re-minted card declares network %q, the source card declares %q",
			card.Network, src.card.Network)
	}
	// PATH IS NOT COMPARED AS A STRING HERE. mk's codec re-renders an origin in
	// `h` notation ("m/48h/0h/0h/2h") where the source card wrote `'`, so a
	// string comparison fails on a CORRECT card -- which is why
	// TestComposerMintCardCarriesTheTieAndRoundTrips compares it
	// structurally. N-1's subject is the identity the plate names, and that is
	// the fingerprint and the xpub above.
}
