package gui

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"seedhammer.com/md"
	"seedhammer.com/mk"
	"seedhammer.com/nonstandard"
)

// Before the first plate of a test-network run the device shows one warning.
// Back, its default, cancels; only holding the button goes on.

const testNetworkWarningSentence = "These plates are for a TEST NETWORK: its coins have no value."

// gatheredStandaloneMD1 is a single-string md1 card as Engrave Bundle gathers it:
// `md encode "wpkh(@0/<0;1>/*)" --path m/84h/<coin>h/0h`, a template with no keys.
func gatheredStandaloneMD1(t *testing.T, coin string) bundleCard {
	t.Helper()
	g := &bundleGatherer{}
	s := map[string]string{"0": "md1pqpm6jzzqqvqlqvrt6fr6t3wd", "1": "md1pqpm6j8pqqxqqn59f2l6ztspjm"}[coin]
	if st := g.offer(mdmkText(s)); st != bundleAddedSingleMD1 {
		t.Fatalf("set-up: the gather says %v", st)
	}
	return g.cards[0]
}

type engraveRun struct {
	name string
	// opens is a text of the run's first screen when that is a screen before the
	// engrave step ("" when the run begins with the engrave step itself). Button
	// 3 leaves it, and Cancel comes back to it.
	opens string
	run   func(ctx *Context)
}

// networkRuns are the four engrave runs, over a wallet on network with slots of
// coin type coin.
func networkRuns(t *testing.T, coin, network string) []engraveRun {
	t.Helper()
	user := netCard(t, originsUser, "m/48'/"+coin+"'/0'/2'", network)
	legal := netCard(t, originsLegal, "m/48'/"+coin+"'/1'/2'", network)
	full, tmpl := netWallet(t, user, legal)
	mk1, err := mk.Encode(user)
	if err != nil {
		t.Fatal(err)
	}
	keyCard := bundleCard{kind: cardMK1, label: "mk1 key card", strings: mk1}
	policy := bundleCard{kind: cardMD1, label: "md1 policy", strings: full}
	template := bundleCard{kind: cardMD1, label: "md1 template", strings: tmpl}
	bundleOf := func(cards ...bundleCard) func(*Context) {
		return func(ctx *Context) { bundleEngrave(ctx, &descriptorTheme, "Engrave Bundle", cards, "", "") }
	}
	tpl, keys, err := md.ExpandWalletPolicyChunks(full)
	if err != nil {
		t.Fatal(err)
	}
	desc, status := expandedToDescriptor(tpl, keys)
	if status != expandOK {
		t.Fatalf("set-up: descriptor status %v", status)
	}
	scanned, err := nonstandard.OutputDescriptor([]byte("wpkh(" + user.Xpub + ")"))
	if err != nil {
		t.Fatal(err)
	}
	return []engraveRun{
		{"bundle, key card and policy", "", bundleOf(keyCard, policy)},
		{"bundle, key card alone", "", bundleOf(keyCard)},
		{"bundle, template alone", "", bundleOf(template)},
		{"bundle, standalone md1", "", bundleOf(gatheredStandaloneMD1(t, coin))},
		{"kit", "", func(ctx *Context) {
			v := kitVerdict{cards: []bundleCard{keyCard, policy}}
			kitRun(ctx, &descriptorTheme, v, kitPlatePlan(ctx.Platform.EngraverParams(), v.cards), 0)
		}},
		{"account xpub", "", func(ctx *Context) { multiPlateEngrave(ctx, &descriptorTheme, mk1, "") }},
		{"descriptor of an md1", "Script", func(ctx *Context) { descriptorFlow(ctx, &descriptorTheme, desc) }},
		{"scanned descriptor", "Script", func(ctx *Context) { descriptorFlow(ctx, &descriptorTheme, scanned) }},
	}
}

// startRun starts r on the shipped panel and goes to its engrave step.
func startRun(t *testing.T, r engraveRun) (*Context, func() (string, bool), *testEngraver, func()) {
	t.Helper()
	p, e := kitRunPlatform()
	ctx := NewContext(p)
	frame, quit := runUI(ctx, func() { r.run(ctx) })
	if r.opens != "" {
		if c, ok := pumpUntil(frame, r.opens, 32); !ok {
			quit()
			t.Fatalf("set-up: never reached %q; got %q", r.opens, c)
		}
		click(&ctx.Router, Button3)
	}
	return ctx, frame, e, quit
}

func isTestNetworkWarning(c string) bool { return uiContains(c, testNetworkWarningSentence) }

func TestTestNetworkWarning(t *testing.T) {
	for _, r := range networkRuns(t, "1", "testnet") {
		t.Run(r.name+"/Back cancels", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, frame, e, quit := startRun(t, r)
				defer quit()
				c, ok := pumpUntil(frame, testNetworkWarningSentence, 32)
				if !ok {
					t.Fatalf("no warning; got %q", c)
				}
				for _, want := range []string{"Test Network", "Do not use them for real bitcoin.", "Back cancels. Hold button to engrave."} {
					if !uiContains(c, want) {
						t.Errorf("the warning lacks %q: %q", want, c)
					}
				}
				click(&ctx.Router, Button1)
				last := ""
				for range 16 {
					c, ok := frame()
					if !ok {
						last = ""
						break
					}
					last = c
					if uiContains(c, "Incomplete") || uiContains(c, "Choose engraving") {
						t.Fatalf("after Back: %q", c)
					}
				}
				if r.opens == "" && last != "" {
					t.Errorf("the run did not end: %q", last)
				}
				if r.opens != "" && !uiContains(last, r.opens) {
					t.Errorf("Back did not return to %q: %q", r.opens, last)
				}
				select {
				case <-e.opens:
					t.Error("the engraver was opened")
				default:
				}
			})
		})
		t.Run(r.name+"/only a hold goes on", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, frame, _, quit := startRun(t, r)
				defer quit()
				if c, ok := pumpUntil(frame, testNetworkWarningSentence, 32); !ok {
					t.Fatalf("no warning; got %q", c)
				}
				click(&ctx.Router, Button3)
				for range 4 {
					time.Sleep(confirmDelay)
					if c, _ := frame(); !isTestNetworkWarning(c) {
						t.Fatalf("a tap left the warning: %q", c)
					}
				}
				press(&ctx.Router, Button3)
				frame()
				time.Sleep(confirmDelay - time.Millisecond)
				if c, _ := frame(); !isTestNetworkWarning(c) {
					t.Fatalf("less than the full hold left the warning: %q", c)
				}
				time.Sleep(time.Millisecond)
				if c, ok := pumpUntil(frame, "Choose engraving", 4); !ok {
					t.Fatalf("the hold did not go on: %q", c)
				}
			})
		})
	}
	for _, r := range networkRuns(t, "0", "mainnet") {
		t.Run(r.name+"/absent on mainnet", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, frame, _, quit := startRun(t, r)
				defer quit()
				for range 32 {
					c, ok := frame()
					if !ok {
						t.Fatal("the run ended")
					}
					if uiContains(strings.ToLower(c), "test network") {
						t.Fatalf("a mainnet run warns: %q", c)
					}
					if uiContains(c, "Choose engraving") {
						return
					}
				}
				t.Fatal("no plate choice")
			})
		})
	}
}

// The warning comes once: not again at the second plate, and not again when the
// operator backs out of a descriptor's engraving and returns to it.
func TestTestNetworkWarningComesOnce(t *testing.T) {
	for _, r := range networkRuns(t, "1", "testnet") {
		t.Run(r.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, frame, e, quit := startRun(t, r)
				defer quit()
				if c, ok := pumpUntil(frame, testNetworkWarningSentence, 32); !ok {
					t.Fatalf("no warning; got %q", c)
				}
				fableHold(ctx, frame)
				if c, ok := pumpUntil(frame, "Choose engraving", 4); !ok {
					t.Fatalf("no plate choice: %q", c)
				}
				if r.opens != "" {
					click(&ctx.Router, Button1) // back to the descriptor
					if c, ok := pumpUntil(frame, r.opens, 8); !ok {
						t.Fatalf("not at the descriptor: %q", c)
					}
					click(&ctx.Router, Button3)
				} else {
					composerEngraveOnePlate(t, ctx, frame, e)
				}
				for range 32 {
					c, ok := frame()
					if !ok || uiContains(c, "Choose engraving") {
						return
					}
					if isTestNetworkWarning(c) {
						t.Fatal("the warning came again")
					}
				}
			})
		})
	}
}

// One mainnet slot makes it a mainnet wallet, as for the addresses.
func TestTestNetworkWarningNotOnAMixedWallet(t *testing.T) {
	full, _ := netWallet(t,
		netCard(t, originsUser, "m/48'/0'/0'/2'", "mainnet"),
		netCard(t, originsLegal, "m/48'/1'/0'/2'", "mainnet"))
	if test, err := testNetworkCards([]bundleCard{{kind: cardMD1, strings: full}}); err != nil || test[0] {
		t.Errorf("a wallet with a mainnet slot: test = %v, %v", test, err)
	}
}

// The gather admits no card it cannot read. Should one reach the engrave step all
// the same, the run ends with the reason, and is not taken for a mainnet run.
func TestUnreadableCardIsNotTakenForMainnet(t *testing.T) {
	md1 := gatheredStandaloneMD1(t, "1").strings[0]
	mk1, err := mk.Encode(netCard(t, originsUser, "m/48'/1'/0'/2'", "testnet"))
	if err != nil {
		t.Fatal(err)
	}
	broken := md1[:len(md1)-1] + "q"
	g := &bundleGatherer{}
	g.offer(mdmkText(broken))
	g.offer(mdmkText(mk1[0]))
	if len(g.cards) != 0 || len(completeCards(broken, mk1[0])) != 0 {
		t.Errorf("the gather admits %v", g.cards)
	}
	for _, c := range []struct {
		card bundleCard
		want string
	}{
		{bundleCard{kind: cardMD1, strings: []string{broken}}, "Couldn't decode the supplied wallet policy."},
		{bundleCard{kind: cardMK1, strings: mk1[:1]}, "Couldn't read one of the key cards."},
	} {
		p, _ := kitRunPlatform()
		ctx := NewContext(p)
		res := bundleEngraveDone
		frame, quit := runUI(ctx, func() { res = bundleEngrave(ctx, &descriptorTheme, "Engrave Bundle", []bundleCard{c.card}, "", "") })
		if s, ok := pumpUntil(frame, c.want, 8); !ok {
			t.Errorf("no reason on the screen: %q", s)
		}
		click(&ctx.Router, Button3)
		for range 8 {
			if s, ok := frame(); ok && uiContains(s, "Choose engraving") {
				t.Fatal("the run went on")
			}
		}
		quit()
		if res != bundleEngraveAborted {
			t.Error("the run counts as done")
		}
	}
}

func TestTestNetworkWarningIsDrawnInFull(t *testing.T) {
	assertModalBodyFits(t, "the test-network warning", confirmWarningBody, testNetworkWarningBody)
	assertModalBodyFits(t, "the test-network warning, two networks", confirmWarningBody, testNetworkSomeWarningBody)
}
