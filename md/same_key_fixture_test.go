package md

import (
	"os"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip39"
)

// Cards made by hand whose two slots hold keys at steps that `md encode` never
// writes. gui/same_key_test.go reads them. The keys are of the published phrase
// "abandon ... about": account 0 (X), a child of it, or account 1 (another key of
// the same person).
//
// Set MD_REGEN_SAME_KEY=1 to rewrite the files after an intentional change.
var sameKeyCards = []struct {
	name   string
	top    tag
	origin [2][]pathComponent // below 84'/0'
	key    [2][]uint32        // steps from m/84'/0'
	use    [2]useSitePath
	// keyless leaves the keys out: they come from key cards.
	keyless bool
}{
	{"same_key_multi_0_2", tagMulti, sameAccount, bothX, [2]useSitePath{plainSteps(0, 1), plainSteps(0, 2)}, false},
	{"same_key_sorted_0_2", tagSortedMulti, sameAccount, bothX, [2]useSitePath{plainSteps(0, 1), plainSteps(0, 2)}, false},
	{"same_key_taproot_0_2", tagMultiA, sameAccount, bothX, [2]useSitePath{plainSteps(0, 1), plainSteps(0, 2)}, false},
	{"same_key_change", tagMulti, sameAccount, bothX, [2]useSitePath{plainSteps(0, 2), plainSteps(1, 2)}, false},
	{"same_key_three", tagMulti, sameAccount, bothX, [2]useSitePath{plainSteps(0, 1, 2), plainSteps(5, 1, 7)}, false},
	{"same_key_depth", tagMulti, [2][]pathComponent{{{true, 0}}, {{true, 0}, {false, 5}}},
		[2][]uint32{{hardened}, {hardened, 5}}, [2]useSitePath{plainSteps(0, 5), {}}, false},
	{"same_key_depth_keyless", tagMulti, [2][]pathComponent{{{true, 0}}, {{true, 0}, {false, 5}}},
		[2][]uint32{{hardened}, {hardened, 5}}, [2]useSitePath{plainSteps(0, 5), {}}, true},
	{"same_key_hardened", tagMulti, sameAccount, bothX, [2]useSitePath{
		{hasMultipath: true, multipath: []alternative{{true, 0}, {false, 1}}},
		{hasMultipath: true, multipath: []alternative{{true, 0}, {false, 2}}}}, false},
	{"two_keys_swapped", tagMulti, sameAccount, bothX, [2]useSitePath{plainSteps(0, 1), plainSteps(1, 0)}, false},
	{"two_keys_accounts_0_2", tagSortedMulti, [2][]pathComponent{{{true, 0}}, {{true, 1}}},
		[2][]uint32{{hardened}, {hardened + 1}}, [2]useSitePath{plainSteps(0, 2), plainSteps(0, 2)}, false},
}

const hardened = hdkeychain.HardenedKeyStart

var (
	sameAccount = [2][]pathComponent{{{true, 0}}, {{true, 0}}}
	bothX       = [2][]uint32{{hardened}, {hardened}}
)

func plainSteps(alts ...uint32) useSitePath {
	u := useSitePath{hasMultipath: true}
	for _, a := range alts {
		u.multipath = append(u.multipath, alternative{value: a})
	}
	return u
}

func TestSameKeyFixturesMatchTheirGenerator(t *testing.T) {
	m, err := bip39.ParseMnemonic(strings.Repeat("abandon ", 11) + "about")
	if err != nil {
		t.Fatal(err)
	}
	master, err := hdkeychain.NewMaster(bip39.MnemonicSeed(m, ""), &chaincfg.MainNetParams)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range sameKeyCards {
		t.Run(v.name, func(t *testing.T) {
			leaf := node{tag: v.top, body: multiKeysBody{k: 2, indices: []uint8{0, 1}}}
			d := &descriptor{n: 2, useSite: v.use[0], tree: over(tagWsh, leaf)}
			if v.top == tagMultiA {
				d.tree = node{tag: tagTr, body: trBody{ik: InternalKeyNUMS, tree: &leaf}}
			}
			d.pathDecl = pathDecl{n: 2}
			d.tlv.fpPresent, d.tlv.pubPresent = true, true
			for i := range 2 {
				path := append([]pathComponent{{true, 84}, {true, 0}}, v.origin[i]...)
				d.pathDecl.divergent = append(d.pathDecl.divergent, originPath{components: path})
				k := master
				for _, s := range append([]uint32{hardened + 84, hardened}, v.key[i]...) {
					if k, err = k.Derive(s); err != nil {
						t.Fatal(err)
					}
				}
				pub, err := k.ECPubKey()
				if err != nil {
					t.Fatal(err)
				}
				p := idxPub{idx: uint8(i)}
				copy(p.xpub[:32], k.ChainCode())
				copy(p.xpub[32:], pub.SerializeCompressed())
				d.tlv.pubkeys = append(d.tlv.pubkeys, p)
				d.tlv.fingerprints = append(d.tlv.fingerprints, idxFP{idx: uint8(i), fp: [4]byte{0x73, 0xc5, 0xda, 0x0a}})
			}
			if v.keyless {
				d.tlv.pubPresent, d.tlv.pubkeys = false, nil
			}
			if !useSitePathEqual(v.use[0], v.use[1]) {
				d.tlv.useSitePresent = true
				d.tlv.useSiteOverrides = []idxUseSite{{idx: 1, path: v.use[1]}}
			}
			chunks, err := split(d)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := ExpandWalletPolicyChunks(chunks); err != nil {
				t.Fatalf("the card is not read: %v", err)
			}
			want := strings.Join(chunks, "\n") + "\n"
			if os.Getenv("MD_REGEN_SAME_KEY") == "1" {
				if err := os.WriteFile(dupSeatPath(v.name), []byte(want), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, err := os.ReadFile(dupSeatPath(v.name))
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != want {
				t.Errorf("%s is not what its generator makes; MD_REGEN_SAME_KEY=1 rewrites it", v.name)
			}
		})
	}
}
