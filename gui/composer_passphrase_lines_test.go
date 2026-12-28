package gui

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip39"
	"seedhammer.com/md"
)

// The restore document of the composer says what this device knows about
// passphrases, for the seeds that made a key of the wallet.
func TestComposerPassphraseLines(t *testing.T) {
	const (
		used = "A BIP-39 passphrase WAS used. It is not on these plates and cannot be " +
			"recovered from them: nothing this device engraves carries a passphrase."
		without = "Without it, the keys that were made with it cannot be made again from the " +
			"seed words. Keep it somewhere separate, and make sure whoever needs this backup " +
			"can also get the passphrase."
		noneUsed = "No BIP-39 passphrase was used, so no passphrase is needed to spend from " +
			"this wallet."
		more = " If more than one is listed here they may be DIFFERENT passphrases; " +
			"record each one against its fingerprint."
		np   = "Full (seed + keys, NOT passphrase)"
		full = "Full (seed + keys)"

		aBare = " (master fingerprint 73c5da0a)"
		aPass = " (master fingerprint b4e3f5ed)"
		bBare = " (master fingerprint b8688df1)"
		bPass = " (master fingerprint 411d9b7b)"
	)
	// The sources: the seeds A, B and A again, and a key that was read.
	const (
		srcA, srcB, srcA2, srcK, none = 0, 1, 2, 3, -1
	)
	belongs := func(who string) string { return "The passphrase belongs to " + who + "." }
	needs := func(who string) string { return "Needs a passphrase: " + who + "." + more }
	needsNo := func(who string) string { return "Needs NO passphrase: " + who + "." }
	noSeed := composerCopyPassphraseNoSeed()
	other := composerCopyPassphraseOtherKeys()

	for _, tc := range []struct {
		name  string
		slots []int
		a, b  string
		label string
		want  []string
	}{
		{"A B, none", []int{srcA, srcB}, "", "", full, []string{noneUsed}},
		{"A A2", []int{srcA, srcA2}, "TREZOR", "", np,
			[]string{used, without, belongs("your seed for @0 and your seed for @1" + aPass)}},
		{"B A", []int{srcB, srcA}, "TREZOR", "", np,
			[]string{used, without,
				needs("your seed for @1" + aPass), needsNo("your seed for @0" + bBare)}},
		{"K A", []int{srcK, srcA}, "TREZOR", "", np,
			[]string{used, without, belongs("your seed for @1" + aPass), other}},
		{"A K A2", []int{srcA, srcK, srcA2}, "TREZOR", "", np,
			[]string{used, without, belongs("your seed for @0 and your seed for @2" + aPass), other}},
		{"A -", []int{srcA, none}, "TREZOR", "", np,
			[]string{used, without, belongs("your seed for @0" + aPass), other}},
		{"A B K, two passphrases", []int{srcA, srcB, srcK}, "TREZOR", "other", np,
			[]string{used, without,
				needs("your seed for @0" + aPass), needs("your seed for @1" + bPass), other}},
		{"A K, none", []int{srcA, srcK}, "", "", full,
			[]string{needsNo("your seed for @0" + aBare), other}},
		{"A B K, none", []int{srcA, srcB, srcK}, "", "", full,
			[]string{needsNo("your seed for @0" + aBare), needsNo("your seed for @1" + bBare), other}},
		{"B K, a passphrase on A only", []int{srcB, srcK}, "TREZOR", "", full,
			[]string{needsNo("your seed for @0" + bBare), other}},
		{"K K", []int{srcK, srcK}, "TREZOR", "TREZOR", full, []string{noSeed}},
		{"- -", []int{none, none}, "TREZOR", "TREZOR", full, []string{noSeed}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			masterA, err := bip39.ParseMnemonic(fixtureMasterA)
			if err != nil {
				t.Fatal(err)
			}
			masterB, err := bip39.ParseMnemonic(fixtureMasterB)
			if err != nil {
				t.Fatal(err)
			}
			st := &composerState{reg: &seedRegistry{}, list: md.PathList{Wrapper: md.ComposeWsh}}
			for _, s := range []struct {
				m    bip39.Mnemonic
				pass string
			}{{masterA, tc.a}, {masterB, tc.b}, {masterA, tc.a}} {
				id, err := st.reg.add("seed", s.m, s.pass, &chaincfg.MainNetParams)
				if err != nil {
					t.Fatal(err)
				}
				st.sources = append(st.sources, composerSource{kind: composerSourceSeed, seedID: id})
			}
			st.sources = append(st.sources, composerSource{kind: composerSourceKey, seedID: -1})
			for _, src := range tc.slots {
				st.assigned = append(st.assigned, composerAssignment{src: src})
			}

			if got := composerPassphraseLines(st); !slices.Equal(got, tc.want) {
				t.Errorf("the lines are\n%s\nand should be\n%s",
					strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}

			p := newPlatform()
			p.display = sh2DisplaySize
			ctx := NewContext(p)
			frame, quit := runUI(ctx, func() { composerEngraveModePick(ctx, &descriptorTheme, st) })
			defer quit()
			got, ok := pumpUntil(frame, "What to engrave?", 24)
			if !ok {
				t.Fatalf("no engrave choice.\nLast frame: %q", got)
			}
			if !uiContains(got, tc.label) || (tc.label == full && uiContains(got, "NOT passphrase")) {
				t.Errorf("the engrave choice does not show %q.\nFrame: %q", tc.label, got)
			}
			if n := st.reg.count(); n != 3 {
				t.Errorf("the registry holds %d seeds, 3 are expected", n)
			}
		})
	}
}

// The composer, from its first screen: a wallet of a key that was read and a
// seed with a passphrase, cut and then described, in both forms.
func TestComposerRestoreDocNamesThePassphrase(t *testing.T) {
	for _, tc := range []struct {
		name  string
		form  []Button // on "Which form?"
		mode  []Button // on "What to engrave?"
		first string   // a census line of this form; the passphrase lines come after it
	}{
		{"keyed, watch-only", []Button{Button3}, []Button{Down, Button3}, "md1 policy: "},
		{"template and cards, full", []Button{Down, Button3}, []Button{Button3}, "md1 template: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restoreDocNamesThePassphrase(t, tc.form, tc.mode, tc.first)
		})
	}
}

func restoreDocNamesThePassphrase(t *testing.T, form, mode []Button, first string) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngraver()
		p := newEngravedAwarePlatform()
		p.display = sh2DisplaySize
		p.engraver = e
		ctx := NewContext(p)
		ctx.sysw = composerSessionWith([]string{composerTestKeyRecord}, nil)
		done := false
		frame, quit := runUI(ctx, func() {
			// Inside synctest a panic ends the test binary with no verdict.
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("the composer panicked: %v", r)
				}
			}()
			composerFlow(ctx, &descriptorTheme)
			done = true
		})
		defer quit()

		at := func(want string) string {
			t.Helper()
			got, ok := pumpUntil(frame, want, 96)
			if !ok {
				t.Fatalf("never reached %q.\nLast frame: %q", want, got)
			}
			return got
		}
		pageThrough := func(want string) {
			t.Helper()
			at(want)
			composerPageToEnd(t, ctx, frame)
		}

		fableStartWsh(t, ctx, frame)
		fableAddKeyedPath(t, ctx, frame, 0, 2, 2)
		fableDone(t, ctx, frame, 1)
		at("Sorted keys, or your order?")
		click(&ctx.Router, Button3)
		pageThrough("Wallet tie: needs every key")
		at("Slot @0")
		click(&ctx.Router, Button3) // the key of the payload
		at("Slot @1")
		click(&ctx.Router, Button3) // Type a seed
		fableTypeSeed(t, ctx, frame)
		at(ppQuestion)
		click(&ctx.Router, Down, Button3)
		at("ABCspaceshow")
		runes(&ctx.Router, "TREZOR")
		frame()
		click(&ctx.Router, Button3)
		at("Slot @1")
		click(&ctx.Router, Button3) // the seed
		pageThrough("Key mapping")
		pageThrough("Wallet tie: ")
		pageThrough("Script:")
		at("Nothing outside this device")
		fableHold(ctx, frame)
		at("Which form?")
		click(&ctx.Router, form...)
		got := at("What to engrave?")
		if !uiContains(got, "Full (seed + keys, NOT passphrase)") {
			t.Errorf("the engrave choice does not name the passphrase.\nFrame: %q", got)
		}
		click(&ctx.Router, mode...)
		pageThrough("Plates To Cut")

		plates := 0
		for i := 0; ; i++ {
			c, ok := frame()
			if !ok || i > 2000 {
				t.Fatalf("no restore document after %d plates.\nLast frame: %q", plates, c)
			}
			if uiContains(c, "Restore Doc") {
				break
			}
			switch {
			case uiContains(c, "Choose engraving"):
				click(&ctx.Router, Button3)
				frame()
				composerEngraveOnePlate(t, ctx, frame, e)
				plates++
				if plates > 12 {
					t.Fatal("the engrave loop did not end")
				}
			case uiContains(c, "hand-engrave"):
				click(&ctx.Router, Button3)
			}
		}
		if plates == 0 {
			t.Fatal("no plate was cut")
		}

		var pages []string
		for range 24 {
			c, ok := frame()
			if !ok {
				break
			}
			if len(pages) > 0 && c == pages[0] {
				break
			}
			pages = append(pages, c)
			click(&ctx.Router, Button2)
		}
		doc := strings.Join(pages, "\n")
		// Each one behind the one before it.
		rest := strings.ToLower(doc)
		for _, want := range []string{
			first,
			"A BIP-39 passphrase WAS used.",
			"Without it, the keys that were made with it cannot be made again from the seed words.",
			"The passphrase belongs to your seed for @1 (master fingerprint b4e3f5ed).",
			"The other keys of this wallet were not made from a seed in this run. This device " +
				"cannot tell whether one of them needs a BIP-39 passphrase.",
		} {
			needle := strings.ReplaceAll(strings.ToLower(want), " ", "")
			i := strings.Index(rest, needle)
			if i < 0 {
				t.Errorf("the restore document does not say %q here.\nPages: %q", want, pages)
				continue
			}
			rest = rest[i+len(needle):]
		}

		click(&ctx.Router, Button3)
		for i := 0; i < 64 && !done; i++ {
			frame()
		}
		if !done {
			t.Error("the composer did not end")
		}
	})
}
