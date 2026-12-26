// package address derives recieve and change addresses from
// output descriptors.
package address

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"

	"github.com/btcsuite/btcd/address/v2"
	"github.com/btcsuite/btcd/btcec/v2/schnorr"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"github.com/btcsuite/btcd/txscript/v2"
	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	"seedhammer.com/bip380"
)

// Change derives the change address at index. A descriptor none of whose keys
// has a multipath (range) step has no change chain, and Change refuses it with
// ErrNoChangeChain rather than deriving the receive address again.
func Change(desc *bip380.Descriptor, index uint32) (string, error) {
	if desc == nil || len(desc.Keys) == 0 {
		return "", ErrUnsupported
	}
	if !HasChangeChain(desc.Keys) {
		return "", ErrNoChangeChain
	}
	return addressAt(desc, index, true)
}

// ErrNoChangeChain: no key has a multipath step, so there is no change chain.
var ErrNoChangeChain = errors.New("address: no change chain (no key has a <0;1> multipath step)")

// HasChangeChain reports whether any key's derivation, as derivePubKey sees it
// (an empty one is <0;1>/*), has a range step, i.e. whether chain 1 exists.
//
// THE RUST PRIMARY'S RULE (md-codec 0.48.7 check_chain_in_range): a chain is
// refused at or beyond the widest multipath alt-count across all keys, a key
// with no multipath counting as 1. derivePubKey consults `change` only on a
// range step, so for keys written `@N/*` the change chain derived exactly the
// receive addresses and a screen titled them "Change addresses" (bug hunt
// 2026-11-25 SH#6). A key without a range step beside one that has it still
// ignores `change`, as in Rust, where its derivation path is empty.
func HasChangeChain(keys []bip380.Key) bool {
	for _, k := range keys {
		for _, c := range effectiveChildren(k) {
			if c.Type == bip380.RangeDerivation {
				return true
			}
		}
	}
	return false
}

func Receive(desc *bip380.Descriptor, index uint32) (string, error) {
	return addressAt(desc, index, false)
}

func Supported(desc *bip380.Descriptor) bool {
	_, err := Receive(desc, 0)
	return !errors.Is(err, errUnsupported) && !errors.Is(err, ErrUnsupported)
}

var errUnsupported = errors.New("unsupported descriptor")

// Errors returned by Find. ErrUnsupported is the exported counterpart to the
// internal errUnsupported, returned for a keyless descriptor.
var (
	ErrUnsupported      = errors.New("address: unsupported descriptor")
	ErrAddrUnparseable  = errors.New("address: candidate is not a valid address")
	ErrAddrWrongNetwork = errors.New("address: candidate is for a different network")
)

// addrFindMaxGap bounds the per-chain gap scan (mirrors gui.addrMaxIndex+1;
// defined here because package address cannot import package gui).
const addrFindMaxGap uint32 = 50

// Find scans the descriptor's receive then change ranges [0,gap) for an address
// equal to candidate. chain is 0 (receive) or 1 (change). Panic-safe / total:
// returns a typed error (never panics) for a keyless/unsupported descriptor, an
// unparseable candidate, or a wrong-network candidate; propagates any per-index
// derivation error rather than masking it as a non-match.
func Find(desc *bip380.Descriptor, candidate string, gap uint32) (chain int, index uint32, found bool, err error) {
	if len(desc.Keys) == 0 { // R0-I1: guard before desc.Keys[0]/Supported (both panic on keyless).
		return 0, 0, false, ErrUnsupported
	}
	if gap == 0 || gap > addrFindMaxGap {
		gap = addrFindMaxGap
	}
	net := desc.Keys[0].Network
	// NOTE: within package `address`, the btcd parser github.com/btcsuite/btcd/address/v2
	// is imported under its own name `address`, so this is `address.DecodeAddress`
	// (a bare `DecodeAddress` is undefined here — R1-M1).
	want, derr := address.DecodeAddress(candidate, net)
	if derr != nil {
		return 0, 0, false, ErrAddrUnparseable
	}
	if !want.IsForNet(net) {
		return 0, 0, false, ErrAddrWrongNetwork
	}
	wantStr := want.String()
	for i := uint32(0); i < gap; i++ {
		got, e := Receive(desc, i) // R0-I2: propagate, don't compare "" silently.
		if e != nil {
			return 0, 0, false, e
		}
		if got == wantStr {
			return 0, i, true, nil
		}
	}
	if !HasChangeChain(desc.Keys) {
		// No change chain to scan (SH#6): Change would refuse, and a receive
		// match has already been ruled out above.
		return 0, 0, false, nil
	}
	for i := uint32(0); i < gap; i++ {
		got, e := Change(desc, i)
		if e != nil {
			return 0, 0, false, e
		}
		if got == wantStr {
			return 1, i, true, nil
		}
	}
	return 0, 0, false, nil
}

func addressAt(desc *bip380.Descriptor, index uint32, change bool) (string, error) {
	if desc == nil || len(desc.Keys) == 0 {
		return "", ErrUnsupported
	}
	var addr address.Address
	var network *chaincfg.Params
	switch desc.Type {
	case bip380.SortedMulti:
		var keys []*address.AddressPubKey
		for _, k := range desc.Keys {
			pub, err := derivePubKey(k, index, change)
			if err != nil {
				return "", fmt.Errorf("address: %w", err)
			}
			if network != nil && k.Network != network {
				return "", fmt.Errorf("address: multisig descriptor mixes networks: %w", errUnsupported)
			}
			network = k.Network
			addrPub, err := address.NewAddressPubKey(pub.SerializeCompressed(), network)
			if err != nil {
				return "", fmt.Errorf("address: %w", err)
			}
			keys = append(keys, addrPub)
		}
		script, err := sortedMultisigScript(keys, desc.Threshold)
		if err != nil {
			return "", fmt.Errorf("address: %w", err)
		}
		switch desc.Script {
		case bip380.P2SH:
			addr, err = address.NewAddressScriptHash(script, network)
		case bip380.P2WSH, bip380.P2SH_P2WSH:
			hash := sha256.Sum256(script)
			addr, err = address.NewAddressWitnessScriptHash(hash[:], network)
		default:
			return "", fmt.Errorf("address: multisig script: %s: %w", desc.Script, errUnsupported)
		}
		if err != nil {
			return "", fmt.Errorf("address: %w", err)
		}
	case bip380.Singlesig:
		k := desc.Keys[0]
		network = k.Network
		pub, err := derivePubKey(k, index, change)
		if err != nil {
			return "", fmt.Errorf("address: %w", err)
		}
		switch desc.Script {
		case bip380.P2PKH:
			pkHash := address.Hash160(pub.SerializeCompressed())
			addr, err = address.NewAddressPubKeyHash(pkHash, network)
		case bip380.P2WPKH, bip380.P2SH_P2WPKH:
			pkHash := address.Hash160(pub.SerializeCompressed())
			addr, err = address.NewAddressWitnessPubKeyHash(pkHash, network)
		case bip380.P2TR:
			tkey := txscript.ComputeTaprootKeyNoScript(pub)
			addr, err = address.NewAddressTaproot(schnorr.SerializePubKey(tkey), network)
		default:
			return "", fmt.Errorf("address: singlesig script: %s: %w", desc.Script, errUnsupported)
		}
		if err != nil {
			return "", fmt.Errorf("address: %w", err)
		}
	default:
		return "", fmt.Errorf("address: descriptor: %w", errUnsupported)
	}
	// Derive wrapped address types.
	switch desc.Script {
	case bip380.P2SH_P2WPKH, bip380.P2SH_P2WSH:
		script, err := txscript.PayToAddrScript(addr)
		if err != nil {
			return "", fmt.Errorf("address: %w", err)
		}
		addr, err = address.NewAddressScriptHash(script, network)
		if err != nil {
			return "", fmt.Errorf("address: %w", err)
		}
	}
	return addr.String(), nil
}

// sortedMultisigScript returns the threshold-of-len(keys) multisig script with
// the keys in BIP-67 order: ascending lexicographic by compressed public key.
// It sorts keys in place.
//
// Split out of addressAt so that BIP-67's published vectors can drive the
// ordering rule directly (bip_vectors_test.go). Those vectors are raw public
// keys, which no descriptor this device parses can carry, so without a seam
// here the only conformance check possible would be a re-implementation of this
// function next to it — and a wrong sort is a wrong address with no other
// symptom.
func sortedMultisigScript(keys []*address.AddressPubKey, threshold int) ([]byte, error) {
	slices.SortFunc(keys, func(addr1, addr2 *address.AddressPubKey) int {
		return bytes.Compare(addr1.PubKey().SerializeCompressed(), addr2.PubKey().SerializeCompressed())
	})
	return txscript.MultiSigScript(keys, threshold)
}

// defaultChildren is the derivation derivePubKey applies to a key that carries
// none of its own: BIP-388's <0;1>/*.
//
// A PACKAGE-LEVEL VALUE, not an append inside derivePubKey, so that the
// normalisation has ONE home. DerivesSameKey below has to apply exactly the
// same default or it compares the spelling of a key expression against the
// meaning of another, and a package-level slice also costs derivePubKey the
// allocation the append used to make on every keyless-children derivation.
var defaultChildren = []bip380.Derivation{
	{Type: bip380.RangeDerivation, Index: 0, End: 1},
	{Type: bip380.WildcardDerivation},
}

// effectiveChildren is a key's derivation as derivePubKey sees it.
func effectiveChildren(k bip380.Key) []bip380.Derivation {
	if len(k.Children) == 0 {
		return defaultChildren
	}
	return k.Children
}

// WithPaths returns desc with defaultChildren written out on every key that
// names no path, so that its text says the path its addresses use, and reports
// whether any key named none. desc itself is not changed.
func WithPaths(desc *bip380.Descriptor) (*bip380.Descriptor, bool) {
	bare := func(k bip380.Key) bool { return len(k.Children) == 0 }
	if !slices.ContainsFunc(desc.Keys, bare) {
		return desc, false
	}
	full := *desc
	full.Keys = slices.Clone(desc.Keys)
	for i, k := range full.Keys {
		full.Keys[i].Children = slices.Clone(effectiveChildren(k))
	}
	return &full, true
}

// resolveChild is the child number written at this element for this chain, and
// whether the element is the wildcard, whose child number is the address index.
//
// It reads what is WRITTEN, for any numbers of a tuple and for a hardened step
// too, so it also answers for keys that derivePubKey refuses.
func resolveChild(c bip380.Derivation, change bool) (id uint32, wildcard bool) {
	if c.Type == bip380.RangeDerivation && change {
		return c.End, false
	}
	return c.Index, c.Type == bip380.WildcardDerivation
}

// DerivesSameKey reports whether two key expressions put the SAME public key at
// one address index of one chain. A key that names a child where the other has
// its wildcard meets it at that one index: A/<0;1> is A/* at index 0.
//
// THE QUESTION A DUPLICATE-KEY RULE MUST ASK, answered here rather than by its
// caller, because the answer depends on derivePubKey's normalisations and those
// live in this file. A caller comparing struct fields compares the SPELLING of
// an expression; two spellings that derive identically compare unequal that
// way (F-530 review C-1), and each one walks a refusal that exists to protect
// funds:
//
//	A            vs A/<0;1>/*   the empty default, materialised
//	A/0/*        vs A/<0;1>/*   equal on the RECEIVE chain, which is the one funded
//	(A/0)/*      vs A/<0;1>/*   an xpub made from the other one, whose path meets it
//
// IT IS THE ONE RULE, also for a wallet card, whose steps hold any number of
// alternatives with any values: gui.sameKeySlots asks it once for each chain,
// with that chain's alternative as a fixed step (sh-same-key-unusual-steps).
//
// A HARDENED STEP below an extended public key cannot be derived, so it is
// compared as written: the same xpub with the same steps is the same key. A
// hardened step and a plain one never meet, whatever their numbers. Of an xpub
// and another one made from it THROUGH a hardened step nobody can tell without
// the private key; they count as two keys.
//
// EITHER CHAIN, not both. The second row above collides only on receive -- and
// receive is the chain an operator funds and the chain descriptorAddressFlow
// opens on, so a collision there is the whole harm even when change differs.
//
// ORIGIN METADATA IS NOT COMPARED, and that is deliberate rather than an
// oversight: MasterFingerprint and DerivationPath record where an xpub came
// from, never reach the script, and do not participate in CKDpub. Two seats
// labelled with different origins still push identical bytes -- which is what a
// coordinator bug producing this shape would plausibly do, so comparing them
// would build a predicate that misses the defect exactly when it is most
// likely. TestDerivesSameKeyIgnoresOriginMetadata pins it.
func DerivesSameKey(a, b bip380.Key) bool {
	ac, bc := effectiveChildren(a), effectiveChildren(b)
	if len(ac) < len(bc) {
		a, b, ac, bc = b, a, bc, ac
	}
	more := len(ac) - len(bc) // the steps that a is written above b
	sameKey := bytes.Equal(a.KeyData, b.KeyData) && bytes.Equal(a.ChainCode, b.ChainCode)
	if more == 0 && !sameKey {
		return false
	}
	for _, change := range [...]bool{false, true} {
		if stepsMeet(ac[more:], bc, change) && (more == 0 || derivesTo(a, ac[:more], change, b)) {
			return true
		}
	}
	return false
}

// stepsMeet reports whether two lists of steps of one length are the same on
// this chain at some address index.
func stepsMeet(a, b []bip380.Derivation, change bool) bool {
	var index uint32 // where a wildcard meets a child number
	fixed := false
	for i := range a {
		aid, awild := resolveChild(a[i], change)
		bid, bwild := resolveChild(b[i], change)
		switch {
		case a[i].Hardened != b[i].Hardened:
			return false
		case awild && bwild:
		case !awild && !bwild:
			if aid != bid {
				return false
			}
		default:
			at := bid
			if bwild {
				at = aid
			}
			if fixed && at != index {
				return false
			}
			index, fixed = at, true
		}
	}
	return true
}

// derivesTo reports whether the steps below a's xpub give b's.
func derivesTo(a bip380.Key, steps []bip380.Derivation, change bool, b bip380.Key) bool {
	xpub := a.ExtendedKey()
	for _, s := range steps {
		id, wild := resolveChild(s, change)
		if wild || s.Hardened {
			return false
		}
		var err error
		if xpub, err = xpub.Derive(id); err != nil {
			return false
		}
	}
	pub, err := xpub.ECPubKey()
	return err == nil && bytes.Equal(pub.SerializeCompressed(), b.KeyData) && bytes.Equal(xpub.ChainCode(), b.ChainCode)
}

func derivePubKey(k bip380.Key, index uint32, change bool) (*secp256k1.PublicKey, error) {
	children := effectiveChildren(k)
	// A pre-scan, so this error wins over a later element's plain error. A hardened step below an
	// extended public key cannot be derived (BIP-32 CKDpub has no hardened case).
	seenRange := false
	for i, c := range children {
		// BIP380 permits only a final wildcard. BIP389 permits one tuple.
		if c.Type == bip380.WildcardDerivation && i != len(children)-1 {
			return nil, fmt.Errorf("nonfinal wildcard: %w", errUnsupported)
		}
		if c.Type == bip380.RangeDerivation {
			if seenRange {
				return nil, fmt.Errorf("multiple range steps: %w", errUnsupported)
			}
			seenRange = true
		}
		if c.Hardened {
			return nil, fmt.Errorf("hardened use-site path element: %w", errUnsupported)
		}
	}
	xpub := k.ExtendedKey()
	for _, c := range children {
		var id uint32
		switch c.Type {
		case bip380.ChildDerivation:
			id = c.Index
		case bip380.RangeDerivation:
			if c.End != c.Index+1 {
				return nil, errors.New("unsupported range path element")
			}
			id = c.Index
			if change {
				id = c.End
			}
		case bip380.WildcardDerivation:
			id = index
		default:
			return nil, errors.New("unsupported path element")
		}
		child, err := xpub.Derive(id)
		if err != nil {
			return nil, err
		}
		xpub = child
	}
	return xpub.ECPubKey()
}
