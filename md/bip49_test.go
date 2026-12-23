package md

import (
	"encoding/hex"
	"errors"
	"testing"

	"seedhammer.com/bip32"
)

// Every card, id and path below was written by the released md-cli 0.25.0
// (tag descriptor-mnemonic-md-cli-v0.25.0) from the public BIP-39 test mnemonic
// "abandon ... about" (master fingerprint 73c5da0a):
//
//	keyed:   md encode '<shape>' --key @i=<xpub> [--fingerprint @i=73c5da0a]
//	keyless: md encode '<shape>' --force-chunked
//	ids:     md inspect <card>
//
// A keyed card carries the origin md itself chose for the shape, which is
// md-codec's canonical_origin answer. md writes no keyed card without one.
// A shape md-codec adds after 0.25.0 turns nothing red here; compare
// canonical_origin.rs on each re-pin.

type canonicalShape struct {
	shape string
	// keyed is md's card with keys; its origin is md-codec's table answer.
	keyed []string
	// pathless is md's card without keys and without a path.
	pathless []string
	origin   []uint32 // hardened components
	// ids are md inspect's, in this order: template, keyed policy, pathless policy.
	templateID, keyedPolicyID, pathlessPolicyID string
}

var canonicalShapes = []canonicalShape{
	{
		shape: "pkh",
		keyed: []string{
			"md1p553wssqyq8dvsssqrpqtgrnchdq592pq76f0qepgngqygax8av3les3x4rdqd40",
			"md1p553wss8lwfqhe20akwwlr0zzv3jyt0y575x3zjryphwny3pl8san4mplhf8v2h9",
			"md1p553wssglafdzrw5720p4w2akd0uv95fwpl0csnhwffxrna7j7se90lf8wqgrv0u",
		},
		pathless:         []string{"md1pacdqsqqyqpqqxzqg8ss909wsafx7"},
		origin:           []uint32{44, 0, 0},
		templateID:       "559e64b234f485622b4529bfe79d6122",
		keyedPolicyID:    "fc90e097847e5544abb6d3f7b2e7d3d9",
		pathlessPolicyID: "7b03b19ed19501a0091944e28664a805",
	},
	{
		shape: "wpkh",
		keyed: []string{
			"md1pean9ssqyq802gggqpsq95peutks2z4qsjjn5z4jrwwujkrfcn5x7u88nrnyrygv",
			"md1pean9ss99gtpr98q8s808l6szjkxjt6r83rk2jg0cqns0f30mtxq4agmphnztunt",
			"md1pean9ssgym4fkca3cxteqm6kacqcp59u7xtxux3d5d847wsf4xclsk42kngjkxqx",
		},
		pathless:         []string{"md1p65tgsqqyqpqqxqq53gxhz8hrtxe5"},
		origin:           []uint32{84, 0, 0},
		templateID:       "45775d4d6561625de6efadaad70a1e9b",
		keyedPolicyID:    "1c0170fe82855f60eeca91a9899b0abe",
		pathlessPolicyID: "3ace1082550f64756b7ad166c0787cb2",
	},
	{
		shape: "tr keypath",
		keyed: []string{
			"md1plw82qsqyq80tgggqpsypdqw0za5zs4gyvvx50yl5crq33f5jyg03fx3ckv56q3l",
			"md1plw82qs8drucqwkkpkaj9drq7gdsc3l9wlszptrz4qxsvz0z3gsu2strmquxt4fm",
			"md1plw82qsfwghwvpfq2c69r5vdqf0gtecep0y083eszd5c56cmc0k346extqcclcmm",
		},
		pathless:         []string{"md1pcdqaqqqyqpqqxqstu53thaa6mh9a"},
		origin:           []uint32{86, 0, 0},
		templateID:       "6a69ed9bce2b51c6fa20895e2209a4a2",
		keyedPolicyID:    "6ae6d59e8d1e028caba2bced7c7d76f0",
		pathlessPolicyID: "1e8e809032090ba6eb393cced7a454b4",
	},
	{
		shape: "sh(wpkh)",
		keyed: []string{
			"md1plzqpqsqyq8d3sssqrqcq95peutks2z4qsm42udj6urs2p24cgvjc05td4yxtqqmq7",
			"md1plzqpqsx0ulxhdsaepyp4lzy705l3hpr6ngre0m9s9u0ng7y3kg8s08uejgevfy380",
			"md1plzqpqst4dr4w8mycd8alkeau4dhntqex7y8vcs34d024jwwsq3qtfrt8fltl9d",
		},
		pathless:         []string{"md1p72umqqqyqpqqxpsqqp0rf3r2ggg9vk"},
		origin:           []uint32{49, 0, 0},
		templateID:       "6a20808f307d122a21916d788ce233e0",
		keyedPolicyID:    "8807be805f4edd6cf06e7adbd6bd657e",
		pathlessPolicyID: "9eda2151ae6b33e36bb99c585b59a79b",
	},
	{
		shape: "wsh(multi)",
		keyed: []string{
			"md1p4t77qcqypfdsssj5qqcyxppg4cyja6p372zc9gwrh7h9q2hyxs7s5yl6smtcxjz9su3jc7dpjyfg7r",
			"md1p4t77qcxem7sgluxl3d2a3syx3m7halwd7s7d5e8l2xm3y3xzfmadfj6e20ur0anzstahr692d657ch",
			"md1p4t77qct5n4shwf72wvkp39rllcf36szwcer8h73mk4csl2yu529qqleaqk0gwfmsq7pad9tzzelh8x",
			"md1p4t77qcv7cmsyjgffgkpqmffa5k8pmzr2lxjzma0qfygnue7d40v4943v82ujlhrqqmsugupwwlp376",
		},
		pathless:         []string{"md1pkuj2sqqyppqqxppsg2afwe00fe5daf5"},
		origin:           []uint32{48, 0, 0, 2},
		templateID:       "a235ee7574702e45f80089c07e73ed22",
		keyedPolicyID:    "949c621144d15257e4cc94921c8dbbc3",
		pathlessPolicyID: "16ba6a79d0a4ce757cf4186d618b640f",
	},
	{
		shape: "wsh(sortedmulti)",
		keyed: []string{
			"md1pnn5xscqypfdsssj5qqcy8ppg4cyja6p372zc9gwrh7h9q2hyxs7s5yl6smtcxjz9swggm909ue06cw",
			"md1pnn5xscxem7sgluxl3d2a3syx3m7halwd7s7d5e8l2xm3y3xzfmadfj6e20ur0anzspgp4s865a8cez",
			"md1pnn5xsct5n4shwf72wvkp39rllcf36szwcer8h73mk4csl2yu529qqleaqk0gwfmsq55tm0fjm7v3xn",
			"md1pnn5xscv7cmsyjgffgkpqmffa5k8pmzr2lxjzma0qfygnue7d40v4943v82ujlhrqq3927kr7hcjhl0",
		},
		pathless:         []string{"md1pk73dsqqyppqqxppcg2wvsdx779tpnzy"},
		origin:           []uint32{48, 0, 0, 2},
		templateID:       "aad0e0e0718cbe91da67cc2bd72c68c9",
		keyedPolicyID:    "568989eaf0344d86c41b9d02e2708f03",
		pathlessPolicyID: "465a5fc124beb89ab17198e1e4a68761",
	},
	{
		shape: "sh(wsh(multi))",
		keyed: []string{
			"md1p572tscqypfdsss3cqpsvyxppg4cyjhz47jmhnyushpvnthmp2ylyas5s793mlr6cseaemvayqfvkpj",
			"md1p572tsc8cwxcv9xxflaleecqxmdye94h369dtnp426a5vns66pgn9nxtqzvwm2fn0s6fy47e4q0wc67",
			"md1p572tscf87yzysted2kh36mdj8ng7syck5h5pvl58k7jnr3pvvz28jl6usfpxe6z9qy3fuwu9lrv2wu",
			"md1p572tscwdctxs87a6qlgs6g3gs89q3d4hz2868e7tgl5h4a3p24qu6ncllh9pc4hyq2pfu5wm0lhz26",
		},
		pathless:         []string{"md1pnzh3sqqyppqqxpsscy9qty55usjm60tpk"},
		origin:           []uint32{48, 0, 0, 1},
		templateID:       "ed9b6a1d5a268b12b6d20c3e5d90d39b",
		keyedPolicyID:    "d6c0cf69762aff33ba4ef825f2062757",
		pathlessPolicyID: "7eb6facb31258880114f9b1dfd66bd72",
	},
	{
		shape: "sh(wsh(sortedmulti))",
		keyed: []string{
			"md1pcu2eqcqypfdsss3cqpsvy8ppg4cyjhz47jmhnyushpvnthmp2ylyas5s793mlr6cs02mmp4kzh3xm9",
			"md1pcu2eqc8cwxcv9xxflaleecqxmdye94h369dtnp426a5vns66pgn9nxtqzvwm2fn0se8g52qxh8dlqk",
			"md1pcu2eqcf87yzysted2kh36mdj8ng7syck5h5pvl58k7jnr3pvvz28jl6usfpxe6z9q8l9a69kgt0d55",
			"md1pcu2eqcwdctxs87a6qlgs6g3gs89q3d4hz2868e7tgl5h4a3p24qu6ncllh9pc4hyqf09aqhgch59sj",
		},
		pathless:         []string{"md1per8vsqqyppqqxpssuy9q9wk9gq0hctkpc"},
		origin:           []uint32{48, 0, 0, 1},
		templateID:       "32795543e9a20f7dda367c90a69a5e9e",
		keyedPolicyID:    "579335a047f402022db29aefc67f7fa4",
		pathlessPolicyID: "1e7daf30baae47af2b4851f25b4048d8",
	},
}

// nonCanonicalShapes are pathless cards md wrote for shapes its table has no
// entry for: md inspect answers "origin: unspecified", exit 4.
var nonCanonicalShapes = []struct {
	shape    string
	pathless string
}{
	{"sh(sortedmulti)", "md1p52yeqqqyppqqxp3cg2amh0h56vq3l9s"},
	{"sh(multi)", "md1patquqqqyppqqxp3sg26uyudh9s65j6f"},
	{"wsh(pk)", "md1pjar2sqqyqpqqxpzsq4mg465lz5srxv"},
	{"tr with a tree", "md1pmrccqqqyppqqxqj2se54kkfl4kc6aa"},
}

func hardenedPath(comps []uint32) bip32.Path {
	p := make(bip32.Path, len(comps))
	for i, c := range comps {
		p[i] = c + 0x80000000
	}
	return p
}

func reassembled(t *testing.T, chunks []string) *descriptor {
	t.Helper()
	d, err := Reassemble(chunks)
	if err != nil {
		t.Fatalf("Reassemble: %v", err)
	}
	return d
}

func checkIDs(t *testing.T, d *descriptor, templateID, policyID string) {
	t.Helper()
	tid, err := WalletDescriptorTemplateId(d)
	if err != nil {
		t.Fatalf("template id: %v", err)
	}
	if got := hex.EncodeToString(tid[:]); got != templateID {
		t.Errorf("template id = %s, md says %s", got, templateID)
	}
	pid, err := WalletPolicyId(d)
	if err != nil {
		t.Fatalf("policy id: %v", err)
	}
	if got := hex.EncodeToString(pid[:]); got != policyID {
		t.Errorf("wallet policy id = %s, md says %s", got, policyID)
	}
}

func checkExpandedPaths(t *testing.T, chunks []string, want bip32.Path) {
	t.Helper()
	_, keys, err := ExpandWalletPolicyChunks(chunks)
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	for _, k := range keys {
		if k.OriginPath.String() != want.String() {
			t.Errorf("@%d origin = %s, want %s", k.Index, k.OriginPath, want)
		}
	}
}

func TestCanonicalOriginTableMatchesMdCodec(t *testing.T) {
	for _, s := range canonicalShapes {
		t.Run(s.shape, func(t *testing.T) {
			keyed := reassembled(t, s.keyed)
			written, err := resolveOriginRaw(keyed, 0)
			if err != nil {
				t.Fatal(err)
			}
			want := hardenedPath(s.origin)
			if got := componentsToPath(written.components); got.String() != want.String() {
				t.Fatalf("md's card carries %s, the row says %s", got, want)
			}
			got, ok := canonicalOrigin(keyed.tree)
			if !ok || componentsToPath(got.components).String() != want.String() {
				t.Errorf("canonicalOrigin = %s (%v), md-codec says %s", componentsToPath(got.components), ok, want)
			}
			checkIDs(t, keyed, s.templateID, s.keyedPolicyID)

			pathless := reassembled(t, s.pathless)
			checkIDs(t, pathless, s.templateID, s.pathlessPolicyID)
			checkExpandedPaths(t, s.pathless, want)
		})
	}
	for _, s := range nonCanonicalShapes {
		t.Run(s.shape, func(t *testing.T) {
			if _, err := Reassemble([]string{s.pathless}); !errors.Is(err, errMissingExplicitOrigin) {
				t.Errorf("err = %v, want %v", err, errMissingExplicitOrigin)
			}
		})
	}
}

// The single-string (unchunked) form md writes by default, as vendored in
// testdata/vectors/sh_wpkh.phrase.txt.
func TestShWpkhPathlessSingleStringCardDecodes(t *testing.T) {
	tpl, err := Decode("md1pqqgqpsvqcfxah9lunmga3")
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if tpl.Root != ScriptSh || !tpl.InnerWpkh || tpl.N != 1 {
		t.Errorf("template = %+v, want sh(wpkh) with one slot", tpl)
	}
}

// md writes no keyed card without a path, so this one is md's keyed card with
// the path declaration emptied: the ids must not move, and the path must be read.
func TestShWpkhKeyedPathlessCardReadsBip49(t *testing.T) {
	s := canonicalShapes[3]
	d := reassembled(t, s.keyed)
	d.pathDecl.shared = &originPath{}
	d.pathDecl.divergent = nil
	chunks, err := split(d)
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	if o, err := resolveOriginRaw(reassembled(t, chunks), 0); err != nil || len(o.components) != 0 {
		t.Fatalf("the card still carries a path: %v (%v)", o.components, err)
	}
	checkIDs(t, reassembled(t, chunks), s.templateID, s.keyedPolicyID)
	checkExpandedPaths(t, chunks, hardenedPath(s.origin))
}

func TestShWpkhEntryNeedsExactlyOneChild(t *testing.T) {
	wpkh := node{tag: tagWpkh, body: keyArgBody{}}
	two := node{tag: tagSh, body: childrenBody{children: []node{wpkh, wpkh}}}
	if isShWpkh(two) {
		t.Error("isShWpkh accepts sh with two children")
	}
	if _, ok := canonicalOrigin(two); ok {
		t.Error("canonicalOrigin answers for sh with two children")
	}
}

// A card that says another path keeps it: md's cards for m/49'/1'/1'.
func TestShWpkhExplicitOtherPathIsKept(t *testing.T) {
	keyed := []string{
		"md1pe5w6ssqyq8d33cuqqcxqpdqw0za5zs4gy2qk2ks0s9y0he6fwxtq5xadcjuhwhh9l",
		"md1pe5w6ssylkp9wwm3cqvqzu0agvm2qlxkl5zd6rtygpkutgnsxzmxgc96t6mg3px3j4",
		"md1pe5w6ssgc6ssjhpnxnr9tnu9qux6ptjuqwfkcx66jcdz22keqqwrpzzntf943zy",
	}
	const keyless = "md1ps2ujqqqyq8d33cuqqcxqqe5h9q4fwfq53u"
	const templateID = "6a20808f307d122a21916d788ce233e0"
	path := hardenedPath([]uint32{49, 1, 1})

	checkIDs(t, reassembled(t, keyed), templateID, "20973f29cadf1b7b03ace01a6afa9b7a")
	checkExpandedPaths(t, keyed, path)
	checkIDs(t, reassembled(t, []string{keyless}), templateID, "243d62a1cbe45731b91c0d80c7de7aac")
	checkExpandedPaths(t, []string{keyless}, path)

	got, err := StripToTemplate(keyed)
	if err != nil {
		t.Fatalf("StripToTemplate: %v", err)
	}
	if len(got) != 1 || got[0] != keyless {
		t.Errorf("template = %v, want %s", got, keyless)
	}
}

// The device goes on engraving the BIP-49 path (md's `--path bip49` card); the
// other shapes' templates stay md's pathless cards.
func TestStripToTemplateOutputPerShape(t *testing.T) {
	for _, s := range canonicalShapes {
		t.Run(s.shape, func(t *testing.T) {
			want := s.pathless
			if s.shape == "sh(wpkh)" {
				want = []string{"md1pu3hssqqyq8d3sssqrqcqqu3k7nkx2qktgv"}
			}
			got, err := StripToTemplate(s.keyed)
			if err != nil {
				t.Fatalf("StripToTemplate: %v", err)
			}
			if len(got) != len(want) || got[0] != want[0] {
				t.Errorf("template = %v, want %v", got, want)
			}
		})
	}
}
