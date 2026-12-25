package address

import (
	"math/rand"
	"testing"

	"github.com/btcsuite/btcd/txscript/v2"
)

// tapTreeRoot hashes each branch as it folds it; txscript works the same root
// out by recursion. The two agree on random trees.
func TestTapTreeRootEqualsTxscript(t *testing.T) {
	r := rand.New(rand.NewSource(1225))
	for range 500 {
		var leaves []LeafScript
		var build func(depth int) txscript.TapNode
		build = func(depth int) txscript.TapNode {
			if depth < 40 && r.Intn(100) < 55 {
				left := build(depth + 1)
				return txscript.NewTapBranch(left, build(depth+1))
			}
			script := make([]byte, 1+r.Intn(40))
			r.Read(script)
			leaves = append(leaves, LeafScript{Depth: depth, Script: script})
			return txscript.NewBaseTapLeaf(script)
		}
		want := build(0).TapHash()
		got, err := tapTreeRoot(leaves)
		if err != nil || got != want {
			t.Fatalf("%d leaves: %x, %v; want %x", len(leaves), got, err, want)
		}
	}
}
