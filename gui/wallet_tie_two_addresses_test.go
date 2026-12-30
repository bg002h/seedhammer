package gui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// wsh(multi(2,A,C,B)) with its keys, by the pinned md. The key cards of A, B and C
// name the sortedmulti wallet of the same keys, and the two have receive address 0
// in common.
var multiTwinPolicy = []string{
	"md1ph4q0pgq9zfds3cff9kz89ff9kz8rj5qqcyxpzrrtelqqqqqqqr48ma0wevls67u2vpxtawqzrjl0khjyec",
	"md1ph4q0pgyu0eanskh8f6vquq3qthnpmdgswkaepcq6k36slxcz3j9hdrd5scw0p9288qcpm82hq4zwugdru4",
	"md1ph4q0pgg5qh5cvuhegru533f2nvw4yqqqqqqm968tpq0k8k7tw7ss4thk56sa30aefl3a2rc5gch64wc7xd",
	"md1ph4q0pgdwwll3zntqtne5talsquz25rjwulmdh6quacvup8hs6dwyz797z40msdd6hhywn0fyehq7nll6lk",
	"md1ph4q0pgjxu79u2lcqqqqqq5lpgy5420ehaq08t00ay6n4c04y9rf86390wkh57k6lnc6w2klwla8pjpme5z",
	"md1ph4q0pg4gf2qu3dnlz3ernec66754la7d7dd8sg9jyglu2mx3hg2yruvktrj0d6swnr9fv4v7vx4h",
}

const (
	twinAddress0    = "tb1qr3az57pxl8z7q6d9q7v0fmeaphuwe3z0ghvkjr457ch4vqwmtkasmn0gme" // of both wallets
	multiAddress1   = "tb1qhleqfp0a4yspzedy69avpe5cfwdgjv33h64qw69940pjzuqvswcsfdz9qc"
	sortedAddress1  = "tb1qfd7fatk9l5q75yqft27jsn4uehtkl4eyhalgusnccwtcha362ywskv2che"
	twoAddressesAsk = "Compare the first two addresses with ones you know."
)

func twinCards(t *testing.T) []bundleCard {
	t.Helper()
	k := exampleKeyCards(t)
	var cards []bundleCard
	for _, name := range []string{"A", "B", "C"} {
		cards = append(cards, bundleCard{kind: cardMK1, label: "mk1 key", strings: encodedCard(t, named(k[name], walletOne))})
	}
	return cards
}

// One equal address is no proof: where a card names another wallet, the holder is
// asked for two addresses, and both are on the screen, on every path.
func TestATieMismatchAsksForTwoAddressesAndShowsThem(t *testing.T) {
	cards := twinCards(t)
	k := exampleKeyCards(t)
	lines, err := walletPolicyConsentLines(exampleTemplate(t, k),
		[]mk.Card{named(k["A"], walletOne), named(k["B"], walletOne), named(k["C"], walletOne)})
	if err != nil || !slices.Contains(lines, twinAddress0) || !slices.Contains(lines, sortedAddress1) {
		t.Fatalf("the cards' own wallet: %v\n%s", err, strings.Join(lines, "\n"))
	}

	consent, err := consentOf(t, multiTwinPolicy, cards)
	if err != nil {
		t.Fatal(err)
	}
	c := checkRun(withPolicy(multiTwinPolicy, cards...))
	if c.refusal != "" {
		t.Fatal(c.refusal)
	}
	for name, text := range map[string]string{
		"Wallet Policy":       consent,
		"the engraving paths": strings.Join(c.lines(), "\n"),
	} {
		if n := strings.Count(text, " names another wallet. "+twoAddressesAsk); n != len(cards) {
			t.Errorf("%s: %d cards are named:\n%s", name, n, text)
		}
		for _, want := range []string{twinAddress0, multiAddress1} {
			if strings.Count(text, want) != 1 {
				t.Errorf("%s: %s is not there once:\n%s", name, want, text)
			}
		}
		if strings.Contains(text, sortedAddress1) {
			t.Errorf("%s: an address of the other wallet", name)
		}
	}
}

// The addresses are those of the policies whose cards are named, each under the
// wallet that it makes; a run without such a card shows none.
func TestTheRunShowsTheAddressesOfTheNamedCardsPolicyOnly(t *testing.T) {
	cards := twinCards(t)
	k := exampleKeyCards(t)
	tmpl := exampleTemplate(t, k)
	if l := checkRun(withPolicy(tmpl, cards...)).lines(); len(l) != 0 {
		t.Errorf("cards of their own wallet: %q", l)
	}
	// Their wallet is in the run too, so nobody names a stranger.
	both := append(withPolicy(multiTwinPolicy, cards...), bundleCard{kind: cardMD1, label: "md1", strings: tmpl})
	if l := checkRun(both).lines(); len(l) != 0 {
		t.Errorf("both wallets in one run: %q", l)
	}
	// A key-less policy: one card of the three names another wallet.
	cards[1].strings = encodedCard(t, named(k["B"], walletTwo))
	l := checkRun(withPolicy(tmpl, cards...)).lines()
	for _, want := range []string{fmt.Sprintf("wallet tie: %x", walletOne), twinAddress0, sortedAddress1} {
		if !slices.Contains(l, want) {
			t.Errorf("a key-less policy: no %q in %q", want, l)
		}
	}
}

// A test wallet whose paths do not say so: the run's addresses are on the network
// that Wallet Policy shows.
func TestTheRunShowsTheAddressesOnTheCardsNetwork(t *testing.T) {
	k := exampleKeyCards(t)
	req := md.EncodeMultisigRequest{K: 2, Script: md.MultisigWsh, OriginMode: md.OriginDivergent}
	var cards []bundleCard
	for i, name := range []string{"A", "B"} {
		c := k[name]
		c.Path = fmt.Sprintf("m/7'/%d'", i)
		c.Xpub = xpubAtPath(t, c.Xpub, c.Path)
		signer, err := cosignerFromCard(c, false)
		if err != nil {
			t.Fatal(err)
		}
		req.Cosigners = append(req.Cosigners, signer)
		cards = append(cards, bundleCard{kind: cardMK1, label: "mk1 key", strings: encodedCard(t, named(c, walletTwo))})
	}
	keyed, _, err := md.EncodeMultisig(req)
	if err != nil {
		t.Fatal(err)
	}
	consent, err := consentOf(t, keyed, cards)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(checkRun(withPolicy(keyed, cards...)).lines(), "\n")
	_, want, _ := strings.Cut(consent, "Receive 0:\n")
	if _, got, _ := strings.Cut(text, "Receive 0:\n"); got != want || !strings.HasPrefix(want, "tb1") {
		t.Errorf("the run shows\n%s\nand Wallet Policy\n%s", got, want)
	}
}

// sh(wsh(or_d(pk(A),and_v(v:pkh(B),older(10))))), by the pinned md: this device
// works out its tie, and has no address for the shape.
var noAddressPolicy = []string{
	"md1pn9ukpqq9pfds3cff9kz8rj5qqcxzvz3xd9msqqqqq2xhzjqqqqqqqw5l04ac2s86eu296d0jw",
	"md1pn9ukpq9jelp4ac5czvh6w8u7ecttn5axqwqgs9mesak5g8twusuqdtgag0ngmuepvqlh484vv",
	"md1pn9ukpq2q5v3dmgmdyxrncf23ecxqwegp0fsee0js8efrzj4xca2sqqqqqznc8eqyeens8clag",
	"md1pn9ukpqwzsff25ln06q7wk7l6f48tsl2g2xj04z27ad0fad4l835u55y4qwgs7477u6mk8vl9k",
	"md1pn9ukpqnvlc5wgu7wxkh490l0n0ntfuzpv3z8lzke5d6z3qlr9jcunmw5qugra0xqsc5rda",
}

// Where the device has no address for the policy, it says so under the question.
func TestTheRunSaysWhereItHasNoAddressToCompare(t *testing.T) {
	k := exampleKeyCards(t)
	card := bundleCard{kind: cardMK1, label: "mk1 key", strings: encodedCard(t, named(k["A"], walletOne))}
	text := strings.Join(checkRun(withPolicy(noAddressPolicy, card)).lines(), "\n")
	for _, want := range []string{twoAddressesAsk, "wallet tie: c75518fe", "This device can't derive\naddresses for this policy."} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %q", want, text)
		}
	}
}

// The gate is a paged screen: Button3 does nothing before its last page, with the
// addresses, was shown.
func TestTheRunGateShowsBothAddressesBeforeItGoesOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		done, ok := false, false
		frame, quit := runUI(ctx, func() {
			ok = checkRunGate(ctx, &descriptorTheme, "Engrave", withPolicy(multiTwinPolicy, twinCards(t)...))
			done = true
		})
		defer quit()
		var seen strings.Builder
		s, _ := frame()
		seen.WriteString(s)
		for range 12 {
			if uiContains(seen.String(), multiAddress1) {
				break
			}
			click(&ctx.Router, Button3)
			s, more := frame()
			if !more || done {
				t.Fatal("the run went on before the second address was shown")
			}
			seen.WriteString(s)
			click(&ctx.Router, Button2)
			s, _ = frame()
			seen.WriteString(s)
		}
		for _, want := range []string{twinAddress0, multiAddress1} {
			if !uiContains(seen.String(), want) {
				t.Errorf("no %s", want)
			}
		}
		readToEnd(&ctx.Router, frame)
		click(&ctx.Router, Button3)
		for i := 0; i < 4 && !done; i++ {
			frame()
		}
		if !done || !ok {
			t.Error("the last page does not let the run go on")
		}
	})
}

// Every text that lets the holder go on without the device's word on the wallet
// asks for two addresses: multi and sortedmulti of the same keys can share one.
func TestEveryTextAsksForTwoAddresses(t *testing.T) {
	for name, text := range map[string]string{
		"G2's warning":                 namesAnotherWalletLine("12345"),
		"G3":                           seatRefusalMessage(errSeatOtherWallet).Error(),
		"a slot without a card":        seatRefusalMessage(errSeatSlotUnfilled).Error(),
		"G4":                           untiedCardsLine,
		"the template's consent":       strings.ReplaceAll(strings.Join(templateWarningLines(), " "), "\n", " "),
		"composer":                     composerCopyNothingChecked(),
		"composer, key-less":           composerCopyNothingCheckedKeyless(),
		"Multisig Build's last screen": multisigBuildExperimentalWarningBody(false),
	} {
		if !strings.Contains(text, "first two addresses") && !strings.Contains(text, "first two receive addresses") {
			t.Errorf("%s: %q", name, text)
		}
	}
}

// A seed that is in no slot: the seed is not the only thing that can be wrong.
func TestTheSupplyRefusalNamesPassphraseAndCard(t *testing.T) {
	for _, want := range []string{"not a cosigner", "words", "passphrase", "another wallet"} {
		if !strings.Contains(multisigSeedInNoSlotText, want) {
			t.Errorf("no %q in %q", want, multisigSeedInNoSlotText)
		}
	}
	assertModalBodyFits(t, "the supply refusal", errorScreenBody, multisigSeedInNoSlotText)
	assertModalBodyFits(t, "G3", errorScreenBody, seatRefusalMessage(errSeatOtherWallet).Error())
	assertModalBodyFits(t, "a slot without a card, after N1", errorScreenBody,
		"Key cards 12345 and 67890 name different wallets.\n\n"+seatRefusalMessage(errSeatSlotUnfilled).Error())
}
