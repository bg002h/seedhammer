package gui

import (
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

// Every plate of a bundle or a kit that holds a test card is marked, a mainnet
// card's too: the exception is for a payload's plate list alone (network rule
// spec 4.4).
func TestEveryPlateOfATwoNetworkRunIsMarked(t *testing.T) {
	card := func(words, coin, network string) bundleCard {
		strs, err := mk.Encode(netCard(t, words, "m/48'/"+coin+"'/0'/2'", network))
		if err != nil {
			t.Fatal(err)
		}
		return bundleCard{kind: cardMK1, label: "mk1", strings: strs}
	}
	cards := []bundleCard{card(originsLegal, "0", "mainnet"), card(originsUser, "1", "testnet")}
	for _, r := range []struct {
		name string
		want [][2]string
		run  func(*Context)
	}{
		{"bundle", [][2]string{{"TEST NETWORK", ""}, {"TEST NETWORK", ""}}, func(ctx *Context) {
			bundleEngrave(ctx, &descriptorTheme, "Engrave Bundle", cards, "", "")
		}},
		{"kit", [][2]string{{"CARD 1/2 TESTNET", "PLATE 1/1"}, {"CARD 2/2 TESTNET", "PLATE 1/1"}}, func(ctx *Context) {
			kitRun(ctx, &descriptorTheme, kitVerdict{cards: cards}, kitPlatePlan(ctx.Platform.EngraverParams(), cards), 0)
		}},
	} {
		t.Run(r.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				marks := plateMarks(t)
				p, e := kitRunPlatform()
				ctx := NewContext(p)
				frame, quit := runUI(ctx, func() { r.run(ctx) })
				defer quit()
				kitPastWarning(t, ctx, frame)
				if s, ok := pumpUntil(frame, "Card 1 of 2", 32); !ok {
					t.Fatalf("no first plate: %q", s)
				}
				composerEngraveOnePlate(t, ctx, frame, e)
				if s, ok := pumpUntil(frame, "Card 2 of 2", 64); !ok {
					t.Fatalf("no second plate: %q", s)
				}
				if !slices.Equal(*marks, r.want) {
					t.Errorf("marked %q, want %q", *marks, r.want)
				}
			})
		})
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
			_, err := walletPolicyConsentLines(full, stubbed(t, full, own, netCard(t, originsLegal, c.path, c.card)))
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
		_, err := walletPolicyConsentLines(full, stubbed(t, full, test, main))
		wantRefusal(t, err, "The key card for slot @1"+toTest)
	})
	t.Run("no coin type, a test card of no slot", func(t *testing.T) {
		full, _ := netWallet(t, netCard(t, originsUser, "m/45'", "testnet"), netCard(t, originsLegal, "m/45'/0'", "testnet"))
		lines, err := walletPolicyConsentLines(full, stubbed(t, full, netCard(t, originsLegal, "m/45'/7'", "testnet")))
		if err != nil {
			t.Fatal(err)
		}
		if got := addressKind(strings.Join(lines, "\n")); got != "tb1" {
			t.Errorf("addresses are %s, want tb1 as the run is a test run", got)
		}
	})
}
