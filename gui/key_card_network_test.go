package gui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip32"
	"seedhammer.com/bip39"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// A key card with a test-network version is accepted only when no slot of the
// wallet has a path with coin type 0'.

const testNetworkRefusal = " is for a test network, and this wallet uses mainnet."

// netCard is a key card of words at path, serialised with network's version.
func netCard(t *testing.T, words, path, network string) mk.Card {
	t.Helper()
	m, err := bip39.ParseMnemonic(words)
	if err != nil {
		t.Fatal(err)
	}
	p, err := bip32.ParsePath(path)
	if err != nil {
		t.Fatal(err)
	}
	n := &chaincfg.MainNetParams
	if network == "testnet" {
		n = &chaincfg.TestNet3Params
	}
	xpub, fp, err := deriveAccountXpub(m, "", n, p)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := mk.Encode(mk.Card{Network: network, Path: path, Fingerprint: fmt.Sprintf("%08x", fp), Stubs: [][4]byte{{1, 2, 3, 4}}, Xpub: xpub})
	if err != nil {
		t.Fatal(err)
	}
	c, err := mk.Decode(enc)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// netWallet is a 2-of-n wsh sortedmulti of the cards' keys at the cards' paths,
// built past the build flow's own checks. It returns the full policy and the
// template.
func netWallet(t *testing.T, cards ...mk.Card) (full, tmpl []string) {
	t.Helper()
	all := make([]md.MultisigCosigner, len(cards))
	for i, c := range cards {
		cs, err := cosignerFromCard(c, true)
		if err != nil {
			t.Fatal(err)
		}
		all[i] = cs
	}
	req := md.EncodeMultisigRequest{Cosigners: all, K: 2, Script: md.MultisigWsh, OriginMode: md.OriginDivergent}
	if shared, ok := commonOrigin(all); ok {
		req.OriginMode, req.SharedOrigin = md.OriginShared, shared
	}
	full, _, _, err := md.EncodeMultisig(req)
	if err != nil {
		t.Fatal(err)
	}
	tmpl, err = md.StripToTemplate(full)
	if err != nil {
		t.Fatal(err)
	}
	return full, tmpl
}

// stubbed binds the cards to md1.
func stubbed(t *testing.T, md1 []string, cards ...mk.Card) []mk.Card {
	t.Helper()
	stub, err := md.FormAwareStubChunks(md1)
	if err != nil {
		t.Fatal(err)
	}
	out := append([]mk.Card(nil), cards...)
	for i := range out {
		out[i].Stubs = [][4]byte{stub}
	}
	return out
}

func wantRefusal(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("accepted; want %q", want)
	}
	if err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestKeyCardNetworkAtSeating(t *testing.T) {
	const slot0 = "The key card for slot @0" + testNetworkRefusal
	const slot1 = "The key card for slot @1" + testNetworkRefusal
	for _, c := range []struct {
		name string
		a, b mk.Card
		want string // "" is accepted
	}{
		{"all mainnet",
			netCard(t, originsUser, "m/48'/0'/0'/2'", "mainnet"),
			netCard(t, originsLegal, "m/48'/0'/1'/2'", "mainnet"), ""},
		{"all testnet",
			netCard(t, originsUser, "m/48'/1'/0'/2'", "testnet"),
			netCard(t, originsLegal, "m/48'/1'/1'/2'", "testnet"), ""},
		{"mainnet version at coin 1",
			netCard(t, originsUser, "m/48'/0'/0'/2'", "mainnet"),
			netCard(t, originsLegal, "m/48'/1'/0'/2'", "mainnet"), ""},
		{"no coin type counts for nothing",
			netCard(t, originsUser, "m/45'", "testnet"),
			netCard(t, originsLegal, "m/45'/0'", "testnet"), ""},
		{"testnet cosigner beside a mainnet slot",
			netCard(t, originsUser, "m/48'/0'/0'/2'", "mainnet"),
			netCard(t, originsLegal, "m/48'/1'/0'/2'", "testnet"), slot1},
		{"the other way round",
			netCard(t, originsUser, "m/48'/1'/0'/2'", "testnet"),
			netCard(t, originsLegal, "m/48'/0'/0'/2'", "mainnet"), slot0},
		{"testnet version at coin 0",
			netCard(t, originsUser, "m/48'/0'/0'/2'", "mainnet"),
			netCard(t, originsLegal, "m/48'/0'/1'/2'", "testnet"), slot1},
		{"testnet version at a Refugium's mainnet slot",
			netCard(t, originsUser, "m/270028'/0'/0'", "mainnet"),
			netCard(t, originsLegal, "m/270028'/0'/1'", "testnet"), slot1},
		{"testnet versions at a Refugium's test slots",
			netCard(t, originsUser, "m/270028'/1'/0'", "testnet"),
			netCard(t, originsLegal, "m/270028'/1'/1'", "testnet"), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			full, tmpl := netWallet(t, c.a, c.b)
			_, err := walletPolicyConsentLines(tmpl, stubbed(t, tmpl, c.a, c.b))
			// The full policy goes through the same seating function.
			_, fullErr := seatKeyCards(full, stubbed(t, full, c.a, c.b))
			if c.want == "" {
				if err != nil || fullErr != nil {
					t.Fatalf("refused: template %v, full policy %v", err, fullErr)
				}
				return
			}
			wantRefusal(t, err, c.want)
			if fullErr == nil {
				t.Fatal("the full policy seated")
			}
			wantRefusal(t, seatRefusalMessage(fullErr), c.want)
		})
	}
}

// A pathless card has its table path, so coin type 0.
func TestKeyCardNetworkBesideAPathlessCard(t *testing.T) {
	wpkh, _, _, _, err := deriveSingleSigBundle(abandonAboutMnemonic(), "", &chaincfg.MainNetParams, singleSigPath(84), md.ScriptWpkh)
	if err != nil {
		t.Fatal(err)
	}
	tb, err := templateizeBundle(wpkh)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("testnet version at the table path", func(t *testing.T) {
		card := netCard(t, originsUser, "m/84'/0'/0'", "testnet")
		_, err := walletPolicyConsentLines(tb.MD1, stubbed(t, tb.MD1, card))
		wantRefusal(t, err, "The key card for slot @0"+testNetworkRefusal)
	})
	// md's pathless sh(wpkh) card: a BIP-49 testnet card matches no slot, so it
	// is named by its fingerprint.
	t.Run("49h/1h/0h beside a pathless sh(wpkh)", func(t *testing.T) {
		pathless := []string{"md1p72umqqqyqpqqxpsqqp0rf3r2ggg9vk"}
		card := netCard(t, originsUser, "m/49'/1'/0'", "testnet")
		_, err := walletPolicyConsentLines(pathless, stubbed(t, pathless, card))
		wantRefusal(t, err, "The key card with fingerprint 73c5da0a"+testNetworkRefusal)
	})
	t.Run("no fingerprint", func(t *testing.T) {
		card := netCard(t, originsUser, "m/49'/1'/0'", "testnet")
		card.Fingerprint = ""
		pathless := []string{"md1p72umqqqyqpqqxpsqqp0rf3r2ggg9vk"}
		_, err := walletPolicyConsentLines(pathless, stubbed(t, pathless, card))
		wantRefusal(t, err, "This key card"+testNetworkRefusal)
	})
}

func netRegistry(t *testing.T) (*seedRegistry, int) {
	t.Helper()
	words, err := bip39.ParseMnemonic(originsUser)
	if err != nil {
		t.Fatal(err)
	}
	reg := &seedRegistry{}
	id, err := reg.add("seed", words, "", &chaincfg.MainNetParams)
	if err != nil {
		t.Fatal(err)
	}
	return reg, id
}

func TestKeyCardNetworkAtBuild(t *testing.T) {
	// The operator's slot from the seed, one cosigner card.
	for _, c := range []struct {
		name, path, network, want string
	}{
		{"all mainnet", "m/48'/0'/0'/2'", "mainnet", ""},
		{"mainnet version at coin 1", "m/48'/1'/0'/2'", "mainnet", ""},
		{"testnet cosigner at coin 1", "m/48'/1'/0'/2'", "testnet", "The key card for slot @1 (payload card 1)" + testNetworkRefusal},
		{"testnet version at coin 0", "m/48'/0'/0'/2'", "testnet", "The key card for slot @1 (payload card 1)" + testNetworkRefusal},
	} {
		t.Run(c.name, func(t *testing.T) {
			reg, id := netRegistry(t)
			p := buildPolicyParams{Script: md.MultisigWsh, N: 2, K: 2, SelfSlots: []int{0}}
			self, err := buildSelfKeys(buildSlotSources(p, []int{id}, []int{0}, reg), p.Script, reg, &chaincfg.MainNetParams)
			if err != nil {
				t.Fatal(err)
			}
			out, _, _, err := assembleBuildPolicy(p, self, []mk.Card{netCard(t, originsLegal, c.path, c.network)})
			if c.want == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if out != nil {
				t.Error("a refused build returned md1 strings")
			}
			assertBuildNetworkRefusal(t, err, p, buildCosignerOrigins(p, []int{0}), c.want)
		})
	}

	// The operator's slot from a test-network card beside a mainnet cosigner.
	t.Run("testnet own card beside a mainnet cosigner", func(t *testing.T) {
		p := buildPolicyParams{Script: md.MultisigWsh, N: 2, K: 2, SelfSlots: []int{0}, SelfFromCard: true}
		_, _, _, err := assembleBuildPolicy(p, nil, []mk.Card{
			netCard(t, originsUser, "m/48'/1'/0'/2'", "testnet"),
			netCard(t, originsLegal, "m/48'/0'/0'/2'", "mainnet"),
		})
		assertBuildNetworkRefusal(t, err, p, buildCosignerOrigins(p, []int{0, 1}),
			"The key card for slot @0 (your key, payload card 1)"+testNetworkRefusal)
	})
}

func assertBuildNetworkRefusal(t *testing.T, err error, p buildPolicyParams, origins []cosignerOrigin, want string) {
	t.Helper()
	var n errBuildTestNetworkCard
	if !errors.As(err, &n) {
		t.Fatalf("err = %v, want the test-network refusal", err)
	}
	if got := buildTestNetworkCardMessage(n, p, origins); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

// An all-test-network 2-of-2 builds and reads back: the device's own plate has
// the test version, the addresses are test addresses, and the template id is
// the one it had on 5336e095.
func TestKeyCardNetworkAllTestWalletStillReadsBack(t *testing.T) {
	cards := []mk.Card{
		netCard(t, originsUser, "m/48'/1'/0'/2'", "testnet"),
		netCard(t, originsLegal, "m/48'/1'/1'/2'", "testnet"),
	}
	reg, id := netRegistry(t)
	p := buildPolicyParams{Script: md.MultisigWsh, N: 2, K: 2, SelfSlots: []int{0}, SelfFromCard: true}
	sources := buildSlotSources(p, []int{id}, []int{0, 1}, reg)
	if _, err := buildSlotGate(sources, p.Script, reg, cards, &chaincfg.MainNetParams); err != nil {
		t.Fatalf("gate: %v", err)
	}
	full, _, _, err := assembleBuildPolicy(p, nil, cards)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	tmpl, err := md.StripToTemplate(full)
	if err != nil {
		t.Fatal(err)
	}
	legs, _, _, err := buildEngraveTail(sources, p.Script, reg, &chaincfg.MainNetParams, cards, tmpl, true)
	if err != nil {
		t.Fatal(err)
	}
	own, err := mk.Decode(legs[0].MK1)
	if err != nil {
		t.Fatal(err)
	}
	if own.Network != "testnet" || own.Path != "m/48h/1h/0h/2h" {
		t.Errorf("own plate: network %s path %s", own.Network, own.Path)
	}
	other := stubbed(t, tmpl, cards[1])[0]
	lines, err := walletPolicyConsentLines(tmpl, []mk.Card{own, other})
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	all := strings.Join(lines, "\n")
	for _, want := range []string{
		"aad0e0e0718cbe91da67cc2bd72c68c9",
		"tb1qmj0klayexvffsp5ku9ftfadteqn63y70ty6rzk3d3zdw80yqrmhs3pkc0y",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("read back lacks %s:\n%s", want, all)
		}
	}
}

// The build flow stops on the refusal, with the card's slot on screen.
func TestKeyCardNetworkBuildFlowRefusal(t *testing.T) {
	card := netCard(t, originsLegal, "m/48'/1'/0'/2'", "testnet")
	records, err := mk.Encode(card)
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		ctx.sysw = sessionHolding(records...)
		frame, quit := runUI(ctx, func() { buildMultisigPolicyFlow(ctx, &descriptorTheme) })
		defer quit()
		pump := func(want string, n int) string {
			c, ok := pumpUntil(frame, want, n)
			if !ok {
				t.Fatalf("never reached %q; last screen %q", want, c)
			}
			return c
		}
		buildWalkParamPickers(t, ctx, frame)
		pump("mk1 keys: 1", 32)
		click(&ctx.Router, Button3)
		frame()
		pump("Payload cards", 32)
		click(&ctx.Router, Button3)
		frame()
		pump("Choose number of words", 32)
		click(&ctx.Router, Button3)
		frame()
		driveWords(&ctx.Router, fixtureMasterA)
		pump("passphrase", 160)
		click(&ctx.Router, Button3) // Skip
		pump("Key sources", 64)
		click(&ctx.Router, Button3)
		c := pump("test network", 64)
		want := "The key card for slot @1 (payload card 1)" + testNetworkRefusal
		if !uiContains(c, want) {
			t.Errorf("screen %q does not draw %q", c, want)
		}
	})
}
