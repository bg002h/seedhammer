package gui

import (
	"slices"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bundle"
	"seedhammer.com/md"
)

// The finds F1 and F2 of the promise hunt of 2026-12-24: a verify is "Verify OK"
// only over the plates of this run, and only when no letter had to be corrected.

func fixHuntBundle(t *testing.T, passphrase string) bundle.Bundle {
	t.Helper()
	b, _, _, _, err := deriveSingleSigBundle(abandonAboutMnemonic(), passphrase, &chaincfg.MainNetParams, singleSigPath(84), md.ScriptWpkh)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fixHuntMiscut changes n letters of an ms1.
func fixHuntMiscut(ms1 string, n int) string {
	b := []byte(strings.ToLower(ms1))
	for _, p := range []int{12, 20, 27, 33}[:n] {
		if b[p] == 'q' {
			b[p] = 'p'
		} else {
			b[p] = 'q'
		}
	}
	return string(b)
}

type fixHuntSingleSig struct {
	wantRefusal       string
	engraved, present bundle.Bundle
	withPassphrase    bool // what the caller says of the engrave
	template          bool
	ms1               string // typed in full mode; "" is watch-only
	fix               bool   // the typed ms1 needs a correction, and it is accepted
	retype            string // after the correction: go back 36 letters and type these
}

// run answers the verify with the words, no passphrase and the present cards,
// and returns its last screen.
func (v fixHuntSingleSig) run(t *testing.T) (screen string, rec verifyRecord, again bool) {
	t.Helper()
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	ctx.syswBundleSeeds = append(append([]string(nil), v.present.MK1...), v.present.MD1...)
	frame, quit := runUI(ctx, func() {
		again = singleSigVerifyFlow(ctx, &descriptorTheme, v.ms1 != "", v.template, v.withPassphrase, v.engraved, &rec)
	})
	defer quit()
	until := func(want string) {
		t.Helper()
		if c, ok := pumpUntil(frame, want, 240); !ok {
			t.Fatalf("no %q; got %q", want, c)
		}
	}
	until("Choose number of words")
	click(&ctx.Router, Button3)
	frame()
	driveWords(&ctx.Router, abandonAboutPhrase())
	until("Wallet Type")
	click(&ctx.Router, Button3)
	until(ppQuestion)
	click(&ctx.Router, Button3) // Skip
	frame()
	until("mk1 keys:")
	click(&ctx.Router, Button3) // Done adding cards
	frame()
	if v.ms1 != "" {
		until("Type ms1")
		runes(&ctx.Router, v.ms1)
		click(&ctx.Router, Button3)
		if v.fix {
			until("Apply this correction?")
			click(&ctx.Router, Button3)
			frame()
			frame()
			if v.retype != "" {
				runes(&ctx.Router, strings.Repeat("⌫", len(v.retype))+v.retype)
				frame()
			}
			click(&ctx.Router, Button3)
		}
		frame()
	}
	for range 96 {
		c, ok := frame()
		if !ok {
			break
		}
		if v.wantRefusal != "" && uiContains(c, v.wantRefusal) {
			return c, rec, again
		}
		if uiContains(c, "Verify OK") || uiContains(c, "Verify Failed") || uiContains(c, verifyMiscutTitle) {
			screen = c
			click(&ctx.Router, Button3)
		}
	}
	return screen, rec, again
}

// F1: the plates of an older set of the same words do not pass as this run's.
func TestFixHuntShSingleSigVerifyIsOfThisRun(t *testing.T) {
	skipUnderRefugium(t, refugiumSkipVerify)
	bare, withPP := fixHuntBundle(t, ""), fixHuntBundle(t, "TREZOR")
	bareTemplate, err := templateizeBundle(bare)
	if err != nil {
		t.Fatal(err)
	}
	ppTemplate, err := templateizeBundle(withPP)
	if err != nil {
		t.Fatal(err)
	}
	const foreign, skipped = "NOT the plates this run engraved", "You chose Skip at \"Add a BIP-39 passphrase?\""
	for _, tc := range []struct {
		name string
		v    fixHuntSingleSig
		want []string
	}{
		{"the older set without the passphrase", fixHuntSingleSig{engraved: withPP, present: bare, withPassphrase: true}, []string{foreign, skipped}},
		{"the same as templates, where the md1 is one", fixHuntSingleSig{engraved: ppTemplate, present: bareTemplate, withPassphrase: true, template: true}, []string{foreign, skipped}},
		{"this run's plates, the passphrase skipped", fixHuntSingleSig{engraved: withPP, present: withPP, withPassphrase: true}, []string{"does NOT match the seed", skipped}},
		{"another set, no passphrase in this run", fixHuntSingleSig{engraved: withPP, present: bare}, []string{foreign}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			screen, rec, again := tc.v.run(t)
			for _, want := range append(tc.want, "Verify Failed") {
				if !uiContains(screen, want) {
					t.Errorf("no %q on %q", want, screen)
				}
			}
			if rec.pass != nil || !rec.adverse || !again {
				t.Errorf("pass %v, adverse %v, again %v", rec.pass, rec.adverse, again)
			}
		})
	}
	t.Run("this run's plates", func(t *testing.T) {
		screen, rec, _ := fixHuntSingleSig{engraved: bare, present: bare}.run(t)
		if !uiContains(screen, "Verify OK") || !uiContains(screen, "This set has no seed plate") || rec.pass == nil || rec.adverse {
			t.Errorf("%q, %+v", screen, rec)
		}
	})
}

// F2: an ms1 that needed a correction is not OK.
func TestFixHuntShSingleSigVerifyNamesAMiscutMs1(t *testing.T) {
	skipUnderRefugium(t, refugiumSkipVerify)
	b := fixHuntBundle(t, "")
	good := strings.ToLower(b.MS1)
	for _, tc := range []struct {
		n    int
		want string
	}{{1, "The plate 'ms1 secret share' has 1 wrong letter."}, {4, "The plate 'ms1 secret share' has 4 wrong letters."}} {
		screen, rec, again := fixHuntSingleSig{engraved: b, present: b, ms1: fixHuntMiscut(b.MS1, tc.n), fix: true}.run(t)
		for _, want := range []string{verifyMiscutTitle, tc.want, "The backup still reads", "Cut it again"} {
			if !uiContains(screen, want) {
				t.Errorf("%d letters: no %q on %q", tc.n, want, screen)
			}
		}
		if rec.pass != nil || !rec.adverse || !again {
			t.Errorf("%d letters: pass %v, adverse %v, again %v", tc.n, rec.pass, rec.adverse, again)
		}
	}
	// Corrected, then typed again as it is on a good plate.
	screen, rec, _ := fixHuntSingleSig{engraved: b, present: b, ms1: fixHuntMiscut(b.MS1, 4), fix: true, retype: good[12:]}.run(t)
	if !uiContains(screen, "Verify OK") || rec.pass == nil {
		t.Errorf("typed again: %q, pass %v", screen, rec.pass)
	}
}

func TestFixHuntShMultisigVerifyNamesAMiscutMs1(t *testing.T) {
	skipUnderRefugium(t, refugiumSkipVerify)
	t.Run("every plate checked", func(t *testing.T) { fixHuntMultisigMiscut(t, false) })
	t.Run("stopped early", func(t *testing.T) { fixHuntMultisigMiscut(t, true) })
}

func fixHuntMultisigMiscut(t *testing.T, stopEarly bool) {
	md1, plates, _ := s5TraceBEngraved(t, true)
	m := bip39FromWords(t, fixtureMasterA)
	_, keys, err := md.ExpandWalletPolicyChunks(md1)
	if err != nil {
		t.Fatal(err)
	}
	idx, origin, ok := findUserSlot(m, "", &chaincfg.MainNetParams, keys)
	if !ok {
		t.Fatal("no slot")
	}
	b, err := deriveMultisigLeg(m, "", &chaincfg.MainNetParams, origin, md1, tiesOf(t, md1), true)
	if err != nil {
		t.Fatal(err)
	}
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	rec := verifyRecord{ties: cutTies(md1)}
	var res multisigVerifyResult
	expected, checked, want := []int{idx}, []int{idx}, verifyFailed
	present := plates[s5PlateFor(t, plates, verifyLeg{Slot: idx, B: b})]
	if stopEarly {
		// This seed fills slots 0 and 1; slot 2 is another seed's.
		expected, checked, want = []int{0, 1, 2}, []int{0, 1}, verifyIncomplete
		present = slices.Concat(plates...)
	}
	ctx.syswBundleSeeds = slices.Concat(md1, present)
	frame, quit := runUI(ctx, func() {
		res = multisigVerifyFlow(ctx, &descriptorTheme, true, expected, md1, &rec)
	})
	defer quit()
	until := func(want string) string {
		t.Helper()
		c, ok := pumpUntil(frame, want, 240)
		if !ok {
			t.Fatalf("no %q; got %q", want, c)
		}
		return c
	}
	until("mk1 keys:")
	click(&ctx.Router, Button3)
	frame()
	until("Choose number of words")
	click(&ctx.Router, Button3)
	frame()
	driveWords(&ctx.Router, fixtureMasterA)
	until("passphrase")
	click(&ctx.Router, Button3) // Skip
	frame()
	until("Type ms1")
	runes(&ctx.Router, fixHuntMiscut(b.MS1, 2))
	click(&ctx.Router, Button3)
	until("Apply this correction?")
	click(&ctx.Router, Button3)
	frame()
	frame()
	click(&ctx.Router, Button3)
	if stopEarly {
		until("Next seed?")
		click(&ctx.Router, Down, Button3) // STOP HERE
	}
	screen := until(verifyMiscutTitle)
	if want := "The plate 'ms1 secret share' of slot " + formatSlotList(checked) + " has 2 wrong letters."; !uiContains(screen, want) {
		t.Errorf("no %q on %q", want, screen)
	}
	click(&ctx.Router, Button3)
	if stopEarly {
		until("Verify Incomplete")
		click(&ctx.Router, Button3)
	}
	for range 32 {
		if _, ok := frame(); !ok {
			break
		}
	}
	if res != want || rec.pass != nil || !rec.adverse {
		t.Errorf("result %v, pass %v, adverse %v", res, rec.pass, rec.adverse)
	}
}

func TestSingleSigVerifyUnreadVersion(t *testing.T) {
	skipUnderRefugium(t, refugiumSkipVerify)
	b := fixHuntBundle(t, "")
	r := vrRow(t, "ms1", "ms1-version-1-length-33")
	screen, rec, _ := fixHuntSingleSig{
		engraved: b, present: b, ms1: r.Strings[0], wantRefusal: r.Sentence,
	}.run(t)
	if !uiContains(screen, r.Sentence) || rec.pass != nil {
		t.Fatal("missing version refusal or a false verification")
	}
}
