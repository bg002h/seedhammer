package md

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
)

// The vectors of SPEC_mk1_optional_wallet_tie_v0_4 section 7, row
// tie_vector_file: a copy of the file md-codec tests with
// (crates/md-codec/tests/vectors/), not made by md-codec. A policy that `md`
// refuses to write is in it too, so the test builds the trees itself.
const tieVectorFile = "testdata/tie-vectors-mk1-v0_4.tsv"

const tieVectorNUMS = "50929b74c1a04954b78b4b6035e97a5e078a5a0f28ec96d547bfee9ace803ac0"

type tieVector struct {
	wallet, template, letters, tie, preimage string
}

func loadTieVectors(t *testing.T) (map[byte][65]byte, []tieVector) {
	t.Helper()
	raw, err := os.ReadFile(tieVectorFile)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[byte][65]byte{}
	var rows []tieVector
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if rest, ok := strings.CutPrefix(line, "# key "); ok {
			letter, xpub, _ := strings.Cut(rest, " ")
			keys[letter[0]] = tieTestKey(t, xpub)
			continue
		}
		f := strings.Split(line, "\t")
		if strings.HasPrefix(line, "#") || f[0] == "wallet" {
			continue
		}
		if len(f) != 5 {
			t.Fatalf("row %q has %d columns", line, len(f))
		}
		rows = append(rows, tieVector{f[0], f[1], f[2], f[3], f[4]})
	}
	return keys, rows
}

func tieTestKey(t *testing.T, xpub string) (out [65]byte) {
	t.Helper()
	k, err := hdkeychain.NewKeyFromString(xpub)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := k.ECPubKey()
	if err != nil {
		t.Fatal(err)
	}
	copy(out[:32], k.ChainCode())
	copy(out[32:], pub.SerializeCompressed())
	return out
}

// tieParser reads the templates of the vector file into the tree a card holds.
type tieParser struct {
	t     *testing.T
	s     string
	sites map[uint8]useSitePath
}

func (p *tieParser) eat(lit string) {
	p.t.Helper()
	if !strings.HasPrefix(p.s, lit) {
		p.t.Fatalf("want %q at %q", lit, p.s)
	}
	p.s = p.s[len(lit):]
}

func (p *tieParser) number() uint32 {
	n := 0
	for n < len(p.s) && p.s[n] >= '0' && p.s[n] <= '9' {
		n++
	}
	v, err := strconv.ParseUint(p.s[:n], 10, 32)
	if err != nil {
		p.t.Fatal(err)
	}
	p.s = p.s[n:]
	return uint32(v)
}

func (p *tieParser) key() uint8 {
	p.eat("@")
	idx := uint8(p.number())
	p.eat("/")
	var u useSitePath
	if strings.HasPrefix(p.s, "<") {
		p.eat("<")
		u.hasMultipath = true
		u.multipath = append(u.multipath, alternative{value: p.number()})
		for strings.HasPrefix(p.s, ";") {
			p.eat(";")
			u.multipath = append(u.multipath, alternative{value: p.number()})
		}
		p.eat(">/")
	}
	p.eat("*")
	p.sites[idx] = u
	return idx
}

func (p *tieParser) wrap(tg tag) node {
	n := node{tag: tg, body: childrenBody{children: []node{p.node()}}}
	p.eat(")")
	return n
}

func (p *tieParser) node() node {
	if strings.HasPrefix(p.s, "{") {
		p.eat("{")
		l := p.node()
		p.eat(",")
		r := p.node()
		p.eat("}")
		return node{tag: tagTapTree, body: childrenBody{children: []node{l, r}}}
	}
	if strings.HasPrefix(p.s, "v:") {
		p.eat("v:")
		return node{tag: tagVerify, body: childrenBody{children: []node{p.node()}}}
	}
	name, rest, _ := strings.Cut(p.s, "(")
	p.s = rest
	switch name {
	case "wsh":
		return p.wrap(tagWsh)
	case "sh":
		return p.wrap(tagSh)
	case "older":
		n := node{tag: tagOlder, body: timelockBody(p.number())}
		p.eat(")")
		return n
	case "or_d", "and_v":
		tg := map[string]tag{"or_d": tagOrD, "and_v": tagAndV}[name]
		l := p.node()
		p.eat(",")
		r := p.node()
		p.eat(")")
		return node{tag: tg, body: childrenBody{children: []node{l, r}}}
	case "multi", "sortedmulti", "multi_a", "sortedmulti_a":
		tg := map[string]tag{"multi": tagMulti, "sortedmulti": tagSortedMulti,
			"multi_a": tagMultiA, "sortedmulti_a": tagSortedMultiA}[name]
		b := multiKeysBody{k: uint8(p.number())}
		for strings.HasPrefix(p.s, ",") {
			p.eat(",")
			b.indices = append(b.indices, p.key())
		}
		p.eat(")")
		return node{tag: tg, body: b}
	case "tr":
		var b trBody
		switch {
		case strings.HasPrefix(p.s, "UNSPENDABLE(liana)"):
			p.eat("UNSPENDABLE(liana)")
			b.ik = InternalKeyLianaUnspendable
		case strings.HasPrefix(p.s, tieVectorNUMS):
			p.eat(tieVectorNUMS)
			b.ik = InternalKeyNUMS
		default:
			b.keyIndex = p.key()
		}
		if strings.HasPrefix(p.s, ",") {
			p.eat(",")
			leaf := p.node()
			b.tree = &leaf
		}
		p.eat(")")
		return node{tag: tagTr, body: b}
	}
	// A key fragment. pkh is a root of its own, and a fragment inside a script.
	inside := name == "pk" || name == "pkh" && len(p.sites) > 0
	tg := map[string]tag{"pk": tagPkK, "pkh": tagPkh, "wpkh": tagWpkh}[name]
	if name == "pkh" && inside {
		tg = tagPkH
	}
	n := node{tag: tg, body: keyArgBody{index: p.key()}}
	p.eat(")")
	return n
}

// tieDescriptor is the card of a vector, with its keys when they are given.
func tieDescriptor(t *testing.T, template string, keys [][65]byte) *descriptor {
	t.Helper()
	p := &tieParser{t: t, s: template, sites: map[uint8]useSitePath{}}
	d := &descriptor{tree: p.node()}
	if p.s != "" {
		t.Fatalf("%q is left of %q", p.s, template)
	}
	d.n = uint8(len(p.sites))
	d.pathDecl.n = d.n
	d.useSite = p.sites[0]
	for i := uint8(1); i < d.n; i++ {
		if !useSitePathEqual(p.sites[i], d.useSite) {
			d.tlv.useSitePresent = true
			d.tlv.useSiteOverrides = append(d.tlv.useSiteOverrides, idxUseSite{idx: i, path: p.sites[i]})
		}
	}
	for i, k := range keys {
		d.tlv.pubPresent = true
		d.tlv.pubkeys = append(d.tlv.pubkeys, idxPub{idx: uint8(i), xpub: k})
	}
	return d
}

// Row device_tie_equals_md_codec: the hashed bytes and the tie of each of the
// 40 policies, with the keys on the card and with them given beside a key-less one.
func Test_device_tie_equals_md_codec(t *testing.T) {
	letters, rows := loadTieVectors(t)
	if len(rows) != 40 {
		t.Fatalf("%d vectors, want 40", len(rows))
	}
	byTie, byWallet := map[string]string{}, map[string]string{}
	for _, v := range rows {
		var keys [][65]byte
		var beside []ExpandedKey
		for i := range v.letters {
			k := letters[v.letters[i]]
			keys = append(keys, k)
			beside = append(beside, ExpandedKey{Index: uint8(i), Xpub: k, XpubPresent: true})
		}
		for _, c := range []struct {
			how  string
			d    *descriptor
			keys []ExpandedKey
		}{
			{"on the card", tieDescriptor(t, v.template, keys), nil},
			{"beside the card", tieDescriptor(t, v.template, nil), beside},
		} {
			pre, err := walletTiePreimage(c.d, c.keys)
			if err != nil {
				t.Errorf("%s, keys %s: %v", v.wallet, c.how, err)
				continue
			}
			if got := hex.EncodeToString(pre); got != v.preimage {
				t.Errorf("%s, keys %s: hashed bytes\n got %s\nwant %s", v.wallet, c.how, got, v.preimage)
			}
			sum := sha256.Sum256(pre)
			if got := hex.EncodeToString(sum[:4]); got != v.tie {
				t.Errorf("%s, keys %s: tie %s, want %s", v.wallet, c.how, got, v.tie)
			}
		}
		if w, ok := byTie[v.tie]; ok && w != v.wallet {
			t.Errorf("%s and %s have one tie", w, v.wallet)
		}
		if tie, ok := byWallet[v.wallet]; ok && tie != v.tie {
			t.Errorf("%s has two ties", v.wallet)
		}
		byTie[v.tie], byWallet[v.wallet] = v.wallet, v.tie
	}
	if len(byTie) != 33 {
		t.Errorf("%d ties, want 33", len(byTie))
	}
}

// The tie as the callers get it: from the strings of a card.
func TestWalletTieOfACard(t *testing.T) {
	letters, _ := loadTieVectors(t)
	const template = "wsh(sortedmulti(2,@0/<0;1>/*,@1/<0;1>/*,@2/<0;1>/*))"
	abc := [][65]byte{letters['A'], letters['B'], letters['C']}
	card := func(keys [][65]byte) []string {
		strs, err := split(tieDescriptor(t, template, keys))
		if err != nil {
			t.Fatal(err)
		}
		return strs
	}
	if tie, err := WalletTie(card(abc)); err != nil || hex.EncodeToString(tie[:]) != "7cb27ebf" {
		t.Errorf("WalletTie = %x, %v", tie, err)
	}
	keyless := card(nil)
	var missing *WalletTieKeysMissingError
	if _, err := WalletTie(keyless); !errors.As(err, &missing) || missing.Idx != 0 {
		t.Errorf("key-less card: %v, want place 0 missing", err)
	}
	keys := []ExpandedKey{{Index: 2}, {Index: 1, Xpub: abc[1], XpubPresent: true}, {Index: 0, Xpub: abc[0], XpubPresent: true}}
	if _, err := WalletTieWithKeys(keyless, keys); !errors.As(err, &missing) || missing.Idx != 2 {
		t.Errorf("without @2: %v, want place 2 missing", err)
	}
	keys[0].Xpub, keys[0].XpubPresent = letters['D'], true
	if tie, err := WalletTieWithKeys(keyless, keys); err != nil || hex.EncodeToString(tie[:]) != "4bb3aabd" {
		t.Errorf("wallet two = %x, %v", tie, err)
	}
	// A key beside a card that has one for the place does not replace it.
	if tie, err := WalletTieWithKeys(card(abc), keys); err != nil || hex.EncodeToString(tie[:]) != "7cb27ebf" {
		t.Errorf("a card with its keys = %x, %v", tie, err)
	}
}

// What has no script has no tie, and a missing key is reported first.
func TestWalletTieNoAddress(t *testing.T) {
	letters, _ := loadTieVectors(t)
	ab := [][65]byte{letters['A'], letters['B']}
	hard := tieDescriptor(t, "wsh(multi(2,@0/<0;1>/*,@1/<0;1>/*))", ab)
	hard.useSite.wildcardHardened = true
	altHard := tieDescriptor(t, "wsh(multi(2,@0/<0;1>/*,@1/<0;1>/*))", ab)
	altHard.useSite.multipath[1].hardened = true
	// A sortedmulti below another fragment, which md-codec refuses to convert.
	nested := tieDescriptor(t, "wsh(and_v(v:sortedmulti(1,@0/<0;1>/*,@1/<0;1>/*),older(9)))", ab)
	lianaBare := tieDescriptor(t, "tr(@0/<0;1>/*)", ab[:1])
	lianaBare.tree.body = trBody{ik: InternalKeyLianaUnspendable}
	lianaThird := tieDescriptor(t, "tr(UNSPENDABLE(liana),pk(@0/<0;1;2>/*))", ab[:1])
	// andor: md-codec can work it out, this device's emitter cannot.
	andor := tieDescriptor(t, "wsh(multi(1,@0/<0;1>/*,@1/<0;1>/*))", ab)
	andor.tree = node{tag: tagWsh, body: childrenBody{children: []node{{tag: tagAndOr, body: childrenBody{children: []node{
		{tag: tagPkK, body: keyArgBody{index: 0}},
		{tag: tagOlder, body: timelockBody(9)},
		{tag: tagPkK, body: keyArgBody{index: 1}},
	}}}}}}
	// Not a script: a bare V at the root.
	untyped := tieDescriptor(t, "wsh(v:multi(1,@0/<0;1>/*,@1/<0;1>/*))", ab)
	badKey := tieDescriptor(t, "wpkh(@0/<0;1>/*)", ab[:1])
	badKey.tlv.pubkeys[0].xpub[32] = 9
	for name, d := range map[string]*descriptor{
		"hardened wildcard": hard, "hardened alternative": altHard, "nested sortedmulti": nested,
		"liana without a tree": lianaBare, "liana, three alternatives": lianaThird,
		"andor": andor, "not a script": untyped, "not a point": badKey,
	} {
		if pre, err := walletTiePreimage(d, nil); !errors.Is(err, ErrWalletTieNoAddress) {
			t.Errorf("%s: %x, %v; want ErrWalletTieNoAddress", name, pre, err)
		}
		if name == "not a point" {
			continue
		}
		var missing *WalletTieKeysMissingError
		d.tlv.pubkeys = slices.Clone(d.tlv.pubkeys)[:0]
		if _, err := walletTiePreimage(d, nil); !errors.As(err, &missing) {
			t.Errorf("%s without keys: %v; the missing key comes first", name, err)
		}
	}
}
