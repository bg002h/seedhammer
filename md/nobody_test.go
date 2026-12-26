package md

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// One input has one nSequence and one transaction one nLockTime, each a count of
// blocks or a time (BIP 65, 68 and 112). A path that asks for both kinds of one
// lock can never be spent, and rust-miniscript refuses it as a "combination of
// heightlock and timelock".
var (
	nbKey       = tpWrap(tagCheck, tpKey(tagPkK, 0))
	nbOlder     = tpLock(tagOlder, 256)
	nbOlderTime = tpLock(tagOlder, sequenceTypeFlag|1)
	nbAfter     = tpLock(tagAfter, 900_000)
	nbAfterTime = tpLock(tagAfter, 1_800_000_000)
	nbNo        = tpEmpty(tagFalse)
	nbNobody    = "warning: NOBODY can ever spend from this card: every path in it asks for something that can never be met. Coins paid to it are lost."
	nbNoAddress = "warning: this device gives no address for this card: one of its scripts is over a limit, or can never be spent."
	nbHead      = "warning: this card can be spent with NO key when: "
)

func nbAnd(a, b node) node { return tpPair(tagAndV, tpWrap(tagVerify, a), b) }
func nbOr(a, b node) node  { return tpPair(tagOrI, a, b) }

// TestCardNobodyCanSpend: the warning says so, no script is given for an address,
// and a condition that no spend can meet is not named.
func TestCardNobodyCanSpend(t *testing.T) {
	mixed := nbAnd(nbOlder, nbOlderTime)
	long := nbKey // over the 201 operations of a P2WSH script
	for i := range 110 {
		long = nbAnd(tpLock(tagOlder, uint32(i+1)), long)
	}
	for _, tc := range []struct {
		name   string
		tree   node
		says   string // the first line, "" for no warning
		script bool
	}{
		{"older blocks and time", tpWsh(nbAnd(nbKey, mixed)), nbNobody, false},
		{"after height and time", tpWsh(nbAnd(nbKey, nbAnd(nbAfter, nbAfterTime))), nbNobody, false},
		{"tr leaf", tpTrLeaf(nbAnd(nbKey, mixed)), nbNobody, false},
		{"both tr leaves", tpTrLeaf(tpPair(tagTapTree, nbAnd(nbKey, mixed), nbAnd(nbKey, nbNo))), nbNobody, false},
		{"and 0", tpWsh(nbAnd(nbKey, nbNo)), nbNobody, false},
		{"older and after", tpWsh(nbAnd(nbKey, nbAnd(nbOlder, nbAfterTime))), "", true},
		{"a key beside it", tpWsh(nbOr(nbKey, mixed)), "", true},
		{"a tr leaf beside it", tpTrLeaf(tpPair(tagTapTree, nbKey, mixed)), "", true},
		{"either lock", tpWsh(nbAnd(nbKey, nbOr(nbOlder, nbOlderTime))), "", true},
		{"no key, either lock", tpWsh(nbOr(nbKey, nbOr(nbOlder, nbOlderTime))),
			nbHead + "or(older(256),older(4194305)).", true},
		{"no key, a lock and either lock, in md's words", tpWsh(nbOr(nbKey, nbAnd(nbAfter, nbOr(nbOlder, nbOlderTime)))),
			nbHead + "and(after(900000),or(older(256),older(4194305))).", true},
		{"no key, one lock fits", tpWsh(nbOr(nbKey, nbAnd(nbOr(nbOlder, nbOlderTime), nbOlder))),
			nbHead + "and(older(256),older(256)).", true},
		{"no key, one lock beside", tpWsh(nbOr(nbKey, nbOr(mixed, nbAfter))), nbHead + "after(900000).", true},
		{"over the limits", tpWsh(long), nbNoAddress, false},
		{"a leaf with 0", tpTrLeaf(tpPair(tagTapTree, nbKey, nbAnd(nbKey, nbNo))), nbNoAddress, false},
	} {
		card, _ := depthCard(t, tc.tree)
		got := NoKeyWarning(card)
		if tc.says == "" && got != nil || tc.says != "" && (len(got) == 0 || got[0] != tc.says) {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.says)
		}
		if script := nbScript(tc.tree, card); script != tc.script {
			t.Errorf("%s: a script for an address: %v", tc.name, script)
		}
	}
}

func nbScript(tree node, card []string) bool {
	size := 33
	if tree.tag == tagTr {
		size = 32
	}
	keys := map[uint8][]byte{}
	for i := range uint8(32) {
		keys[i] = slices.Repeat([]byte{2}, size)
	}
	if tree.tag == tagTr {
		_, _, _, err := EmitTapLeavesChunks(card, keys)
		return err == nil
	}
	_, err := EmitWitnessScriptChunks(card, keys)
	return err == nil
}

// nbMet decides tree for one spend: keys and preimages say whether it has them,
// and olderTime and afterTime which kind its two lock fields are.
func nbMet(n node, keys, preimages, olderTime, afterTime bool) bool {
	met := func(c node) bool { return nbMet(c, keys, preimages, olderTime, afterTime) }
	switch b := n.body.(type) {
	case timelockBody:
		if n.tag == tagOlder {
			return (uint32(b)&(1<<22) != 0) == olderTime
		}
		return (uint32(b) >= 500_000_000) == afterTime
	case hash256Body, hash160Body:
		return preimages
	case trBody:
		return met(*b.tree)
	case childrenBody:
		switch n.tag {
		case tagAndV:
			return met(b.children[0]) && met(b.children[1])
		case tagOrI, tagTapTree:
			return met(b.children[0]) || met(b.children[1])
		case tagAndOr:
			return met(b.children[0]) && met(b.children[1]) || met(b.children[2])
		}
		return met(b.children[0])
	}
	return n.tag == tagTrue || n.tag != tagFalse && keys
}

// TestNobodyRandom compares both answers with the policy itself, over every kind
// of spend, for random cards.
func TestNobodyRandom(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261225, 55))
	leaves := []node{nbKey, nbKey, nbKey, nbOlder, nbOlderTime, nbAfter, nbAfterTime,
		tpLock(tagOlder, 1<<16), nbNo, tpEmpty(tagTrue), {tag: tagSha256, body: hash256Body{7}}}
	var tree func(depth int) node
	tree = func(depth int) node {
		if depth == 0 || rng.IntN(5) == 0 {
			return leaves[rng.IntN(len(leaves))]
		}
		if rng.IntN(5) < 3 {
			return nbAnd(tree(depth-1), tree(depth-1))
		}
		return nbOr(tree(depth-1), tree(depth-1))
	}
	seen := map[string]int{}
	for range 3000 {
		root := tree(1 + rng.IntN(4))
		if rng.IntN(2) == 0 {
			root = tpTrLeaf(tpPair(tagTapTree, root, tree(2)))
		} else {
			root = tpWsh(root)
		}
		next := 0
		root = zzRenumberForDepth(root, &next)
		if next == 0 || next > 32 || !treeConverts(root, false) {
			seen["no card"]++
			continue
		}
		card, _ := depthCardKeys(t, root, uint8(next))
		var somebody, noKey, noSecret bool
		for kinds := range 4 {
			o, a := kinds&1 != 0, kinds&2 != 0
			somebody = somebody || nbMet(root, true, true, o, a)
			noKey = noKey || nbMet(root, false, true, o, a)
			noSecret = noSecret || nbMet(root, false, false, o, a)
		}
		says := strings.Join(NoKeyWarning(card), " ")
		has := func(s string) bool { return strings.Contains(says, s) }
		if has("NOBODY") == somebody || has("can be spent with NO key") != noKey ||
			(has("needs no secret at all") || has("NO secret and")) != noSecret || has("could not check") {
			t.Fatalf("somebody %v, no key %v, no secret %v: %q\n%+v", somebody, noKey, noSecret, says, root)
		}
		if !somebody && nbScript(root, card) {
			t.Fatalf("a script for an address: %+v", root)
		}
		switch {
		case !somebody:
			seen["nobody"]++
		case noKey:
			seen["no key"]++
		default:
			seen["a key"]++
		}
	}
	t.Log(seen)
	for _, s := range []string{"nobody", "no key", "a key"} {
		if seen[s] < 100 {
			t.Errorf("only %d cards of %q", seen[s], s)
		}
	}
}
