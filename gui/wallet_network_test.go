package gui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip32"
	"seedhammer.com/bip39"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// A wallet whose slots are all test-network slots gets a test-network key card
// from this device and is read back with test-network addresses.

func TestWalletNetwork(t *testing.T) {
	for _, c := range []struct {
		name  string
		paths []string
		test  bool
	}{
		{"test slots", []string{"m/48'/1'/0'/2'", "m/48'/1'/1'/2'"}, true},
		{"mainnet slots", []string{"m/48'/0'/0'/2'", "m/48'/0'/1'/2'"}, false},
		{"mixed, test first", []string{"m/48'/1'/0'/2'", "m/48'/0'/0'/2'"}, false},
		{"mixed, mainnet first", []string{"m/48'/0'/0'/2'", "m/48'/1'/0'/2'"}, false},
		{"no coin type", []string{"m/45'/1'", "m"}, false},
		{"a test slot beside one with no coin type", []string{"m/45'", "m/84'/1'/0'"}, true},
		{"another coin", []string{"m/48'/2'/0'/2'"}, false},
		{"unhardened 1", []string{"m/48'/1/0'/2'"}, false},
		{"Refugium test slot", []string{"m/270028'/1'/0'"}, true},
		{"Refugium mainnet slot", []string{"m/270028'/0'/0'"}, false},
		{"no slot", nil, false},
	} {
		var paths []bip32.Path
		for _, s := range c.paths {
			p, err := bip32.ParsePath(s)
			if err != nil {
				t.Fatal(err)
			}
			paths = append(paths, p)
		}
		if got := walletNetwork(paths) == &chaincfg.TestNet3Params; got != c.test {
			t.Errorf("%s: test network = %v, want %v", c.name, got, c.test)
		}
	}
	// The key cards decide only when no slot has a coin type.
	test, main := mk.Card{Network: "testnet"}, mk.Card{Network: "mainnet"}
	path := func(s string) []bip32.Path {
		p, err := bip32.ParsePath(s)
		if err != nil {
			t.Fatal(err)
		}
		return []bip32.Path{p}
	}
	for _, c := range []struct {
		path  string
		cards []mk.Card
		test  bool
	}{
		{"m/45'", []mk.Card{test, test}, true},
		{"m/45'", []mk.Card{main, test}, true},
		{"m/48'/2'/0'/2'", []mk.Card{test}, true},
		{"m/45'", []mk.Card{main, main}, false},
		{"m/48'/0'/0'/2'", []mk.Card{test}, false},
		{"m/48'/1'/0'/2'", []mk.Card{main}, true},
	} {
		if got := walletNetwork(path(c.path), c.cards...) == &chaincfg.TestNet3Params; got != c.test {
			t.Errorf("%s with %d cards: test network = %v, want %v", c.path, len(c.cards), got, c.test)
		}
	}
}

// The build flow's verify and restore document take the network from the run's
// key cards too: an assembled md1 with no coin type does not say it.
func TestBuildFlowHandsOnTheCardNetwork(t *testing.T) {
	body := funcBody(t, "multisig_build.go", "func buildMultisigPolicyFlow(")
	for _, want := range []string{"rec.cardNet = walletNetwork(nil, cosigners...)", "markTestKeys(keys, cosigners)"} {
		if !strings.Contains(body, want) {
			t.Errorf("buildMultisigPolicyFlow lacks %q", want)
		}
	}
	full, _ := netWallet(t, netCard(t, originsUser, "m/45'", "testnet"), netCard(t, originsLegal, "m/45'/0'", "testnet"))
	tpl, keys, err := md.ExpandWalletPolicyChunks(full)
	if err != nil {
		t.Fatal(err)
	}
	markTestKeys(keys, []mk.Card{netCard(t, originsUser, "m/45'", "testnet")})
	lines, _, err := multisigRestoreLines(full, tpl, keys)
	if err != nil {
		t.Fatal(err)
	}
	if doc := strings.Join(lines, ""); addressKind(doc) != "tb1" || !strings.Contains(doc, "tpub") {
		t.Errorf("restore document:\n%s", doc)
	}
}

// ownPlate is the key card the device cuts for words at path in the wallet md1.
func ownPlate(t *testing.T, words, path string, md1, full []string) mk.Card {
	t.Helper()
	m, err := bip39.ParseMnemonic(words)
	if err != nil {
		t.Fatal(err)
	}
	p, err := bip32.ParsePath(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := deriveMultisigLeg(m, "", &chaincfg.MainNetParams, p, md1, tiesOf(t, full), false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(b.MD1, " ") != strings.Join(md1, " ") {
		t.Error("the md1 card changed")
	}
	c, err := mk.Decode(b.MK1)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// addressKind says which network the addresses in text are for.
func addressKind(text string) string {
	switch bc, tb := strings.Contains(text, "bc1"), strings.Contains(text, "tb1"); {
	case bc && !tb:
		return "bc1"
	case tb && !bc:
		return "tb1"
	}
	return "unclear"
}

func TestOwnPlateTestNetwork(t *testing.T) {
	for _, c := range []struct {
		name, user, legal string // slot paths
		userNet, legalNet string // the versions of the cards the wallet is made of
		network, prefix   string // the device's own card
		addresses         string
	}{
		{"mainnet", "m/48'/0'/0'/2'", "m/48'/0'/1'/2'", "mainnet", "mainnet", "mainnet", "xpub", "bc1"},
		{"test network", "m/48'/1'/0'/2'", "m/48'/1'/1'/2'", "testnet", "testnet", "testnet", "tpub", "tb1"},
		{"Refugium test network", "m/270028'/1'/0'", "m/270028'/1'/1'", "testnet", "testnet", "testnet", "tpub", "tb1"},
		{"one mainnet slot", "m/48'/1'/0'/2'", "m/48'/0'/0'/2'", "mainnet", "mainnet", "mainnet", "xpub", "bc1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			user := netCard(t, originsUser, c.user, c.userNet)
			legal := netCard(t, originsLegal, c.legal, c.legalNet)
			full, tmpl := netWallet(t, user, legal)
			for form, md1 := range map[string][]string{"full policy": full, "template": tmpl} {
				own := ownPlate(t, originsUser, c.user, md1, full)
				if own.Network != c.network || !strings.HasPrefix(own.Xpub, c.prefix) {
					t.Errorf("%s: own card is %s %.4s, want %s %s", form, own.Network, own.Xpub, c.network, c.prefix)
				}
				if own.Xpub != user.Xpub || own.Path != user.Path || own.Fingerprint != user.Fingerprint {
					t.Errorf("%s: own card %+v, want the key of %+v", form, own, user)
				}
				cards := []mk.Card{own, tiedTo(t, full, legal)[0]}
				lines, err := walletPolicyConsentLines(md1, cards)
				if err != nil {
					t.Fatalf("%s: read back: %v", form, err)
				}
				if got := addressKind(strings.Join(lines, "\n")); got != c.addresses {
					t.Errorf("%s: read-back addresses are %s, want %s", form, got, c.addresses)
				}
			}

			tpl, keys, err := md.ExpandWalletPolicyChunks(full)
			if err != nil {
				t.Fatal(err)
			}
			lines, _, err := multisigRestoreLines(full, tpl, keys)
			if err != nil {
				t.Fatal(err)
			}
			doc := strings.Join(lines, "")
			if got := addressKind(doc); got != c.addresses {
				t.Errorf("restore document addresses are %s, want %s", got, c.addresses)
			}
			if !strings.Contains(doc, c.prefix) {
				t.Errorf("the restore document's descriptor has no %s key:\n%s", c.prefix, doc)
			}
		})
	}
}

// The policies that take the other address route: a taproot script tree and a
// wsh miniscript.
func TestComplexPolicyAddressesFollowTheNetwork(t *testing.T) {
	for _, w := range []md.ComposeWrapper{md.ComposeWsh, md.ComposeTr} {
		for coin, want := range []string{"bc1", "tb1"} {
			t.Run(fmt.Sprintf("wrapper %v coin %d", w, coin), func(t *testing.T) {
				var records []string
				for _, words := range []string{originsUser, originsLegal} {
					c := netCard(t, words, fmt.Sprintf("m/48'/%d'/0'/2'", coin), "mainnet")
					records = append(records, composerRecord("key:", fmt.Sprintf("[%s/48'/%d'/0'/2']%s", c.Fingerprint, coin, c.Xpub)))
				}
				ctx := NewContext(newPlatform())
				ctx.sysw = composerSessionWith(records, nil)
				st := &composerState{reg: &seedRegistry{}, list: md.PathList{Wrapper: w, Paths: []md.SpendPath{
					{Keys: &md.KeySet{K: 1, N: 1}},
					{Keys: &md.KeySet{K: 1, N: 1}, Lock: &md.Lock{Kind: md.LockOlderBlocks, Value: 1000}},
				}}}
				composerSizeAssignments(st)
				st.sources = composerKeySources(ctx)
				if len(st.sources) != 2 || len(st.assigned) != 2 {
					t.Fatalf("set-up: %d sources, %d slots", len(st.sources), len(st.assigned))
				}
				for i, s := range st.sources {
					st.assigned[i] = composerAssignment{src: i, origin: s.origin, fingerprint: s.fingerprint, fpPresent: s.fpPresent, xpub: s.xpub}
				}
				_, keyed, err := composerArtifactsFor(st)
				if err != nil {
					t.Fatal(err)
				}
				tpl, keys, err := md.ExpandWalletPolicyChunks(keyed)
				if err != nil {
					t.Fatal(err)
				}
				if _, status := expandedToDescriptor(tpl, keys); status == expandOK {
					t.Fatal("set-up: the policy takes the flat route")
				}
				if got := addressKind(strings.Join(walletPolicyAddressLines(keyed, tpl, keys), "\n")); got != want {
					t.Errorf("addresses are %s, want %s", got, want)
				}
			})
		}
	}
}
