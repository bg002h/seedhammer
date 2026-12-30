package gui

import (
	"errors"
	"fmt"

	"seedhammer.com/bip32"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// ─── Seating gathered mk1 key cards onto a keyless template (F-216, D3) ──────
//
// A keyless template names its slots by ORIGIN — `@0` lives at
// `48'/0'/0'/2'` — and carries no keys. An mk1 card carries a key and declares
// the origin it came from. Seating is the join, and the ruling
// (`design/agent-reports/RULING_f216_slot_mapping.md`) fixes how:
//
//	the card's origin must equal the slot's declared origin, and its
//	fingerprint the slot's, when the template declares one
//
// The wallet that a card names plays no part here: it is compared once every
// slot has its key (seatedCardsLines).
//
// GATHER ORDER IS NEVER AN INPUT, and the operator is never asked to assign a
// card to a slot. Both were rejected for the same reason: they are silent when
// wrong. A misassignment does not fail — it derives a different wallet's
// address and shows it to the operator as PROOF, which is worse than showing
// none. Every state this cannot decide is a refusal.
//
// ONE CARD MAY FILL SEVERAL SLOTS. A policy can legitimately seat one master at
// several accounts, and a card whose origin matches two slots fills both. What
// is refused is the reverse: two DIFFERENT cards claiming one slot.

// Typed refusals, so the screen can say which of them happened. "Your cards
// were refused" without a reason is the worst version of a correct refusal.
var (
	// errSeatNoSlot — the card matches no slot's declared origin.
	errSeatNoSlot = errors.New("seat: card matches no slot in this policy")
	// errSeatSlotUnfilled — a slot has no card.
	errSeatSlotUnfilled = errors.New("seat: a slot has no key card")
	// errSeatSlotContested — two DIFFERENT cards claim one slot. Undecidable,
	// and the one state where guessing would be invisible.
	errSeatSlotContested = errors.New("seat: two different cards claim one slot")
)

// seatKeyCards fills a keyless template's slots from gathered mk1 cards.
//
// Returns the template's `[]md.ExpandedKey` with every slot's xpub populated,
// or a typed refusal. On any error NOTHING is returned to derive from: a
// partial seating is exactly the state that produces a plausible wrong address.
func seatKeyCards(templateMd1 []string, cards []mk.Card) ([]md.ExpandedKey, error) {
	_, keys, err := md.ExpandWalletPolicyChunks(templateMd1)
	if err != nil {
		return nil, err
	}

	// NETWORK. Before the seating, so a card of the other network that matches no
	// slot is refused for its network and not for its path.
	if err := keyCardsNetworkError(keys, cards, cards); err != nil {
		return nil, err
	}

	filledBy := make([]int, len(keys))
	for i := range filledBy {
		filledBy[i] = -1
	}
	for ci, c := range cards {
		seated := false
		for si := range keys {
			ok, err := slotMatchesCard(keys[si], c)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			seated = true
			if prev := filledBy[si]; prev >= 0 {
				if !sameCardKey(cards[prev], c) {
					return nil, fmt.Errorf("%w: @%d claimed by cards %d and %d",
						errSeatSlotContested, keys[si].Index, prev+1, ci+1)
				}
				// The card that knows the parent fingerprint stays; of two that know it, the
				// later one.
				if k, err := accountKeyFromXpub(c.Xpub); err == nil && k.ParentFingerprint == [4]byte{} {
					continue
				}
			}
			filledBy[si] = ci
		}
		if !seated {
			return nil, fmt.Errorf("%w: card %d (%s)", errSeatNoSlot, ci+1, c.Path)
		}
	}

	out := make([]md.ExpandedKey, len(keys))
	copy(out, keys)
	for si := range out {
		ci := filledBy[si]
		if ci < 0 {
			return nil, fmt.Errorf("%w: @%d (%s)", errSeatSlotUnfilled, out[si].Index, out[si].OriginPath)
		}
		k, err := accountKeyFromXpub(cards[ci].Xpub)
		if err != nil {
			return nil, err
		}
		out[si].Xpub = k.Key
		out[si].ParentFingerprint = k.ParentFingerprint
		out[si].XpubPresent = true
	}
	return out, nil
}

// errSeatCardNetwork is the network refusal of one card. who names it: the slot
// it would fill when that is one slot, else its fingerprint, else neither.
// mainnet is the card's network.
type errSeatCardNetwork struct {
	who     string
	mainnet bool
}

func (e errSeatCardNetwork) Error() string {
	return "seat: " + cardNetworkRefusal(e.who, e.mainnet)
}

func seatNetworkError(keys []md.ExpandedKey, c mk.Card) error {
	var slots []uint8
	for _, k := range keys {
		// A path that does not parse leaves the card unnamed by slot.
		if ok, err := slotMatchesCard(k, c); err == nil && ok {
			slots = append(slots, k.Index)
		}
	}
	who := "This key card"
	if len(slots) == 1 {
		who = fmt.Sprintf("The key card for slot @%d", slots[0])
	} else if c.Fingerprint != "" {
		who = "The key card with fingerprint " + c.Fingerprint
	}
	return errSeatCardNetwork{who, composerCardIsMainnet(c)}
}

// slotMatchesCard is the seating's predicate: same origin, and same fingerprint
// when the template declares one.
//
// THE PATHS ARE COMPARED STRUCTURALLY, NOT AS STRINGS, and this is not a
// stylistic choice. `bip32.Path.String()` renders `m/48h/0h/0h/2h` while
// `mk.Card.Path` carries `m/48'/0'/0'/2'` — the same path in two notations. A
// string comparison matches NEITHER card against ANY slot, and the symptom is
// every card refused, which reads as a corrupt card rather than a formatting
// mismatch. `bip32.ParsePath` accepts both spellings, so parsing is exact.
func slotMatchesCard(slot md.ExpandedKey, c mk.Card) (bool, error) {
	cp, err := bip32.ParsePath(c.Path)
	if err != nil {
		return false, fmt.Errorf("seat: card path %q: %w", c.Path, err)
	}
	if len(cp) != len(slot.OriginPath) {
		return false, nil
	}
	for i := range cp {
		if cp[i] != slot.OriginPath[i] {
			return false, nil
		}
	}
	// The fingerprint is checked only when the TEMPLATE declares one. A
	// template may elide fingerprints; requiring the card to match an absent
	// declaration would refuse every card for a legal template.
	if slot.FingerprintPresent {
		if c.Fingerprint == "" {
			return false, nil
		}
		if !equalFingerprint(slot.Fingerprint, c.Fingerprint) {
			return false, nil
		}
	}
	return true, nil
}

func equalFingerprint(want [4]byte, got string) bool {
	const hexDigits = "0123456789abcdef"
	if len(got) != 8 {
		return false
	}
	for i, b := range want {
		if got[i*2] != hexDigits[b>>4] || got[i*2+1] != hexDigits[b&0xf] {
			return false
		}
	}
	return true
}

// sameCardKey reports whether two cards carry the same key, so that one master
// seated at one slot by two scans of the SAME card is not read as a contest.
// The parent fingerprint does not count: a card can state 00000000 for a
// parent that was not known.
func sameCardKey(a, b mk.Card) bool {
	ka, oka := composerKeyMaterial(a.Xpub)
	kb, okb := composerKeyMaterial(b.Xpub)
	return oka && okb && ka == kb
}
