package gui

import (
	"slices"
	"strings"
	"testing"
)

const (
	// tr(NUMS,{and_v(v:pk(@0),0),older(256)}): nobody can spend the first leaf.
	deadLeafCard = "md1ph2e0qsqyqfdsssj5qqcrg4xdxz5fcqqqqyqqks883w6pg25z9m5rru59sqfkfay2tk6359 md1ph2e0qsyz58pmltjs9tjrg0g2z0agd4urfpzanhaq3lcdlz64mrqgdrhaqlwytuvajmvr98 md1ph2e0qst7lhxlg0x6vnl4rdcjgnpya7k5edv487ph7e30f8tpwunu5sqc9jejvhcya0su"
	// wsh(or_i(older(256),and_v(pk(@0),older(1)))): not miniscript, so not judged.
	uncheckedCard    = "md1pemldssqyqfdsssj5qqcyewqqqqpqpxv98qqqqqqzz6qu79mg9p2sghwsvwl02gnf9d4m82c md1pemldss89pvz58pmltjs9tjrg0g2z0agd4urfpzanhaq3lcdlz64mrqgdrkq6k0gdupvy7xc md1pemldsst6lhaeh6reknylagmwyjycf8044xtt9flsdlkvt6f6cthyl9yy0g6ktwddcl2p"
	noKeyCard        = "md1p4897qsqyqfdsssj5qqcy49kmdscvx5uqqqqzqqtgrnchdq592pza6p37qxzysp0tym9ka0 md1p4897qsxskp2rsal4egz4ep5859p875x67p5s3wem7sgluxl3d2a3syx3se3zssvs74t887 md1p4897qs2l4l0mn058ndxfl63kufyfsjwlt2vkk2nlqmlvch5n4shwf72gq2pykccss5kgpw"
	everyPathKeyCard = "md1pkt64qsqyqfdsssj5qqcynxjnsqqqqgqpdqw0za5zs4gythgx8egtq4qqjaf6sc6ytacz md1pkt64qs9cwl6u5p2us6r6zsnl2rd0q6gghvalgy07r0ck4wcczrgaltupq6fsaq8gkpu2 md1pkt64qs2lhxlg0x6vnl4rdcjgnpya7k5edv487ph7e30f8tpwunu5snh634ac7xpsqz"
	noKeyOneString   = "md1pqztvyyy4qqxpxfdcqqqqyqqdu7rwqnya2ceu"
)

// TestConsentWarnsOfAPathWithoutASignature: a card with a path that anyone can
// spend says so above its addresses, in the words of `md address`. The cards are
// from `md encode --experimental` 0.27.0.
func TestConsentWarnsOfAPathWithoutASignature(t *testing.T) {
	for _, tc := range []struct{ policy, card, want string }{
		{"wsh(andor(pkh(@0),after(1837504618),older(256)))",
			noKeyCard,
			"warning: this card can be spent with NO key when: older(256). A path there needs no secret at all: once its timelock condition is met, anyone who has this policy and its public keys can spend it. older(256) is 256 blocks after each coin confirms."},
		{"wsh(and_v(v:pk(@0),older(256)))",
			everyPathKeyCard, ""},
	} {
		lines, err := walletPolicyConsentLines(strings.Fields(tc.card), nil)
		if err != nil {
			t.Fatalf("%s: %v", tc.policy, err)
		}
		at := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "warning: ") })
		if tc.want == "" {
			if at >= 0 {
				t.Errorf("%s: %q", tc.policy, lines[at])
			}
			continue
		}
		if at < 0 || !strings.HasPrefix(strings.Join(lines[at:], " "), tc.want+"  Receive 0: ") {
			t.Errorf("%s: the consent reads\n%s", tc.policy, strings.Join(lines, "\n"))
		}
	}
}

// noKeySentence is on the warning's own screen and not on the first page of a
// consent.
const noKeySentence = "A path there needs no secret at all"

const uncheckedSentence = "this device could not check whether this card can be spent with NO key"

// TestNoKeyIsWarnedOnEveryRoad: on every road of a loaded card the warning comes
// before the first address and before a plate, and the road goes on after it.
func TestNoKeyIsWarnedOnEveryRoad(t *testing.T) {
	for _, r := range exampleHashRoads(t) {
		t.Run(r.name, func(t *testing.T) {
			if !walkRoadTo(t, r, strings.Fields(noKeyCard), noKeySentence) {
				t.Errorf("no warning before %q", r.next)
			}
			odd := r
			if r.name == "inspect" { // the device derives no address of these
				odd.next = "Complex policy - display only."
			}
			if !walkRoadTo(t, odd, strings.Fields(deadLeafCard), noKeySentence) {
				t.Errorf("no warning before %q beside a leaf that nobody can spend", odd.next)
			}
			if !walkRoadTo(t, odd, strings.Fields(uncheckedCard), uncheckedSentence) {
				t.Errorf("no word before %q that the card is not checked", odd.next)
			}
			if walkRoadTo(t, r, strings.Fields(everyPathKeyCard), uncheckedSentence) {
				t.Error("a card that was checked is said not to be")
			}
			if walkRoadTo(t, r, strings.Fields(everyPathKeyCard), noKeySentence) {
				t.Error("a card that needs a key on every path is warned about")
			}
		})
	}
	// One string that is the whole card: `md encode --experimental --path
	// m/48h/0h/0h/2h "wsh(or_i(pkh(@0/<0;1>/*),older(256)))"`.
	t.Run("scan", func(t *testing.T) {
		r := exampleHashRoad{"scan", nil, "Inspect descriptor", func(ctx *Context, card []string) {
			mdmkFlow(ctx, &descriptorTheme, mdmkText(card[0]))
		}}
		if !walkRoadTo(t, r, []string{noKeyOneString}, noKeySentence) {
			t.Errorf("no warning before %q", r.next)
		}
	})
}

// TestNoKeyWarningSaysWhichWallet: with two policy cards in one run.
func TestNoKeyWarningSaysWhichWallet(t *testing.T) {
	open := bundleCard{kind: cardMD1, strings: strings.Fields(noKeyCard)}
	other := bundleCard{kind: cardMD1, strings: strings.Fields(everyPathKeyCard)}
	name, err := walletNameLine(open.strings)
	if err != nil {
		t.Fatal(err)
	}
	for _, cards := range [][]bundleCard{{other, open}, {open}} {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		frame, quit := runUI(ctx, func() { loadedCardsGate(ctx, &descriptorTheme, cards) })
		got, ok := pumpUntil(frame, noKeySentence, 8)
		if !ok || uiContains(got, name) != (len(cards) > 1) {
			t.Errorf("%d cards: %q", len(cards), got)
		}
		quit()
	}
}

// TestNoKeyWarningBack: Back at the warning shows no address and offers no plate.
func TestNoKeyWarningBack(t *testing.T) {
	for _, r := range exampleHashRoads(t) {
		t.Run(r.name, func(t *testing.T) {
			p := newPlatform()
			p.display = sh2DisplaySize
			ctx := NewContext(p)
			frame, quit := runUI(ctx, func() { r.run(ctx, strings.Fields(noKeyCard)) })
			defer quit()
			before, warned := r.before, false
			for range 200 {
				c, ok := frame()
				switch {
				case !ok:
					if !warned {
						t.Error("the road ended without the warning")
					}
					return
				case uiContains(c, noKeySentence):
					if !warned {
						click(&ctx.Router, Button1)
					}
					warned = true
				case warned:
					if uiContains(c, r.next) || uiContains(c, "bc1") || uiContains(c, "Choose engraving") {
						t.Fatalf("Back went on: %q", c)
					}
				case uiContains(c, "Cards from where?"):
					click(&ctx.Router, Button3)
				case len(before) > 0 && uiContains(c, before[0]):
					if uiContains(c, "Scan cards") {
						click(&ctx.Router, Down)
					}
					before = before[1:]
					click(&ctx.Router, Button3)
				}
			}
			if !warned {
				t.Error("no warning")
			}
		})
	}
}

// TestConsentSaysWhatTheGateSays: the wallet policy consent has the lines too.
func TestConsentSaysWhatTheGateSays(t *testing.T) {
	for _, tc := range []struct{ card, says string }{
		{deadLeafCard, noKeySentence}, {uncheckedCard, uncheckedSentence},
	} {
		lines, err := walletPolicyConsentLines(strings.Fields(tc.card), nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.Join(lines, " "), tc.says) {
			t.Errorf("no %q in\n%s", tc.says, strings.Join(lines, "\n"))
		}
	}
}
