package gui

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"

	"seedhammer.com/hashlock"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// The rows of SPEC_mk1_optional_wallet_tie v0.4 for the device, by their names.

const (
	untiedAddressLine = "The key cards name no wallet. Compare the first two addresses with ones you know."
	otherWalletText   = "These key cards are not of one wallet. A card of another wallet may be among them. Check them. To go on without address proof, start again with the policy card alone, and compare the first two addresses on your computer before you trust it."
)

var (
	walletOne = [4]byte{0x7c, 0xb2, 0x7e, 0xbf} // keys A, B, C
	walletTwo = [4]byte{0x4b, 0xb3, 0xaa, 0xbd} // keys A, B, D
)

// exampleKeyCards are untied key cards of the published example's keys A, B, C and
// D, without fingerprints. D is written at B's path.
func exampleKeyCards(t *testing.T) map[string]mk.Card {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "md", "testdata", "tie-vectors-mk1-v0_4.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{"A": "m/48'/1'/0'/2'", "B": "m/48'/1'/1'/2'", "C": "m/48'/1'/2'/2'", "D": "m/48'/1'/1'/2'"}
	out := map[string]mk.Card{}
	for _, l := range strings.Split(string(raw), "\n") {
		f := strings.Fields(l)
		if len(f) == 4 && f[0] == "#" && f[1] == "key" && paths[f[2]] != "" {
			out[f[2]] = mk.Card{Network: "testnet", Path: paths[f[2]], Xpub: xpubAtPath(t, f[3], paths[f[2]])}
		}
	}
	if len(out) != 4 {
		t.Fatalf("%d example keys", len(out))
	}
	return out
}

// exampleTemplate is wallet one's key-less policy card, without fingerprints.
func exampleTemplate(t *testing.T, k map[string]mk.Card) []string {
	t.Helper()
	req := md.EncodeMultisigRequest{K: 2, Script: md.MultisigWsh, OriginMode: md.OriginDivergent}
	for _, name := range []string{"A", "B", "C"} {
		c, err := cosignerFromCard(k[name], false)
		if err != nil {
			t.Fatal(err)
		}
		req.Cosigners = append(req.Cosigners, c)
	}
	full, _, err := md.EncodeMultisig(req)
	if err != nil {
		t.Fatal(err)
	}
	if tie := tiesOf(t, full)[0]; tie != walletOne {
		t.Fatalf("wallet one is %x", tie)
	}
	tmpl, err := md.StripToTemplate(full)
	if err != nil {
		t.Fatal(err)
	}
	return tmpl
}

func named(c mk.Card, ties ...[4]byte) mk.Card { return mk.AddTies(c, ties...) }

func Test_device_seating_tied_untied_foreign(t *testing.T) {
	k := exampleKeyCards(t)
	// The template has no fingerprints, so D's card fits B's place.
	tmpl := exampleTemplate(t, k)
	const first = "tb1qr3az57pxl8z7q6d9q7v0fmeaphuwe3z0ghvkjr457ch4vqwmtkasmn0gme"
	for _, c := range []struct {
		name  string
		cards []mk.Card
		want  []string // lines, in this order; the first address last
		err   string
	}{
		{"all tied", []mk.Card{named(k["A"], walletOne), named(k["B"], walletOne), named(k["C"], walletOne)},
			[]string{"Key cards name this wallet: 7cb27ebf", first}, ""},
		{"all tied, one to a second wallet too", []mk.Card{named(k["A"], walletOne, walletTwo), named(k["B"], walletOne), named(k["C"], walletOne)},
			[]string{"Key cards name this wallet: 7cb27ebf", first}, ""},
		{"one tied", []mk.Card{named(k["A"], walletOne), k["B"], k["C"]},
			[]string{"One key card names this wallet: 7cb27ebf", first}, ""},
		{"two tied, one to another wallet", []mk.Card{named(k["A"], walletOne), named(k["B"], walletTwo), named(k["C"], walletOne)},
			[]string{"2 key cards name this wallet: 7cb27ebf", "Key card card-1 names another wallet. Compare the first two addresses with ones you know.", first}, ""},
		{"untied", []mk.Card{k["A"], k["B"], k["C"]}, []string{untiedAddressLine, first}, ""},
		{"A, D, C", []mk.Card{named(k["A"], walletOne), named(k["D"], walletTwo), named(k["C"], walletOne)}, nil, otherWalletText},
		{"A, D untied, C", []mk.Card{named(k["A"], walletOne), k["D"], named(k["C"], walletOne)}, nil, otherWalletText},
		// Untied cards of two wallets make a wallet that nobody named: only the
		// holder's comparison of the addresses shows it.
		{"A, D, C untied", []mk.Card{k["A"], k["D"], k["C"]},
			[]string{untiedAddressLine, "tb1q40az9rmmjkv5hx08f7eup75ujt5tumjqyx8u6f33nszv4ka5j3asqkez95"}, ""},
	} {
		lines, err := walletPolicyConsentLines(tmpl, c.cards, "card-0", "card-1", "card-2")
		if c.err != "" {
			if err == nil || err.Error() != c.err || strings.Contains(strings.Join(lines, "\n"), "tb1") {
				t.Errorf("%s: %q, %v", c.name, lines, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		at := -1
		for _, w := range c.want {
			i := slices.Index(lines, w)
			if i <= at {
				t.Errorf("%s: %q at %d, after %d:\n%s", c.name, w, i, at, strings.Join(lines, "\n"))
			}
			at = i
		}
		if a := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "tb1") }); a != at {
			t.Errorf("%s: an address stands before %q", c.name, c.want[len(c.want)-1])
		}
	}
}

// firstByte is the first byte of a key card's content.
func firstByte(mk1 string) byte {
	const alphabet = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
	return byte(strings.IndexByte(alphabet, mk1[11])<<3 | strings.IndexByte(alphabet, mk1[12])>>2)
}

func Test_device_xpub_card_is_untied(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngraver()
		p := newEngravedAwarePlatform()
		p.display = sh2DisplaySize
		p.engraver = e
		ctx := NewContext(p)
		frame, quit := runUI(ctx, func() { deriveXpubFlow(ctx, &descriptorTheme) })
		defer quit()
		reach := func(want string) string {
			t.Helper()
			s, ok := pumpUntil(frame, want, 128)
			if !ok {
				t.Fatalf("no %q: %q", want, s)
			}
			return s
		}
		frame()
		click(&ctx.Router, Button3) // 12 words
		frame()
		driveWords(&ctx.Router, abandonAboutPhrase())
		reach("passphrase")
		click(&ctx.Router, Button3) // Skip
		frame()
		chooseEntry(frame, &ctx.Router, 2)
		chooseEntry(frame, &ctx.Router, 0)
		reach("Verify Xpub")
		readAndContinue(ctx, frame)
		s := reach("This card names no wallet.")
		for _, want := range []string{"Key Card", "This card names no wallet. Nothing on it will show if it is mixed up with a card of another wallet."} {
			if !uiContains(s, want) {
				t.Errorf("no %q: %q", want, s)
			}
		}
		fableHold(ctx, frame)
		for range 2 {
			reach("Choose engraving")
			click(&ctx.Router, Button3)
			frame()
			composerEngraveOnePlate(t, ctx, frame, e)
		}
		strs := strings.Fields(strings.Join(p.engraved, "\n"))
		card, err := mk.Decode(strs)
		if err != nil || len(card.WalletTies) != 0 || firstByte(strs[0]) != 0x0c {
			t.Errorf("engraved %q: %v, ties %x, first byte %02x", strs, err, card.WalletTies, firstByte(strs[0]))
		}
	})
}

func encodedCard(t *testing.T, c mk.Card) []string {
	t.Helper()
	strs, err := mk.Encode(c)
	if err != nil {
		t.Fatal(err)
	}
	return strs
}

// The composer with a payload of key cards alone, to the plate count. It returns
// the pages of that screen and the cards that were cut.
func composeFromCards(t *testing.T, a, b mk.Card, end func(ctx *Context, frame func() (string, bool), p *engravedAwarePlatform, e *testEngraver)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		e := newEngraver()
		p := newEngravedAwarePlatform()
		p.display = sh2DisplaySize
		p.engraver = e
		ctx := NewContext(p)
		ctx.sysw = composerSessionWith(slices.Concat(encodedCard(t, a), encodedCard(t, b)), nil)
		frame, _, _, quit := runUITouchRaster(ctx, func() { composerFlow(ctx, &descriptorTheme) })
		defer quit()
		reach := func(want string) {
			t.Helper()
			if s, ok := pumpUntil(frame, want, 48); !ok {
				t.Fatalf("never reached %q: %q", want, s)
			}
		}
		fableStartWsh(t, ctx, frame)
		fableAddKeyedPath(t, ctx, frame, 0, 2, 2)
		fableDone(t, ctx, frame, 1)
		reach("Sorted keys, or your order?")
		click(&ctx.Router, Button3)
		reach("Wallet tie: needs every key")
		composerPageToEnd(t, ctx, frame)
		reach("Slot @0")
		click(&ctx.Router, Button3)
		reach("Slot @1")
		click(&ctx.Router, Button3)
		reach("Key mapping")
		composerPageToEnd(t, ctx, frame)
		reach("Wallet tie: ")
		composerPageToEnd(t, ctx, frame)
		reach("Script:")
		composerPageToEnd(t, ctx, frame)
		reach("Nothing outside this device")
		fableHold(ctx, frame)
		reach("Which form?")
		click(&ctx.Router, Down, Button3) // Template plus key cards
		reach("Plates To Cut")
		end(ctx, frame, p, e)
	})
}

func Test_device_untied_payload_card_says_so(t *testing.T) {
	user, legal := netCard(t, originsUser, "m/48'/0'/0'/2'", "mainnet"), netCard(t, originsLegal, "m/48'/0'/0'/2'", "mainnet")
	full, _ := netWallet(t, user, legal)
	tie, other := tiesOf(t, full)[0], [4]byte{0xde, 0xad, 0xbe, 0xef}
	line := fmt.Sprintf("The card that was read names no wallet. The new one names wallet %x.", tie)
	for _, c := range []struct {
		name string
		ties [][4]byte // of the second card
		says int       // how often D3's line stands there
	}{
		{"both untied", nil, 2},
		{"one names another wallet", [][4]byte{other}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			composeFromCards(t, user, named(legal, c.ties...), func(ctx *Context, frame func() (string, bool), p *engravedAwarePlatform, e *testEngraver) {
				seen := map[string]bool{}
				var pages []string
				for {
					s, ok := frame()
					if !ok || seen[s] {
						break
					}
					seen[s] = true
					pages = append(pages, s)
					click(&ctx.Router, Button2)
				}
				all := strings.Join(pages, "")
				squash := func(s string) string { return strings.Join(strings.Fields(s), "") }
				if got := strings.Count(squash(all), squash(line)); got != c.says {
					t.Errorf("%d times %q, want %d: %q", got, line, c.says, pages)
				}
				if got := strings.Count(squash(all), squash("This checks nothing: it names the wallet that the keys on this device make.")); got != c.says {
					t.Errorf("%d times \"This checks nothing\", want %d: %q", got, c.says, pages)
				}
				click(&ctx.Router, Button3)
				for range 3 {
					if s, ok := pumpUntil(frame, "Choose engraving", 48); !ok {
						t.Fatalf("no plate: %q", s)
					}
					click(&ctx.Router, Button3)
					frame()
					composerEngraveOnePlate(t, ctx, frame, e)
				}
				var mk1 []string
				for _, l := range strings.Fields(strings.Join(p.engraved, "\n")) {
					if strings.HasPrefix(l, "mk1") {
						mk1 = append(mk1, l)
					}
				}
				cards := fableDecodeCards(t, mk1)
				if len(cards) != 2 {
					t.Fatalf("%d key cards", len(cards))
				}
				for i, want := range [][][4]byte{{tie}, named(mk.Card{}, append([][4]byte{tie}, c.ties...)...).WalletTies} {
					if !slices.Equal(cards[i].WalletTies, want) {
						t.Errorf("card %d names %x, want %x", i, cards[i].WalletTies, want)
					}
				}
			})
		})
	}
}

// A raw key hash has no key: this device cannot derive the wallet.
func Test_device_underivable_wallet(t *testing.T) {
	keyed := loadVectorChunks(t, "gap_wsh_raw_pkh")
	const text = "This device can't derive this wallet's addresses, so the card will name no wallet. To have a card that does, make it on your computer."
	user, legal := netCard(t, originsUser, "m/48'/0'/0'/2'", "mainnet"), netCard(t, originsLegal, "m/48'/0'/0'/2'", "mainnet")
	for _, yes := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			st := composerSeated(t, encodedCard(t, user), encodedCard(t, legal))
			template, _, err := composerArtifactsFor(st)
			if err != nil {
				t.Fatal(err)
			}
			p := newEngravedAwarePlatform()
			p.display = sh2DisplaySize
			e := newEngraver()
			p.engraver = e
			ctx := NewContext(p)
			frame, quit := runUI(ctx, func() { composerEngraveStep(ctx, &descriptorTheme, st, template, keyed) })
			defer quit()
			if s, ok := pumpUntil(frame, "Which form?", 32); !ok {
				t.Fatalf("no form: %q", s)
			}
			click(&ctx.Router, Down, Button3) // Template plus key cards
			s, ok := pumpUntil(frame, text, 32)
			if !ok || !uiContains(s, "Key Card") {
				t.Fatalf("no D4: %q", s)
			}
			if !yes {
				click(&ctx.Router, Button1)
				if s, ok := pumpUntil(frame, "Plates To Cut", 16); ok {
					t.Errorf("Back went on: %q", s)
				}
				return
			}
			fableHold(ctx, frame)
			if s, ok := pumpUntil(frame, "Plates To Cut", 32); !ok {
				t.Fatalf("no plate count: %q", s)
			}
			composerPageToEnd(t, ctx, frame)
			for range 3 {
				if s, ok := pumpUntil(frame, "Choose engraving", 48); !ok {
					t.Fatalf("no plate: %q", s)
				}
				click(&ctx.Router, Button3)
				frame()
				composerEngraveOnePlate(t, ctx, frame, e)
			}
			n := 0
			for _, l := range strings.Fields(strings.Join(p.engraved, "\n")) {
				if strings.HasPrefix(l, "mk1") && l[10] == 'q' { // a card's first string
					n++
					if b := firstByte(l); b != 0x0c {
						t.Errorf("first byte %02x of %s, want 0c", b, l)
					}
				}
			}
			if n != 2 {
				t.Errorf("%d key cards in %q", n, p.engraved)
			}
		})
	}
}

func Test_device_policy_card_finds_untied_key_card(t *testing.T) {
	user, legal := netCard(t, originsUser, "m/45'", "testnet"), netCard(t, originsLegal, "m/45'/0'", "testnet")
	if len(user.WalletTies) != 0 {
		t.Fatal("the card is not untied")
	}
	full, tmpl := netWallet(t, user, legal)
	for name, md1 := range map[string][]string{"with its keys": full, "key-less": tmpl} {
		keys, err := md1Keys(md1)
		if err != nil {
			t.Fatal(err)
		}
		if own := ownKeyCards(keys, []mk.Card{user, netCard(t, originsLegal, "m/45'/7'", "testnet")}); len(own) != 1 || own[0].Xpub != user.Xpub {
			t.Errorf("%s: %d own cards", name, len(own))
		}
		// Found, it says that the policy card is of a test network.
		cards := withPolicy(md1, bundleCard{kind: cardMK1, label: "mk1", strings: encodedCard(t, user)})
		if got, err := testNetworkCards(cards); err != nil || !slices.Equal(got, []bool{true, true}) {
			t.Errorf("%s: test cards %v", name, got)
		}
	}
}

func Test_device_no_text_says_stub(t *testing.T) {
	user, legal := netCard(t, originsUser, "m/48'/1'/0'/2'", "testnet"), netCard(t, originsLegal, "m/48'/1'/1'/2'", "testnet")
	full, tmpl := netWallet(t, user, legal)
	id, err := md.TemplateIdChunks(tmpl)
	if err != nil {
		t.Fatal(err)
	}
	withKeys, without := fmt.Sprintf("wallet tie: %x", tiesOf(t, full)[0]), fmt.Sprintf("template id starts: %x", id[:4])
	st := composerH6PlateState(t, hashlockAnchorPhrase)
	locked, err := composerTemplateChunksFor(st)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		md1  []string
		want string
	}{{"every key", full, withKeys}, {"no key", tmpl, without}} {
		consent, err := composerConsentLinesFor(c.md1, nil, 0, false)
		if err != nil || !slices.Contains(consent, c.want) {
			t.Errorf("consent screen, %s: no %q (%v):\n%s", c.name, c.want, err, strings.Join(consent, "\n"))
		}
		// The rows cut on the hashlock plates of a wallet.
		if name, err := walletNameLine(c.md1); err != nil || name != c.want {
			t.Errorf("%s: %q, %v", c.name, name, err)
		}
	}
	// A payload with an md1 that holds the hash: the row on the plate.
	s := composerSessionWith(locked, []string{composerTestPreimageRecord(t, hashlock.PreimageSHA256([]byte(hashlockAnchorPhrase)))})
	lid, err := md.TemplateIdChunks(locked)
	if err != nil {
		t.Fatal(err)
	}
	if want, got := fmt.Sprintf("template id starts: %x", lid[:4]), hashlockPlatesLocator(s, hashlockPlatesRecords(s)[0]); !slices.Contains(got, want) {
		t.Errorf("hashlock plate: no %q in %q", want, got)
	}

	// No text at all, of any package that the firmware shows or cuts.
	for _, dir := range []string{".", "../backup", "../bundle", "../md", "../mk", "../sysw", "../seal", "../address", "../cmd/controller"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %d files, %v", dir, len(files), err)
		}
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
					if s, err := strconv.Unquote(l.Value); err != nil || strings.Contains(strings.ToLower(s), "stub") {
						t.Errorf("%s: a text says %q (%v)", name, s, err)
					}
				}
				return true
			})
		}
	}
}

// What the device says of untied cards does not sound like a check.
func Test_no_checked_word_for_untied(t *testing.T) {
	k := exampleKeyCards(t)
	tmpl := exampleTemplate(t, k)
	lines, err := walletPolicyConsentLines(tmpl, []mk.Card{k["A"], k["B"], k["C"]})
	if err != nil || !slices.Contains(lines, untiedAddressLine) {
		t.Fatalf("no word on untied cards: %v\n%s", err, strings.Join(lines, "\n"))
	}
	texts := append(lines, untiedCardBody, underivableWalletBody, untiedCardsLine, uncomparedTieText, uncomparedKeyMissing(1))
	texts = append(texts, tiedCardLines(walletOne)...)
	texts = append(texts, cardNamesLines(k["A"])...)
	tieLines, err := composerTieLines(tmpl, nil, composerTieUnchanged)
	if err != nil {
		t.Fatal(err)
	}
	texts = append(texts, tieLines...)
	for _, s := range texts {
		for _, w := range []string{"checked", "confirmed", "matches", "verified", "belongs to this", "✓"} {
			if strings.Contains(strings.ToLower(s), w) {
				t.Errorf("%q says %q", s, w)
			}
		}
	}
	// An untied card of an open place beside its policy is not counted as verified.
	own := bundleCard{kind: cardMK1, label: "mk1 key", strings: encodedCard(t, k["A"])}
	cards := withPolicy(tmpl, own)
	review := strings.Join(bundleReviewLines(cards, []bool{false, false}, checkRun(cards).sure), "\n")
	_, uncompared, ok := strings.Cut(review, "\nRead, but not compared with a wallet:\n")
	if !ok || !strings.Contains(review, "1 cards verified:") || strings.Count(review, "verified") != 1 || !strings.Contains(uncompared, "Names no wallet") {
		t.Errorf("review:\n%s", review)
	}
}
