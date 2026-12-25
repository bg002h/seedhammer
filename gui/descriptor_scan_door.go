package gui

import (
	"errors"
	"fmt"
	"slices"

	"seedhammer.com/bip380"
	"seedhammer.com/md"
	"seedhammer.com/mk"
	"seedhammer.com/sysw"
)

// The NFC scan door asks the payload door's whole admission
// (sysw.AdmitDescriptor, sh-scan-door-other-conjuncts-audit). A descriptor that
// is not a wallet form this device reads is "Unknown format", as sysw makes it
// ClassUnknown (sweep-1122 EN-Q7). One that is such a form and fails a check is
// refused by name: the holder has to know not to use it.

// descriptorScanRead reports whether the scan door answers for d at all.
func descriptorScanRead(d *bip380.Descriptor) bool {
	r := sysw.AdmitDescriptor(d)
	return r == sysw.Admitted || descriptorRefusalText(r, d) != ""
}

// descriptorScanFlow opens an admitted descriptor, or says why it is refused.
func descriptorScanFlow(ctx *Context, th *Colors, d *bip380.Descriptor) {
	r := sysw.AdmitDescriptor(d)
	if r == sysw.Admitted {
		descriptorFlow(ctx, th, d)
		return
	}
	if text := descriptorRefusalText(r, d); text != "" {
		showError(ctx, th, "Wallet refused", text)
	}
}

// md1WalletRefusal is the sentence for a wallet card whose descriptor the
// admission refuses, or "". A card that has no such descriptor (key-less, or a
// policy that is not one of its forms) is not judged here.
func md1WalletRefusal(tpl md.Template, keys []md.ExpandedKey) string {
	desc, status := expandedToDescriptor(tpl, keys)
	if status != expandOK {
		return ""
	}
	r := sysw.AdmitDescriptor(desc)
	if r == sysw.Admitted {
		return ""
	}
	if text := descriptorRefusalText(r, desc); text != "" {
		return text
	}
	return descriptorRefusedOther
}

// duplicateSeatText is the refusal of a wallet that seats one key twice (F-218),
// or "".
func duplicateSeatText(tpl md.Template, keys []md.ExpandedKey) string {
	a, b, dup := md.DuplicateKeySlots(keys)
	if !dup {
		return ""
	}
	return fmt.Sprintf("Slots @%d and @%d hold the same key. This policy names %d cosigners "+
		"but one of them holds two seats.", a, b, tpl.N)
}

// suppliedWalletRefusal is the sentence for a wallet card, made elsewhere, that
// this device does not engrave, or "". Every road from such a card to a plate
// asks it before a seed is typed or a plate is cut.
func suppliedWalletRefusal(tpl md.Template, keys []md.ExpandedKey) string {
	if text := duplicateSeatText(tpl, keys); text != "" {
		return text
	}
	return md1WalletRefusal(tpl, keys)
}

// cardsWalletRefusal is suppliedWalletRefusal for the md1 cards of cards, or "".
// A key-less policy is asked with the keys of its key cards. An md1 that does
// not expand is not judged here.
func cardsWalletRefusal(cards []bundleCard) string {
	for _, c := range cards {
		if c.kind != cardMD1 {
			continue
		}
		tpl, keys, err := md1Expand(c.strings)
		if err != nil {
			continue
		}
		if templateIsKeyless(keys) {
			seated, text := seatedCardKeys(c.strings, keys, cards)
			if text != "" {
				return text
			}
			if seated != nil {
				keys = seated
			}
		}
		if text := suppliedWalletRefusal(tpl, keys); text != "" {
			return text
		}
	}
	return ""
}

// seatedCardKeys seats the key cards of a key-less policy as Wallet Policy does,
// and gives the sentence of a seating that it refuses. cards may hold the key
// cards of other wallets: only those that name this policy are seated. When they
// are not all there, the keys are those of the cards that are, so that one key
// at two slots is still refused. slots are the policy's keys without them.
func seatedCardKeys(md1 []string, slots []md.ExpandedKey, cards []bundleCard) ([]md.ExpandedKey, string) {
	stub, err := md.FormAwareStubChunks(md1)
	if err != nil {
		return nil, ""
	}
	var own []mk.Card
	for _, c := range cards {
		if c.kind != cardMK1 {
			continue
		}
		if card, err := mk.Decode(c.strings); err == nil && hasStub(card.Stubs, stub) {
			own = append(own, card)
		}
	}
	if len(own) == 0 {
		return nil, ""
	}
	keys, err := seatKeyCards(md1, own)
	switch {
	case errors.Is(err, errSeatSlotUnfilled):
		return presentCardKeys(slots, own), ""
	case err != nil:
		return nil, seatRefusalMessage(err).Error()
	}
	return keys, ""
}

// presentCardKeys fills each slot that one of cards matches. The cards have been
// through seatKeyCards, which refuses two keys for one slot.
func presentCardKeys(slots []md.ExpandedKey, cards []mk.Card) []md.ExpandedKey {
	keys := slices.Clone(slots)
	for i := range keys {
		for _, c := range cards {
			if ok, err := slotMatchesCard(keys[i], c); err != nil || !ok {
				continue
			}
			cc, pk, _, err := decodeXpubBytes(c.Xpub)
			if err != nil {
				continue
			}
			copy(keys[i].Xpub[:32], cc[:])
			copy(keys[i].Xpub[32:], pk[:])
			keys[i].XpubPresent = true
			break
		}
	}
	return keys
}

// descriptorRefusalText is the sentence for a refusal, or "" for the ones that
// read as "Unknown format". The threshold conjunct has none: the parsers refuse
// a threshold out of range before any door sees it.
func descriptorRefusalText(r sysw.Refusal, d *bip380.Descriptor) string {
	switch r {
	case sysw.RefusedKeyCount:
		return descriptorRefusedKeyCount(len(d.Keys), sysw.MaxKeys(d))
	case sysw.RefusedNetwork:
		return descriptorRefusedNetworks
	case sysw.RefusedOrigin:
		for i, k := range d.Keys {
			if k.MasterFingerprint != 0 && len(k.DerivationPath) == 0 {
				return descriptorRefusedOrigin(i + 1)
			}
		}
	case sysw.RefusedKeyIdentity:
		if i, j, ok := descriptorRepeatsAKey(d); ok {
			return descriptorRefusedDuplicate(i+1, j+1)
		}
		return descriptorRefusedOriginClash
	}
	return ""
}

func descriptorRefusedKeyCount(n, max int) string {
	return fmt.Sprintf("%d keys is too many for this script (at most %d): money sent to it could never be spent. Make a wallet with fewer keys.", n, max)
}

func descriptorRefusedOrigin(key int) string {
	return fmt.Sprintf("Key %d has a fingerprint and no derivation path. Export the wallet again with the path of every key.", key)
}

func descriptorRefusedDuplicate(a, b int) string {
	return fmt.Sprintf("Keys %d and %d are one key, so fewer signers can spend than the wallet says. Make it again with a different key in each.", a, b)
}

const (
	descriptorRefusedOther       = "This device cannot derive the addresses of this wallet, so do not engrave it here."
	descriptorRefusedNetworks    = "This wallet mixes mainnet and test-network keys. Make it again with keys of one network."
	descriptorRefusedOriginClash = "Two different keys claim one fingerprint and path. Export the wallet again from the program that holds the keys."
)
