package md

import "testing"

// A tree that is not miniscript has no script in the Rust primary, which refuses
// the card. Its opcodes one after the other are still a script, whose address is of
// no wallet: c: over andor(X,pk,pk) checks a signature twice, since a key on the
// wire is pk(), not pk_k().
func TestAnUntypedTreeHasNoScript(t *testing.T) {
	d, err := Reassemble(vectorChunksFor(t, "gap_wsh_andor"))
	if err != nil {
		t.Fatal(err)
	}
	key := func(i uint8) node { return node{tag: tagPkK, body: keyArgBody{index: i}} }
	of := func(tg tag, children ...node) node { return node{tag: tg, body: childrenBody{children: children}} }
	older := node{tag: tagOlder, body: timelockBody(9)}
	one := node{tag: tagTrue, body: emptyBody{}}
	for _, c := range []struct {
		name  string
		tree  node
		typed bool
	}{
		{"andor(pk,older,pk)", of(tagAndOr, key(0), older, key(1)), true},
		{"t:andor(pk,v:older,v:pk)", of(tagAndV, of(tagAndOr, key(0), of(tagVerify, older), of(tagVerify, key(1))), one), true},
		{"or_i(pk,pk)", of(tagOrI, key(0), key(1)), true},
		{"c:andor(pk,pk,pk)", of(tagCheck, of(tagAndOr, key(0), key(1), key(1))), false},
		{"andor(older,pk,pk)", of(tagAndOr, older, key(0), key(1)), false},
		{"andor(pk,v:pk,1)", of(tagAndOr, key(0), of(tagVerify, key(1)), one), false},
		{"c:or_i(pk,pk)", of(tagCheck, of(tagOrI, key(0), key(1))), false},
		{"or_d(older,pk)", of(tagOrD, older, of(tagAndV, of(tagVerify, key(0)), key(1))), false},
	} {
		w := *d
		w.tree = of(tagWsh, c.tree)
		strs, err := split(&w)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if _, err := EmitWitnessScriptChunks(strs, map[uint8][]byte{0: make([]byte, 33), 1: make([]byte, 33)}); (err == nil) != c.typed {
			t.Errorf("wsh(%s): error %v, typed %v", c.name, err, c.typed)
		}
		leaf := c.tree
		w.tree = node{tag: tagTr, body: trBody{ik: InternalKeySlot, tree: &leaf}}
		if strs, err = split(&w); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if _, _, _, err := EmitTapLeavesChunks(strs, map[uint8][]byte{0: make([]byte, 32), 1: make([]byte, 32)}); (err == nil) != c.typed {
			t.Errorf("tr(@0,%s): error %v, typed %v", c.name, err, c.typed)
		}
	}
}
