package md

import "testing"

// Every place a hashlock can sit in a tree is found, each with its own kind, and
// the raw pk hash that shares hash160's body is not one.
func TestFixCi3ShHashLocksWalk(t *testing.T) {
	d32, d20 := [32]byte{1}, [20]byte{2}
	leaf := node{tag: tagTapTree, body: childrenBody{children: []node{
		{tag: tagSha256, body: hash256Body(d32)},
		{tag: tagThresh, body: variableBody{k: 1, children: []node{
			{tag: tagHash256, body: hash256Body(d32)},
			{tag: tagRipemd160, body: hash160Body(d20)},
			{tag: tagHash160, body: hash160Body(d20)},
			{tag: tagRawPkH, body: hash160Body(d20)},
		}}},
	}}}
	got := appendHashLocks(nil, node{tag: tagTr, body: trBody{tree: &leaf}})
	want := []HashKind{KindSha256, KindHash256, KindRipemd160, KindHash160}
	if len(got) != len(want) {
		t.Fatalf("found %d locks, want %d", len(got), len(want))
	}
	for i, h := range got {
		if h.Kind() != want[i] {
			t.Errorf("lock %d has kind %v, want %v", i, h.Kind(), want[i])
		}
	}
}
