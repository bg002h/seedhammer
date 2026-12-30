package gui

import (
	"strings"
	"testing"

	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// twoDepthCard and twoDepthTemplate are a card made by hand, with its keys and
// without them: a 2-of-2 whose slot @0 holds X, the account key of the published
// phrase "abandon ... about" at m/84'/0'/0', and whose slot @1 holds Y, the xpub
// made from it at step 0: one key in both slots.
var (
	twoDepthCard = []string{
		"md1pln0wscq9p802ggyh4yyqyqqcyxppgpwrt3fqqqqqqqjjn5z4jrwwujkrfcn5j59s3jnsrcqegfelwgs48xwe",
		"md1pln0wsc8hnlagpftrf9apnc3m9fy8uqfc85cha4npxa2dk8vwpj7gx74hwqxqdp083jehp5gx9sevuzmvsq62",
		"md1pln0wsctdrfa0n5zdfhqqqqqqzlk9lny3c3gdvrmg5kkwhhnks6nrmrmvfr3xsp2zn8vyrzq9exfe0mtuqqgn",
		"md1pln0wscdyj68qprvr577ygjdcdz0qyvaqfqdsnym6fjd786tfxjccalyrertm8k2zcqhe496dwtpyjg8",
	}
	twoDepthTemplate = []string{"md1pgfm6jzp9afpqpqqxppsg2qtsu20pg7jyt4l6n"}
)

// TestAPolicyCardWithOneKeyAtTwoDepthsIsRefused: an xpub and an xpub made from it
// put one public key at both seats, so one holder spends a 2-of-2 alone. The
// scanned descriptor is refused (address.DerivesSameKey), and so is the card, on
// every road.
func TestAPolicyCardWithOneKeyAtTwoDepthsIsRefused(t *testing.T) {
	const says = "Slots @0 and @1 hold the same key."
	if lines, err := walletPolicyConsentLines(twoDepthCard, nil); err == nil || !strings.HasPrefix(err.Error(), says) {
		t.Errorf("Engrave Wallet Policy: %v\n%s", err, strings.Join(lines, "\n"))
	}
	tpl, keys, err := md.ExpandWalletPolicyChunks(twoDepthCard)
	if err != nil {
		t.Fatal(err)
	}
	if got := suppliedWalletRefusal(tpl, keys); !strings.HasPrefix(got, says) {
		t.Errorf("a supplied wallet: %q", got)
	}
	if got := checkRun([]bundleCard{{kind: cardMD1, strings: twoDepthCard}}).refusal; !strings.HasPrefix(got, says) {
		t.Errorf("a run of plates: %q", got)
	}

	xpubs, ok := expandedKeysToBip380(keys)
	if !ok || len(xpubs) != 2 {
		t.Fatal("set-up: the card's keys were not read")
	}
	var cards []mk.Card
	run := []bundleCard{{kind: cardMD1, strings: twoDepthTemplate}}
	for i, path := range []string{"m/84'/0'/0'", "m/84'/0'/0'/0"} {
		c := mk.Card{Network: "mainnet", Path: path, Fingerprint: "73c5da0a", Xpub: xpubs[i].String()}
		s, err := mk.Encode(c)
		if err != nil {
			t.Fatal(err)
		}
		cards = append(cards, c)
		run = append(run, bundleCard{kind: cardMK1, strings: s})
	}
	if got := checkRun(run).refusal; !strings.HasPrefix(got, says) {
		t.Errorf("a template and its key cards, cut together: %q", got)
	}
	if lines, err := walletPolicyConsentLines(twoDepthTemplate, cards); err == nil || !strings.HasPrefix(err.Error(), says) {
		t.Errorf("Engrave Wallet Policy, a template and its key cards: %v\n%s", err, strings.Join(lines, "\n"))
	}

	ctx := NewContext(newPlatform())
	frame, quit := runUI(ctx, func() { gatheredDescriptorFlow(ctx, &descriptorTheme, twoDepthCard) })
	defer quit()
	if got, ok := pumpUntil(frame, says, 16); !ok {
		t.Errorf("Inspect does not say it: %q", got)
	}
}
