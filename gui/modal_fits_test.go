package gui

import (
	"strings"
	"testing"
	"testing/synctest"

	"seedhammer.com/gui/assets"
	"seedhammer.com/gui/op"
	"seedhammer.com/gui/widget"
	"seedhammer.com/hashlock"
	"seedhammer.com/md"
)

// ─── F-185: the CLASS check, not another per-screen trim ─────────────────────
//
// A modal's body SCROLLS (Warning.Layout binds Up/Down) and nothing on the frame
// says so. The SH2 has no directional buttons, so a body that runs past the
// viewport is text the operator cannot reach and is not told exists. S4 found
// this on the one screen whose whole purpose is to tell an operator what to do
// about a seed<->key mismatch: the host route -- the single safe action the
// screen offered -- sat below the fold, and the rendered first frame ended
//
//	"...rewrite the payload on the host with `"
//
// WHY NO GO TEST CAUGHT IT, and this is the transferable half. Every content
// assertion in this package checks the string that was SUBMITTED, never the
// pixels that were DRAWN: ExtractText walks the op tree, so a body the panel
// renders as nothing still "appears" to uiContains. This is F-179's seam by a
// different route -- there a missing glyph blanked a line, here the viewport ate
// one -- and a string assertion cannot see either.
//
// So the check compares the DRAWN FRAME against the SOURCE STRING. It is not a
// character budget: capacity depends on how the words WRAP, not on how many
// there are. Measured 2026-08-16 on sh2DisplaySize with 5-to-7-letter filler,
// both modal shapes drew 588 normalized characters in full; F-185's real refusal
// was cut at ~500. A constant calibrated on either number would be wrong for the
// other, which is why this measures each body instead of budgeting all of them.
//
// AND IT CARRIES A MARGIN, which is the half F-185 explicitly says its own fix
// lacked: "the new test pins 'it draws today', not a margin. A +65-character
// mutation still fits on the first frame, so a future edit can re-break it
// without turning the test red." So every screen is asserted to fit with
// modalBodyMargin characters of headroom to spare, and the measured headroom is
// logged so the number is a fact rather than a hope.

// modalBodyMargin is the growth a screen must tolerate before this check has any
// right to call it safe.
//
// 80 CHARACTERS, AND THE NUMBER IS F-185's OWN. That entry measured a +65
// character mutation still fitting on the first frame of the screen it had just
// pinned, and named that as the defect in its fix. A margin at or below 65 would
// reproduce the criticism verbatim; 80 clears it with the smallest round number
// that does.
const modalBodyMargin = 80

// normalizeDrawn strips case and every kind of whitespace.
//
// ExtractText concatenates glyph runs with no separators at all -- a drawn frame
// reads "Thisdevice-authoredmultisigpolicyisNOT..." -- so the source string has
// to be reduced the same way before the two can be compared. uiContains already
// does exactly this to its needle, for exactly this reason; this is that rule
// applied to both sides.
func normalizeDrawn(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		switch r {
		case ' ', '\n', '\t', '\r', '\v', '\f':
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// bodyDrawnFully reports whether the drawn frame carries the WHOLE body, and
// when it does not, how far in it got.
//
// The cut point is found by prefix search rather than reported as a bare
// boolean, because "the body did not fit" and "the body was cut after the third
// sentence" cost the same to compute and only one of them tells the next author
// what to trim. A body that is cut mid-word is reported at the last whole
// character that drew, which is where the operator's screen actually ends.
func bodyDrawnFully(drawn, body string) (ok bool, drewChars, wantChars int) {
	d, b := normalizeDrawn(drawn), normalizeDrawn(body)
	if len(b) == 0 {
		return true, 0, 0
	}
	if strings.Contains(d, b) {
		return true, len(b), len(b)
	}
	// Longest prefix of the body that IS on the frame. Binary search: prefix
	// containment is monotone -- if a prefix of length n is absent, so is every
	// longer one -- so this is exact rather than a probe.
	lo, hi := 0, len(b)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if strings.Contains(d, b[:mid]) {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return false, lo, len(b)
}

// modalRenderer draws a modal's FIRST frame with the given body and returns that
// frame's extracted text. First frame deliberately: pumpUntil would advance past
// it, and a later frame proves only that the text exists somewhere in a screen
// nobody can scroll.
type modalRenderer func(t *testing.T, body string) string

// errorScreenBody renders showError -- the shape behind every refusal, every
// notice and every reminder in this flow.
func errorScreenBody(t *testing.T, body string) string {
	t.Helper()
	return firstModalFrame(t, func(ctx *Context) {
		showError(ctx, &descriptorTheme, "Modal Fit", body)
	})
}

// confirmWarningBody renders ConfirmWarningScreen -- the hold-to-confirm shape,
// which is what the mandatory EXPERIMENTAL warning is.
func confirmWarningBody(t *testing.T, body string) string {
	t.Helper()
	return firstModalFrame(t, func(ctx *Context) {
		w := &ConfirmWarningScreen{Title: "Modal Fit", Body: body, Icon: assets.IconHammer}
		for !ctx.Done {
			dims := ctx.Platform.DisplaySize()
			d, res := w.Layout(ctx, &descriptorTheme, dims)
			if res == ConfirmNo || res == ConfirmYes {
				return
			}
			ctx.Frame(op.Layer(d, op.Color(&ctx.B, descriptorTheme.Background)))
		}
	})
}

// firstModalFrame runs a modal until it draws once and returns that frame's
// text. It also holds the frame to the raster floor, because a comparison
// against a BLANK frame would fail every body for the wrong reason and a
// comparison against an empty one would pass none at all.
func firstModalFrame(t *testing.T, ui func(*Context)) string {
	t.Helper()
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	frame, _, ink, quit := runUITouchRaster(ctx, func() { ui(ctx) })
	defer quit()
	first, ok := frame()
	if !ok {
		t.Fatal("the modal never rendered a frame")
	}
	if ink() < buildWalkRasterFloor {
		t.Fatalf("the modal drew only %d ink pixels (floor %d) -- this frame is near "+
			"blank, so comparing text against it would report a truncation that is "+
			"really a blanking", ink(), buildWalkRasterFloor)
	}
	return first
}

// modalFiller is padding that grows a body the way prose grows it: whole words
// of ordinary length, separated by spaces, so the wrap behaves like real text
// rather than like one unbreakable token.
func modalFiller(n int) string {
	const words = "and the operator must read every word of this before any steel is cut so "
	var b strings.Builder
	for len(normalizeDrawn(b.String())) < n {
		b.WriteString(words)
	}
	s := b.String()
	// Trim to exactly n normalized characters, on a rune boundary.
	for len(normalizeDrawn(s)) > n {
		s = s[:len(s)-1]
	}
	return s
}

// modalHeadroom measures how many more characters of ordinary prose this body
// could carry and still be drawn IN FULL on the first frame.
//
// Binary search over the padding length. Growth is monotone in the same
// direction as fit -- a body that is cut does not un-cut when more is appended
// -- so the search is exact.
func modalHeadroom(t *testing.T, r modalRenderer, body string) int {
	t.Helper()
	const ceiling = 1200
	lo, hi := 0, ceiling
	for lo < hi {
		mid := (lo + hi + 1) / 2
		padded := body + " " + modalFiller(mid)
		ok, _, _ := bodyDrawnFully(r(t, padded), padded)
		if ok {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

// assertModalBodyFits is the class check: this body is DRAWN IN FULL on its own
// first frame, and it has modalBodyMargin characters of room left.
func assertModalBodyFits(t *testing.T, what string, r modalRenderer, body string) {
	t.Helper()
	drawn := r(t, body)
	ok, drew, want := bodyDrawnFully(drawn, body)
	if !ok {
		t.Errorf("%s: the screen draws %d of the body's %d characters on its FIRST "+
			"FRAME. Since S6b P5 the missing %d are reachable -- Warning now draws "+
			"touchable scroll arrows, and both renderers here embed it "+
			"(TestErrorScreenModalCarriesTheScrollArrows) -- so this is no longer "+
			"text lost in silence. It is still a defect: a funds-critical modal must "+
			"not require the operator to scroll to reach a warning they may act "+
			"without.\ncut after: ...%s\nlost:      %s",
			what, drew, want, want-drew,
			tailOf(normalizeDrawn(body)[:drew], 48),
			headOf(normalizeDrawn(body)[drew:], 96))
		return
	}
	head := modalHeadroom(t, r, body)
	t.Logf("%s: %d chars drawn in full, headroom %d chars (margin %d)",
		what, want, head, modalBodyMargin)
	if head < modalBodyMargin {
		t.Errorf("%s fits today with only %d characters to spare, under the %d-character "+
			"margin. F-185's own fix failed exactly here: a +65-character edit still fit, "+
			"so the screen could be re-broken without turning a test red. Shorten this "+
			"body rather than lowering the margin.", what, head, modalBodyMargin)
	}
}

func tailOf(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

func headOf(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// TestModalFitCheckCatchesATruncatedBody is the MUTATION PROOF for the check
// above, and it is the reason this file is a class check rather than a fourth
// per-screen trim.
//
// A guard that has only ever been run against bodies that fit has never been
// shown to be able to fail. So: take a real production body, confirm it passes,
// then grow it past its own measured headroom and confirm the primitive reports
// the truncation AND says where. Both directions are asserted, because a check
// that fails everything is as useless as one that passes everything.
func TestModalFitCheckCatchesATruncatedBody(t *testing.T) {
	body := multisigBuildExperimentalWarningBody(false)

	// Direction 1: the real body is drawn in full.
	ok, drew, want := bodyDrawnFully(confirmWarningBody(t, body), body)
	if !ok {
		t.Fatalf("INCONCLUSIVE: the unmutated warning is already cut (%d of %d drawn), "+
			"so this test cannot show the check DETECTING a mutation", drew, want)
	}
	head := modalHeadroom(t, confirmWarningBody, body)
	t.Logf("unmutated: %d chars drawn in full, headroom %d chars", want, head)

	// Direction 2: grown past its headroom, the check reports the cut and names
	// the point. The overshoot is deliberate rather than +1 -- the headroom search
	// lands on a wrap boundary, and this test is about the check's ability to see
	// a truncation, not about its resolution at the boundary.
	mutated := body + " " + modalFiller(head+120)
	ok, drew, want = bodyDrawnFully(confirmWarningBody(t, mutated), mutated)
	if ok {
		t.Fatalf("the check did NOT go red on a body %d characters past its measured "+
			"headroom of %d: it is not able to see the defect it exists for",
			head+120, head)
	}
	t.Logf("mutated (+%d chars past headroom): the check went RED, reporting %d of %d "+
		"characters drawn, cut after ...%q",
		120, drew, want, tailOf(normalizeDrawn(mutated)[:drew], 40))

	// And the cut point is INSIDE the body's growth, not at zero: a check that
	// reports "0 of N drawn" for every long body has found the frame, not the fold.
	if drew < len(normalizeDrawn(body)) {
		t.Errorf("the check reported the cut at %d characters, before the end of the "+
			"unmutated body (%d) which is known to fit. That is a blank-frame report "+
			"wearing a truncation's clothes.", drew, len(normalizeDrawn(body)))
	}
}

// TestModalsThisBlockTouchesAreDrawnInFull applies the class check to the
// remaining modals S5's screens-and-prose block edited or introduced.
//
// The per-screen tests next to each string check what it SAYS; this checks that
// the operator can read all of it. Two different questions, and F-185 exists
// because the second had no owner: every content assertion in this package reads
// the string submitted, so a body cut by the viewport passes them all.
//
// SCOPED TO WHAT THIS BLOCK TOUCHED, deliberately. F-185's second open item is
// that "every other long modal in the firmware carries the same unmeasured
// exposure", and that is still true -- the check now exists and is a one-line
// call, but pointing it at every modal in the package is a sweep this block does
// not own and would fold into an unrelated diff.
func TestModalsThisBlockTouchesAreDrawnInFull(t *testing.T) {
	for _, tc := range []struct {
		what string
		body string
	}{
		{
			"the end-of-engrave ms1 reminder (F-182's screen)",
			bundleMs1ReminderText(),
		},
		// F-531's inspect refusal, both duplicate kinds AND both key forms.
		// This block did not author it; review M-4 did -- the modal concatenates
		// two sentences, and the only other test that reads this screen asserts
		// a 40-character prefix of the FIRST one, so an edit pushing the refusal
		// past the fold passes everything else. Measured at 159 and 145 drawn
		// characters with 80px of margin, which is comfortable and is exactly
		// the kind of number that stops being true after one copy edit.
		{
			"F-531's inspect refusal, fewer-keys, keyed",
			composerCopyDuplicateKeys(0, md.DuplicateFewerKeys) + " " +
				composerCopyNoAddressesDuplicateKeys(),
		},
		{
			"F-531's inspect refusal, refused-by-core, keyed",
			composerCopyDuplicateKeys(0, md.DuplicateRefusedByCore) + " " +
				composerCopyNoAddressesDuplicateKeys(),
		},
		{
			"F-531's inspect refusal, fewer-keys, keyless (warning alone)",
			composerCopyDuplicateKeys(0, md.DuplicateFewerKeys),
		},
		// F-533's third kind, both forms. This list enumerates kinds by hand
		// too, so a new one ships unmeasured unless it is added here.
		{
			"F-533's inspect refusal, taproot internal key, keyed",
			composerCopyDuplicateKeys(0, md.DuplicateTaprootInternalKey) + " " +
				composerCopyNoAddressesDuplicateKeys(),
		},
		{
			"F-533's inspect refusal, taproot internal key, keyless (warning alone)",
			composerCopyDuplicateKeys(0, md.DuplicateTaprootInternalKey),
		},
		{
			"the build's unshowable-keys refusal",
			"Couldn't show the keys this policy holds, so it was not engraved. Build " +
				"again; if it happens twice, rewrite the payload on the host with `me sysw pack`.",
		},
		// F-76's rewritten "incomplete card" advice, all four arms. This block
		// authored them, so it owns their exposure: the ROUTE is the last
		// sentence of each, which is precisely the position F-185's original
		// defect cut off ("...rewrite the payload on the host with `").
		{
			"the incomplete-card refusal, reader + payload",
			bundlePendingMessage(true, true),
		},
		{
			"the incomplete-card refusal, reader only",
			bundlePendingMessage(true, false),
		},
		{
			"the incomplete-card refusal, payload only",
			bundlePendingMessage(false, true),
		},
		{
			"the incomplete-card refusal, neither",
			bundlePendingMessage(false, false),
		},
		{
			"the hashlock ms1-plate refusal (H2 §2 rule 3)",
			composerCopyHashlockRefusal(hashlock.ErrMS1Shaped),
		},
		{
			// The LONGEST variant: `hardened` is the longer method name and
			// `chars: 100` the widest count hashlock.PhraseMaxChars permits.
			"the hashlock reconciliation screen (H2 §4.5, H5 §1)",
			composerCopyHashlockReconcile("b867db87..edbc96cb", "hardened", 100, md.KindRipemd160),
		},
		{
			"HASH ON EVERY PATH, phrase-route form (H2 §4.7)",
			composerCopyHashEveryPathPhrase(),
		},
		// H6 Task 9. Every DEVICE body the Done review adds, measured ALONE as
		// it is drawn.
		{"H6 §8.4a, no preimage plate was cut", composerCopyAbortNoPreimage()},
		{"H6 §8.4b, a preimage plate was cut and the set is not complete", composerCopyAbortPreimageCut()},
		{"H6 §10.1, HASH ON EVERY PATH held form", composerCopyHashEveryPathHeld()},
		{"H6 §10.1, HASH ON EVERY PATH held-phrase form", composerCopyHashEveryPathHeldPhrase()},
		{"H6 §8.3, the stand-alone unused-preimage notice", composerCopyPreimageOnlyNotice()},
		{"H6 §5.3, the preimage-plate refusal", composerCopyPreimagePlateRefusal()},
		{"H6 §5.2, the Hashlock plates flow's own abort", composerCopyHashlockPlatesNotCut()},
		{"H6 §5.2, the empty-payload refusal", composerCopyHashlockPlatesEmpty()},
		{"H6 §5.2, no wallet from the payload's md1", composerCopyHashlockPlatesNoWallet()},
		{"H6 §5.2, no md1 holds the preimage", composerCopyHashlockPlatesNotInPolicy(md.KindRipemd160)},
		{"verify, three ms1 plates with corrected letters", verifyMiscutBody([]ms1Miscut{
			{slots: []int{0, 1, 2}, letters: 4}, {slots: []int{3, 4, 5}, letters: 4}, {slots: []int{6, 7, 8}, letters: 4}})},
		{"wallet card, any other refusal", descriptorRefusedOther},
		{"scan door, too many keys", descriptorRefusedKeyCount(21, 20)},
		{"scan door, two networks", descriptorRefusedNetworks},
		{"scan door, a fingerprint with no path", descriptorRefusedOrigin(20)},
		{"scan door, one key twice", descriptorRefusedDuplicate(19, 20)},
		{"scan door, one origin and two keys", descriptorRefusedOriginClash},
		{"md1 card, too many keys", (&md.MultisigKeyCountError{Keys: 32, Max: 20}).Error()},
		{"md1 card, script too long", (&md.ScriptSizeError{Max: 520}).Error()},
		{"H6 §8.8, the Password-program notice", composerCopyHashlockPhraseNotPassphrase()},
		{"H6 §9, the ms1-shaped warning on errorScreenBody", composerCopyHashlockLooksLikeMS1()},
	} {
		t.Run(tc.what, func(t *testing.T) {
			assertModalBodyFits(t, tc.what, errorScreenBody, tc.body)
		})
	}
}

// The H2 bodies drawn by composerConfirmScreen -> ConfirmWarningScreen, measured
// on THAT renderer and WRAPPED in composerConfirmBody exactly as production
// draws them.
//
// A separate table rather than a renderer column on the one above, because
// TestModalsThisBlockTouchesAreDrawnInFull's rows are all showError bodies and
// a third positional field would have had to be added to every pre-existing row
// to say so.
//
// r0 fidelity I-3 = journey I-2 (PARTIAL): these three rows were measured
// through errorScreenBody and unwrapped, while being named as modals -- the
// table's claim about its own subject was false. The NUMBERS do not move: the
// refute pass measured the capacity delta between the two renderers at ZERO for
// seven different bodies, because warningBodyClip (gui/gui.go:595-600) depends
// only on dims. Journey's further suggestion -- re-run §4.5's drop order and
// restore the reconciliation line if the unshortened body "now fits" -- is
// declined on that measurement; the line's real loss was §8h's guard, fixed by
// composerCopyHashlockReconcile instead.
func TestConfirmScreensThisBlockTouchesAreDrawnInFull(t *testing.T) {
	for _, tc := range []struct {
		what string
		body string
	}{
		{
			"the hashlock hardened warning (H2 §4.3)",
			composerConfirmBody(composerCopyHashlockHardenedWarning()),
		},
		{
			"the hashlock sha256 warning (H2 §4.3)",
			composerConfirmBody(composerCopyHashlockSHA256Warning()),
		},
		{
			"the hashlock confirm modal, longest variant (H2 §4.5)",
			composerConfirmBody(composerCopyHashlockConfirm("b867db87..edbc96cb", "hardened", 100,
				composerCopyHashlockRelation(-1), composerCopyHashlockOtherPath(), md.KindRipemd160)),
		},
		{
			// H6 §9: the ms1-shaped warning as BOTH programs draw it -- through
			// composerConfirmScreen, wrapped in composerConfirmBody.
			"the ms1-shaped warning (H6 §9)",
			composerConfirmBody(composerCopyHashlockLooksLikeMS1()),
		},
		{
			// H6 §8.5: the QR warning, drawn through composerConfirmBody exactly
			// as composerPreimagePlatePick draws it.
			"the preimage QR warning (H6 §8.5)",
			composerConfirmBody(composerCopyPreimageQRWarning()),
		},
		{
			// H6 §5.1: the payload PREIMAGE record's confirm, longest variant
			// -- both relation lines present, which is the widest this body
			// gets.
			"the payload preimage-record confirm, longest variant (H6 §5.1)",
			composerConfirmBody(composerCopyHashlockPreimageConfirm("b867db87..edbc96cb",
				composerCopyHashlockRelation(-1), composerCopyHashlockOtherPath(), md.KindRipemd160)),
		},
	} {
		t.Run(tc.what, func(t *testing.T) {
			assertModalBodyFits(t, tc.what, confirmWarningBody, tc.body)
		})
	}
}

// ─── The template consent: a paged screen, so "fits" is per page ─────────────

// The consent text shown before a "Template-only md1" is engraved.
const (
	consentPlateAlone  = "This plate alone cannot restore the wallet."
	consentKeepCards   = "Keep every key card with it."
	consentKeepSeed    = "For mnemonic restore keep the seed."
	consentNoteAddress = "Note the first two receive addresses from your wallet app, to check a restore."
	consentMayNotRead  = "This machine may not be able to read the set back."
	// The fifth as templateConsentLines passes it, with its line break.
	consentMayNotReadDrawn = "This machine may not be able to\nread the set back."
)

// reviewPages returns the drawn text of every page of the review screen that is
// showing, starting from the page in first.
func reviewPages(t *testing.T, ctx *Context, frame func() (string, bool), first string) []string {
	t.Helper()
	pages := []string{first}
	for range 12 {
		click(&ctx.Router, Button2)
		c, ok := frame()
		if !ok {
			t.Fatal("the review screen stopped drawing")
		}
		if c == first {
			return pages
		}
		pages = append(pages, c)
	}
	t.Fatalf("the pager did not come back to the first page: %q", pages)
	return nil
}

// drawnOnOnePage reports whether one page carries the whole sentence.
func drawnOnOnePage(pages []string, sentence string) bool {
	for _, p := range pages {
		if strings.Contains(normalizeDrawn(p), normalizeDrawn(sentence)) {
			return true
		}
	}
	return false
}

// No line of the five sentences reaches the navigation buttons: a centred line
// wider than the panel less two button widths runs under them, and the text
// assertions below would still pass.
func TestTemplateConsentTextClearsTheButtons(t *testing.T) {
	ctx := NewContext(newPlatform())
	limit := sh2DisplaySize.X - 2*assets.NavBtnPrimary.Bounds().Dx()
	n := 0
	for _, line := range templateWarningLines(consentMayNotReadDrawn) {
		sentence := strings.ReplaceAll(line, "\n", " ")
		if sentence != consentPlateAlone && sentence != consentKeepCards && sentence != consentKeepSeed &&
			sentence != consentNoteAddress && sentence != consentMayNotRead {
			continue
		}
		n++
		// MaxWidth is far past the panel, so only the line's own breaks count.
		_, sz := widget.Labelw(&ctx.B, ctx.Styles.body, 4*sh2DisplaySize.X, descriptorTheme.Text, line)
		if sz.X > limit {
			t.Errorf("%q is %d px wide, the buttons leave %d", line, sz.X, limit)
		}
	}
	if n != 5 {
		t.Errorf("%d of the five sentences found", n)
	}
	// The older lines too: the added ones move them down beside the buttons.
	for _, line := range templateConsentLines(md.Template{}, "template id starts: deadbeef", 0, md.PolicyShape{}) {
		_, sz := widget.Labelw(&ctx.B, ctx.Styles.body, 4*sh2DisplaySize.X, descriptorTheme.Text, line)
		if sz.X > limit {
			t.Errorf("%q is %d px wide, the buttons leave %d", line, sz.X, limit)
		}
	}
}

// The multisig consent: all five sentences, each drawn whole on a page.
func TestMultisigTemplateConsentText(t *testing.T) {
	for _, c := range []struct{ name, file string }{
		{"wsh sortedmulti", "../md/testdata/template/wsh_sortedmulti.tmpl.md1.txt"},
		{"taproot depth 2", "../md/testdata/template/tr4_depth2.tmpl.md1.txt"},
	} {
		t.Run(c.name, func(t *testing.T) {
			tmpl := mustTemplateMD1(t, c.file)
			synctest.Test(t, func(t *testing.T) {
				p := newPlatform()
				p.display = sh2DisplaySize
				ctx := NewContext(p)
				frame, quit := runUI(ctx, func() {
					templateConsentFlow(ctx, &descriptorTheme, "wallet tie: 7cb27ebf", tmpl)
				})
				defer quit()
				first, ok := frame()
				if !ok {
					t.Fatal("no consent screen")
				}
				pages := reviewPages(t, ctx, frame, first)
				for _, s := range []string{consentPlateAlone, consentKeepCards, consentKeepSeed, consentNoteAddress, consentMayNotRead} {
					if !drawnOnOnePage(pages, s) {
						t.Errorf("no page draws %q; pages: %q", s, pages)
					}
				}
			})
		})
	}
}

// The single-sig consent, as the program shows it: the first four sentences.
// The fifth is false there (TestSingleSigTemplateSetReadsBack).
func TestSingleSigTemplateConsentText(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		frame, quit := runUI(ctx, func() {
			engraveSingleSigFlow(ctx, &descriptorTheme)
		})
		defer quit()
		frame()
		click(&ctx.Router, Button3) // 12 WORDS
		frame()
		driveWords(&ctx.Router, abandonAboutPhrase())
		for _, step := range []string{"Wallet Type", "passphrase", "Engrave Mode", "Engrave wallet policy"} {
			if c, ok := pumpUntil(frame, step, 160); !ok {
				t.Fatalf("did not reach %q; got %q", step, c)
			}
			if step != "Engrave wallet policy" {
				click(&ctx.Router, Button3)
			}
		}
		click(&ctx.Router, Down) // Template-only md1
		frame()
		click(&ctx.Router, Button3)
		first, ok := pumpUntil(frame, "TEMPLATE-ONLY md1", 64)
		if !ok {
			t.Fatalf("template consent not shown; got %q", first)
		}
		pages := reviewPages(t, ctx, frame, first)
		if len(pages) != 1 {
			t.Errorf("%d pages: this screen takes the checkmark before its last page is shown", len(pages))
		}
		for _, s := range []string{consentPlateAlone, consentKeepCards, consentKeepSeed, consentNoteAddress} {
			if !drawnOnOnePage(pages, s) {
				t.Errorf("no page draws %q; pages: %q", s, pages)
			}
		}
		if all := normalizeDrawn(strings.Join(pages, "")); strings.Contains(all, "maynotbeabletoread") {
			t.Errorf("the single-sig consent says the set may not read back: %q", pages)
		}
	})
}
