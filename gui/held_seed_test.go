package gui

import (
	"slices"
	"testing"
	"testing/synctest"

	"seedhammer.com/bip39"
)

// Back into a seed step that holds a seed asks whether to keep it or to enter
// another one.

func heldTestSeed(words, i int) bip39.Mnemonic {
	return bip39.New(ms1TestEntropy(words/3*4, i))
}

func heldLead(words int) string {
	if words == 24 {
		return "A seed of 24 words is entered."
	}
	return "A seed of 12 words is entered."
}

func heldWait(t *testing.T, frame func() (string, bool), want string) string {
	t.Helper()
	c, ok := pumpUntil(frame, want, 240)
	if !ok {
		t.Fatalf("did not reach %q; got %q", want, c)
	}
	return c
}

// heldType picks the word count on the count picker and types m.
func heldType(ctx *Context, frame func() (string, bool), m bip39.Mnemonic) {
	down := 0
	if len(m) == 24 {
		down = 1
	}
	chooseEntry(frame, &ctx.Router, down)
	driveWords(&ctx.Router, m.String())
}

// heldBip85 is BIP-85 with first typed and Back pressed at the passphrase
// question. master receives the master of the derived child.
func heldBip85(t *testing.T, first bip39.Mnemonic) (ctx *Context, frame func() (string, bool), master *bip39.Mnemonic, quit func()) {
	t.Helper()
	master = new(bip39.Mnemonic)
	bip85SeedHook = func(m, _ bip39.Mnemonic) { *master = slices.Clone(m) }
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx = NewContext(p)
	frame, stop := runUI(ctx, func() { bip85DeriveFlow(ctx, &descriptorTheme) })
	quit = func() {
		stop()
		bip85SeedHook = nil
	}
	frame()
	heldType(ctx, frame, first)
	heldWait(t, frame, ppQuestion)
	click(&ctx.Router, Button1)
	return ctx, frame, master, quit
}

// heldDeriveChild goes from the passphrase question to a child.
func heldDeriveChild(t *testing.T, ctx *Context, frame func() (string, bool), master *bip39.Mnemonic) {
	t.Helper()
	click(&ctx.Router, Button3) // Skip
	heldWait(t, frame, "Child word count")
	chooseEntry(frame, &ctx.Router, 0) // 12 WORDS
	runes(&ctx.Router, "0")            // child index
	frame()
	click(&ctx.Router, Button3)
	for i := 0; i < 64 && *master == nil; i++ {
		frame()
	}
	if *master == nil {
		t.Fatal("no child was derived")
	}
}

// T7
func TestHeldSeedKeep(t *testing.T) {
	for _, words := range []int{12, 24} {
		synctest.Test(t, func(t *testing.T) {
			first := heldTestSeed(words, 31)
			ctx, frame, master, quit := heldBip85(t, first)
			defer quit()
			c := heldWait(t, frame, heldLead(words))
			for _, row := range []string{"KEEP THIS SEED", "ENTER ANOTHER"} {
				if !uiContains(c, row) {
					t.Errorf("the question has no row %q: %q", row, c)
				}
			}
			click(&ctx.Router, Button3) // KEEP THIS SEED
			heldWait(t, frame, ppQuestion)
			heldDeriveChild(t, ctx, frame, master)
			if !slices.Equal(*master, first) {
				t.Errorf("%d words: the master is not the first seed", words)
			}
		})
	}
}

// T8
func TestHeldSeedEnterAnother(t *testing.T) {
	for _, tc := range []struct{ held, entered int }{{24, 12}, {12, 24}} {
		first, second := heldTestSeed(tc.held, 32), heldTestSeed(tc.entered, 33)

		// In a flow: the master is the new seed.
		synctest.Test(t, func(t *testing.T) {
			ctx, frame, master, quit := heldBip85(t, first)
			defer quit()
			heldWait(t, frame, heldLead(tc.held))
			chooseEntry(frame, &ctx.Router, 1) // ENTER ANOTHER
			heldWait(t, frame, "Choose number of words")
			heldType(ctx, frame, second)
			heldWait(t, frame, ppQuestion)
			heldDeriveChild(t, ctx, frame, master)
			if !slices.Equal(*master, second) {
				t.Errorf("held %d, entered %d: the master is not the new seed", tc.held, tc.entered)
			}
		})

		// Directly: the held slice is wiped.
		synctest.Test(t, func(t *testing.T) {
			held := slices.Clone(first)
			p := newPlatform()
			p.display = sh2DisplaySize
			ctx := NewContext(p)
			var got bip39.Mnemonic
			ok, done := false, false
			frame, quit := runUI(ctx, func() {
				got, ok = heldSeedFlow(ctx, &descriptorTheme, held, seedEntryFlow)
				done = true
			})
			defer quit()
			heldWait(t, frame, heldLead(tc.held))
			chooseEntry(frame, &ctx.Router, 1) // ENTER ANOTHER
			heldWait(t, frame, "Choose number of words")
			heldType(ctx, frame, second)
			for i := 0; i < 64 && !done; i++ {
				frame()
			}
			if !done || !ok || !slices.Equal(got, second) {
				t.Fatalf("held %d, entered %d: done %v, ok %v, or not the new seed", tc.held, tc.entered, done, ok)
			}
			if !slices.Equal(held, make(bip39.Mnemonic, tc.held)) {
				t.Errorf("held %d, entered %d: the held seed is not wiped", tc.held, tc.entered)
			}
		})
	}
}

// T9
func TestHeldSeedBackOutOfEntry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first, other := heldTestSeed(12, 34), heldTestSeed(12, 35)
		ctx, frame, master, quit := heldBip85(t, first)
		defer quit()
		heldWait(t, frame, heldLead(12))
		chooseEntry(frame, &ctx.Router, 1) // ENTER ANOTHER
		heldWait(t, frame, "Choose number of words")
		click(&ctx.Router, Button3) // 12 WORDS
		frame()
		driveWords(&ctx.Router, bip39.Mnemonic(other[:1]).String())
		heldWait(t, frame, "Word 2 of 12")
		click(&ctx.Router, Button1) // to the count
		heldWait(t, frame, "Choose number of words")
		click(&ctx.Router, Button1)
		heldWait(t, frame, heldLead(12))
		click(&ctx.Router, Button3) // the first row
		heldWait(t, frame, ppQuestion)
		heldDeriveChild(t, ctx, frame, master)
		if !slices.Equal(*master, first) {
			t.Error("the master is not the first seed")
		}
	})
}

// T10
func TestHeldSeedBackLeaves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var seen []bip39.Mnemonic
		singleSigSeedHook = func(m bip39.Mnemonic) { seen = append(seen, m) }
		defer func() { singleSigSeedHook = nil }()

		ctx := NewContext(newPlatform())
		done := false
		frame, quit := runUI(ctx, func() {
			engraveSingleSigFlow(ctx, &descriptorTheme)
			done = true
		})
		defer quit()
		frame()
		heldType(ctx, frame, heldTestSeed(12, 36))
		heldWait(t, frame, "Wallet Type")
		click(&ctx.Router, Button1)
		heldWait(t, frame, heldLead(12))
		click(&ctx.Router, Button3) // KEEP THIS SEED
		heldWait(t, frame, "Wallet Type")
		click(&ctx.Router, Button1)
		heldWait(t, frame, heldLead(12))
		click(&ctx.Router, Button1)
		for i := 0; i < 64 && !done; i++ {
			frame()
		}
		if !done {
			t.Fatal("Back at the question did not leave the flow")
		}
		if len(seen) == 0 {
			t.Fatal("the seed hook saw no seed")
		}
		for _, m := range seen {
			if !slices.Equal(m, make(bip39.Mnemonic, len(m))) {
				t.Error("a seed is not wiped after the flow")
			}
		}
	})
}

// T11
func TestHeldSeedFromPayload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		ctx.sysw = composerSessionWith(nil, []string{composerTestMnemonicRecord})
		frame, quit := runUI(ctx, func() { engraveSingleSigFlow(ctx, &descriptorTheme) })
		defer quit()
		heldWait(t, frame, "Where from?")
		click(&ctx.Router, Button3) // FROM PAYLOAD
		heldWait(t, frame, "systemwide payload")
		click(&ctx.Router, Button3)
		heldWait(t, frame, "Wallet Type")
		click(&ctx.Router, Button1)
		heldWait(t, frame, "words is entered.")
		chooseEntry(frame, &ctx.Router, 1) // ENTER ANOTHER
		heldWait(t, frame, "Where from?")
	})
}

// T12
func TestHeldSeedVerifyTypesOnly(t *testing.T) {
	skipUnderRefugium(t, refugiumSkipVerify)
	md1, plates, _ := s5TraceBEngraved(t, false)
	records := append([]string(nil), md1...)
	for _, pl := range plates {
		records = append(records, pl...)
	}
	ctx, frame, quit := s5DriveVerifyToPassphrase(t, records, []int{0, 1, 2}, md1, fixtureMasterA)
	defer quit()
	ctx.sysw = composerSessionWith(nil, []string{composerTestMnemonicRecord})

	click(&ctx.Router, Button1) // Back at the passphrase prompt
	heldWait(t, frame, heldLead(12))
	chooseEntry(frame, &ctx.Router, 1) // ENTER ANOTHER
	var c string
	for i := 0; i < 64 && !uiContains(c, "Choose number of words"); i++ {
		c, _ = frame()
		if uiContains(c, "Where from?") {
			t.Fatalf("the check offers a seed source: %q", c)
		}
	}
	if !uiContains(c, "Choose number of words") {
		t.Fatalf("did not reach the word count; got %q", c)
	}
}

// T13
func TestDeriveBip85ChildChecksTheMaster(t *testing.T) {
	// zoo and 11 times abandon.
	m := make(bip39.Mnemonic, 12)
	m[0] = bip39.NumWords - 1
	if m.Valid() {
		t.Fatal("the master of this test has a right checksum")
	}
	child, err := deriveBip85Child(m, "", 12, 0)
	if err == nil || err.Error() != "bip85: the master seed's checksum is wrong" {
		t.Errorf("error %v, want the checksum error", err)
	}
	if child != nil {
		t.Error("a child was derived from a master with a wrong checksum")
	}

	child, err = deriveBip85Child(abandonAboutMnemonic(), "", 12, 0)
	if err != nil || len(child) != 12 {
		t.Errorf("the valid test seed gave no child: %v", err)
	}
}

// T14
func TestWordEntryOfKnownLengthHasNoDone(t *testing.T) {
	for _, filled := range []int{0, 6, 12} {
		ctx := NewContext(newPlatform())
		m := emptyBIP39Mnemonic(12)
		for i := range filled {
			m[i] = bip39.Word(i)
		}
		var confirmed, ended bool
		frame, drawer, quit := runUITouch(ctx, func() {
			_, confirmed = inputWordsFlow(ctx, &descriptorTheme, m, 0, "", wordEntryOpts{checksumGate: true})
			ended = true
		})
		defer quit()
		frame()
		if hasNavSlot(ctx, drawer(), Button2) {
			t.Errorf("%d of 12 words filled: the word entry of 12 words draws a done button", filled)
		}
		click(&ctx.Router, Button2)
		for i := 0; i < 8 && !ended; i++ {
			frame()
		}
		click(&ctx.Router, Button1)
		for i := 0; i < 64 && !ended; i++ {
			frame()
		}
		if !ended || confirmed {
			t.Errorf("%d of 12 words filled: ended %v, confirmed %v; want Back to end the entry unconfirmed", filled, ended, confirmed)
		}
	}
}

// T15
func TestUnfinishedSeedIsWiped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := heldTestSeed(12, 37)
		var seen, words bip39.Mnemonic
		unfinishedSeedHook = func(left bip39.Mnemonic) { seen, words = left, slices.Clone(left) }
		defer func() { unfinishedSeedHook = nil }()

		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		frame, quit := runUI(ctx, func() { seedEntryFlowTypedOnly(ctx, &descriptorTheme) })
		defer quit()
		heldWait(t, frame, "Choose number of words")
		click(&ctx.Router, Button3) // 12 WORDS
		frame()
		driveWords(&ctx.Router, bip39.Mnemonic(m[:11]).String())
		heldWait(t, frame, "Word 12 of 12")
		click(&ctx.Router, Button1) // to the count
		heldWait(t, frame, "Choose number of words")

		if len(words) != 12 || !slices.Equal(words[:11], m[:11]) {
			t.Fatalf("the seam did not see the 11 typed words: %d words", len(words))
		}
		if !slices.Equal(seen, make(bip39.Mnemonic, 12)) {
			t.Error("the typed words are not wiped at the count picker")
		}
	})
}
