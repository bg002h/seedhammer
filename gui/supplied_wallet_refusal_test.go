package gui

import (
	"testing"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"seedhammer.com/bip32"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// A wallet card, made elsewhere, that Wallet Policy refuses is refused on every
// road to a plate, before a seed is typed or a plate is cut (F-218).

func suppliedWalletCard(t *testing.T, phrases ...string) []string {
	t.Helper()
	var cs []md.MultisigCosigner
	for _, phrase := range phrases {
		xpub, fp := dupTestSelf(t, phrase)
		cc, pk, _, err := decodeXpubBytes(xpub)
		if err != nil {
			t.Fatal(err)
		}
		cs = append(cs, md.MultisigCosigner{ChainCode: cc, CompressedPubkey: pk, Fingerprint: fpBytes(fp), FpPresent: true})
	}
	card, _, err := md.EncodeMultisig(md.EncodeMultisigRequest{Cosigners: cs, K: 2, Script: md.MultisigWsh,
		OriginMode: md.OriginShared, SharedOrigin: originComponents(multisigSharedOrigin())})
	if err != nil {
		t.Fatal(err)
	}
	return card
}

// suppliedClashCard declares one origin for two different keys. This device's
// encoder does not make it.
var suppliedClashCard = []string{
	"md1pu55y3gqyzfdsssj5qqcy8pzrqhesksgqn34dqsp8r5m4n2uqd08uqqqqqqrd7sr9mfc8yrq5tsyrynmdzf33",
	"md1pu55y3gxcx73cd9tl84rqhhecp4vsxckdxtej6sfqpdfk8qqaf899z7xj0n9sn5utf2my9gqwxafpktnjasep",
	"md1pu55y3gtmdhfh33ycuycu3qu3pkfnaws90ydqqqqqqzr3mlhkwekkmg35c9z9n9exphw5vzc2dzj6k9e9htcj",
	"md1pu55y3g0qsulr6sf6kfgq9w7xuupzcpzr94dcf0au95layh8qa5stygzyawjksxvnpmka24c92sqx0g7dyy4r",
	"md1pu55y3g39wp2scf4ay5qqqqqqftv6fzwfhlf03ccs9k5jmk477z5tkyhsytp44jklx3ecnvgy2uqwwzjvu07d",
	"md1pu55y3ghf7m3gzlde9ql7zphd6j2v3k97yhdrxzv9djw5gdee3w5pnhdp780rctfksprunrlc446ssc",
}

func TestSuppliedWalletRefusedOnEveryRoad(t *testing.T) {
	good := suppliedWalletCard(t, fixtureMasterA, fixtureMasterB, fixtureMasterC)
	mr1 := kitVectorRecords(t, "kit-single")
	roads := []struct {
		name string
		// next is what a good wallet reaches.
		next string
		done string
		run  func(*Context, []string)
	}{
		{"supply", "Choose number of words", "md1 descriptors: 1", func(ctx *Context, card []string) {
			ctx.syswBundleSeeds = card
			supplyMultisigPolicyFlow(ctx, &descriptorTheme)
		}},
		{"bundle", "cards verified", "md1 descriptors: 1", func(ctx *Context, card []string) {
			ctx.syswBundleSeeds = card
			bundleFlow(ctx, &descriptorTheme)
		}},
		{"kit", "Start at:", "", func(ctx *Context, card []string) {
			ctx.sysw = sessionWith(append(append([]string{}, mr1...), card...)...)
			bundleFlow(ctx, &descriptorTheme)
		}},
		{"plate list", "QR ONLY", "record 1", func(ctx *Context, card []string) {
			unlockPlateListFlow(ctx, &descriptorTheme, listed(card...))
		}},
	}
	for _, w := range []struct {
		name string
		card []string
		want string // "" for a wallet that is let through
	}{
		{"good", good, ""},
		{"another cosigner twice", suppliedWalletCard(t, fixtureMasterA, fixtureMasterB, fixtureMasterB), "hold the same key"},
		{"one origin, two keys", suppliedClashCard, "claim one fingerprint and path"},
	} {
		for _, r := range roads {
			t.Run(w.name+"/"+r.name, func(t *testing.T) {
				p := newPlatform()
				p.display = sh2DisplaySize
				ctx := NewContext(p)
				frame, quit := runUI(ctx, func() { r.run(ctx, append([]string(nil), w.card...)) })
				defer quit()
				if r.done != "" {
					if c, ok := pumpUntil(frame, r.done, 64); !ok {
						t.Fatalf("the card was not taken: %q", c)
					}
					click(&ctx.Router, Button3)
				}
				want := w.want
				if want == "" {
					want = r.next
				}
				c, ok := pumpUntil(frame, want, 64)
				if !ok || w.want != "" && uiContains(c, r.next) {
					t.Fatalf("want %q; got %q", want, c)
				}
				t.Logf("%q", c)
			})
		}
	}
}

// A key-less policy card with its key cards beside it is seated as Wallet Policy
// seats it, and the seated keys are asked. The first plate of each list is a key
// card, so the plate list is asked from a card that is not the wallet card.
func TestSuppliedTemplateWithKeyCardsRefusedOnEveryRoad(t *testing.T) {
	tmpl, keyCards, _ := seatFixture(t)
	// Four slots, so that one can be left without a card while two hold one key.
	tmpl4, keyCards4, _ := seatFixtureFor(t, "keyed_compose_preset_kofn_recovery")
	for i := range keyCards4 {
		keyCards4[i].Xpub = xpubAtPath(t, keyCards4[i].Xpub, keyCards4[i].Path)
	}
	strsOf := func(tmpl []string, cards []mk.Card) []string {
		var out []string
		for _, c := range cards {
			s, err := mk.Encode(c)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, s...)
		}
		return append(out, tmpl...)
	}
	strs := func(cards []mk.Card) []string { return strsOf(tmpl, cards) }
	twice4 := append([]mk.Card(nil), keyCards4...)
	twice4[1].Xpub = twice4[0].Xpub
	twice := append([]mk.Card(nil), keyCards...)
	twice[1].Xpub = twice[0].Xpub
	mr1 := kitVectorRecords(t, "kit-single")
	roads := []struct {
		name, next, done string
		run              func(*Context, []string)
	}{
		{"bundle", "cards verified", "md1 descriptors: 1", func(ctx *Context, card []string) {
			ctx.syswBundleSeeds = card
			bundleFlow(ctx, &descriptorTheme)
		}},
		{"kit", "Start at:", "", func(ctx *Context, card []string) {
			ctx.sysw = sessionWith(append(append([]string{}, mr1...), card...)...)
			bundleFlow(ctx, &descriptorTheme)
		}},
		{"plate list", "QR ONLY", "record 1", func(ctx *Context, card []string) {
			unlockPlateListFlow(ctx, &descriptorTheme, listed(card...))
		}},
	}
	for _, w := range []struct {
		name  string
		cards []string
		want  string // "" for a wallet that is let through
		note  string // the screen before that
	}{
		{"good", strs(keyCards), "", ""},
		{"key cards not all there", strs(twice[:1]), "", "was not compared: the key of slot @1 is missing."},
		{"one key on two cards", strs(twice), "hold the same key", ""},
		{"four slots, one card missing", strsOf(tmpl4, keyCards4[:3]), "", "was not compared: the key of slot @3 is missing."},
		{"one key on two cards, a slot without a card", strsOf(tmpl4, twice4[:3]), "hold the same key", ""},
	} {
		for _, r := range roads {
			t.Run(w.name+"/"+r.name, func(t *testing.T) {
				p := newPlatform()
				p.display = sh2DisplaySize
				ctx := NewContext(p)
				frame, quit := runUI(ctx, func() { r.run(ctx, append([]string(nil), w.cards...)) })
				defer quit()
				if r.done != "" {
					if c, ok := pumpUntil(frame, r.done, 64); !ok {
						t.Fatalf("the cards were not taken: %q", c)
					}
					click(&ctx.Router, Button3)
				}
				if w.note != "" {
					if c, ok := pumpUntil(frame, w.note, 64); !ok {
						t.Fatalf("want %q; got %q", w.note, c)
					}
					click(&ctx.Router, Button3)
				}
				want := w.want
				if want == "" {
					want = r.next
				}
				c, ok := pumpUntil(frame, want, 64)
				if !ok || w.want != "" && uiContains(c, r.next) {
					t.Fatalf("want %q; got %q", want, c)
				}
				t.Logf("%q", c)
			})
		}
	}
}

// xpubAtPath is xpub with the depth and child number of path, as mk.Encode asks.
func xpubAtPath(t *testing.T, xpub, path string) string {
	t.Helper()
	k, err := hdkeychain.NewKeyFromString(xpub)
	if err != nil {
		t.Fatal(err)
	}
	p, err := bip32.ParsePath(path)
	if err != nil {
		t.Fatal(err)
	}
	pk, err := k.ECPubKey()
	if err != nil {
		t.Fatal(err)
	}
	return hdkeychain.NewExtendedKey(k.Version(), pk.SerializeCompressed(), k.ChainCode(), []byte{0, 0, 0, 0}, uint8(len(p)), p[len(p)-1], false).String()
}
