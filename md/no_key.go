package md

import (
	"fmt"
	"slices"
	"strings"
)

// The warning for a card with a spend path that needs no signature, as
// `md address` prints it (md-cli keyless_advisory.rs): what opens the path, and
// who can then spend.

// noKeyPolicy is what is left of a policy when nobody has a key: any k of subs,
// each spelled as md spells it. With k 0 it needs nothing, and with fewer than k
// subs it can never be met.
type noKeyPolicy struct {
	k     int
	subs  []string
	locks []string // what md adds about each lock in subs
	hash  bool     // a hash is among subs
	kinds lockKind // the kinds of the locks in subs
	mixed bool     // subs has a pair that may ask for both kinds of one lock
}

// lockKind is a set of the ways to count a lock. One input has one nSequence and
// one transaction one nLockTime (BIP 65, 68, 112), each a count of blocks or a
// time, so a spend meets the locks of one kind of older() and of one kind of
// after(), and none of the other.
type lockKind uint8

const (
	kindOlderBlocks lockKind = 1 << iota
	kindOlderTime
	kindAfterHeight
	kindAfterTime
)

// spendKinds are the locks that one spend can meet.
var spendKinds = []lockKind{
	kindOlderBlocks | kindAfterHeight, kindOlderBlocks | kindAfterTime, kindOlderTime | kindAfterHeight, kindOlderTime | kindAfterTime,
}

func lockKindOf(n node, v uint32) lockKind {
	switch {
	case n.tag == tagAfter && v < 500_000_000:
		return kindAfterHeight
	case n.tag == tagAfter:
		return kindAfterTime
	case v&sequenceTypeFlag != 0:
		return kindOlderTime
	}
	return kindOlderBlocks
}

// clash is true when a lock of a and one of b can never be met by one spend.
func (a lockKind) clash(b lockKind) bool {
	return a&kindOlderBlocks != 0 && b&kindOlderTime != 0 || a&kindOlderTime != 0 && b&kindOlderBlocks != 0 ||
		a&kindAfterHeight != 0 && b&kindAfterTime != 0 || a&kindAfterTime != 0 && b&kindAfterHeight != 0
}

func (p noKeyPolicy) String() string {
	list := strings.Join(p.subs, ",")
	switch {
	case len(p.subs) == 1:
		return list
	case p.k == len(p.subs):
		return "and(" + list + ")"
	case p.k == 1:
		return "or(" + list + ")"
	}
	return fmt.Sprintf("thresh(%d,%s)", p.k, list)
}

// noKeyThresh is thresh(k, subs) in rust-miniscript's normal form
// (policy/semantic.rs, normalized).
func noKeyThresh(k int, subs ...noKeyPolicy) noKeyPolicy {
	var open []noKeyPolicy
	for _, s := range subs {
		if s.k == 0 {
			k--
		} else if s.k <= len(s.subs) {
			open = append(open, s)
		}
	}
	switch {
	case k <= 0:
		return noKeyPolicy{}
	case k > len(open):
		return noKeyPolicy{k: 1}
	case len(open) == 1:
		return open[0]
	}
	and := k == len(open)
	p := noKeyPolicy{k: k}
	for _, s := range open {
		if and && s.k == len(s.subs) || k == 1 && s.k == 1 {
			p.subs = append(p.subs, s.subs...)
		} else {
			p.subs = append(p.subs, s.String())
		}
		p.locks = append(p.locks, s.locks...)
		p.hash = p.hash || s.hash
		p.mixed = p.mixed || s.mixed || k > 1 && p.kinds.clash(s.kinds)
		p.kinds |= s.kinds
	}
	if and {
		p.k = len(p.subs)
	}
	return p
}

// olderMeans is what consensus reads in older(v) (BIP 68): the low 16 bits, in
// units of 512 seconds with bit 22 and in blocks without it.
func olderMeans(v uint32) string {
	wait, unit := v&0xffff, "blocks"
	if v&sequenceTypeFlag != 0 {
		wait, unit = wait*512, "seconds"
	}
	s := fmt.Sprintf("is %d %s after each coin confirms", wait, unit)
	if wait == 0 {
		s += ", so this lock is open at once"
	}
	s += "."
	if rest := v &^ (sequenceTypeFlag | 0xffff); rest != 0 {
		s += fmt.Sprintf(" It has bits that BIP 68 does not count: 0x%08x.", rest)
	}
	return s
}

// noKeyLeaf is a node without children. A key, or a hash when nobody has a
// preimage either, can never be met.
func noKeyLeaf(n node, preimages bool) noKeyPolicy {
	hash := func(name string, h []byte) noKeyPolicy {
		if !preimages {
			return noKeyPolicy{k: 1}
		}
		return noKeyPolicy{k: 1, subs: []string{fmt.Sprintf("%s(%x)", name, h)}, hash: true}
	}
	switch b := n.body.(type) {
	case timelockBody:
		v, name := uint32(b), "older"
		var more string
		switch {
		case n.tag == tagAfter && v < 500_000_000:
			name, more = "after", fmt.Sprintf("is block height %d, not %d blocks from now; if the chain is already past height %d, this lock is open today.", v, v, v)
		case n.tag == tagAfter:
			name, more = "after", fmt.Sprintf("is Unix time %d; once the chain's median time passes it, this lock is open.", v)
		default:
			more = olderMeans(v)
		}
		lock := fmt.Sprintf("%s(%d)", name, v)
		return noKeyPolicy{k: 1, subs: []string{lock}, locks: []string{lock + " " + more}, kinds: lockKindOf(n, v)}
	case hash256Body:
		if n.tag == tagSha256 {
			return hash("sha256", b[:])
		}
		return hash("hash256", b[:])
	case hash160Body:
		switch n.tag {
		case tagRipemd160:
			return hash("ripemd160", b[:])
		case tagHash160:
			return hash("hash160", b[:])
		}
	}
	if n.tag == tagTrue {
		return noKeyPolicy{}
	}
	return noKeyPolicy{k: 1}
}

// noKeyOf is what tree asks for when nobody has a key.
func noKeyOf(tree node, preimages bool) noKeyPolicy {
	p := policyOf(tree, func(n node) noKeyPolicy { return noKeyLeaf(n, preimages) })
	if !p.mixed {
		return p
	}
	// A condition with both kinds of one lock is not md's: it is said once for
	// each kind of spend that can meet it, and a spend that cannot is left out.
	var each []noKeyPolicy
	for _, kinds := range spendKinds {
		one := policyOf(tree, func(n node) noKeyPolicy {
			if l := noKeyLeaf(n, preimages); l.kinds&^kinds == 0 {
				return l
			}
			return noKeyPolicy{k: 1}
		})
		if !slices.ContainsFunc(each, func(p noKeyPolicy) bool { return p.String() == one.String() }) {
			each = append(each, one)
		}
	}
	p = noKeyThresh(1, each...)
	if p.k == 1 {
		var subs []string
		for _, s := range p.subs {
			if !slices.Contains(subs, s) {
				subs = append(subs, s)
			}
		}
		p.subs = subs
	}
	return p
}

// nobodySpends is true when no spend can meet tree, with every key and every
// preimage. The satisfaction limits are not asked.
func nobodySpends(tree node) bool {
	if b, ok := tree.body.(trBody); ok && b.ik == InternalKeySlot {
		return false
	}
	for _, kinds := range spendKinds {
		p := policyOf(tree, func(n node) noKeyPolicy {
			switch b := n.body.(type) {
			case timelockBody:
				if lockKindOf(n, uint32(b))&kinds == 0 {
					return noKeyPolicy{k: 1}
				}
			case trBody: // without a tree and without a key
				return noKeyPolicy{k: 1}
			}
			if n.tag == tagFalse {
				return noKeyPolicy{k: 1}
			}
			return noKeyPolicy{}
		})
		if p.k == 0 {
			return false
		}
	}
	return true
}

// policyOf is tree with leaf for each node that has no children. Iterative, as
// msNode is.
func policyOf(tree node, leaf func(node) noKeyPolicy) noKeyPolicy {
	type frame struct {
		n     node
		arity int // -1 until its children are on work
	}
	work := []frame{{tree, -1}}
	var vals []noKeyPolicy
	for len(work) > 0 {
		f := work[len(work)-1]
		work = work[:len(work)-1]
		if f.arity < 0 {
			var children []node
			switch b := f.n.body.(type) {
			case childrenBody:
				children = b.children
			case variableBody:
				children = b.children
			case trBody:
				if b.tree != nil {
					children = []node{*b.tree}
				}
			}
			if len(children) == 0 {
				vals = append(vals, leaf(f.n))
				continue
			}
			work = append(work, frame{f.n, len(children)})
			for i := len(children) - 1; i >= 0; i-- {
				work = append(work, frame{children[i], -1})
			}
			continue
		}
		at := len(vals) - f.arity
		subs, p := vals[at:], vals[at]
		switch f.n.tag {
		case tagAndV, tagAndB:
			p = noKeyThresh(2, subs...)
		case tagAndOr:
			p = noKeyThresh(1, noKeyThresh(2, subs[:2]...), subs[2])
		case tagOrB, tagOrC, tagOrD, tagOrI, tagTapTree:
			p = noKeyThresh(1, subs...)
		case tagThresh:
			p = noKeyThresh(int(f.n.body.(variableBody).k), subs...)
		}
		vals = append(vals[:at], p)
	}
	return vals[0]
}

// noKeyUnchecked is said of a card that the device cannot judge.
const noKeyUnchecked = "warning: this device could not check whether this card can be spent with NO key."

// nobodyCanSpend is said of a card that no spend can meet, and noAddressCard of
// one whose satisfaction limits keep this device from giving an address
// (treeTypeChecks). `md address` refuses the second, and of the first all but the
// cards whose locks clash (0.27.0).
const (
	nobodyCanSpend = "warning: NOBODY can ever spend from this card: every path in it asks for something that can never be met. Coins paid to it are lost."
	noAddressCard  = "warning: this device gives no address for this card: one of its scripts is over a limit, or can never be spent."
)

// NoKeyWarning is what `md address` says of a card that can be spent without a
// signature, a line for each sentence, and what this device says of a card that
// nobody can spend or that has no address. It is nil only when every path needs a
// signature and somebody can spend.
// The satisfaction limits do not silence it: a path that nobody can spend does
// not close the one beside it. A card that does not decode or is not miniscript
// gets noKeyUnchecked. Two things that md says are left out, for they are about
// md: that it cannot see the chain, and that the card was minted with
// --experimental. Of an older() it says what BIP 68 counts (olderMeans).
//
// A paged screen breaks between lines and never inside one, so a condition that
// is longer than one hash has a line for each of its parts.
func NoKeyWarning(strs []string) []string {
	d, err := Reassemble(strs)
	if err != nil || !treeConverts(d.tree, false) {
		return []string{noKeyUnchecked}
	}
	if nobodySpends(d.tree) {
		return []string{nobodyCanSpend}
	}
	lines := noKeyLines(d.tree)
	if !treeTypeChecks(d.tree) {
		lines = append(lines, noAddressCard)
	}
	return lines
}

// noKeyLines are the sentences about the paths of tree without a signature.
func noKeyLines(tree node) []string {
	p := noKeyOf(tree, true)
	switch {
	case p.k == 0:
		return []string{"warning: this card can be spent with NO key, NO secret and NO timelock: " +
			"anyone who has this policy and its public keys can spend it now."}
	case p.k > len(p.subs):
		return nil
	}
	const head = "warning: this card can be spent with NO key when:"
	when := p.String() + "."
	lines := []string{head + " " + when}
	if len(when) > 80 {
		lines = append([]string{head}, strings.SplitAfter(when, ",")...)
	}
	if t := noKeyOf(tree, false); t.k <= len(t.subs) {
		lines = append(lines, "A path there needs no secret at all: once its timelock condition is met, "+
			"anyone who has this policy and its public keys can spend it.")
	}
	if p.hash {
		lines = append(lines, "Whoever learns a preimage named there can spend that path without a key once any timelock "+
			"beside it is met. If such a preimage is engraved, THE PLATE IS BEARER ACCESS.")
	}
	for _, l := range p.locks {
		if !slices.Contains(lines, l) {
			lines = append(lines, l)
		}
	}
	return lines
}
