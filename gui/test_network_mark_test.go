package gui

import (
	"slices"
	"testing"
	"testing/synctest"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip32"
	"seedhammer.com/bip39"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// A test wallet refuses a mainnet key card, as a mainnet wallet refuses a test
// one, and says which of the two it is.
func TestMainnetCardRefusedInTestWallet(t *testing.T) {
	const refusal = " is for mainnet, and this wallet uses a test network."
	user := netCard(t, originsUser, "m/48'/1'/0'/2'", "testnet")
	legal := netCard(t, originsLegal, "m/48'/1'/1'/2'", "testnet")
	full, tmpl := netWallet(t, user, legal)
	for _, c := range []struct {
		name string
		card mk.Card
		want string
	}{
		{"at a slot", netCard(t, originsLegal, "m/48'/1'/1'/2'", "mainnet"), "The key card for slot @1" + refusal},
		{"at no slot", netCard(t, originsLegal, "m/48'/1'/5'/2'", "mainnet"), "The key card with fingerprint b8688df1" + refusal},
	} {
		t.Run("read back, "+c.name, func(t *testing.T) {
			for _, md1 := range [][]string{tmpl, full} {
				_, err := seatKeyCards(md1, tiedTo(t, md1, user, c.card))
				if err == nil {
					t.Fatal("accepted")
				}
				wantRefusal(t, seatRefusalMessage(err), c.want)
			}
		})
	}
	t.Run("read back, at a Refugium's slot", func(t *testing.T) {
		a := netCard(t, originsUser, "m/270028'/1'/0'", "testnet")
		b := netCard(t, originsLegal, "m/270028'/1'/1'", "mainnet")
		_, tmpl := netWallet(t, a, b)
		_, err := walletPolicyConsentLines(tmpl, tiedTo(t, tmpl, a, b))
		wantRefusal(t, err, "The key card for slot @1"+refusal)
	})
	t.Run("build", func(t *testing.T) {
		p := buildPolicyParams{Script: md.MultisigWsh, N: 2, K: 2, SelfSlots: []int{0}, SelfFromCard: true}
		out, _, err := assembleBuildPolicy(p, nil, []mk.Card{user, netCard(t, originsLegal, "m/48'/1'/1'/2'", "mainnet")})
		if out != nil {
			t.Error("a refused build returned md1 strings")
		}
		assertBuildNetworkRefusal(t, err, p, buildCosignerOrigins(p, []int{0, 1}),
			"The key card for slot @1 (payload card 2)"+refusal)
	})
}

// plateMarks records the title and footer of every plate laid out while the test
// runs.
func plateMarks(t *testing.T) *[][2]string {
	t.Helper()
	var marks [][2]string
	plateMarkHook = func(title, footer string) { marks = append(marks, [2]string{title, footer}) }
	t.Cleanup(func() { plateMarkHook = nil })
	return &marks
}

func TestTestNetworkPlateMark(t *testing.T) {
	const h = uint32(0x80000000)
	words, err := bip39.ParseMnemonic(originsUser)
	if err != nil {
		t.Fatal(err)
	}
	for _, network := range []struct{ coin, name, bundle, kit string }{
		{"1", "testnet", "TEST NETWORK", "CARD 99/99 TESTNET"},
		{"0", "mainnet", "", "CARD 99/99"},
	} {
		user := netCard(t, originsUser, "m/48'/"+network.coin+"'/0'/2'", network.name)
		full, _ := netWallet(t, user, netCard(t, originsLegal, "m/48'/"+network.coin+"'/1'/2'", network.name))
		leg, err := deriveMultisigLeg(words, "", &chaincfg.MainNetParams,
			bip32.Path{48 + h, uint32(network.coin[0]-'0') + h, h, 2 + h}, full, tiesOf(t, full), true)
		if err != nil {
			t.Fatal(err)
		}
		key := bundleCard{kind: cardMK1, label: "mk1", strings: leg.MK1}

		// The first plate the run lays out, and the second after cutting it.
		firstTwo := func(t *testing.T, run func(*Context)) [][2]string {
			marks := plateMarks(t)
			p, e := kitRunPlatform()
			ctx := NewContext(p)
			frame, quit := runUI(ctx, func() { run(ctx) })
			defer quit()
			if network.name == "testnet" {
				if c, ok := pumpUntil(frame, testNetworkWarningSentence, 32); !ok {
					t.Fatalf("no warning: %q", c)
				}
				fableHold(ctx, frame)
			}
			if c, ok := pumpUntil(frame, "Choose engraving", 32); !ok {
				t.Fatalf("no plate choice: %q", c)
			}
			composerEngraveOnePlate(t, ctx, frame, e)
			pumpUntil(frame, "Choose engraving", 32)
			return *marks
		}
		want := func(t *testing.T, got [][2]string, want ...[2]string) {
			t.Helper()
			if !slices.Equal(got, want) {
				t.Errorf("plate marks %q, want %q", got, want)
			}
		}
		t.Run(network.name+"/bundle, seed plate unmarked", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				got := firstTwo(t, func(ctx *Context) {
					bundleEngrave(ctx, &descriptorTheme, "Bundle", []bundleCard{{kind: cardMS1, label: "ms1", strings: []string{leg.MS1}}, key}, "", "")
				})
				want(t, got, [2]string{}, [2]string{network.bundle, ""})
			})
		})
		t.Run(network.name+"/account xpub", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				got := firstTwo(t, func(ctx *Context) { multiPlateEngrave(ctx, &descriptorTheme, leg.MK1, "") })
				want(t, got, [2]string{network.bundle, ""}, [2]string{network.bundle, ""})
			})
		})
		t.Run(network.name+"/kit", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				got := firstTwo(t, func(ctx *Context) {
					v := kitVerdict{cards: slices.Repeat([]bundleCard{key}, 99)}
					kitRun(ctx, &descriptorTheme, v, kitPlatePlan(ctx.Platform.EngraverParams(), v.cards), 98)
				})
				want(t, got, [2]string{network.kit, "PLATE 1/1"})
			})
		})
	}
}

// A plate that already has a title keeps it, in the free footer row.
func TestTestNetworkMarkKeepsTheOtherMark(t *testing.T) {
	for _, c := range []struct{ title, footer, wantTitle, wantFooter string }{
		{"", "", "TEST NETWORK", ""},
		{"", "SEED FP: FC60 C6DF", "TEST NETWORK", "SEED FP: FC60 C6DF"},
		{"PREIMAGE REQUIRED", "", "TEST NETWORK", "PREIMAGE REQUIRED"},
		{"PASSWORD REQUIRED", "COMB FP: FC60 C6DF", "PASSWORD REQUIRED", "COMB FP: FC60 C6DF"},
	} {
		if title, footer := testNetworkMark(c.title, c.footer); title != c.wantTitle || footer != c.wantFooter {
			t.Errorf("%q, %q: marked %q, %q", c.title, c.footer, title, footer)
		}
	}
}

// The mark takes no layout away from a plate.
func TestTestNetworkMarkChangesNoLayoutChoice(t *testing.T) {
	pl := newPlatform()
	for _, paths := range [][2]string{{"m/48'/1'/0'/2'", "m/48'/1'/1'/2'"}, {"m/270028'/1'/0'", "m/270028'/1'/1'"}} {
		user := netCard(t, originsUser, paths[0], "testnet")
		full, tmpl := netWallet(t, user, netCard(t, originsLegal, paths[1], "testnet"))
		key, err := mk.Encode(user)
		if err != nil {
			t.Fatal(err)
		}
		check := func(strs []string) {
			plain, _, err := validateMdmkStrings(pl, strs, "", "")
			if err != nil {
				t.Fatal(err)
			}
			marked, _, err := validateMdmkStrings(pl, strs, "TEST NETWORK", "")
			if err != nil || !slices.Equal(plain, marked) {
				t.Errorf("%d strings: layouts %q, marked %q (%v)", len(strs), plain, marked, err)
			}
		}
		for _, card := range [][]string{key, full, tmpl} {
			for _, group := range bundleCardPlates(pl.EngraverParams(), card) {
				check(group)
			}
			for _, s := range card {
				check([]string{s}) // Account Xpub cuts one string per plate
			}
		}
	}
}
