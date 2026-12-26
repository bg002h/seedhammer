package address

import (
	"testing"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip32"
	"seedhammer.com/bip380"
)

// DerivesSameKey's contract, pinned where the normalisations live (F-530).
//
// The caller in gui/ used to compare struct fields and was walked past by four
// spellings of one key (review C-1). These rows are that contract stated as
// tests, including the two exclusions that are DELIBERATE -- review M-1 found
// that reinstating them left all 1319 gui tests green, so the choice was
// documented and held by nothing.

func testKey(t *testing.T, children ...bip380.Derivation) bip380.Key {
	t.Helper()
	cc := make([]byte, 32)
	for i := range cc {
		cc[i] = byte(i + 1)
	}
	// A valid compressed point: the generator.
	pk := []byte{
		0x02, 0x79, 0xbe, 0x66, 0x7e, 0xf9, 0xdc, 0xbb, 0xac, 0x55, 0xa0,
		0x62, 0x95, 0xce, 0x87, 0x0b, 0x07, 0x02, 0x9b, 0xfc, 0xdb, 0x2d,
		0xce, 0x28, 0xd9, 0x59, 0xf2, 0x81, 0x5b, 0x16, 0xf8, 0x17, 0x98,
	}
	return bip380.Key{
		Network:   &chaincfg.MainNetParams,
		KeyData:   pk,
		ChainCode: cc,
		Children:  children,
	}
}

func rangeD(i, e uint32) bip380.Derivation {
	return bip380.Derivation{Type: bip380.RangeDerivation, Index: i, End: e}
}
func childD(i uint32, hard bool) bip380.Derivation {
	return bip380.Derivation{Type: bip380.ChildDerivation, Index: i, Hardened: hard}
}
func wildD(hard bool) bip380.Derivation {
	return bip380.Derivation{Type: bip380.WildcardDerivation, Hardened: hard}
}

func TestDerivesSameKeySpellings(t *testing.T) {
	for _, tc := range []struct {
		name string
		a, b []bip380.Derivation
		want bool
		why  string
	}{
		{"implicit vs explicit <0;1>/*", nil, []bip380.Derivation{rangeD(0, 1), wildD(false)}, true,
			"derivePubKey materialises exactly this default for empty Children"},
		{"child 0 vs range on receive", []bip380.Derivation{childD(0, false), wildD(false)},
			[]bip380.Derivation{rangeD(0, 1), wildD(false)}, true,
			"a range resolves to Index on receive -- the chain that gets funded"},
		{"hardened child vs not", []bip380.Derivation{childD(0, true), wildD(false)},
			[]bip380.Derivation{childD(0, false), wildD(false)}, false,
			"0h and 0 are two children"},
		{"hardened wildcard vs not", []bip380.Derivation{wildD(true)},
			[]bip380.Derivation{wildD(false)}, false, "same reason"},
		{"hardened both sides", []bip380.Derivation{childD(0, true), wildD(false)},
			[]bip380.Derivation{childD(0, true), wildD(false)}, true,
			"compared as written: the same xpub at the same steps is the same key, though only its holder can derive it"},
		{"hardened wildcard both sides", []bip380.Derivation{wildD(true)},
			[]bip380.Derivation{wildD(true)}, true, "same reason"},
		{"different fixed child", []bip380.Derivation{childD(0, false), wildD(false)},
			[]bip380.Derivation{childD(1, false), wildD(false)}, false,
			"different child index, different key, on both chains"},
		{"disjoint multipath", []bip380.Derivation{rangeD(0, 1), wildD(false)},
			[]bip380.Derivation{rangeD(2, 3), wildD(false)}, false,
			"BIP 388 permits one key at disjoint multipath sets"},
		{"different depth", []bip380.Derivation{wildD(false)},
			[]bip380.Derivation{childD(0, false), wildD(false)}, false,
			"a different number of derivations is a different key"},
		{"one wide tuple twice", []bip380.Derivation{rangeD(0, 5), wildD(false)},
			[]bip380.Derivation{rangeD(0, 5), wildD(false)}, true,
			"this device derives no such tuple, but other wallets do"},
		{"tuples that meet on receive", []bip380.Derivation{rangeD(0, 1), wildD(false)},
			[]bip380.Derivation{rangeD(0, 2), wildD(false)}, true, "both take step 0 there"},
		{"tuples that meet on change", []bip380.Derivation{rangeD(0, 7), wildD(false)},
			[]bip380.Derivation{rangeD(3, 7), wildD(false)}, true, "both take step 7 there"},
		{"one number at two places", []bip380.Derivation{rangeD(0, 1), wildD(false)},
			[]bip380.Derivation{rangeD(1, 2), wildD(false)}, false,
			"step 1 is change here and receive there: no address holds both"},
		{"a child at the wildcard's place", []bip380.Derivation{rangeD(0, 1)},
			[]bip380.Derivation{wildD(false)}, true, "A/<0;1> is A/* at index 0"},
		{"no wildcard, another child", []bip380.Derivation{childD(0, false), childD(4, false)},
			[]bip380.Derivation{childD(1, false), wildD(false)}, false, "the step above differs"},
		{"two wildcards, two children", []bip380.Derivation{wildD(false), wildD(false)},
			[]bip380.Derivation{childD(1, false), childD(2, false)}, false, "both wildcards are the one address index"},
		{"two wildcards, one child twice", []bip380.Derivation{wildD(false), wildD(false)},
			[]bip380.Derivation{childD(1, false), childD(1, false)}, true, "at index 1"},
		{"a hardened child at the wildcard's place", []bip380.Derivation{childD(4, true)},
			[]bip380.Derivation{wildD(false)}, false, "the wildcard counts plain children only"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := testKey(t, tc.a...), testKey(t, tc.b...)
			if got := DerivesSameKey(a, b); got != tc.want {
				t.Errorf("DerivesSameKey = %v, want %v -- %s", got, tc.want, tc.why)
			}
			if got := DerivesSameKey(b, a); got != tc.want {
				t.Errorf("not symmetric: reversed gives %v, want %v", got, tc.want)
			}
		})
	}
}

// TestDerivesSameKeyAcrossDepths: an xpub and an xpub made from it are two texts
// of one key when their paths meet.
func TestDerivesSameKeyAcrossDepths(t *testing.T) {
	child := func(k bip380.Key, steps ...uint32) bip380.Key {
		t.Helper()
		x := k.ExtendedKey()
		for _, s := range steps {
			var err error
			if x, err = x.Derive(s); err != nil {
				t.Fatal(err)
			}
		}
		pub, err := x.ECPubKey()
		if err != nil {
			t.Fatal(err)
		}
		k.KeyData, k.ChainCode = pub.SerializeCompressed(), x.ChainCode()
		return k
	}
	with := func(k bip380.Key, c ...bip380.Derivation) bip380.Key { k.Children = c; return k }
	chainCodeOff := func(k bip380.Key) bip380.Key {
		k.ChainCode = append([]byte{k.ChainCode[0] ^ 1}, k.ChainCode[1:]...)
		return k
	}
	p := testKey(t)
	for _, tc := range []struct {
		name string
		a, b bip380.Key
	}{
		{"P/<0;1>/* and (P/0)/*", p, with(child(p, 0), wildD(false))},
		{"P/<0;1>/* and (P/1)/*", p, with(child(p, 1), wildD(false))},
		{"P/<0;1>/* and (P/2)/*", p, with(child(p, 2), wildD(false))},
		{"P/7/<0;1>/* and P/7", with(p, childD(7, false), rangeD(0, 1), wildD(false)), child(p, 7)},
		{"P/7/8/0/* and (P/7/8)/0/*", with(p, childD(7, false), childD(8, false), childD(0, false), wildD(false)), with(child(p, 7, 8), childD(0, false), wildD(false))},
		{"P/7/<0;1>/* and P/8", with(p, childD(7, false), rangeD(0, 1), wildD(false)), child(p, 8)},
		{"P/7h/<0;1>/* and P/7", with(p, childD(7, true), rangeD(0, 1), wildD(false)), child(p, 7)},
		{"P/* and P/0", with(p, wildD(false)), child(p, 0)},
		{"P and P with another chain code", p, chainCodeOff(p)},
		{"P/<0;1>/* and (P/0)/* with another chain code", p, with(chainCodeOff(child(p, 0)), wildD(false))},
	} {
		want := false
		for _, change := range []bool{false, true} {
			same := true
			for _, index := range []uint32{0, 1, 1000} {
				ka, erra := derivePubKey(tc.a, index, change)
				kb, errb := derivePubKey(tc.b, index, change)
				same = same && erra == nil && errb == nil && ka.IsEqual(kb)
			}
			want = want || same
		}
		if got := DerivesSameKey(tc.a, tc.b); got != want {
			t.Errorf("%s: DerivesSameKey = %v, the derived keys say %v", tc.name, got, want)
		}
		if got := DerivesSameKey(tc.b, tc.a); got != want {
			t.Errorf("%s, reversed: DerivesSameKey = %v, the derived keys say %v", tc.name, got, want)
		}
	}
}

// TestDerivesSameKeyIgnoresOriginMetadata is review M-1: the exclusion was
// documented and pinned by nothing, so reinstating the comparison left every
// test green.
//
// Two seats labelled with DIFFERENT origins still push identical bytes into the
// script -- MasterFingerprint and DerivationPath record where an xpub came from
// and take no part in CKDpub. A predicate comparing them would miss the
// duplicate exactly when the two seats were labelled differently, which is what
// a coordinator bug producing this shape would plausibly do.
func TestDerivesSameKeyIgnoresOriginMetadata(t *testing.T) {
	a := testKey(t)
	b := testKey(t)
	a.MasterFingerprint = 0xdeadbeef
	b.MasterFingerprint = 0xfeedface
	a.DerivationPath = bip32.Path{1, 2, 3}
	b.DerivationPath = bip32.Path{9}
	if !DerivesSameKey(a, b) {
		t.Fatal("two keys differing only in origin metadata are reported as different " +
			"keys. Origin records where the xpub came from; it never reaches the script, " +
			"and both of these push identical bytes")
	}

	// And the derivation agrees, so the claim above is measured rather than
	// asserted: same pubkey out, despite the differing metadata.
	pa, err := derivePubKey(a, 0, false)
	if err != nil {
		t.Fatalf("derivePubKey(a): %v", err)
	}
	pb, err := derivePubKey(b, 0, false)
	if err != nil {
		t.Fatalf("derivePubKey(b): %v", err)
	}
	if !pa.IsEqual(pb) {
		t.Fatal("the two keys derive DIFFERENT pubkeys, so ignoring origin metadata is " +
			"wrong and this test has been pinning the wrong contract")
	}
}
