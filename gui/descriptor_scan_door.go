package gui

import (
	"fmt"
	"slices"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/address"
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
		if sysw.PathsInDoubt(d) && !composerReadScreen(ctx, th, "Paths on the plate", platePathLines(d)) {
			return
		}
		descriptorFlow(ctx, th, d)
		return
	}
	if text := descriptorRefusalText(r, d); text != "" {
		showError(ctx, th, "Wallet refused", text)
	}
}

// platePathLines is the origin of each key as the plate will say it, the keys in
// the order of the plate.
func platePathLines(d *bip380.Descriptor) []string {
	lines := []string{"Compare these paths with your wallet before you engrave."}
	for i, k := range d.Keys {
		// As bip380 writes it: a zero fingerprint stands only before a path.
		if k.MasterFingerprint == 0 && (!k.ZeroOrigin || len(k.DerivationPath) == 0) {
			continue
		}
		lines = append(lines, fmt.Sprintf("Key %d: [%.8x%s]", i+1, k.MasterFingerprint, k.DerivationPath.Encode()))
	}
	return lines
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
	a, b, dup := sameKeySlots(keys)
	if !dup {
		return ""
	}
	return fmt.Sprintf("Slots @%d and @%d hold the same key. This policy names %d cosigners "+
		"but one of them holds two seats.", a, b, tpl.N)
}

// sameKeySlots is the first pair of slots that give one public key at the same
// chain and address index (address.DerivesSameKey).
//
// It compares the steps the card holds, chain by chain, so it also answers for
// steps that this device derives no address from: a plate is cut from those too.
// One person with several keys, and one xpub at steps that never meet, are no such
// pair (F-218).
func sameKeySlots(keys []md.ExpandedKey) (a, b uint8, dup bool) {
	for i, k := range keys {
		for _, other := range keys[i+1:] {
			if k.XpubPresent && other.XpubPresent && slotsMeet(k, other) {
				return k.Index, other.Index, true
			}
		}
	}
	return 0, 0, false
}

// slotsMeet asks the one rule for each chain that both slots have.
func slotsMeet(a, b md.ExpandedKey) bool {
	for chain := 0; ; chain++ {
		ka, oka := slotAtChain(a, chain)
		kb, okb := slotAtChain(b, chain)
		if !oka || !okb {
			return false
		}
		if address.DerivesSameKey(ka, kb) {
			return true
		}
		if !a.UseSite.HasMultipath && !b.UseSite.HasMultipath {
			return false // every chain is the first one
		}
	}
}

// slotAtChain is a slot's key with the steps it takes on one chain, or !ok when it
// has no such chain. A slot without alternatives takes its steps on every chain.
func slotAtChain(k md.ExpandedKey, chain int) (bip380.Key, bool) {
	at := bip380.Key{
		Network:   &chaincfg.MainNetParams, // an ExtendedKey needs one; no step reads it
		KeyData:   k.Xpub[32:],
		ChainCode: k.Xpub[:32],
	}
	if k.UseSite.HasMultipath {
		if chain >= len(k.UseSite.Multipath) {
			return bip380.Key{}, false
		}
		alt := k.UseSite.Multipath[chain]
		at.Children = append(at.Children, bip380.Derivation{
			Type:     bip380.ChildDerivation,
			Index:    alt.Value &^ hdkeychain.HardenedKeyStart,
			Hardened: alt.Hardened || alt.Value >= hdkeychain.HardenedKeyStart,
		})
	}
	at.Children = append(at.Children, bip380.Derivation{
		Type:     bip380.WildcardDerivation,
		Hardened: k.UseSite.WildcardHardened,
	})
	return at, true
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

// presentCardKeys fills each slot that one of cards matches. The cards have been
// through seatKeyCards, which refuses two keys for one slot.
func presentCardKeys(slots []md.ExpandedKey, cards []mk.Card) []md.ExpandedKey {
	keys := slices.Clone(slots)
	for i := range keys {
		for _, c := range cards {
			if ok, err := slotMatchesCard(keys[i], c); err != nil || !ok {
				continue
			}
			k, err := accountKeyFromXpub(c.Xpub)
			if err != nil {
				continue
			}
			keys[i].Xpub = k.Key
			keys[i].ParentFingerprint = k.ParentFingerprint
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
