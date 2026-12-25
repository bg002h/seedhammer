package md

import (
	"fmt"
	"strings"
	"testing"
)

// keyLessCard is the key-less card of top over n placeholders.
func keyLessCard(t *testing.T, n int, top node) []string {
	t.Helper()
	d := &descriptor{
		n: uint8(n),
		pathDecl: pathDecl{n: uint8(n), shared: &originPath{components: []pathComponent{
			{hardened: true, value: 48}, {hardened: true, value: 0},
			{hardened: true, value: 0}, {hardened: true, value: 1},
		}}},
		useSite: useSitePath{hasMultipath: true, multipath: []alternative{{value: 0}, {value: 1}}},
		tree:    top,
	}
	chunks, err := split(d)
	if err != nil {
		t.Fatal(err)
	}
	return chunks
}

func multiNode(kind tag, n int) node {
	indices := make([]uint8, n)
	for i := range indices {
		indices[i] = uint8(i)
	}
	return node{tag: kind, body: multiKeysBody{k: 2, indices: indices}}
}

func over(t tag, children ...node) node {
	return node{tag: t, body: childrenBody{children: children}}
}

// OP_CHECKMULTISIG takes at most 20 keys (consensus), and a bare sh() script is
// one element of at most 520 bytes, which 15 keys fill. Money sent to a wallet
// over either limit can never be spent. `md encode` refuses the 16-key bare sh
// (md 0.25.0), and so does the reader (sh-scan-door-other-conjuncts-audit).
func TestFixCi3ShMultisigKeyLimit(t *testing.T) {
	timed := func(n int) node {
		return over(tagAndV, over(tagVerify, multiNode(tagMulti, n)), node{tag: tagOlder, body: timelockBody(1000)})
	}
	for _, tc := range []struct {
		name string
		n    int
		top  node
		max  int // 0: the card is read
	}{
		{"sh sortedmulti 15", 15, over(tagSh, multiNode(tagSortedMulti, 15)), 0},
		{"sh sortedmulti 16", 16, over(tagSh, multiNode(tagSortedMulti, 16)), 15},
		{"sh multi 16", 16, over(tagSh, multiNode(tagMulti, 16)), 15},
		{"sh nested 16", 16, over(tagSh, timed(16)), 15},
		{"sh wsh sortedmulti 16", 16, over(tagSh, over(tagWsh, multiNode(tagSortedMulti, 16))), 0},
		{"sh wsh sortedmulti 20", 20, over(tagSh, over(tagWsh, multiNode(tagSortedMulti, 20))), 0},
		{"sh wsh sortedmulti 21", 21, over(tagSh, over(tagWsh, multiNode(tagSortedMulti, 21))), 20},
		{"wsh sortedmulti 20", 20, over(tagWsh, multiNode(tagSortedMulti, 20)), 0},
		{"wsh sortedmulti 21", 21, over(tagWsh, multiNode(tagSortedMulti, 21)), 20},
		{"wsh multi 21", 21, over(tagWsh, multiNode(tagMulti, 21)), 20},
		{"wsh nested 20", 20, over(tagWsh, timed(20)), 0},
		{"wsh nested 21", 21, over(tagWsh, timed(21)), 20},
	} {
		chunks := keyLessCard(t, tc.n, tc.top)
		_, err := DecodeChunks(chunks)
		switch {
		case tc.max == 0 && err != nil:
			t.Errorf("%s: %v, want it read", tc.name, err)
		case tc.max != 0 && (err == nil || !strings.Contains(err.Error(), fmt.Sprintf("at most %d", tc.max))):
			t.Errorf("%s: err = %v, want the refusal over %d keys", tc.name, err, tc.max)
		}
	}
}

// multi_a is not OP_CHECKMULTISIG: the limit of 20 is not its limit.
func TestFixCi3ShMultiAHasNoSuchLimit(t *testing.T) {
	leaf := multiNode(tagSortedMultiA, 21)
	chunks := keyLessCard(t, 22, node{tag: tagTr, body: trBody{keyIndex: 21, tree: &leaf}})
	if _, err := DecodeChunks(chunks); err != nil {
		t.Errorf("tr with a 21-key sortedmulti_a leaf: %v", err)
	}
}
