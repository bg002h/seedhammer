package gui

import (
	"os"
	"strings"
	"testing"

	"seedhammer.com/mk"
)

// Every way a key card comes to a policy card, against every state of its ties.
// "checked" is said only where a tie was compared or the policy holds the key.
func TestKeyCardPlacesByTie(t *testing.T) {
	const vector, noTie = "keyed_compose_preset_kofn_recovery", "gap_wsh_raw_pkh"
	other, third := [4]byte{0x4b, 0xb3, 0xaa, 0xbd}, [4]byte{0xfe, 1, 2, 3}
	const g3 = "These key cards are not of one wallet. A card of another wallet may be among them. " +
		"Check them. To go on without address proof, start again with the policy card alone, and compare the first two addresses on your computer before you trust it."
	for _, c := range []struct {
		name   string
		vector string
		ties   func(i int, own [4]byte) [][4]byte
		drop   int // cards left out at the end
		// Parts of what the device says; a leading ! is a refusal, a leading -
		// must not be said. consent is Wallet Policy with the key-less card,
		// run the engraving paths with it, keyed those with the policy's keys.
		consent, run, keyed []string
		uncompared          bool // the key-less review sets the cards apart
	}{
		{"tied to this wallet", vector, func(_ int, own [4]byte) [][4]byte { return [][4]byte{own} }, 0,
			[]string{"Key cards name this wallet: ", "-another"}, []string{"-another"}, []string{"-another"}, false},
		{"tied to this and another", vector, func(_ int, own [4]byte) [][4]byte { return [][4]byte{other, own} }, 0,
			[]string{"Key cards name this wallet: ", "-another"}, []string{"-another"}, []string{"-another"}, false},
		{"tied to another", vector, func(int, [4]byte) [][4]byte { return [][4]byte{other} }, 0,
			[]string{"!" + g3}, []string{"!" + g3}, []string{" names another wallet. "}, true},
		{"untied", vector, func(int, [4]byte) [][4]byte { return nil }, 0,
			[]string{untiedCardsLine, "-name this wallet"}, []string{"-name this wallet"}, []string{"-wallet"}, true},
		{"no wallet in common", vector, func(i int, own [4]byte) [][4]byte { return [][4]byte{[][4]byte{other, third}[i%2]} }, 0,
			[]string{"!" + g3}, []string{"!" + g3}, []string{" names another wallet. "}, true},
		{"the tie cannot be computed", noTie, func(int, [4]byte) [][4]byte { return [][4]byte{other} }, 0,
			[]string{"!" + uncomparedTieText}, []string{"!" + uncomparedTieText}, []string{"!" + uncomparedTieText}, true},
		{"a slot is open, one wallet named", vector, func(_ int, own [4]byte) [][4]byte { return [][4]byte{own} }, 1,
			[]string{"!", "-different wallets", "-name this wallet"}, []string{"was not compared: the key of slot @", "-different wallets"}, []string{"-another"}, true},
		{"a slot is open, no wallet in common", vector, func(i int, own [4]byte) [][4]byte { return [][4]byte{[][4]byte{other, third}[i%2]} }, 1,
			[]string{"!", " name different wallets."}, []string{" name different wallets.", "was not compared: the key of slot @"}, []string{" names another wallet. "}, true},
		{"a slot is open, untied", vector, func(int, [4]byte) [][4]byte { return nil }, 1,
			[]string{"!", "-different wallets"}, []string{"-wallet"}, []string{"-wallet"}, true},
	} {
		keyed, keyless, cards := tieCards(t, c.vector, c.ties)
		cards = cards[:len(cards)-c.drop]
		consent, err := consentOf(t, keyless, cards)
		wantTieWords(t, c.name+", Wallet Policy", consent, errText(err), c.consent)
		for _, p := range []struct {
			name string
			md1  []string
			want []string
		}{{"engraving", keyless, c.run}, {"engraving with the policy's keys", keyed, c.keyed}} {
			refusal, notes := runWords(withPolicy(p.md1, cards...))
			wantTieWords(t, c.name+", "+p.name, strings.Join(notes, "\n"), refusal, p.want)
		}
		sure := checkRun(withPolicy(keyless, cards...)).sure
		for i := range cards {
			if sure[i+1] == c.uncompared {
				t.Errorf("%s: card %d counted as verified: %v", c.name, i, sure[i+1])
			}
		}
	}
}

func wantTieWords(t *testing.T, name, said, refusal string, want []string) {
	t.Helper()
	if refused := strings.HasPrefix(want[0], "!"); refused != (refusal != "") {
		t.Errorf("%s: refusal %q, want one: %v", name, refusal, refused)
		return
	}
	said += refusal
	for _, w := range want {
		w = strings.TrimPrefix(w, "!")
		if not, ok := strings.CutPrefix(w, "-"); ok == strings.Contains(said, not) {
			t.Errorf("%s: want %q in\n%s", name, w, said)
		}
	}
}

// A key card at a slot that is open, beside other cards: one that names another
// wallet is not counted as this wallet's although its path fits.
func TestAPathThatFitsAnOpenSlotIsNoProof(t *testing.T) {
	_, keyless, cards := tieCards(t, "keyed_compose_preset_kofn_recovery", func(int, [4]byte) [][4]byte {
		return [][4]byte{{0x4b, 0xb3, 0xaa, 0xbd}}
	})
	run := withPolicy(keyless, cards[0])
	foreign, err := foreignKeyCards(run)
	if err != nil {
		t.Fatal(err)
	}
	c := checkRun(run)
	text := strings.Join(bundleReviewLines(run, foreign, c.sure), "\n")
	if c.sure[1] || !strings.Contains(text, "1 cards verified:") || !strings.Contains(text, "Read, but not compared with a wallet:") {
		t.Errorf("%+v\n%s", c, text)
	}
	if card, err := mk.Decode(cards[0].strings); err != nil || len(card.WalletTies) != 1 {
		t.Fatalf("%v, %+v", err, card)
	}
}

// The consent asks for a comparison of addresses: no page may put a line, an
// address least of all, under a button.
func TestConsentOfTiedCardsStaysClearOfTheButtons(t *testing.T) {
	if src, err := os.ReadFile("wallet_policy.go"); err != nil || !strings.Contains(string(src), "walletPolicyConsentScreen(ctx, th, title, lines)") {
		t.Errorf("Wallet Policy's consent does not use the layout tested here: %v", err)
	}
	const vector = "keyed_compose_preset_kofn_recovery"
	other := [4]byte{0x4b, 0xb3, 0xaa, 0xbd}
	for name, ties := range map[string]func(i int, own [4]byte) [][4]byte{
		"right":         func(_ int, own [4]byte) [][4]byte { return [][4]byte{own} },
		"untied":        func(int, [4]byte) [][4]byte { return nil },
		"names another": func(i int, own [4]byte) [][4]byte { return [][4]byte{[][4]byte{own, other}[min(i, 1)]} },
	} {
		_, keyless, cards := tieCards(t, vector, ties)
		text, err := consentOf(t, keyless, cards)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(text, "\n")
		ctx := NewContext(newPlatform())
		dims := ctx.Platform.DisplaySize()
		for start := 0; start < len(lines); {
			body, shown, _ := composerPageLines(ctx, &descriptorTheme, dims, lines, start, -1)
			if r, at, hit := inkUnderNavOps(t, dims, body); hit {
				t.Errorf("%s, page from %q: ink at %v under the button %v", name, lines[start], at, r)
			}
			start += shown
		}
	}
}
