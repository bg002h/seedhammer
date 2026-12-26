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
		"md1p3d47scq9p802ggyh4yyqyqqcyxppgpwptsfz22ws2kgdemj2cd8zwj2skzx2wq0qw70c2hcfp2ahzp0kz",
		"md1p3d47sc86szjkxjt6r83rk2jg0cqns0f30mtxzd65mvwcur9usdatwuqvq6z70r9nwrgskzugzwex8uv75",
		"md1p3d47sctdrfa0n5zdfht7ch7vj8z9p4s0dzj6e677w6r2v0v0d3ywy6q9g2vassvgyjtgjqpr0gwhxjler",
		"md1p3d47scvwqzxc8faug3yms6y7qge6qjqmpxfh5nymu05kjd933m7g8jxhk0v59sqdchegmh4rlfm0",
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
