package gui

import (
	"errors"
	"fmt"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip32"
	"seedhammer.com/bip39"
	"seedhammer.com/bundle"
	"seedhammer.com/codex32"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// ─── T6b: derive the operator's leg of a SUPPLIED multisig bundle ────────────
//
// deriveMultisigLeg builds the operator's mk1 (with ties, the wallets it names)
// and ms1 (full only) for the matched slot. The md1 leg is the SUPPLIED chunk
// strings VERBATIM (I-2 — the device never re-encodes a multisig descriptor).
//
// mk1.Path is the matched slot origin (so compactFromXpub's depth/child gate
// passes — the xpub was derived AT this origin). ties come from the caller: an
// md1 cut as a template has no keys to work them out from.
// The card's version is that of the network the wallet's slots name
// (slotsNetwork); net decides only for a wallet none of whose slots has a coin
// type.
// Network is a LABEL only; it is not serialized; mk.Encode refuses it if it
// disagrees with the xpub (T36).
//
// SECURITY: gate m.Valid() before m.Entropy() (which panics on invalid);
// deriveAccountXpub scrubs the seed/master internally; the entropy buffer is
// wiped after ms1 encode.
// b.MS1 is a Go string (codex32.EncodeMS1) and cannot
// be wiped: it is the card's engraved text, not a SPEC_multisig_build_repair
// §4.2 working copy, and this is a non-wiping program (SYSW decision 2).
// The caller scrubs the mnemonic []Word.
var errMultisigInvalidSeed = errors.New("multisig: invalid seed mnemonic")

func deriveMultisigLeg(m bip39.Mnemonic, passphrase string, net *chaincfg.Params, origin bip32.Path, suppliedMd1 []string, ties [][4]byte, full bool) (bundle.Bundle, error) {
	if !m.Valid() {
		return bundle.Bundle{}, errMultisigInvalidSeed
	}

	_, keys, err := md.ExpandWalletPolicyChunks(suppliedMd1)
	if err != nil {
		return bundle.Bundle{}, err
	}
	if n := slotsNetwork(keyPaths(keys)); n != nil {
		net = n
	}
	network := "mainnet"
	if !isMainnet(net) {
		network = "testnet"
	}

	xpub, masterFP, err := deriveAccountXpub(m, passphrase, net, origin)
	if err != nil {
		return bundle.Bundle{}, err
	}

	mk1, err := mk.Encode(mk.Card{
		Network:     network, // LABEL only (not serialized; Encode checks it).
		Path:        origin.String(),
		Fingerprint: fmt.Sprintf("%08x", masterFP),
		WalletTies:  ties,
		Xpub:        xpub,
	})
	if err != nil {
		return bundle.Bundle{}, err
	}

	// md1 leg = the SUPPLIED strings VERBATIM (clone so the caller's slice can't
	// be mutated downstream).
	md1 := append([]string(nil), suppliedMd1...)

	b := bundle.Bundle{MK1: mk1, MD1: md1}
	if full {
		entropy := m.Entropy()
		ms1, err := codex32.EncodeMS1(entropy)
		wipeBytes(entropy)
		if err != nil {
			return bundle.Bundle{}, err
		}
		b.MS1 = ms1
	}
	return b, nil
}
