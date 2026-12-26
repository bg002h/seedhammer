package gui

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bspline"
	"seedhammer.com/md"
	"seedhammer.com/mk"
	"seedhammer.com/seal"
)

// With no coin type in any slot the key cards say which network the wallet is on.
func TestNoCoinTypeFollowsTheKeyCards(t *testing.T) {
	for _, c := range []struct{ network, prefix, addresses string }{
		{"mainnet", "xpub", "bc1"}, {"testnet", "tpub", "tb1"},
	} {
		t.Run(c.network, func(t *testing.T) {
			cards := []mk.Card{netCard(t, originsUser, "m/45'", c.network), netCard(t, originsLegal, "m/45'/0'", c.network)}
			reg, id := netRegistry(t)
			p := buildPolicyParams{Script: md.MultisigWsh, N: 2, K: 2, SelfSlots: []int{0}, SelfFromCard: true}
			sources := buildSlotSources(p, []int{id}, []int{0, 1}, reg)
			full, _, err := assembleBuildPolicy(p, nil, cards)
			if err != nil {
				t.Fatal(err)
			}
			tmpl, err := md.StripToTemplate(full)
			if err != nil {
				t.Fatal(err)
			}
			for form, md1 := range map[string][]string{"full policy": full, "template": tmpl} {
				legs, _, _, err := buildEngraveTail(sources, p.Script, reg, &chaincfg.MainNetParams, cards, md1, tiesOf(t, full), false)
				if err != nil {
					t.Fatal(err)
				}
				own, err := mk.Decode(legs[0].MK1)
				if err != nil {
					t.Fatal(err)
				}
				if own.Network != c.network || !strings.HasPrefix(own.Xpub, c.prefix) || own.Xpub != cards[0].Xpub {
					t.Errorf("%s: own card %s %.4s, want %s %s", form, own.Network, own.Xpub, c.network, c.prefix)
				}
				lines, err := walletPolicyConsentLines(md1, []mk.Card{own, tiedTo(t, full, cards[1])[0]})
				if err != nil {
					t.Fatalf("%s: read back: %v", form, err)
				}
				if got := addressKind(strings.Join(lines, "\n")); got != c.addresses {
					t.Errorf("%s: read-back addresses are %s, want %s", form, got, c.addresses)
				}
			}
		})
	}
}

// The verify step derives the key again on the network of the run's cards, so the
// plate this run cut at m/45' checks out. The mainnet row is the control: there
// the same plate is another key card than the one derived.
func TestVerifyOfATestWalletWithNoCoinType(t *testing.T) {
	skipUnderRefugium(t, refugiumSkipVerify)
	cards := []mk.Card{netCard(t, originsUser, "m/45'", "testnet"), netCard(t, originsLegal, "m/45'/0'", "testnet")}
	reg, id := netRegistry(t)
	p := buildPolicyParams{Script: md.MultisigWsh, N: 2, K: 2, SelfSlots: []int{0}, SelfFromCard: true}
	full, _, err := assembleBuildPolicy(p, nil, cards)
	if err != nil {
		t.Fatal(err)
	}
	legs, _, _, err := buildEngraveTail(buildSlotSources(p, []int{id}, []int{0, 1}, reg), p.Script, reg, &chaincfg.MainNetParams, cards, full, tiesOf(t, full), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		net  *chaincfg.Params
		want string
	}{{walletNetwork(nil, cards...), "Verify OK"}, {nil, "Verify Failed"}} {
		pl := newPlatform()
		pl.display = sh2DisplaySize
		ctx := NewContext(pl)
		ctx.syswBundleSeeds = append(slices.Clone(full), legs[0].MK1...)
		frame, quit := runUI(ctx, func() {
			multisigVerifyFlow(ctx, &descriptorTheme, false, []int{0}, full, &verifyRecord{cardNet: c.net, ties: cutTies(full)})
		})
		pumpUntil(frame, "mk1 keys:", 64)
		click(&ctx.Router, Button3) // Done adding cards
		pumpUntil(frame, "Choose number of words", 64)
		click(&ctx.Router, Button3) // 12 WORDS
		frame()
		driveWords(&ctx.Router, originsUser)
		pumpUntil(frame, "passphrase", 240)
		click(&ctx.Router, Button3) // Skip
		if s, ok := pumpUntil(frame, c.want, 96); !ok {
			t.Errorf("want %q, got %q", c.want, s)
		}
		quit()
	}
}

func TestNoCoinTypeMainnetCardBesideATestCardRefused(t *testing.T) {
	const refusal = " is for mainnet, and this wallet uses a test network."
	test, main := netCard(t, originsUser, "m/45'", "testnet"), netCard(t, originsLegal, "m/45'/0'", "mainnet")
	_, tmpl := netWallet(t, test, main)
	for _, cards := range [][]mk.Card{{test, main}, {main, test}} {
		_, err := walletPolicyConsentLines(tmpl, tiedTo(t, tmpl, cards...))
		wantRefusal(t, err, "The key card for slot @1"+refusal)
	}
	p := buildPolicyParams{Script: md.MultisigWsh, N: 2, K: 2, SelfSlots: []int{0}, SelfFromCard: true}
	_, _, err := assembleBuildPolicy(p, nil, []mk.Card{test, main})
	assertBuildNetworkRefusal(t, err, p, buildCosignerOrigins(p, []int{0, 1}), "The key card for slot @1 (payload card 2)"+refusal)
}

// listed are strs as a locked payload's plate list holds them.
func listed(strs ...string) []unlockPlate {
	var out []unlockPlate
	for i, s := range strs {
		out = append(out, unlockPlate{rec: seal.AdmittedRecord{Class: seal.ClassMDMK, Record: []byte(s)}, idx: i})
	}
	return out
}

func TestPlateListOfATestWallet(t *testing.T) {
	card := func(network, coin string) []string {
		strs, err := mk.Encode(netCard(t, originsUser, "m/48'/"+coin+"'/0'/2'", network))
		if err != nil {
			t.Fatal(err)
		}
		return strs
	}
	full, _ := netWallet(t, netCard(t, originsUser, "m/48'/1'/0'/2'", "testnet"), netCard(t, originsLegal, "m/48'/1'/1'/2'", "testnet"))
	noCoin, _ := netWallet(t, netCard(t, originsUser, "m/45'", "testnet"), netCard(t, originsLegal, "m/45'/0'", "testnet"))
	for _, c := range []struct {
		name string
		strs []string
		test bool
	}{
		{"test key card", card("testnet", "1"), true},
		{"test policy", full, true},
		{"standalone md1", append(gatheredStandaloneMD1(t, "1").strings, full...), true},
		{"plain md1 with no coin type and no key card", noCoin, false},
		{"mainnet key card", card("mainnet", "0"), false},
		{"one string of a test key card", card("testnet", "1")[:1], false},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				marks := plateMarks(t)
				frame, _, _, ctx, quit := runPlateList(t, newPlatform(), listed(c.strs...))
				defer quit()
				frame()
				click(&ctx.Router, Button3)
				if !c.test {
					if s, ok := pumpUntil(frame, "Choose engraving", 16); !ok {
						// An incomplete card is not engraved from the list; what matters is no warning.
						if isTestNetworkWarning(s) {
							t.Fatal("warned")
						}
						return
					}
					if got := (*marks)[len(*marks)-1]; got != [2]string{} {
						t.Errorf("marked %q", got)
					}
					return
				}
				if s, ok := pumpUntil(frame, testNetworkWarningSentence, 16); !ok {
					t.Fatalf("no warning: %q", s)
				}
				click(&ctx.Router, Button1) // cancel: the list again
				if s, ok := pumpUntil(frame, "1/", 16); !ok && !uiContains(s, "record 1") {
					t.Fatalf("Back did not return to the list: %q", s)
				}
				click(&ctx.Router, Button3)
				if s, ok := pumpUntil(frame, testNetworkWarningSentence, 16); !ok {
					t.Fatalf("no warning after a cancel: %q", s)
				}
				fableHold(ctx, frame)
				if s, ok := pumpUntil(frame, "Choose engraving", 16); !ok {
					t.Fatalf("the hold did not go on: %q", s)
				}
				if got := (*marks)[len(*marks)-1]; got != [2]string{"TEST NETWORK", ""} {
					t.Errorf("marked %q", got)
				}
				click(&ctx.Router, Button1) // the list, and the next plate: no second warning
				frame()
				click(&ctx.Router, Button3)
				if s, ok := pumpUntil(frame, "Choose engraving", 16); !ok {
					t.Fatalf("the warning came again: %q", s)
				}
			})
		})
	}
}

// A locked payload may hold cards of two wallets on two networks: the warning
// comes before the first plate chosen, whichever that is, and the mark goes on
// the plates of the test cards only.
func TestPlateListOfTwoNetworks(t *testing.T) {
	const some = "Some of these plates are for a TEST NETWORK: its coins have no value."
	encode := func(words, path, network string) []string {
		strs, err := mk.Encode(netCard(t, words, path, network))
		if err != nil {
			t.Fatal(err)
		}
		return strs
	}
	noCoin, _ := netWallet(t, netCard(t, originsUser, "m/45'", "testnet"), netCard(t, originsLegal, "m/45'/0'", "testnet"))
	test45, main45 := encode(originsUser, "m/45'", "testnet"), encode(originsLegal, "m/45'/0'", "mainnet")
	testKey, mainKey := encode(originsUser, "m/48'/1'/0'/2'", "testnet"), encode(originsLegal, "m/48'/0'/0'/2'", "mainnet")
	upper := make([]string, len(testKey))
	for i, s := range testKey {
		upper[i] = strings.ToUpper(s)
	}
	type card struct {
		strs []string
		mark string
	}
	for _, c := range []struct {
		name  string
		cards []card
		some  bool
	}{
		{"test card first", []card{{testKey, "TEST NETWORK"}, {mainKey, ""}}, true},
		{"mainnet card first", []card{{mainKey, ""}, {testKey, "TEST NETWORK"}}, true},
		{"a test card in capitals", []card{{upper, "TEST NETWORK"}, {mainKey, ""}}, true},
		{"no coin type, all key cards test", []card{{noCoin, "TEST NETWORK"}, {test45, "TEST NETWORK"}}, false},
		{"no coin type, one key card mainnet", []card{{noCoin, ""}, {test45, "TEST NETWORK"}, {main45, ""}}, true},
		{"no coin type, no key card", []card{{noCoin, ""}, {gatheredStandaloneMD1(t, "1").strings, "TEST NETWORK"}}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var strs, want []string
			for _, k := range c.cards {
				for _, s := range k.strs {
					strs, want = append(strs, s), append(want, k.mark)
				}
			}
			for i := range strs { // each string once as the first plate chosen
				synctest.Test(t, func(t *testing.T) {
					marks := plateMarks(t)
					frame, _, _, ctx, quit := runPlateList(t, newPlatform(), listed(append(slices.Clone(strs[i:]), strs[:i]...)...))
					defer quit()
					frame()
					click(&ctx.Router, Button3)
					s, ok := pumpUntil(frame, "Do not use them for real bitcoin.", 16)
					if !ok {
						t.Fatalf("string %d: no warning: %q", i, s)
					}
					// The other sentence is the end of this one, so its absence shows nothing.
					if uiContains(s, some) != c.some {
						t.Errorf("string %d: want the sentence with Some = %v: %q", i, c.some, s)
					}
					fableHold(ctx, frame)
					if s, ok := pumpUntil(frame, "Choose engraving", 16); !ok {
						t.Fatalf("string %d: the hold did not go on: %q", i, s)
					}
					if got := (*marks)[len(*marks)-1]; got != [2]string{want[i], ""} {
						t.Errorf("string %d: marked %q, want %q", i, got, want[i])
					}
				})
			}
		})
	}
}

func TestScannedTestCard(t *testing.T) {
	chunk, err := mk.Encode(netCard(t, originsUser, "m/48'/1'/0'/2'", "testnet"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, str string
		test      bool
	}{
		{"complete test card", gatheredStandaloneMD1(t, "1").strings[0], true},
		{"complete mainnet card", gatheredStandaloneMD1(t, "0").strings[0], false},
		{"one string of several", chunk[0], false},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				marks := plateMarks(t)
				p, _ := kitRunPlatform()
				ctx := NewContext(p)
				frame, quit := runUI(ctx, func() { mdmkFlow(ctx, &descriptorTheme, mdmkText(c.str)) })
				defer quit()
				pick := func() string {
					if s, ok := pumpUntil(frame, "Choose action", 16); !ok {
						t.Fatalf("no menu: %q", s)
					}
					click(&ctx.Router, Down, Button3) // the first engraving, below Inspect
					s := ""
					for range 6 {
						s, _ = frame()
					}
					return s
				}
				s := pick()
				if isTestNetworkWarning(s) != c.test {
					t.Fatalf("warned = %v, want %v: %q", !c.test, c.test, s)
				}
				want := [2]string{}
				if c.test {
					want[0] = "TEST NETWORK"
				}
				if got := (*marks)[0]; got != want {
					t.Errorf("marked %q, want %q", got, want)
				}
				if !c.test {
					return
				}
				click(&ctx.Router, Button1)
				if s := pick(); !isTestNetworkWarning(s) {
					t.Fatalf("no warning after a cancel: %q", s)
				}
				fableHold(ctx, frame)
				if s, _ := frame(); isTestNetworkWarning(s) || uiContains(s, "Choose action") {
					t.Fatalf("the hold did not go on: %q", s)
				}
				click(&ctx.Router, Button1) // leave the engrave screen
				if s := pick(); isTestNetworkWarning(s) {
					t.Fatal("the warning came again")
				}
			})
		})
	}
}

func TestDescriptorPlateOfATestWalletIsMarked(t *testing.T) {
	pl := newPlatform()
	for _, network := range []struct{ coin, name, title string }{{"1", "testnet", "TEST NETWORK"}, {"0", "mainnet", ""}} {
		card := func(words, account string) mk.Card {
			return netCard(t, words, "m/48'/"+network.coin+"'/"+account+"'/2'", network.name)
		}
		one := "wpkh(" + card(originsUser, "0").Xpub + ")"
		three, _ := netWallet(t, card(originsUser, "0"), card(originsLegal, "1"), card(originsZoo, "2"))
		tpl, keys, err := md.ExpandWalletPolicyChunks(three)
		if err != nil {
			t.Fatal(err)
		}
		twoOfThree, status := expandedToDescriptor(tpl, keys)
		if status != expandOK {
			t.Fatal(status)
		}
		marks := plateMarks(t)
		labels, plates, err := validateDescriptor(pl.EngraverParams(), loadTestDesc(t, one))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(labels, []string{"TEXT + QR", "TEXT ONLY", "QR ONLY"}) {
			t.Errorf("%s: one key is offered %q", network.name, labels)
		}
		for i := range plates {
			t.Logf("%s, one key, %s: ink %v", network.name, labels[i], bspline.Measure(plates[i].Spline).Bounds)
		}
		labels, _, err = validateDescriptor(pl.EngraverParams(), twoOfThree)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s, 2-of-3: offered %q", network.name, labels)
		if len(*marks) == 0 {
			t.Fatalf("%s: no plate was laid out through the mark", network.name)
		}
		for _, m := range *marks {
			if m != [2]string{network.title, ""} {
				t.Errorf("%s: marked %q", network.name, m)
			}
		}
	}
}
