package gui

import (
	"slices"
	"testing"

	"seedhammer.com/md"
)

// A wallet policy card that carries the vectors' example hash, made elsewhere
// and loaded here, is never refused: its plate may have to be cut again. Before
// its addresses and before a plate the device says that nobody has the preimage.

const exampleHashSentence = "Nobody has its preimage, so the path with that hash can never be spent."

const hashlockVector = "keyed_compose_preset_hashlock_gated"

// hashlockCard is the hashlock-gated template with a digest of bytes b, under
// kind, with the vector's keys or with none.
func hashlockCard(t *testing.T, kind md.HashKind, b byte, keyed bool) []string {
	t.Helper()
	list := md.PathList{Wrapper: md.ComposeWsh, Paths: []md.SpendPath{
		{Keys: composerPresetKeys(1, 1), Hash: composerTestLockOf(kind, b)},
		{Keys: composerPresetKeys(1, 1), Lock: composerPresetOlder(26280)},
	}}
	c, err := md.Compose(list)
	if err != nil {
		t.Fatal(err)
	}
	if keyed {
		_, keys, err := md.ExpandWalletPolicyChunks(composerLoadPhraseChunks(t, hashlockVector))
		if err != nil {
			t.Fatal(err)
		}
		pub, fps := map[uint8]md.AccountKey{}, map[uint8][4]byte{}
		for _, k := range keys {
			pub[k.Index], fps[k.Index] = md.AccountKey{ParentFingerprint: k.ParentFingerprint, Key: k.Xpub}, k.Fingerprint
		}
		if err := c.Bind(pub, fps); err != nil {
			t.Fatal(err)
		}
	}
	chunks, err := c.Chunks()
	if err != nil {
		t.Fatal(err)
	}
	return chunks
}

type exampleHashRoad struct {
	name string
	// before are the screens up to the warning, each left with Button 3.
	before []string
	// next is the screen after it.
	next string
	run  func(*Context, []string)
}

func exampleHashRoads(t *testing.T) []exampleHashRoad {
	mr1 := kitVectorRecords(t, "kit-single")
	return []exampleHashRoad{
		{"inspect", nil, "Policy id", func(ctx *Context, card []string) {
			gatheredDescriptorFlow(ctx, &descriptorTheme, card)
		}},
		{"wallet policy", []string{"From payload", "md1 descriptors: 1"}, "Policy-ID", func(ctx *Context, card []string) {
			ctx.sysw = composerSessionWith(card, nil)
			walletPolicyFlow(ctx, &descriptorTheme)
		}},
		{"supply", []string{"md1 descriptors: 1"}, "Choose number of words", func(ctx *Context, card []string) {
			ctx.syswBundleSeeds = card
			supplyMultisigPolicyFlow(ctx, &descriptorTheme)
		}},
		{"bundle", []string{"md1 descriptors: 1"}, "cards verified", func(ctx *Context, card []string) {
			ctx.syswBundleSeeds = card
			bundleFlow(ctx, &descriptorTheme)
		}},
		{"kit", nil, "Start at:", func(ctx *Context, card []string) {
			ctx.sysw = sessionWith(append(slices.Clone(mr1), card...)...)
			bundleFlow(ctx, &descriptorTheme)
		}},
		{"plate list", []string{"record 1"}, "QR ONLY", func(ctx *Context, card []string) {
			unlockPlateListFlow(ctx, &descriptorTheme, listed(card...))
		}},
	}
}

// walkRoad runs r over card up to its next screen, and reports whether the
// warning came. No address and no choice of a plate may come before it.
func walkRoad(t *testing.T, r exampleHashRoad, card []string) (warned bool) {
	t.Helper()
	return walkRoadTo(t, r, card, exampleHashSentence)
}

// walkRoadTo is walkRoad for the warning that has sentence.
func walkRoadTo(t *testing.T, r exampleHashRoad, card []string, sentence string) (warned bool) {
	t.Helper()
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	frame, quit := runUI(ctx, func() { r.run(ctx, slices.Clone(card)) })
	defer quit()
	before, screen := r.before, ""
	for range 200 {
		c, ok := frame()
		if !ok {
			break
		}
		screen = c
		switch {
		case warned && uiContains(c, r.next): // it may have the sentence too
			return true
		case uiContains(c, sentence):
			if warned {
				continue // the same screen, until the button is read
			}
			warned = true
			if len(before) > 0 {
				t.Fatalf("the warning came before %q", before[0])
			}
			if sentence == exampleHashSentence && !uiContains(c, "The other paths are not touched.") {
				t.Errorf("the warning does not speak of the other paths: %q", c)
			}
			click(&ctx.Router, Button3)
		case uiContains(c, r.next):
			return warned
		case uiContains(c, "Cards from where?"):
			click(&ctx.Router, Button3)
		case len(before) > 0 && uiContains(c, before[0]):
			if uiContains(c, "Scan cards") {
				click(&ctx.Router, Down)
			}
			before = before[1:]
			click(&ctx.Router, Button3)
		case uiContains(c, "bc1") || uiContains(c, "Choose engraving"):
			t.Fatalf("an address or a plate before %q: %q", r.next, c)
		}
	}
	t.Fatalf("never reached %q: %q", r.next, screen)
	return false
}

// TestLoadedExampleHashIsWarnedOnEveryRoad: on every road of a loaded card, under
// every kind of hash, the warning comes first and the road goes on after it. The
// vectors of the three other kinds carry the hash of a preimage, not the example.
func TestLoadedExampleHashIsWarnedOnEveryRoad(t *testing.T) {
	clean := map[string][]string{"no hash": composerLoadPhraseChunks(t, "keyed_compose_preset_decaying_multisig")}
	example := map[string][]string{}
	for _, kind := range composerHashKinds {
		example[kind.Token()] = hashlockCard(t, kind, 0xa8, true)
		if kind != md.KindSha256 {
			clean["another "+kind.Token()] = composerLoadPhraseChunks(t, hashlockVector+"_"+kind.Token())
		}
	}
	if !slices.Equal(example["sha256"], composerLoadPhraseChunks(t, hashlockVector)) {
		t.Error("the built sha256 card is not the vector")
	}
	for _, r := range exampleHashRoads(t) {
		for name, card := range example {
			t.Run(r.name+"/"+name, func(t *testing.T) {
				if !walkRoad(t, r, card) {
					t.Errorf("no warning before %q", r.next)
				}
			})
		}
		for name, card := range clean {
			t.Run(r.name+"/"+name, func(t *testing.T) {
				if walkRoad(t, r, card) {
					t.Error("a card without the example hash is warned about")
				}
			})
		}
	}
}

// The hash160 of one-string cards: `md encode "wsh(and_v(v:pk(@0/<0;1>/*),
// hash160(<20 bytes>)))" --path m/48h/0h/0h/2h`, with every byte a8 and a7.
const (
	oneStringExample = "md1pqztvyyy4qqxpye5574z52329g4z52329g4z52329g4z52329gqerr3vp5yzqyf"
	oneStringAnother = "md1pqztvyyy4qqxpye55757n60fa857n60fa857n60fa857n60fa8a280ys9rwczf2"
)

// TestLoadedExampleHashOfAKeylessCard: the same for a template without keys. A
// scan of one string is warned about when that string is the whole card.
func TestLoadedExampleHashOfAKeylessCard(t *testing.T) {
	t.Run("scan", func(t *testing.T) {
		r := exampleHashRoad{"scan", nil, "Inspect descriptor", func(ctx *Context, card []string) {
			mdmkFlow(ctx, &descriptorTheme, mdmkText(card[0]))
		}}
		if !walkRoad(t, r, []string{oneStringExample}) {
			t.Errorf("no warning before %q", r.next)
		}
		if walkRoad(t, r, []string{oneStringAnother}) {
			t.Error("another hash is warned about")
		}
	})
	example := hashlockCard(t, md.KindHash160, 0xa8, false)
	for _, r := range exampleHashRoads(t) {
		switch r.name {
		case "supply": // takes no card without keys
			continue
		case "inspect":
			r.next = "Complex policy - display only."
		case "wallet policy":
			r.next = "Template-ID"
		}
		t.Run(r.name, func(t *testing.T) {
			if !walkRoad(t, r, example) {
				t.Errorf("no warning before %q", r.next)
			}
			if walkRoad(t, r, hashlockCard(t, md.KindHash160, 0xa7, false)) {
				t.Error("another hash is warned about")
			}
		})
	}
}

// TestLoadedExampleHashSaysWhichWallet: with two policy cards in one run the
// warning names the one it is about.
func TestLoadedExampleHashSaysWhichWallet(t *testing.T) {
	example := bundleCard{kind: cardMD1, strings: hashlockCard(t, md.KindSha256, 0xa8, true)}
	clean := bundleCard{kind: cardMD1, strings: composerLoadPhraseChunks(t, "keyed_compose_preset_decaying_multisig")}
	name, err := walletNameLine(example.strings)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		cards []bundleCard
		named bool
	}{{[]bundleCard{clean, example}, true}, {[]bundleCard{example}, false}} {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		frame, quit := runUI(ctx, func() { loadedCardsGate(ctx, &descriptorTheme, tc.cards) })
		got, ok := pumpUntil(frame, exampleHashSentence, 8)
		if !ok || uiContains(got, name) != tc.named {
			t.Errorf("%d cards: named is %v, want %v: %q", len(tc.cards), !tc.named, tc.named, got)
		}
		quit()
	}
}

func TestExampleHashNoticeFits(t *testing.T) {
	assertModalBodyFits(t, "the example hash of a loaded card", errorScreenBody,
		exampleHashBody+"\n\ntemplate id starts: 00000000")
}
