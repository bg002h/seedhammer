package gui

import (
	"errors"
	"fmt"
	"slices"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip32"
	"seedhammer.com/bip380"
	"seedhammer.com/md"
	"seedhammer.com/mk"
	"seedhammer.com/sysw"
)

// keyCardNetworkRefused reports whether card must not join a wallet whose slots
// declare slotPaths and whose key cards are walletCards: a card's key version
// must be of the wallet's network. A slot of a pathless md1 arrives here with
// its table path (md.ExpandWalletPolicyChunks fills it in).
func keyCardNetworkRefused(slotPaths []bip32.Path, card mk.Card, walletCards ...mk.Card) bool {
	return composerCardIsMainnet(card) != isMainnet(walletNetwork(slotPaths, walletCards...))
}

func isMainnet(n *chaincfg.Params) bool { return n == &chaincfg.MainNetParams }

// hasMainnetCoinType reports whether p is a path with a coin type and that coin
// type is 0'.
func hasMainnetCoinType(p bip32.Path) bool {
	coin, ok := pathCoinType(p)
	return ok && coin == 0
}

// pathCoinType is the coin type of a path: its second step, when that is 0' or
// 1' and the first is one that has a coin type after it (the BIP-44, 48, 49, 84,
// 86 and 87 forms, and a Refugium's 270028').
func pathCoinType(p bip32.Path) (uint32, bool) {
	const h = hdkeychain.HardenedKeyStart
	if len(p) < 2 || p[1] != h && p[1] != h+1 {
		return 0, false
	}
	switch p[0] {
	case h + 44, h + 48, h + 49, h + 84, h + 86, h + 87, h + 270028:
		return p[1] - h, true
	}
	return 0, false
}

// slotsNetwork is the network a wallet's slots name: mainnet when one has coin
// type 0', else a test network when one has 1', else nil.
func slotsNetwork(slotPaths []bip32.Path) *chaincfg.Params {
	var net *chaincfg.Params
	for _, p := range slotPaths {
		switch _, ok := pathCoinType(p); {
		case hasMainnetCoinType(p):
			return &chaincfg.MainNetParams
		case ok:
			net = &chaincfg.TestNet3Params
		}
	}
	return net
}

// walletNetwork is the network of a wallet: the one its slots name, and with no
// coin type in any slot a test network when one of its key cards is a test card.
// Mainnet is everything else. An md1 card does not record its network.
func walletNetwork(slotPaths []bip32.Path, cards ...mk.Card) *chaincfg.Params {
	if n := slotsNetwork(slotPaths); n != nil {
		return n
	}
	for _, c := range cards {
		if !composerCardIsMainnet(c) {
			return &chaincfg.TestNet3Params
		}
	}
	return &chaincfg.MainNetParams
}

// coinTypeLines warn of the slots whose path is a test network's in a wallet that
// another slot puts on mainnet (slotsNetwork). `md address` refuses such a wallet
// unless it is told --accept-coin-type-mismatch, and then says the same.
func coinTypeLines(keys []md.ExpandedKey) []string {
	paths := keyPaths(keys)
	if slotsNetwork(paths) != &chaincfg.MainNetParams {
		return nil
	}
	var lines []string
	for i, p := range paths {
		if coin, ok := pathCoinType(p); ok && coin == 1 {
			lines = append(lines, "", fmt.Sprintf("warning: @%d's path %s is a test-network path, and this wallet is for mainnet. "+
				"A signer or recovery tool that looks only at mainnet paths will not find coins sent here.", keys[i].Index, p))
		}
	}
	return lines
}

func keyPaths(keys []md.ExpandedKey) []bip32.Path {
	paths := make([]bip32.Path, len(keys))
	for i, k := range keys {
		paths[i] = k.OriginPath
	}
	return paths
}

// keysNetwork is walletNetwork of an expanded policy whose key cards, when it has
// any, were given to markTestKeys.
func keysNetwork(keys []md.ExpandedKey) *chaincfg.Params {
	if n := slotsNetwork(keyPaths(keys)); n != nil {
		return n
	}
	for _, k := range keys {
		if k.TestKey {
			return &chaincfg.TestNet3Params
		}
	}
	return &chaincfg.MainNetParams
}

// markTestKeys sets TestKey on the keys of a wallet that has a test card among
// its key cards. One is enough (walletNetwork): it need not be the key of a slot.
func markTestKeys(keys []md.ExpandedKey, cards []mk.Card) {
	test := !isMainnet(walletNetwork(nil, cards...))
	for i := range keys {
		keys[i].TestKey = test
	}
}

// keyCardsNetworkError refuses the first of a policy's key cards that is not of
// the wallet's network, or is nil. A policy with its keys seats no card, but the
// cards gathered with it are cut in the same run.
// own are those of the cards that are the wallet's (ownKeyCards).
func keyCardsNetworkError(keys []md.ExpandedKey, cards, own []mk.Card) error {
	paths := keyPaths(keys)
	for _, c := range cards {
		if keyCardNetworkRefused(paths, c, own...) {
			return seatNetworkError(keys, c)
		}
	}
	return nil
}

// ownKeyCards are the key cards of an md1's own wallet: those that hold one of
// its keys, or fit a place that has no key by path and fingerprint. A card of
// another wallet says nothing about the network of this one.
func ownKeyCards(keys []md.ExpandedKey, cards []mk.Card) []mk.Card {
	var own []mk.Card
	for _, c := range cards {
		if holdsKeyOf(keys, c) || fitsAnOpenSlot(keys, c) {
			own = append(own, c)
		}
	}
	return own
}

func fitsAnOpenSlot(keys []md.ExpandedKey, c mk.Card) bool {
	return slices.ContainsFunc(keys, func(k md.ExpandedKey) bool {
		ok, err := slotMatchesCard(k, c)
		return !k.XpubPresent && ok && err == nil
	})
}

// holdsKeyOf reports whether c's key is the key of one of the slots.
func holdsKeyOf(keys []md.ExpandedKey, c mk.Card) bool {
	cc, pk, _, err := decodeXpubBytes(c.Xpub)
	return err == nil && slices.ContainsFunc(keys, func(k md.ExpandedKey) bool {
		return k.XpubPresent && [32]byte(k.Xpub[:32]) == cc && [33]byte(k.Xpub[32:]) == pk
	})
}

// md1Keys expands an md1 card in either form a card can have: a chunk set, or
// one standalone string.
func md1Keys(strs []string) ([]md.ExpandedKey, error) {
	_, keys, err := md1Expand(strs)
	return keys, err
}

// md1Expand expands a whole md1 card, chunked or not.
func md1Expand(strs []string) (md.Template, []md.ExpandedKey, error) {
	if len(strs) == 1 {
		if h, err := md.ParseChunkHeader(strs[0]); err == nil && !h.Chunked {
			return md.ExpandWalletPolicyString(strs[0])
		}
	}
	return md.ExpandWalletPolicyChunks(strs)
}

// testNetworkCards reports, card by card, which of an engrave run's cards are for
// a test network: a key card with a test version, an md1 whose slots are on one,
// and an md1 with no coin type when it has key cards of its own (ownKeyCards) and
// all of those are test cards.
// A card of another kind does not say its network: it is for one when the run has
// md1 or mk1 cards and all of them are.
// It is the one answer for the warning and for the mark on the plates. A card
// that cannot be read is an error, never mainnet; no run holds one, since every
// card is decoded before it joins a run or was encoded by this device.
func testNetworkCards(cards []bundleCard) ([]bool, error) {
	test := make([]bool, len(cards))
	var noCoinType, others []int
	var keyCards []mk.Card
	for i, c := range cards {
		switch c.kind {
		case cardMK1:
			card, err := mk.Decode(c.strings)
			if err != nil {
				return nil, errors.New("Couldn't read one of the key cards.")
			}
			keyCards = append(keyCards, card)
			test[i] = !composerCardIsMainnet(card)
		case cardMD1:
			keys, err := md1Keys(c.strings)
			if err != nil {
				return nil, errors.New("Couldn't decode the supplied wallet policy.")
			}
			if n := slotsNetwork(keyPaths(keys)); n == nil {
				noCoinType = append(noCoinType, i)
			} else {
				test[i] = !isMainnet(n)
			}
		default:
			others = append(others, i)
		}
	}
	for _, i := range noCoinType {
		keys, err := md1Keys(cards[i].strings)
		if err != nil {
			return nil, errors.New("Couldn't decode the supplied wallet policy.")
		}
		own := ownKeyCards(keys, keyCards)
		test[i] = len(own) > 0 && !slices.ContainsFunc(own, composerCardIsMainnet)
	}
	testCards := 0
	for _, t := range test {
		if t {
			testCards++
		}
	}
	for _, i := range others {
		test[i] = testCards > 0 && testCards == len(cards)-len(others)
	}
	return test, nil
}

// completeCards are the md1 and mk1 cards that strs hold whole. They are read as
// the plate list reads them (sysw.MDMKRead), not gathered: a gather makes one
// card of a set id and leaves the strings of a second one out.
func completeCards(strs ...string) []bundleCard {
	var cards []bundleCard
	for _, set := range sysw.MDMKCards(strs) {
		kind := cardMD1
		if hasMKPrefix(set[0]) {
			kind = cardMK1
		}
		cards = append(cards, bundleCard{kind: kind, strings: set})
	}
	return cards
}

// descriptorOnTestNetwork is testNetworkCards for a descriptor plate.
func descriptorOnTestNetwork(desc *bip380.Descriptor) bool {
	for _, k := range desc.Keys {
		if !isMainnet(k.Network) {
			return true
		}
	}
	return false
}

// testNetworkGate stands before the first plate of an engrave run over cards. It
// reports which cards' plates have the test-network mark, and whether to go on.
func testNetworkGate(ctx *Context, th *Colors, title string, cards []bundleCard) (test []bool, goOn bool) {
	test, err := testNetworkCards(cards)
	if err != nil {
		showError(ctx, th, title, err.Error())
		return nil, false
	}
	if !slices.Contains(test, true) {
		return test, true
	}
	body := testNetworkWarningBody
	if slices.Contains(test, false) {
		body = testNetworkSomeWarningBody
	}
	return test, testNetworkWarning(ctx, th, body)
}

// testNetworkListGate is testNetworkGate for a list of strings. marked holds the
// strings of the test cards only, each as sysw.MDMKString gives it.
func testNetworkListGate(ctx *Context, th *Colors, title string, strs []string) (marked map[string]bool, goOn bool) {
	cards := completeCards(strs...)
	test, goOn := testNetworkGate(ctx, th, title, cards)
	if !goOn {
		return nil, false
	}
	marked = map[string]bool{}
	for i, c := range cards {
		for _, s := range c.strings {
			if test[i] {
				marked[s] = true
			}
		}
	}
	return marked, true
}

const (
	testNetworkWarningBody = "These plates" + testNetworkWarningRest
	// testNetworkSomeWarningBody is for a run that has a mainnet card too.
	testNetworkSomeWarningBody = "Some of these plates" + testNetworkWarningRest

	testNetworkWarningRest = " are for a TEST NETWORK: its coins have no value. " +
		"Do not use them for real bitcoin.\n\nBack cancels. Hold button to engrave."
)

// testNetworkWarning is shown before the first plate of a test-network run. It
// reports whether to go on: Back cancels, and only a held button goes on.
func testNetworkWarning(ctx *Context, th *Colors, body string) bool {
	return composerConfirmScreen(ctx, th, "Test Network", body)
}

// testNetworkTitle is the title row of a test card's plates.
const testNetworkTitle = "TEST NETWORK"

// testNetworkMark adds testNetworkTitle to a plate's marking. A title the plate
// already has moves to the footer row, and stays when that row is taken too.
func testNetworkMark(title, footer string) (string, string) {
	switch {
	case title == "":
		return testNetworkTitle, footer
	case footer == "":
		return testNetworkTitle, title
	}
	return title, footer
}

// cardNetworkRefusal is the refusal's one sentence. who names the card, and
// mainnet is the card's network.
func cardNetworkRefusal(who string, mainnet bool) string {
	if mainnet {
		return who + " is for mainnet, and this wallet uses a test network."
	}
	return who + " is for a test network, and this wallet uses mainnet."
}

// errBuildCardNetwork is the build flow's refusal of a supplied key card.
type errBuildCardNetwork struct {
	Slot    int
	Mainnet bool // the card's network
}

func (e errBuildCardNetwork) Error() string {
	return "multisig build: " + cardNetworkRefusal(fmt.Sprintf("slot @%d's card", e.Slot), e.Mainnet)
}

// buildCardNetworkMessage is the operator-facing form, naming the slot the way
// the build flow's other refusals do.
func buildCardNetworkMessage(e errBuildCardNetwork, p buildPolicyParams, origins []cosignerOrigin) string {
	return cardNetworkRefusal("The key card for "+buildSlotProvenance(e.Slot, p, origins), e.Mainnet)
}
