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
			"md1pex28ssqyq8dvsssqrpqtgrnchdq5d29qqqqqqq8kjtcxg2y6qpz8fm27w8l7cpjf7s",
			"md1pex28ssx8adlhystu487m8803h3pxgez9hj202rg3fpjqmhfjgslnctpggzxqtwrulv",
			"md1pex28ssglafdzrw5720p4w2akd0uv95fwpl0csnhwffxrna7j7sp7d756gqgftjl",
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
			"md1plmxzssqyq802gggqpsq95peutks2x4zsqqqqqqy55aq4vsmnhy4s6j40htjz6gcz6k",
			"md1plmxzss9cn5j59s3jnsrcrhnlagpftrf9apnc3m9fy8uqfc85cha4nc5ht24nzp7mkm",
			"md1plmxzssgym4fkca3cxteqm6kacqcp59u7xtxux3d5d847wsf4xc94ng595puywp4",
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
			"md1pmv96ssqyq80tgggqpsypdqw0za5z34g5qqqqqqrrp4re8axqcyv2dn0l3jxe4qf0tt",
			"md1pmv96ssyjyfk37vq8ttqmwezk3s0yxcvgljh0cpq4332srgxp83g5gxyr9vvc97rh4u",
			"md1pmv96ssfwghwvpfq2c69r5vdqf0gtecep0y083eszd5c56cmc0kvdv4g9ma7ftd5",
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
			"md1plfwcssqyq8d3sssqrqcq95peutks2x4zsqqqqqqxa2hrvkhquzs246snlxvysynpz7",
			"md1plfwcss9cgvjule7dwmpmjzgrt7yfulflrwz84xs8jlktqtclx3ufr2nds2tje8yuax",
			"md1plfwcssfjpa6k36hrajvxn7lmv772kme4svn0zrkvgg6kh42e88gqtee3wew524y32",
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
			"md1pe8rfqcqypfdsssj5qqcyxppf4c5sqqqqqqhwsv0jskp2rsal4egz4ep5859p875x67psyknkujqgmzf0q",
			"md1pe8rfqcxgghvalgy07r0ck4wcczrgalt7lhxlg0x6vnl4rdcjgnpya7k5edv487ph7e3gs7jv7st75lfdv",
			"md1pe8rfqct5n4shwf72vqqqqqqn9svfgll7zvw5qnkxgeal5wa4wy86389z3gq870g9n6rs9wen273zstzps",
			"md1pe8rfqcd8wq0vdczfyy55tqsd5576trsa3p40nfpd7hsyjyf7vlx6hk2j6ckr4wf0m3sqgg75yh0kdx8qh",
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
			"md1ps9tuqcqypfdsssj5qqcy8ppf4c5sqqqqqqhwsv0jskp2rsal4egz4ep5859p875x67ps98wkjgwl38y33",
			"md1ps9tuqcxgghvalgy07r0ck4wcczrgalt7lhxlg0x6vnl4rdcjgnpya7k5edv487ph7e3geqh2crpdk7sje",
			"md1ps9tuqct5n4shwf72vqqqqqqn9svfgll7zvw5qnkxgeal5wa4wy86389z3gq870g9n6rsvsu4vdm3j2m79",
			"md1ps9tuqcd8wq0vdczfyy55tqsd5576trsa3p40nfpd7hsyjyf7vlx6hk2j6ckr4wf0m3sqpkmjzy99087lz",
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
			"md1p7lzwscqypfdsss3cqpsvyxppf4c5sqqqqqq4c405kaue8y9cty6a7c238e8v9y83vwlcw93nc5lcypjyn",
			"md1p7lzwscy0tru8rvxznryl7luuuqrdkjvj6mcazk4es64dw6xfcddq5fjen9spx8d4yehcu3whelymju5sq",
			"md1p7lzwscf87yzysted25qqqqqq4uwkmv3u685px949aqt8apah55cugtrqj3uh7hyzgfkg0r9r09t7pzluw",
			"md1p7lzwsc0gg4xu9ngrlwaq05gdyg5grjsgk6m39rarul9506t67cs42swdfu0lmjsu2mjqs7cxca5gpgycp",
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
			"md1phrdqqcqypfdsss3cqpsvy8ppf4c5sqqqqqq4c405kaue8y9cty6a7c238e8v9y83vwlcz2tk39sx5skmn",
			"md1phrdqqcy0tru8rvxznryl7luuuqrdkjvj6mcazk4es64dw6xfcddq5fjen9spx8d4yehc66ry5xwd2uva9",
			"md1phrdqqcf87yzysted25qqqqqq4uwkmv3u685px949aqt8apah55cugtrqj3uh7hyzgfkgfggszupgez83t",
			"md1phrdqqc0gg4xu9ngrlwaq05gdyg5grjsgk6m39rarul9506t67cs42swdfu0lmjsu2mjqk4444y77egu4y",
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
		"md1p68n3qsqyq8d33cuqqcxqpdqw0za5z34g5qqqqqqzs9j45rupfra7wqsmfhkzdrfsym",
		"md1p68n3qsxfwxtplvz2uahrsqcq9cl6sek5p7ddlgym5xkgsrdck38qvyrppdlchl84tt",
		"md1p68n3qsgkejvdggftsenf3j4e7zswrdq4ewq8ymvrddfvx399tvsqh0386gvkhkehg",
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
