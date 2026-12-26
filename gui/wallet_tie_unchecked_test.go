package gui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// tieCards are a key-less copy of a keyed vector and a key card for each of its
// places. ties(i) are those of card i, given the wallet's own (zero when the
// device cannot work it out).
func tieCards(t *testing.T, vector string, ties func(i int, own [4]byte) [][4]byte) (keyed, keyless []string, cards []bundleCard) {
	t.Helper()
	keyed = loadVectorChunks(t, vector)
	_, keys, err := md.ExpandWalletPolicyChunks(keyed)
	if err != nil {
		t.Fatal(err)
	}
	if keyless, err = md.StripToTemplate(keyed); err != nil {
		t.Fatal(err)
	}
	own, _ := md.WalletTie(keyed)
	for i, k := range keys {
		version := []byte{0x04, 0x88, 0xb2, 0x1e}
		if !isMainnet(slotsNetwork(keyPaths(keys))) {
			version = []byte{0x04, 0x35, 0x87, 0xcf}
		}
		xpub := hdkeychain.NewExtendedKey(version, k.Xpub[32:], k.Xpub[:32], []byte{1, 2, 3, 4},
			uint8(len(k.OriginPath)), k.OriginPath[len(k.OriginPath)-1], false).String()
		card := mk.Card{Path: k.OriginPath.String(), Xpub: xpub, WalletTies: ties(i, own)}
		if k.FingerprintPresent {
			card.Fingerprint = fmt.Sprintf("%x", k.Fingerprint)
		}
		strs, err := mk.Encode(card)
		if err != nil {
			t.Fatal(err)
		}
		cards = append(cards, bundleCard{kind: cardMK1, label: "mk1 key", strings: strs})
	}
	return keyed, keyless, cards
}

func consentOf(t *testing.T, md1 []string, cards []bundleCard) (string, error) {
	t.Helper()
	keyCards, ids, err := walletPolicyKeyCards(cards)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := walletPolicyConsentLines(md1, keyCards, ids...)
	return strings.Join(lines, "\n"), err
}

func withPolicy(md1 []string, cards ...bundleCard) []bundleCard {
	return append([]bundleCard{{kind: cardMD1, label: "md1", strings: md1}}, cards...)
}

// The device cannot work out the tie of a wallet with a raw key hash. Key cards
// that name one were then not compared, and no path goes on with them as if they
// had been.
func TestAnUncomparedTieIsRefusedOnEveryPath(t *testing.T) {
	named := func(int, [4]byte) [][4]byte { return [][4]byte{{0x7c, 0xb2, 0x7e, 0xbf}} }
	untied := func(int, [4]byte) [][4]byte { return nil }
	keyed, keyless, cards := tieCards(t, "gap_wsh_raw_pkh", named)
	if _, err := md.WalletTie(keyed); err == nil {
		t.Fatal("gap_wsh_raw_pkh has a tie now: this test needs another wallet")
	}
	_, _, plain := tieCards(t, "gap_wsh_raw_pkh", untied)
	for _, c := range []struct {
		name  string
		md1   []string
		cards []bundleCard
		want  string
	}{
		{"key-less policy, tied cards", keyless, cards, uncomparedTieText},
		{"key-less policy, one tied card", keyless, []bundleCard{cards[0], plain[1]}, uncomparedTieText},
		{"policy with its keys, a tied card of it", keyed, cards[:1], uncomparedTieText},
		{"key-less policy, untied cards", keyless, plain, ""},
		{"policy with its keys, untied cards", keyed, plain, ""},
		{"policy with its keys, no card", keyed, nil, ""},
	} {
		_, err := consentOf(t, c.md1, c.cards)
		if got := errText(err); got != c.want {
			t.Errorf("%s, Wallet Policy: %q, want %q", c.name, got, c.want)
		}
		if got := checkRun(withPolicy(c.md1, c.cards...)).refusal; got != c.want {
			t.Errorf("%s, the engraving paths: %q, want %q", c.name, got, c.want)
		}
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// A card that names another wallet is spoken of on the consent screen and on the
// paths that engrave without one.
func TestACardOfAnotherWalletIsNamedOnEveryPath(t *testing.T) {
	const vector = "keyed_compose_preset_kofn_recovery"
	other := [4]byte{0x4b, 0xb3, 0xaa, 0xbd}
	id := func(c bundleCard) string {
		h, err := mk.ParseHeader(c.strings[0])
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%05x", h.ChunkSetID)
	}

	keyed, keyless, cards := tieCards(t, vector, func(i int, own [4]byte) [][4]byte {
		if i == 1 {
			return [][4]byte{other}
		}
		return [][4]byte{own}
	})
	warning := "Key card " + id(cards[1]) + " names another wallet. Compare the first two addresses with ones you know."
	for name, md1 := range map[string][]string{"key-less": keyless, "with its keys": keyed} {
		text, err := consentOf(t, md1, cards)
		if err != nil || strings.Count(text, warning) != 1 {
			t.Errorf("%s, Wallet Policy: %v\n%s", name, err, text)
		}
		refusal, notes := runWords(withPolicy(md1, cards...))
		if refusal != "" || !slices.Equal(notes, []string{warning}) {
			t.Errorf("%s, the engraving paths: %q, %q", name, refusal, notes)
		}
	}

	// Its path fits, and the others vouch for its key, but the wallet that it
	// names is another: the review sets it apart, unless the policy has the key.
	for i, sure := range checkRun(withPolicy(keyless, cards...)).sure {
		if sure != (i != 2) {
			t.Errorf("key-less, entry %d of the review: counted as verified: %v", i, sure)
		}
	}
	if slices.Contains(checkRun(withPolicy(keyed, cards...)).sure, false) {
		t.Error("a card whose key is on the policy card is not counted as verified")
	}

	// All of them name other wallets: refused, but with the keys on the policy
	// card the keys decide (V7).
	_, _, strangers := tieCards(t, vector, func(int, [4]byte) [][4]byte { return [][4]byte{other} })
	const g3 = "These key cards are not of one wallet. A card of another wallet may be among them. " +
		"Check them. To go on without address proof, start again with the policy card alone, and compare the first two addresses on your computer before you trust it."
	if text, err := consentOf(t, keyless, strangers); errText(err) != g3 || text != "" {
		t.Errorf("Wallet Policy: %v\n%s", err, text)
	}
	if refusal, notes := runWords(withPolicy(keyless, strangers...)); refusal != g3 || len(notes) != 0 {
		t.Errorf("the engraving paths: %q, %q", refusal, notes)
	}
	if refusal, notes := runWords(withPolicy(keyed, strangers...)); refusal != "" || len(notes) != len(cards) {
		t.Errorf("a policy with its keys: %q, %q", refusal, notes)
	}

	// A place without a card: what the cards name was not compared.
	refusal, notes := runWords(withPolicy(keyless, cards[:2]...))
	wantNotes := []string{
		"Key cards " + id(cards[0]) + " and " + id(cards[1]) + " name different wallets.",
		uncomparedKeyMissing(2),
	}
	if refusal != "" || !slices.Equal(notes, wantNotes) {
		t.Errorf("a place without a card: %q, %q", refusal, notes)
	}
}

// Two wallets in one engraving run share a key: its card names one of them, and
// is no card of a stranger for the other.
func TestACardOfOnePolicyInTheRunIsNotNamed(t *testing.T) {
	keyed, _, cards := tieCards(t, "keyed_compose_preset_kofn_recovery", func(_ int, own [4]byte) [][4]byte { return [][4]byte{own} })
	twin := loadVectorChunks(t, "keyed_tr_liana_kofn_recovery") // the same keys, another key path
	all := append(withPolicy(twin, cards...), bundleCard{kind: cardMD1, strings: keyed})
	if refusal, notes := runWords(all); refusal != "" || len(notes) != 0 {
		t.Errorf("%q, %q", refusal, notes)
	}
	if _, notes := runWords(withPolicy(twin, cards...)); len(notes) != len(cards) {
		t.Errorf("without that policy: %q", notes)
	}
}

func runWords(cards []bundleCard) (refusal string, notes []string) {
	c := checkRun(cards)
	return c.refusal, c.notes
}

// The review counts a key card as verified only when its key, or a wallet that a
// card names, shows that it is of a policy of the run.
func TestTheReviewCountsNoUncomparedCard(t *testing.T) {
	const vector = "keyed_compose_preset_kofn_recovery"
	named := func(_ int, own [4]byte) [][4]byte { return [][4]byte{own} }
	untied := func(int, [4]byte) [][4]byte { return nil }
	keyed, keyless, tied := tieCards(t, vector, named)
	_, _, plain := tieCards(t, vector, untied)
	n := len(tied)
	for _, c := range []struct {
		name     string
		cards    []bundleCard
		verified int
		says     string
	}{
		{"every card names the wallet", withPolicy(keyless, tied...), n + 1, ""},
		{"one names it and vouches for the rest", withPolicy(keyless, append(slices.Clone(plain[1:]), tied[0])...), n + 1, ""},
		{"none names a wallet", withPolicy(keyless, plain...), 1, "Names no wallet"},
		{"none names a wallet, the policy has the keys", withPolicy(keyed, plain...), n + 1, ""},
		{"a slot is open", withPolicy(keyless, tied[1:]...), 1, "Names wallet: "},
		{"no policy to compare with", tied, n, ""},
	} {
		foreign, err := foreignKeyCards(c.cards)
		if err != nil {
			t.Fatal(err)
		}
		lines := bundleReviewLines(c.cards, foreign, checkRun(c.cards).sure)
		if want := fmt.Sprintf("%d cards verified:", c.verified); lines[0] != want {
			t.Errorf("%s: %q, want %q", c.name, lines[0], want)
		}
		text := strings.Join(lines, "\n")
		if strings.Contains(text, "not compared") != (c.says != "") || !strings.Contains(text, c.says) {
			t.Errorf("%s:\n%s", c.name, text)
		}
	}
}

// The key cards of the sealed vectors and of the kit name the wallet of the policy
// card beside them: no word of another wallet, and each is counted as verified. The
// same sets with cards that name another wallet get the word for each card.
func TestTheVectorsKeyCardsNameTheirWallet(t *testing.T) {
	sets := map[string][]string{"kit-2of3": kitVectorRecords(t, "kit-2of3")}
	for _, name := range []string{"D", "E", "G"} {
		sets[name] = sealVector(t, name).Public
		cards := completeCards(strangersVector(t, name).Public...)
		c := checkRun(cards)
		if n := len(c.notes); c.refusal != "" || n == 0 || n != len(cards)-1 || strings.Count(strings.Join(c.notes, " "), "names another wallet") != n {
			t.Errorf("vector %s, cards of another wallet: %d cards, %+v", name, len(cards), c)
		}
	}
	for name, records := range sets {
		cards := completeCards(records...)
		if c := checkRun(cards); len(cards) < 2 || c.refusal != "" || len(c.notes) != 0 || slices.Contains(c.sure, false) {
			t.Errorf("%s: %d cards, %+v", name, len(cards), c)
		}
	}
}
