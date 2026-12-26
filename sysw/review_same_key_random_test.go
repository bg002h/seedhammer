package sysw

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"seedhammer.com/address"
	"seedhammer.com/bip380"
)

// TestOneKeyAtTwoDepthsAtRandom judges address.DerivesSameKey and the admission of a
// descriptor by the public keys themselves: each key is derived step by step from its
// xpub, on both chains, at three address indices.
func TestOneKeyAtTwoDepthsAtRandom(t *testing.T) {
	const account = "xpub6CatWdiZiodmUeTDp8LT5or8nmbKNcuyvz7WyksVFkKB4RHwCD3XyuvPEbvqAQY3rAPshWcMLoP2fMFMKHPJ4ZeZXYVUhLv1VMrjPC7PW6V"
	root, err := hdkeychain.NewKeyFromString(account)
	if err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(1225, 1))
	derive := func(k *hdkeychain.ExtendedKey, steps ...uint32) *hdkeychain.ExtendedKey {
		for _, s := range steps {
			var err error
			if k, err = k.Derive(s); err != nil {
				t.Fatal(err)
			}
		}
		return k
	}
	type key struct {
		text  string
		x     *hdkeychain.ExtendedKey
		chain [2][]uint32 // the steps before the address index
	}
	random := func() key {
		var steps []uint32
		for range r.IntN(3) {
			steps = append(steps, uint32(r.IntN(3)))
		}
		k := key{x: derive(root, steps...)}
		n := uint32(r.IntN(3))
		switch r.IntN(4) {
		case 0:
			k.text, k.chain = "", [2][]uint32{{0}, {1}}
		case 1:
			k.text = "/*"
		case 2:
			k.text, k.chain = fmt.Sprintf("/%d/*", n), [2][]uint32{{n}, {n}}
		case 3:
			k.text, k.chain = fmt.Sprintf("/<%d;%d>/*", n, n+1), [2][]uint32{{n}, {n + 1}}
		}
		k.text = k.x.String() + k.text
		return k
	}
	pub := func(k key, chain int, index uint32) []byte {
		p, err := derive(derive(k.x, k.chain[chain]...), index).ECPubKey()
		if err != nil {
			t.Fatal(err)
		}
		return p.SerializeCompressed()
	}
	counts := map[bool]int{}
	for range 4000 {
		a, b := random(), random()
		want := false
		for chain := range 2 {
			same := true
			for _, i := range []uint32{0, 1, 77} {
				same = same && bytes.Equal(pub(a, chain, i), pub(b, chain, i))
			}
			want = want || same
		}
		counts[want]++
		desc := fmt.Sprintf("wsh(sortedmulti(2,%s,%s))", a.text, b.text)
		d, err := bip380.Parse(desc)
		if err != nil {
			t.Fatal(err)
		}
		if got := address.DerivesSameKey(d.Keys[0], d.Keys[1]); got != want {
			t.Fatalf("%s: DerivesSameKey = %v, the keys say %v", desc, got, want)
		}
		if got := AdmitDescriptor(d) == RefusedKeyIdentity; got != want {
			t.Fatalf("%s: refused as one key = %v, the keys say %v", desc, got, want)
		}
	}
	if counts[true] < 200 || counts[false] < 200 {
		t.Fatalf("the run is one-sided: %v", counts)
	}
	t.Logf("one key %d, two keys %d", counts[true], counts[false])
}
