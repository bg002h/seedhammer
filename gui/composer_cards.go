package gui

import (
	"errors"
	"fmt"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// Minting and re-minting the composer's key cards (SPEC §7d, §7f).
//
// EVERY SEATED SLOT YIELDS A CARD IN FORM B, whatever it was seated from: a
// key: record is MINTED as an mk1, a payload mk1 is RE-MINTED with the composed
// wallet's tie ADDED to the ones it already carries (D3), and a seed-derived
// slot is minted likewise.
//
// mk.Encode is deterministic (mk/encode.go:39), so a re-mint is exact.

// composerMintCard builds the mk1 for one seated slot.
//
// ties are the composed wallet's: none while a slot is unseated, since the tie
// needs every key. untied is for a wallet whose addresses the device cannot
// derive: the holder was told that the card names none (D4).
func composerMintCard(st *composerState, slot uint8, templateChunks []string, ties [][4]byte, untied bool) ([]string, error) {
	if int(slot) >= len(st.assigned) {
		return nil, errors.New("composer: no such slot")
	}
	a := st.assigned[slot]
	if a.src < 0 {
		return nil, fmt.Errorf("composer: slot @%d is unseated and has no card", slot)
	}
	src := st.sources[a.src]
	// A key: record holds an xpub at any path. The card's version is that of the
	// wallet's network, or the device refuses the card at read-back.
	_, keys, err := md.ExpandWalletPolicyChunks(templateChunks)
	if err != nil {
		return nil, err
	}
	network, xpub := "mainnet", a.xpub
	if net := walletNetwork(keyPaths(keys)); !isMainnet(net) {
		network = "testnet"
		if xpub, err = xpubForNetwork(xpub, net); err != nil {
			return nil, err
		}
	}
	card := mk.Card{
		Network:     network, // LABEL only (not serialized; Encode checks it).
		Path:        composerOriginText(a.origin),
		Fingerprint: fmt.Sprintf("%x", a.fingerprint),
		Xpub:        xpub,
	}
	if src.kind == composerSourceCard {
		// RE-MINT: the payload card verbatim, with its own ties, and in its
		// own form of path, where the path it is made at has a short form.
		card = src.card
		card.Path = composerOriginText(a.origin)
		card.ShortPath = card.ShortPath && mk.HasShortPath(card.Path)
	}
	if untied {
		card.WalletTies = nil
	}
	return mk.Encode(mk.AddTies(card, ties...))
}

// xpubForNetwork is the same public key with net's version bytes.
func xpubForNetwork(xpub string, net *chaincfg.Params) (string, error) {
	key, err := hdkeychain.NewKeyFromString(xpub)
	if err != nil {
		return "", err
	}
	if key, err = key.CloneWithVersion(net.HDPublicKeyID[:]); err != nil {
		return "", err
	}
	return key.String(), nil
}

// composerMintCards mints every seated slot's card, in emitted slot order --
// which is the order the census lists them and the order the restore document
// reads.
func composerMintCards(st *composerState, templateChunks []string, ties [][4]byte, untied bool) ([]bundleCard, error) {
	var out []bundleCard
	for i := range st.assigned {
		if st.assigned[i].src < 0 {
			continue
		}
		strs, err := composerMintCard(st, uint8(i), templateChunks, ties, untied)
		if err != nil {
			return nil, err
		}
		var notes []string
		if src := st.sources[st.assigned[i].src]; src.kind == composerSourceCard && len(src.card.WalletTies) == 0 && len(ties) > 0 {
			notes = tiedCardLines(ties[0])
		}
		out = append(out, bundleCard{
			notes:   notes,
			kind:    cardMK1,
			label:   fmt.Sprintf("mk1 key @%d", i),
			strings: strs,
			summary: composerOriginText(st.assigned[i].origin),
		})
	}
	return out, nil
}

func composerTestNetwork(templateChunks []string) bool {
	_, keys, err := md.ExpandWalletPolicyChunks(templateChunks)
	return err == nil && !isMainnet(walletNetwork(keyPaths(keys)))
}
