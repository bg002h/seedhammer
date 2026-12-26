package gui

import (
	"errors"
	"fmt"
	"slices"

	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// The wallet tie on the device's screens: what a new key card names, and what
// the key cards that were read name (SPEC_mk1_optional_wallet_tie §4.4, §5.6).

const untiedCardTitle = "Key Card"

const untiedCardBody = "This card names no wallet. Nothing on it will show if it is mixed up " +
	"with a card of another wallet."

const underivableWalletBody = "This device can't derive this wallet's addresses, so the card will " +
	"name no wallet. To have a card that does, make it on your computer."

// untiedCardConfirm stands before an untied key card is cut (D2, D4). Hold to
// confirm; Back is false.
func untiedCardConfirm(ctx *Context, th *Colors, body string) bool {
	return composerConfirmScreen(ctx, th, untiedCardTitle, composerConfirmBody(body))
}

// newCardTies are the ties of the key cards of a wallet that the device has just
// built or was given whole: its own, or none, after the holder's yes, where the
// device cannot derive its addresses (D1, D4).
func newCardTies(ctx *Context, th *Colors, md1 []string) (ties [][4]byte, ok bool) {
	tie, err := md.WalletTie(md1)
	switch {
	case errors.Is(err, md.ErrWalletTieNoAddress):
		return nil, untiedCardConfirm(ctx, th, underivableWalletBody)
	case err != nil:
		showError(ctx, th, untiedCardTitle, "Couldn't decode the wallet policy.")
		return nil, false
	}
	return [][4]byte{tie}, true
}

func untiedCard(c bundleCard) bool {
	card, err := mk.Decode(c.strings)
	return err != nil || len(card.WalletTies) == 0
}

// walletNameLine names a wallet policy on a screen or a plate: by its tie, or,
// where a key is missing or the device cannot derive it, by its shape (D5a).
func walletNameLine(md1 []string) (string, error) {
	if tie, err := md.WalletTie(md1); err == nil {
		return fmt.Sprintf("wallet tie: %x", tie), nil
	}
	id, err := md.TemplateIdChunks(md1)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("template id starts: %x", id[:4]), nil
}

// tiedCardLines are the lines under an untied card of the payload that is cut
// tied (D3).
func tiedCardLines(tie [4]byte) []string {
	return []string{
		fmt.Sprintf("The card that was read names no wallet. The new one names wallet %x.", tie),
		"This checks nothing: it names the wallet that the keys on this device make.",
	}
}

// readKeyCard is a key card that was read, with the id its strings carry.
type readKeyCard struct {
	mk.Card
	id string
}

// readKeyCards gives each card the id of ids, or the one its content makes.
func readKeyCards(cards []mk.Card, ids []string) []readKeyCard {
	out := make([]readKeyCard, len(cards))
	for i, c := range cards {
		out[i].Card = c
		if i < len(ids) {
			out[i].id = ids[i]
		} else if id, err := mk.DerivedChunkSetID(c); err == nil {
			out[i].id = fmt.Sprintf("%05x", id)
		}
	}
	return out
}

var (
	// errSeatOtherWallet: the seated key cards name wallets, and none names the
	// one that their keys make (V2).
	errSeatOtherWallet = errors.New("seat: the key cards are not of one wallet")
	// errSeatTieUnknown: a key card names a wallet, and this device cannot work
	// out the tie to compare it with.
	errSeatTieUnknown = errors.New("seat: the wallet's tie cannot be worked out")
)

const untiedCardsLine = "The key cards name no wallet. Compare the first two addresses with ones you know."

const uncomparedTieText = "A key card names a wallet, and this device can't work out which wallet these keys " +
	"make, so the two were not compared. Compare them on your computer."

func uncomparedKeyMissing(slot uint8) string {
	return fmt.Sprintf("The wallet that the key cards name was not compared: the key of slot @%d is missing.", slot)
}

// namesAnotherWalletLine asks for two addresses, as every such text does: multi and
// sortedmulti wallets of the same keys can have one in common.
func namesAnotherWalletLine(id string) string {
	return "Key card " + id + " names another wallet. Compare the first two addresses with ones you know."
}

func anyTied(cards []readKeyCard) bool {
	return slices.ContainsFunc(cards, func(c readKeyCard) bool { return len(c.WalletTies) > 0 })
}

// onlyOthers are the cards that name wallets and none of ties.
func onlyOthers(cards []readKeyCard, ties ...[4]byte) []readKeyCard {
	return slices.DeleteFunc(slices.Clone(cards), func(c readKeyCard) bool {
		return len(c.WalletTies) == 0 ||
			slices.ContainsFunc(ties, func(t [4]byte) bool { return slices.Contains(c.WalletTies, t) })
	})
}

// seatedVerdict compares the ties of a key-less policy's seated cards with the
// tie of the wallet that all their keys make. keys hold every key. naming is how
// many cards name it: none only where no card names any wallet (V3). Every error
// is a refusal (seatRefusalMessage).
func seatedVerdict(md1 []string, keys []md.ExpandedKey, cards []readKeyCard) (tie [4]byte, naming int, err error) {
	if !anyTied(cards) {
		return tie, 0, nil
	}
	if tie, err = md.WalletTieWithKeys(md1, keys); err != nil {
		return tie, 0, errSeatTieUnknown
	}
	for _, c := range cards {
		if slices.Contains(c.WalletTies, tie) {
			naming++
		}
	}
	if naming == 0 {
		return tie, 0, errSeatOtherWallet
	}
	return tie, naming, nil
}

// seatedCardsLines is the consent screen's word on seated cards (G2, G4).
func seatedCardsLines(md1 []string, keys []md.ExpandedKey, cards []readKeyCard) ([]string, error) {
	tie, naming, err := seatedVerdict(md1, keys, cards)
	if err != nil {
		return nil, err
	}
	var line string
	switch naming {
	case 0:
		return []string{untiedCardsLine}, nil
	case len(cards):
		line = fmt.Sprintf("Key cards name this wallet: %x", tie)
	case 1:
		line = fmt.Sprintf("One key card names this wallet: %x", tie)
	default:
		line = fmt.Sprintf("%d key cards name this wallet: %x", naming, tie)
	}
	lines := []string{line}
	for _, c := range onlyOthers(cards, tie) {
		lines = append(lines, namesAnotherWalletLine(c.id))
	}
	return lines, nil
}

// policyCards is for a policy that has keys of its own: they decide which cards
// are its own, and only a card of its own that names other wallets is spoken of
// (V7). A policy with a key missing has no tie to compare with (V4).
func policyCards(md1 []string, keys []md.ExpandedKey, cards []readKeyCard) (others []readKeyCard, notes []string, err error) {
	own := slices.DeleteFunc(slices.Clone(cards), func(c readKeyCard) bool {
		return len(ownKeyCards(keys, []mk.Card{c.Card})) == 0
	})
	if !anyTied(own) {
		return nil, nil, nil
	}
	if i := slices.IndexFunc(keys, func(k md.ExpandedKey) bool { return !k.XpubPresent }); i >= 0 {
		return nil, openSlotNotes(keys[i].Index, own), nil
	}
	tie, err := md.WalletTie(md1)
	if err != nil {
		return nil, nil, errSeatTieUnknown
	}
	return onlyOthers(own, tie), nil, nil
}

// openSlotNotes speak of tied cards that cannot be compared, since slot has no
// key: two that name different wallets, and that nothing was compared (N1, N2).
func openSlotNotes(slot uint8, cards []readKeyCard) []string {
	if !anyTied(cards) {
		return nil
	}
	var notes []string
	if line := noCommonWalletLine(cards); line != "" {
		notes = append(notes, line)
	}
	return append(notes, uncomparedKeyMissing(slot))
}

// noCommonWalletLine names the first two tied cards that have no tie in common,
// or is "" (N1).
func noCommonWalletLine(cards []readKeyCard) string {
	for i, a := range cards {
		for _, b := range cards[i+1:] {
			if len(a.WalletTies) > 0 && len(onlyOthers([]readKeyCard{b}, a.WalletTies...)) > 0 {
				return fmt.Sprintf("Key cards %s and %s name different wallets.", a.id, b.id)
			}
		}
	}
	return ""
}

// runCheck is what the md1 and mk1 cards of one engraving run say of each other.
type runCheck struct {
	refusal string   // why the run is refused, or ""
	notes   []string // what the holder must read before it
	// addresses are the first ones of each policy of which a card names another
	// wallet, for the comparison that its note asks for.
	addresses []string
	// sure is false for a key card of a run with a policy card when neither its
	// key nor a wallet that a card names shows that it is of a policy of the run.
	sure []bool
}

// lines are the notes, and the addresses to compare.
func (c runCheck) lines() []string { return append(slices.Clone(c.notes), c.addresses...) }

// runPolicy is a policy card of a run with all its keys, and those of its key cards
// that name only other wallets.
type runPolicy struct {
	tie    [4]byte
	md1    []string
	tpl    md.Template
	keys   []md.ExpandedKey
	others []readKeyCard
}

// checkRun is the one comparison of key cards with the policy cards beside them,
// for every path that cuts them. A policy without its keys is seated as Wallet
// Policy seats it, with those of the key cards that fit one of its slots: a run
// may hold the cards of other wallets. An md1 that does not expand is not judged
// here.
func checkRun(cards []bundleCard) runCheck {
	out := runCheck{sure: make([]bool, len(cards))}
	var read []readKeyCard // one for each card: an md1's is empty
	policies := 0
	for i, c := range cards {
		var r readKeyCard
		switch c.kind {
		case cardMK1:
			card, err := mk.Decode(c.strings)
			h, herr := mk.ParseHeader(c.strings[0])
			if err != nil || herr != nil {
				return runCheck{refusal: "Couldn't read one of the key cards.", sure: out.sure}
			}
			r = readKeyCard{card, fmt.Sprintf("%05x", h.ChunkSetID)}
		case cardMD1:
			policies++
			out.sure[i] = true
		default:
			out.sure[i] = true
		}
		read = append(read, r)
	}
	if policies == 0 {
		for i := range out.sure {
			out.sure[i] = true // nothing to compare with
		}
		return out
	}

	var ties [][4]byte // the wallets of the run
	var whole []runPolicy
	refuse := func(err error) runCheck {
		out.refusal, out.notes = seatRefusalMessage(err).Error(), nil
		return out
	}
	for _, p := range cards {
		if p.kind != cardMD1 {
			continue
		}
		tpl, keys, err := md1Expand(p.strings)
		if err != nil {
			continue
		}
		var own []readKeyCard
		var at []int
		for i, c := range read {
			if cards[i].kind == cardMK1 && len(ownKeyCards(keys, []mk.Card{c.Card})) > 0 {
				own, at = append(own, c), append(at, i)
			}
		}
		ownCards := make([]mk.Card, len(own))
		for n, c := range own {
			ownCards[n] = c.Card
		}
		switch {
		case !templateIsKeyless(keys):
			o, notes, err := policyCards(p.strings, keys, own)
			if err != nil {
				return refuse(err)
			}
			out.notes = append(out.notes, notes...)
			if tie, err := md.WalletTie(p.strings); err == nil {
				ties = append(ties, tie)
				markTestKeys(keys, ownCards)
				whole = append(whole, runPolicy{tie, p.strings, tpl, keys, o})
			}
			for n, i := range at {
				out.sure[i] = out.sure[i] || holdsKeyOf(keys, own[n].Card)
			}
		case len(own) > 0:
			seated, err := seatKeyCards(p.strings, ownCards)
			if errors.Is(err, errSeatSlotUnfilled) {
				keys = presentCardKeys(keys, ownCards)
				open := slices.IndexFunc(keys, func(k md.ExpandedKey) bool { return !k.XpubPresent })
				out.notes = append(out.notes, openSlotNotes(keys[open].Index, own)...)
				break
			}
			if err != nil {
				return refuse(err)
			}
			keys = seated
			// A key on two cards also changes the wallet: say the key, not the wallet.
			if text := suppliedWalletRefusal(tpl, keys); text != "" {
				return runCheck{refusal: text, sure: out.sure}
			}
			tie, naming, err := seatedVerdict(p.strings, seated, own)
			if err != nil {
				return refuse(err)
			}
			if naming == 0 {
				break
			}
			ties = append(ties, tie)
			markTestKeys(keys, ownCards)
			whole = append(whole, runPolicy{tie, p.strings, tpl, keys, onlyOthers(own, tie)})
			for n, i := range at {
				out.sure[i] = out.sure[i] || len(onlyOthers(own[n:n+1], tie)) == 0
			}
		}
		if text := suppliedWalletRefusal(tpl, keys); text != "" {
			return runCheck{refusal: text, sure: out.sure}
		}
	}
	for _, p := range whole {
		others := onlyOthers(p.others, ties...)
		for _, c := range others {
			out.notes = append(out.notes, namesAnotherWalletLine(c.id))
		}
		if name := fmt.Sprintf("wallet tie: %x", p.tie); len(others) > 0 && !slices.Contains(out.addresses, name) {
			out.addresses = append(append(out.addresses, "", name), walletPolicyAddressLines(p.md1, p.tpl, p.keys)...)
		}
	}
	slices.Sort(out.notes)
	out.notes = slices.Compact(out.notes)
	return out
}

// checkRunGate shows what checkRun found, and is false where the run must not go
// on: refused, or Back.
func checkRunGate(ctx *Context, th *Colors, title string, cards []bundleCard) bool {
	c := checkRun(cards)
	if c.refusal != "" {
		showError(ctx, th, title, c.refusal)
		return false
	}
	return len(c.notes) == 0 || composerReadScreen(ctx, th, title, c.lines())
}
