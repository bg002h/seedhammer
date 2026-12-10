package gui

import (
	"strings"
	"testing"
	"testing/synctest"
)

// Typed seeds are always visible (design/FIX_seed_visible.md; Brian
// 2026-12-09: "A user must be able to see a seed they type anywhere and
// everywhere. Otherwise they will make a mistake."). The hashlock phrase is a
// seed (coordinator ruling Q1), so its keyboard draws the phrase in cleartext
// from the first character and has no show/hide key. Passphrase keyboards stay
// masked with their `show` key; public-value keyboards stay cleartext with it.
// The SV-SH-P rows pin those two unchanged.

// svPhrase is ten page-0 letters in an order no keyboard row spells, so a
// match in the drawn frame is the readout and never a run of key caps.
const svPhrase = "tqzvkxwjmp"

// svHashlockPhraseScreen walks composerHashEdit to the Hashlock phrase screen
// (the route TestHashlockPhraseScreenKeepsTheReadoutBudget takes) and returns
// the harness with the keyboard the screen registered.
func svHashlockPhraseScreen(t *testing.T) (*sessionHarness, *PassphraseKeyboard) {
	t.Helper()
	st := composerStateWithPaths(t, 1)
	var ret bool
	h := runComposerHashEdit(t, st, composerSessionWith(nil, nil), 0, &ret)
	h.mustReach("Type a hashlock phrase")
	h.tapRow(0, 3)
	h.mustReach("32-byte value")
	h.tapNav(Button3)
	h.pickKind(0) // sha256
	h.mustReach("Hashlock phrase")
	kbd, ok := hashlockKbdFor[h]
	if !ok {
		t.Fatal("no *PassphraseKeyboard was registered: this test measured nothing")
	}
	return h, kbd
}

// SV-SH-01: the phrase is drawn as typed, not as asterisks.
func TestSeedVisibleHashlockPhraseReadoutIsCleartext(t *testing.T) {
	h, _ := svHashlockPhraseScreen(t)
	typeOnPassphraseKeyboard(t, h, svPhrase)
	frame := h.mustReach("10/100")
	if n := strings.Count(frame, "*"); n != 0 {
		t.Errorf("the hashlock phrase readout drew %d asterisks for %d typed characters; a typed seed is shown in cleartext. frame: %q",
			n, len(svPhrase), frame)
	}
	if !uiHas(frame, svPhrase) {
		t.Errorf("the hashlock phrase readout does not show the typed %q. frame: %q", svPhrase, frame)
	}
}

// SV-SH-02: no page of the phrase keyboard carries a show/hide key, and no
// page draws one.
func TestSeedVisibleHashlockKeyboardHasNoShowKey(t *testing.T) {
	h, kbd := svHashlockPhraseScreen(t)
	for p := range kbd.pages {
		for _, row := range kbd.pages[p] {
			for _, key := range row {
				if key.action == ppReveal {
					t.Errorf("hashlock phrase keyboard page %d has a show/hide key (label %q); a seed keyboard has none", p, key.label)
				}
			}
		}
	}
	frame := h.next("phrase screen, page 0")
	for range ppPages {
		for _, label := range []string{"show", "hide"} {
			if uiHas(frame, label) {
				t.Errorf("hashlock phrase screen page %d draws a %q key. frame: %q", kbd.page, label, frame)
			}
		}
		cyc := ppTagFor(kbd, func(k ppKey) bool { return k.action == ppPageCycle })
		if cyc == nil {
			t.Fatalf("no page-cycle key on keyboard page %d", kbd.page)
		}
		h.tapAt(h.point(cyc, "page-cycle key"))
		frame = h.next("after cycling the keyboard page")
	}
}

// SV-SH-03: Back from the method pick restores the phrase (F-571), and the
// restored phrase is drawn in cleartext on the fresh keyboard too.
func TestSeedVisibleHashlockRestoredPhraseIsCleartext(t *testing.T) {
	h, _ := svHashlockPhraseScreen(t)
	typeOnPassphraseKeyboard(t, h, svPhrase)
	h.mustReach("10/100")
	h.tapNav(Button3) // OK -> method pick
	h.mustReach("Which method?")
	h.tapNav(Button1) // Back -> phrase screen, phrase kept
	frame := h.mustReach("10/100")
	if n := strings.Count(frame, "*"); n != 0 {
		t.Errorf("the restored hashlock phrase drew %d asterisks; a typed seed is shown in cleartext. frame: %q", n, frame)
	}
	if !uiHas(frame, svPhrase) {
		t.Errorf("the restored hashlock phrase readout does not show %q. frame: %q", svPhrase, frame)
	}
}

// SV-SH-04: at the 100-character cap the readout keeps its clamped tail, and
// that tail is cleartext.
func TestSeedVisibleHashlockLongPhraseTailIsCleartext(t *testing.T) {
	h, _ := svHashlockPhraseScreen(t)
	typeOnPassphraseKeyboard(t, h, strings.Repeat(svPhrase, 10))
	frame := h.mustReach("100/100")
	if n := strings.Count(frame, "*"); n != 0 {
		t.Errorf("a 100-character hashlock phrase drew %d asterisks; a typed seed is shown in cleartext. frame: %q", n, frame)
	}
	if tail := svPhrase + svPhrase; !uiHas(frame, tail) {
		t.Errorf("the clamped readout does not end in the typed tail %q. frame: %q", tail, frame)
	}
}

// SV-SH-P1 (pin, passphrase): the passphrase program's entry keyboard
// (passphrase_flow.go:75) stays masked by default and keeps its show key, which
// still reveals.
func TestSeedVisiblePinPassphraseEntryMaskedWithShowKey(t *testing.T) {
	h, _ := startPPEntry(t)
	kbd, ok := h.widget("kbd").(*PassphraseKeyboard)
	if !ok {
		t.Fatal("widget \"kbd\" is not a *PassphraseKeyboard")
	}
	h.typeString("qzxv")
	if !uiHas(h.content, "****") || uiHas(h.content, "qzxv") {
		t.Fatalf("passphrase entry readout is not masked by default. frame: %q", h.content)
	}
	if !uiHas(h.content, "show") {
		t.Fatalf("passphrase entry draws no show key. frame: %q", h.content)
	}
	rev := ppTagFor(kbd, func(k ppKey) bool { return k.action == ppReveal })
	if rev == nil {
		t.Fatal("passphrase entry keyboard has no reveal key")
	}
	h.tapAt(h.point(rev, "reveal key"))
	h.next("after tapping show")
	if !uiHas(h.content, "qzxv") || !uiHas(h.content, "hide") {
		t.Fatalf("the show key did not reveal the passphrase. frame: %q", h.content)
	}
}

// SV-SH-P2 (pin, passphrase): the BIP-39 passphrase keyboard
// (passphraseFlowTitled, gui.go:927; also sysw_source.go:118's fallback) stays
// masked by default with its show key.
func TestSeedVisiblePinPassphraseFlowMaskedWithShowKey(t *testing.T) {
	skipUnderRefugium(t, refugiumSkipPassphrase)
	ctx := NewContext(newPlatform())
	frame, quit := runUI(ctx, func() { passphraseFlowTitled(ctx, &descriptorTheme, "Enter Passphrase") })
	defer quit()
	frame()
	runes(&ctx.Router, "qzxv")
	content, _ := frame()
	if !uiHas(content, "****") || uiHas(content, "qzxv") {
		t.Fatalf("BIP-39 passphrase readout is not masked by default. frame: %q", content)
	}
	if !uiHas(content, "show") {
		t.Fatalf("BIP-39 passphrase keyboard draws no show key. frame: %q", content)
	}
}

// svPinCleartextWithHideKey is the public-keyboard pin: the typed value is
// drawn as typed, no asterisks, and the reveal key reads `hide`.
func svPinCleartextWithHideKey(t *testing.T, what, content, typed string) {
	t.Helper()
	if !uiHas(content, typed) || strings.Contains(content, "*") {
		t.Errorf("%s: readout is not cleartext (want %q). frame: %q", what, typed, content)
	}
	if !uiHas(content, "hide") {
		t.Errorf("%s: the reveal key does not read \"hide\". frame: %q", what, content)
	}
}

// SV-SH-P3 (pin, public): typed-address verification (verify_address.go:47).
func TestSeedVisiblePinAddressEntryCleartext(t *testing.T) {
	ctx := NewContext(newPlatform())
	frame, quit := runUI(ctx, func() { typeAddressFlow(ctx, &descriptorTheme) })
	defer quit()
	frame()
	runes(&ctx.Router, "qzxv")
	content, _ := frame()
	svPinCleartextWithHideKey(t, "typed address", content, "qzxv")
}

// SV-SH-P4 (pin, public): BIP-85 child index (bip85.go:183), and its
// re-prompt keyboard after a refused index (bip85.go:199).
func TestSeedVisiblePinBip85IndexCleartext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := NewContext(newPlatform())
		frame, quit := runUI(ctx, func() { bip85IndexEntryFlow(ctx, &descriptorTheme) })
		defer quit()
		frame()
		runes(&ctx.Router, "qzxv")
		content, _ := frame()
		svPinCleartextWithHideKey(t, "BIP-85 index", content, "qzxv")
		click(&ctx.Router, Button3) // OK on a non-number -> error screen
		if c, ok := pumpUntil(frame, "index", 16); !ok {
			t.Fatalf("no refusal for a non-numeric index; got %q", c)
		}
		click(&ctx.Router, Button3) // dismiss -> the re-created keyboard
		frame()
		runes(&ctx.Router, "vxzq")
		content, _ = frame()
		svPinCleartextWithHideKey(t, "BIP-85 index re-prompt", content, "vxzq")
	})
}

// SV-SH-P5 (pin, public): the passphrase program's fingerprint fields
// (passphrase_flow.go:255).
func TestSeedVisiblePinFingerprintEntryCleartext(t *testing.T) {
	for _, which := range []ppFingerprintStep{ppSeedFP, ppCombinedFP} {
		h, _ := startPPFingerprint(t, which)
		h.typeString("deadbeef")
		svPinCleartextWithHideKey(t, ppFingerprintTitle(which), h.content, "deadbeef")
	}
}

// SV-SH-P6 (pin, constructors): NewPassphraseKeyboard starts masked with its
// reveal key at function-row index 2; NewAddressKeyboard starts revealed with
// the same key. The seed change is local to the hashlock phrase screen.
func TestSeedVisiblePinKeyboardConstructors(t *testing.T) {
	ctx := NewContext(newPlatform())
	for _, c := range []struct {
		name     string
		k        *PassphraseKeyboard
		revealed bool
	}{
		{"NewPassphraseKeyboard", NewPassphraseKeyboard(ctx), false},
		{"NewAddressKeyboard", NewAddressKeyboard(ctx), true},
	} {
		if c.k.revealed != c.revealed {
			t.Errorf("%s: revealed = %v, want %v", c.name, c.k.revealed, c.revealed)
		}
		for p := range c.k.pages {
			fr := c.k.pages[p][len(c.k.pages[p])-1]
			if len(fr) < 3 || fr[2].action != ppReveal {
				t.Errorf("%s page %d: function row has no reveal key at index 2", c.name, p)
			}
		}
	}
}

// STOP-1 ruling (coordinator 2026-12-09, provisional): the free-text plate
// keyboards -- the body (ftTextEntryFlow) and Title and Footer
// (ftLineEntryFlow) -- are where a seed phrase is typed (free-text spec §9), so
// they are seed keyboards too: cleartext from the first character, no show/hide
// key. They keep the newline key and (body only) the gear.

// svFTNoRevealKey fails when the active page of the free-text keyboard has a
// reveal key or the frame draws `show` / `hide`, on every page.
func svFTNoRevealKey(t *testing.T, h *ppHarness, step string) {
	t.Helper()
	kbd := ftKbd(h)
	for range ppPages {
		if ftHasKey(h, ppReveal) {
			t.Errorf("%s keyboard page %d has a show/hide key; a seed keyboard has none", step, kbd.page)
		}
		for _, label := range []string{"show", "hide"} {
			if uiHas(h.content, label) {
				t.Errorf("%s screen page %d draws a %q key. frame: %q", step, kbd.page, label, h.content)
			}
		}
		cyc := ppTagFor(kbd, func(k ppKey) bool { return k.action == ppPageCycle })
		if cyc == nil {
			t.Fatalf("no page-cycle key on %s keyboard page %d", step, kbd.page)
		}
		h.tapAt(h.point(cyc, "page-cycle key"))
		h.next("after cycling the keyboard page")
	}
}

// SV-SH-05: the free-text body readout is cleartext from the first character.
func TestSeedVisibleFreeTextBodyReadoutIsCleartext(t *testing.T) {
	h, _ := startFT(t)
	ftPastQR(h, false)
	h.typeString(svPhrase)
	if n := strings.Count(h.content, "*"); n != 0 {
		t.Errorf("the free-text body readout drew %d asterisks; a typed seed is shown in cleartext. frame: %q", n, h.content)
	}
	if !uiHas(h.content, svPhrase) {
		t.Errorf("the free-text body readout does not show the typed %q. frame: %q", svPhrase, h.content)
	}
}

// SV-SH-06: the free-text body keyboard has no show/hide key on any page, and
// keeps its newline key and gear.
func TestSeedVisibleFreeTextBodyKeyboardHasNoShowKey(t *testing.T) {
	h, _ := startFT(t)
	ftPastQR(h, false)
	h.typeString(svPhrase)
	svFTNoRevealKey(t, h, "free-text body")
	if !ftHasKey(h, ppSettings) || !ftHasNewline(h) {
		t.Error("the free-text body keyboard lost its gear or newline key; only the show key was meant to go")
	}
}

// SV-SH-07: Title and Footer readouts are cleartext, have no show/hide key,
// and keep the newline key and no gear.
func TestSeedVisibleFreeTextTitleAndFooterAreCleartextWithNoShowKey(t *testing.T) {
	h, _ := startFT(t)
	ftPastQR(h, false)
	ftSetText(h, "body")
	for _, what := range []string{"Title", "Footer"} {
		ftOK(h)
		h.mustReach(what)
		h.typeString(svPhrase)
		if n := strings.Count(h.content, "*"); n != 0 {
			t.Errorf("the %s readout drew %d asterisks; a typed seed is shown in cleartext. frame: %q", what, n, h.content)
		}
		if !uiHas(h.content, svPhrase) {
			t.Errorf("the %s readout does not show the typed %q. frame: %q", what, svPhrase, h.content)
		}
		svFTNoRevealKey(t, h, what)
		if ftHasKey(h, ppSettings) || !ftHasNewline(h) {
			t.Errorf("the %s keyboard changed beyond the show key (gear present or newline lost)", what)
		}
	}
}
