package gui

import (
	"errors"
	"fmt"

	"seedhammer.com/mk"
)

// A key card that is not of the wallet policy it was gathered with (12-24 hunt,
// F3). Every card of a run is whole and is cut as it was given, so the review
// said "2 cards verified" over a key card of another wallet. Such a card is not
// counted as verified, is named, and is cut only after a yes.

// foreignKeyCards reports, card by card, which key cards are of none of the
// md1 cards in the set. A policy with all its keys says itself which keys it
// has; one without them is bound to its key cards by its stub. A set with no
// md1 has nothing to compare with.
func foreignKeyCards(cards []bundleCard) ([]bool, error) {
	foreign := make([]bool, len(cards))
	for i, c := range cards {
		if c.kind != cardMK1 {
			continue
		}
		card, err := mk.Decode(c.strings)
		if err != nil {
			return nil, errors.New("Couldn't read one of the key cards.")
		}
		policies, own := 0, false
		for _, p := range cards {
			if p.kind != cardMD1 {
				continue
			}
			policies++
			of, err := keyCardOfPolicy(p.strings, card)
			if err != nil {
				return nil, errors.New("Couldn't decode the supplied wallet policy.")
			}
			own = own || of
		}
		foreign[i] = policies > 0 && !own
	}
	return foreign, nil
}

func keyCardOfPolicy(md1 []string, card mk.Card) (bool, error) {
	keys, err := md1Keys(md1)
	if err != nil {
		return false, err
	}
	if holdsKeyOf(keys, card) {
		return true, nil
	}
	if len(keys) > 0 && allSlotsHaveXpub(keys) {
		return false, nil
	}
	stub, err := md1Stub(md1)
	return err == nil && hasStub(card.Stubs, stub), err
}

// bundleChooseCards is the review and, for each foreign key card, the question
// whether to cut it. It returns the cards to cut; ok is false on Back at the
// review.
func bundleChooseCards(ctx *Context, th *Colors, title string, cards []bundleCard) (chosen []bundleCard, ok bool) {
	foreign, err := foreignKeyCards(cards)
	if err != nil {
		showError(ctx, th, title, err.Error())
		return nil, false
	}
	for !ctx.Done {
		if !bundleReviewFlow(ctx, th, cards, foreign) {
			return nil, false
		}
		if chosen, ok := foreignKeyCardsChoice(ctx, th, cards, foreign); ok {
			return chosen, true
		}
	}
	return nil, false
}

func foreignKeyCardsChoice(ctx *Context, th *Colors, cards []bundleCard, foreign []bool) (chosen []bundleCard, ok bool) {
	for i, c := range cards {
		if foreign[i] {
			cs := &ChoiceScreen{
				Title:   "Not This Wallet",
				Lead:    foreignKeyCardLead(i+1, c),
				Choices: []string{"Leave it out", "Engrave it"},
			}
			sel, ok := cs.Choose(ctx, th)
			if !ok {
				return nil, false
			}
			if sel != 1 {
				continue
			}
		}
		chosen = append(chosen, c)
	}
	return chosen, true
}

// foreignKeyCardLead names the card by its number on the review, and by its
// fingerprint. The lead's band holds two lines.
func foreignKeyCardLead(n int, c bundleCard) string {
	name := fmt.Sprintf("Key card %d", n)
	if card, err := mk.Decode(c.strings); err == nil && card.Fingerprint != "" {
		name += " (fp " + card.Fingerprint + ")"
	}
	return name + " is not of this wallet policy. Engrave it too?"
}
