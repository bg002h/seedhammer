package md

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"

	btcaddr "github.com/btcsuite/btcd/address/v2"
	"github.com/btcsuite/btcd/btcec/v2/schnorr"
	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/txscript/v2"
	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	"seedhammer.com/address"
)

// The wallet tie of a key card: four bytes that name a wallet
// (SPEC_mk1_optional_wallet_tie_v0_4 section 3.2; the counterpart of md-codec's
// tie.rs, held to it by testdata/tie-vectors-mk1-v0_4.tsv).
//
//	tie = first 4 bytes of SHA-256(
//	  "mk1 wallet tie" || a || len(S1) || S1 || ... || len(Sa) || Sa || n || K1 || ... || Kn )
//
// S1 to Sa are one scriptPubKey for each alternative of the multipath, in
// written order. In each, every key is taken at index 0, but the keys of a
// sortedmulti or sortedmulti_a at index 1, in the ascending order they have
// there (a multisig whose keys are all one derived key: at index 0). K is the 65
// bytes chain code || public key of the key in every @N place, each once, in
// ascending order, without keys whose public key is the NUMS point.
//
// It is a name, not a proof. It does not depend on fingerprints, written key
// paths or the network.
const walletTieDomain = "mk1 wallet tie"

// WalletTieKeysMissingError: the tie of a wallet needs every key, and place Idx
// is the first without one.
type WalletTieKeysMissingError struct{ Idx uint8 }

func (e *WalletTieKeysMissingError) Error() string {
	return fmt.Sprintf("md: no key for @%d, so the wallet has no name yet", e.Idx)
}

// ErrWalletTieNoAddress: this device can work out no script for the wallet from
// its public keys. md-codec can for a few more (andor), so a wallet without a tie
// here may have one there; two ties never differ.
var ErrWalletTieNoAddress = errors.New("md: the wallet's first address cannot be worked out")

// WalletTie is the tie of a wallet card that holds its keys.
func WalletTie(strs []string) ([4]byte, error) { return WalletTieWithKeys(strs, nil) }

// WalletTieWithKeys is the tie of the wallet that a card makes with keys in its
// places. A key that the card holds itself stays. The error is a
// *WalletTieKeysMissingError, ErrWalletTieNoAddress, or that of a card that
// cannot be read.
func WalletTieWithKeys(strs []string, keys []ExpandedKey) (tie [4]byte, err error) {
	d, err := decodeCard(strs)
	if err != nil {
		return tie, err
	}
	pre, err := walletTiePreimage(d, keys)
	if err != nil {
		return tie, err
	}
	sum := sha256.Sum256(pre)
	copy(tie[:], sum[:4])
	return tie, nil
}

// decodeCard reads an md1 card in either form it can have: a chunk set, or one
// standalone string.
func decodeCard(strs []string) (*descriptor, error) {
	if len(strs) == 1 {
		if h, err := ParseChunkHeader(strs[0]); err == nil && !h.Chunked {
			return decodeString(strs[0])
		}
	}
	return Reassemble(strs)
}

// walletTiePreimage is what the tie is the hash of.
func walletTiePreimage(d *descriptor, beside []ExpandedKey) ([]byte, error) {
	keys := make([][65]byte, d.n)
	for idx := range keys {
		i := uint8(idx)
		if hasXpub(d, i) {
			keys[idx] = xpubBytesFor(d, i)
			continue
		}
		at := slices.IndexFunc(beside, func(k ExpandedKey) bool { return k.Index == i && k.XpubPresent })
		if at < 0 {
			return nil, &WalletTieKeysMissingError{Idx: i}
		}
		keys[idx] = beside[at].Xpub
	}

	// The converter's own refusals, on the tree as it is written and on the one
	// that is hashed: a tree they refuse has no script in md-codec either.
	if !treeConverts(d.tree, false) || !treeConverts(unsortedTree(d.tree), false) {
		return nil, ErrWalletTieNoAddress
	}
	sites := make([]useSitePath, d.n)
	alternatives := 1
	for idx := range sites {
		u := resolveUseSiteRaw(d, uint8(idx))
		if u.wildcardHardened || slices.ContainsFunc(u.multipath, func(a alternative) bool { return a.hardened }) {
			return nil, ErrWalletTieNoAddress
		}
		if u.hasMultipath {
			alternatives = max(alternatives, len(u.multipath))
		}
		sites[idx] = u
	}

	out := append([]byte(walletTieDomain), byte(alternatives))
	for alt := range alternatives {
		spk, err := tieScript(d.tree, keys, sites, alt)
		if err != nil {
			return nil, ErrWalletTieNoAddress
		}
		out = append(out, byte(len(spk)))
		out = append(out, spk...)
	}

	keys = slices.DeleteFunc(keys, func(k [65]byte) bool { return [33]byte(k[32:]) == numsHCompressed })
	slices.SortFunc(keys, func(a, b [65]byte) int { return bytes.Compare(a[:], b[:]) })
	keys = slices.Compact(keys)
	out = append(out, byte(len(keys)))
	for _, k := range keys {
		out = append(out, k[:]...)
	}
	return out, nil
}

// unsortedTree is n with each sorted multisig written as an unsorted one.
func unsortedTree(n node) node {
	switch b := n.body.(type) {
	case multiKeysBody:
		switch n.tag {
		case tagSortedMulti:
			n.tag = tagMulti
		case tagSortedMultiA:
			n.tag = tagMultiA
		}
	case childrenBody:
		n.body = childrenBody{children: unsortedChildren(b.children)}
	case variableBody:
		n.body = variableBody{k: b.k, children: unsortedChildren(b.children)}
	case trBody:
		if b.tree != nil {
			t := unsortedTree(*b.tree)
			b.tree = &t
			n.body = b
		}
	}
	return n
}

func unsortedChildren(children []node) []node {
	out := make([]node, len(children))
	for i, c := range children {
		out[i] = unsortedTree(c)
	}
	return out
}

// tieKeys derives the keys of one alternative, each once.
type tieKeys struct {
	account []*hdkeychain.ExtendedKey // after the alternative's step
	at      [2]map[uint8][]byte       // by index 0 or 1, as the script writes them
	xonly   bool
}

func tieChild(k *hdkeychain.ExtendedKey, i uint32) (*hdkeychain.ExtendedKey, error) {
	if i >= hdkeychain.HardenedKeyStart {
		return nil, ErrWalletTieNoAddress
	}
	return k.Derive(i)
}

func tieAccountKey(k [65]byte) *hdkeychain.ExtendedKey {
	return hdkeychain.NewExtendedKey(make([]byte, 4), slices.Clone(k[32:]), slices.Clone(k[:32]), make([]byte, 4), 0, 0, false)
}

func (t *tieKeys) pub(idx uint8, index uint32) (*secp256k1.PublicKey, error) {
	if int(idx) >= len(t.account) {
		return nil, ErrWalletTieNoAddress
	}
	k, err := tieChild(t.account[idx], index)
	if err != nil {
		return nil, err
	}
	return k.ECPubKey()
}

// fill derives the keys of places at index into t.at[index].
func (t *tieKeys) fill(places []uint8, index uint32) error {
	for _, idx := range places {
		if _, ok := t.at[index][idx]; ok {
			continue
		}
		pub, err := t.pub(idx, index)
		if err != nil {
			return err
		}
		if t.xonly {
			t.at[index][idx] = schnorr.SerializePubKey(pub)
		} else {
			t.at[index][idx] = pub.SerializeCompressed()
		}
	}
	return nil
}

// oneKey reports whether the keys at places are one and the same derived key.
// Its order then says nothing, so it is taken at index 0 too.
func (t *tieKeys) oneKey(places []uint8) bool {
	first := t.account[places[0]]
	for _, idx := range places[1:] {
		k := t.account[idx]
		a, erra := first.ECPubKey()
		b, errb := k.ECPubKey()
		if erra != nil || errb != nil || !a.IsEqual(b) || !bytes.Equal(first.ChainCode(), k.ChainCode()) {
			return false
		}
	}
	return true
}

// tieScript is S of one alternative.
func tieScript(tree node, keys [][65]byte, sites []useSitePath, alt int) ([]byte, error) {
	t := &tieKeys{at: [2]map[uint8][]byte{{}, {}}, xonly: tree.tag == tagTr}
	for idx, k := range keys {
		acc := tieAccountKey(k)
		// A key without a multipath is the same in every alternative.
		if u := sites[idx]; u.hasMultipath {
			if alt >= len(u.multipath) {
				return nil, ErrWalletTieNoAddress
			}
			var err error
			if acc, err = tieChild(acc, u.multipath[alt].value); err != nil {
				return nil, err
			}
		}
		t.account = append(t.account, acc)
	}
	// A sorted multisig is given its keys when it is written; the rest are at index 0.
	if err := t.fill(unsortedPlaces(tree), 0); err != nil {
		return nil, err
	}
	var sortErr error
	env := emitEnv{keys: t.at[0], tap: t.xonly, sortedKeys: func(places []uint8) map[uint8][]byte {
		index := uint32(1)
		if t.oneKey(places) {
			index = 0
		}
		if err := t.fill(places, index); err != nil {
			sortErr = err
		}
		return t.at[index]
	}}
	spk, err := tieRootScript(tree, t, env, keys, alt)
	if err != nil {
		return nil, err
	}
	return spk, sortErr
}

// unsortedPlaces are the places that a script holds outside a sorted multisig.
func unsortedPlaces(root node) []uint8 {
	var out []uint8
	work := []node{root}
	for len(work) > 0 {
		n := work[len(work)-1]
		work = work[:len(work)-1]
		switch b := n.body.(type) {
		case keyArgBody:
			out = append(out, b.index)
		case multiKeysBody:
			if n.tag != tagSortedMulti && n.tag != tagSortedMultiA {
				out = append(out, b.indices...)
			}
		case childrenBody:
			work = append(work, b.children...)
		case variableBody:
			work = append(work, b.children...)
		case trBody:
			if b.tree != nil {
				work = append(work, *b.tree)
			}
		}
	}
	return out
}

func tieRootScript(tree node, t *tieKeys, env emitEnv, keys [][65]byte, alt int) ([]byte, error) {
	switch tree.tag {
	case tagPkh:
		script := []byte{}
		b := tree.body.(keyArgBody)
		err := emitFragment(node{tag: tagPkH, body: b}, env, &script)
		return script, err
	case tagWpkh:
		return append([]byte{op0, 20}, btcaddr.Hash160(env.keys[tree.body.(keyArgBody).index])...), nil
	case tagWsh:
		inner, _ := soleChild(tree)
		var script []byte
		if err := emitFragment(inner, env, &script); err != nil {
			return nil, err
		}
		h := sha256.Sum256(script)
		return append([]byte{op0, 32}, h[:]...), nil
	case tagSh:
		inner, _ := soleChild(tree)
		var redeem []byte
		var err error
		if inner.tag == tagWsh || inner.tag == tagWpkh {
			redeem, err = tieRootScript(inner, t, env, keys, alt)
		} else {
			err = emitFragment(inner, env, &redeem)
		}
		if err != nil {
			return nil, err
		}
		out := append([]byte{opHASH160, 20}, btcaddr.Hash160(redeem)...)
		return append(out, opEQUAL), nil
	case tagTr:
		b := tree.body.(trBody)
		internal, err := tieInternalKey(b, t, keys, alt)
		if err != nil {
			return nil, err
		}
		out := txscript.ComputeTaprootKeyNoScript(internal)
		if b.tree != nil {
			var leaves []TapLeafScript
			if err := emitTapLeaves(*b.tree, 0, env, &leaves); err != nil {
				return nil, err
			}
			scripts := make([]address.LeafScript, len(leaves))
			for i, l := range leaves {
				scripts[i] = address.LeafScript(l)
			}
			if out, err = address.TaprootOutputKey(internal, scripts); err != nil {
				return nil, err
			}
		}
		return append([]byte{0x51, 32}, schnorr.SerializePubKey(out)...), nil
	}
	return nil, ErrWalletTieNoAddress
}

// tieInternalKey is the internal key of one alternative at index 0. Liana's is
// made from the leaf keys in written order and has the path <0;1>/* whatever the
// path of the wallet's own keys.
func tieInternalKey(b trBody, t *tieKeys, keys [][65]byte, alt int) (*secp256k1.PublicKey, error) {
	switch b.ik {
	case InternalKeyNUMS:
		return address.NUMSInternalKey()
	case InternalKeySlot:
		return t.pub(b.keyIndex, 0)
	case InternalKeyLianaUnspendable:
		if b.tree == nil || alt > 1 {
			return nil, ErrWalletTieNoAddress
		}
		var places []uint8
		collectKeyOccurrences(*b.tree, &places)
		var leaves [][33]byte
		for _, idx := range places {
			leaves = append(leaves, [33]byte(keys[idx][32:]))
		}
		k, err := tieChild(tieAccountKey(lianaUnspendableKey(leaves)), uint32(alt))
		if err != nil {
			return nil, err
		}
		if k, err = tieChild(k, 0); err != nil {
			return nil, err
		}
		return k.ECPubKey()
	}
	return nil, ErrWalletTieNoAddress
}
