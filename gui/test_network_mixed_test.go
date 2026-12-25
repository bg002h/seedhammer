package gui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"seedhammer.com/codex32"
	"seedhammer.com/mk"
)

// withSetIDOf is the mk1 card strs with the chunk-set id of the card other, and
// otherwise the same card.
func withSetIDOf(t *testing.T, strs, other []string) []string {
	t.Helper()
	id, err := codex32.MKDataSymbols(other[0])
	if err != nil {
		t.Fatal(err)
	}
	want, err := mk.Decode(strs)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range strs {
		syms, err := codex32.MKDataSymbols(s)
		if err != nil {
			t.Fatal(err)
		}
		syms = slices.Clone(syms)
		copy(syms[2:6], id[2:6]) // the set id, after version and type
		for _, long := range []bool{false, true} {
			sum, err := codex32.MKChecksumSymbols(syms, long)
			if err != nil {
				continue
			}
			var b strings.Builder
			b.WriteString("mk1")
			for _, v := range slices.Concat(syms, sum) {
				b.WriteByte("qpzry9x8gf2tvdw0s3jn54khce6mua7l"[v])
			}
			if len(b.String()) == len(s) && codex32.ValidMK(b.String()) {
				out = append(out, b.String())
				break
			}
		}
	}
	got, err := mk.Decode(out)
	if err != nil || got.Xpub != want.Xpub {
		t.Fatalf("set-up: %d of %d strings, %v", len(out), len(strs), err)
	}
	return out
}

// Two cards of a payload may have one set id. Each is read, and each has the mark
// of its own network.
func TestPlateListOfTwoNetworksWithOneSetID(t *testing.T) {
	encode := func(words, path, network string) []string {
		strs, err := mk.Encode(netCard(t, words, path, network))
		if err != nil {
			t.Fatal(err)
		}
		return strs
	}
	main := encode(originsLegal, "m/48'/0'/0'/2'", "mainnet")
	test := withSetIDOf(t, encode(originsUser, "m/48'/1'/0'/2'", "testnet"), main)
	for _, records := range [][]string{
		slices.Concat(main, test),
		slices.Concat(test, main),
		{main[0], test[0], main[1], test[1]},
	} {
		for i := range records {
			synctest.Test(t, func(t *testing.T) {
				marks := plateMarks(t)
				first := records[i]
				frame, _, _, ctx, quit := runPlateList(t, newPlatform(), listed(slices.Concat(records[i:], records[:i])...))
				defer quit()
				frame()
				click(&ctx.Router, Button3)
				if s, ok := pumpUntil(frame, "Some of these plates are for a TEST NETWORK", 16); !ok {
					t.Fatalf("no warning: %q", s)
				}
				fableHold(ctx, frame)
				if s, ok := pumpUntil(frame, "Choose engraving", 16); !ok {
					t.Fatalf("no plate choice: %q", s)
				}
				want := ""
				if slices.Contains(test, first) {
					want = "TEST NETWORK"
				}
				if got := (*marks)[len(*marks)-1]; got != [2]string{want, ""} {
					t.Errorf("marked %q, want %q", got, want)
				}
			})
		}
	}
}

// A bundle or a kit with cards of both networks marks each plate by its own card
// (network rule spec, amendment 2, B1), also when a kit is taken up again at a
// later card. A run whose md1 and mk1 cards are all test cards marks every plate.
func TestPlatesOfATwoNetworkRunAreMarkedByCard(t *testing.T) {
	const these = "These plates are for a TEST NETWORK: its coins have no value."
	const some = "Some of these plates are for a TEST NETWORK: its coins have no value."
	key := func(words, path, network string) bundleCard {
		strs, err := mk.Encode(netCard(t, words, path, network))
		if err != nil {
			t.Fatal(err)
		}
		return bundleCard{kind: cardMK1, label: "mk1", strings: strs}
	}
	mainKey, testKey := key(originsLegal, "m/48'/0'/0'/2'", "mainnet"), key(originsUser, "m/48'/1'/0'/2'", "testnet")
	_, tmpl := netWallet(t, netCard(t, originsUser, "m/45'", "testnet"), netCard(t, originsLegal, "m/45'/0'", "testnet"))
	main45 := key(originsLegal, "m/45'/7'", "mainnet")
	bound, err := mk.Encode(tiedTo(t, tmpl, netCard(t, originsUser, "m/45'", "testnet"))[0])
	if err != nil {
		t.Fatal(err)
	}
	test45 := bundleCard{kind: cardMK1, label: "mk1", strings: bound}
	// main45 fits no place of tmpl; own45 does.
	bound, err = mk.Encode(tiedTo(t, tmpl, netCard(t, originsLegal, "m/45'/0'", "mainnet"))[0])
	if err != nil {
		t.Fatal(err)
	}
	own45 := bundleCard{kind: cardMK1, label: "mk1", strings: bound}
	noCoin := bundleCard{kind: cardMD1, label: "md1", strings: tmpl}
	mr1 := kitCards(sessionWith(kitVectorRecords(t, "kit-single")...)).cards[0]
	for _, r := range []struct {
		name  string
		cards []bundleCard
		test  []bool
		body  string
	}{
		{"mainnet card first", []bundleCard{mainKey, testKey}, []bool{false, true}, some},
		{"test card first", []bundleCard{testKey, mainKey}, []bool{true, false}, some},
		{"no coin type, all key cards test", []bundleCard{noCoin, test45}, []bool{true, true}, these},
		{"no coin type, a stranger's mainnet card", []bundleCard{noCoin, test45, main45}, []bool{true, true, false}, some},
		{"no coin type, own cards of both networks", []bundleCard{noCoin, test45, own45}, []bool{false, true, false}, some},
		{"mr1 card, all others test", []bundleCard{mr1, testKey}, []bool{true, true}, these},
		{"mr1 card, both networks", []bundleCard{mr1, testKey, mainKey}, []bool{false, true, false}, some},
	} {
		// -1 is the bundle run, else the kit run from that card on.
		for start := -1; start < len(r.cards); start++ {
			if r.cards[0].kind == cardMR1 && start < 0 {
				continue // no bundle holds an mr1 card
			}
			t.Run(fmt.Sprintf("%s/from %d", r.name, start), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					marks := plateMarks(t)
					p, e := kitRunPlatform()
					ctx := NewContext(p)
					var want [][2]string
					for _, pl := range bundlePlatePlan(p.EngraverParams(), r.cards) {
						test := r.test[pl.cardIdx-1]
						switch {
						case start < 0 && test:
							want = append(want, [2]string{"TEST NETWORK", ""})
						case start < 0:
							want = append(want, [2]string{"", ""})
						case pl.cardIdx > start:
							title := fmt.Sprintf("CARD %d/%d", pl.cardIdx, pl.cardTotal)
							if test {
								title += " TESTNET"
							}
							want = append(want, [2]string{title, fmt.Sprintf("PLATE %d/%d", pl.plateIdx, pl.plateTotal)})
						}
					}
					frame, quit := runUI(ctx, func() {
						if start < 0 {
							bundleEngrave(ctx, &descriptorTheme, "Engrave Bundle", r.cards, "", "")
							return
						}
						kitRun(ctx, &descriptorTheme, kitVerdict{cards: r.cards}, kitPlatePlan(p.EngraverParams(), r.cards), start)
					})
					defer quit()
					s, ok := pumpUntil(frame, "are for a TEST NETWORK", 64)
					if !ok {
						t.Fatalf("no warning: %q", s)
					}
					if !uiContains(s, r.body) {
						t.Errorf("the warning is %q, want %q", s, r.body)
					}
					fableHold(ctx, frame)
					for i := range want {
						if s, ok := pumpUntil(frame, "Choose engraving", 64); !ok {
							t.Fatalf("no plate %d: %q", i+1, s)
						}
						if i < len(want)-1 {
							composerEngraveOnePlate(t, ctx, frame, e)
						}
					}
					if !slices.Equal(*marks, want) {
						t.Errorf("marked %q, want %q", *marks, want)
					}
				})
			})
		}
	}
}

// A policy that has its keys seats no card, but a card gathered beside it must be
// of its network all the same: its plate is cut in the same run.
func TestFullPolicyAndAKeyCardOfTheOtherNetwork(t *testing.T) {
	const toTest = " is for mainnet, and this wallet uses a test network."
	const toMain = " is for a test network, and this wallet uses mainnet."
	for _, c := range []struct {
		name, coin, network, card string
		path                      string
		want                      string
	}{
		{"mainnet card, test wallet", "1", "testnet", "mainnet", "m/48'/1'/1'/2'", "The key card for slot @1" + toTest},
		{"test card, mainnet wallet", "0", "mainnet", "testnet", "m/48'/0'/1'/2'", "The key card for slot @1" + toMain},
		{"test card of no slot, mainnet wallet", "0", "mainnet", "testnet", "m/48'/1'/7'/2'", "The key card with fingerprint b8688df1" + toMain},
		{"mainnet card, mainnet wallet", "0", "mainnet", "mainnet", "m/48'/0'/1'/2'", ""},
		{"test card, test wallet", "1", "testnet", "testnet", "m/48'/1'/1'/2'", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			own := netCard(t, originsUser, "m/48'/"+c.coin+"'/0'/2'", c.network)
			full, _ := netWallet(t, own, netCard(t, originsLegal, "m/48'/"+c.coin+"'/1'/2'", c.network))
			_, err := walletPolicyConsentLines(full, tiedTo(t, full, own, netCard(t, originsLegal, c.path, c.card)))
			if c.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			wantRefusal(t, err, c.want)
		})
	}
	t.Run("no coin type, one card of each network", func(t *testing.T) {
		test, main := netCard(t, originsUser, "m/45'", "testnet"), netCard(t, originsLegal, "m/45'/0'", "mainnet")
		full, _ := netWallet(t, test, main)
		_, err := walletPolicyConsentLines(full, tiedTo(t, full, test, main))
		wantRefusal(t, err, "The key card for slot @1"+toTest)
	})
	t.Run("no coin type, a test card of no slot", func(t *testing.T) {
		full, _ := netWallet(t, netCard(t, originsUser, "m/45'", "testnet"), netCard(t, originsLegal, "m/45'/0'", "testnet"))
		stranger := netCard(t, originsLegal, "m/45'/7'", "testnet")
		_, err := walletPolicyConsentLines(full, []mk.Card{stranger})
		wantRefusal(t, err, "The key card with fingerprint b8688df1"+toMain) // no card of the wallet says test
		lines, err := walletPolicyConsentLines(full, []mk.Card{netCard(t, originsUser, "m/45'", "testnet"), stranger})
		if err != nil {
			t.Fatal(err)
		}
		if got := addressKind(strings.Join(lines, "\n")); got != "tb1" {
			t.Errorf("addresses are %s, want tb1 as the run is a test run", got)
		}
	})
}
