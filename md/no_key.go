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
		s += ", so that path is open at once"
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
			name, more = "after", fmt.Sprintf("is block height %d, not %d blocks from now; if the chain is already past height %d, that path is open today.", v, v, v)
		case n.tag == tagAfter:
			name, more = "after", fmt.Sprintf("is Unix time %d; once the chain's median time passes it, that path is open.", v)
		default:
			more = olderMeans(v)
		}
		lock := fmt.Sprintf("%s(%d)", name, v)
		return noKeyPolicy{k: 1, subs: []string{lock}, locks: []string{lock + " " + more}}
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

// noKeyOf is what tree asks for when nobody has a key. Iterative, as msNode is.
func noKeyOf(tree node, preimages bool) noKeyPolicy {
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
				vals = append(vals, noKeyLeaf(f.n, preimages))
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

// NoKeyWarning is what `md address` says of a card that can be spent without a
// signature, a line for each sentence, and nil only when every path needs one.
// The satisfaction limits are not asked: a path that nobody can spend does not
// close the one beside it. A card that does not decode or is not miniscript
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
	p := noKeyOf(d.tree, true)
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
	if t := noKeyOf(d.tree, false); t.k <= len(t.subs) {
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
