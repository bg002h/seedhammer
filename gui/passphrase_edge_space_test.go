package gui

import (
	"testing"
)

// Uniformity spec §6j J4: the keypad refuses a space at either end of a
// passphrase where a plate or card is made with it; a `pass:` record is taken
// as recorded; a step that only reads a passphrase takes what is typed.

const (
	edgeRefused = "begins or ends with a space, so it was not used"
	onlySpaces  = "is only spaces, so it was not used"
)

// edgeFlow runs one flow and lets the test type into its keyboard by events.
func edgeFlow(t *testing.T, ctx *Context, flow func()) (until func(string) string, quit func()) {
	t.Helper()
	frame, quit := runUI(ctx, flow)
	until = func(want string) string {
		t.Helper()
		var last string
		for range 32 {
			c, ok := frame()
			if !ok {
				break
			}
			if last = c; uiContains(c, want) {
				return c
			}
		}
		t.Fatalf("never reached %q; last frame %q", want, last)
		return ""
	}
	return until, quit
}

// The keypad behind every program that derives and engraves with the
// passphrase (single-sig, multisig, build policy, derive xpub, BIP-85).
func TestKeypadRefusesEdgeSpaceWhenMaking(t *testing.T) {
	for _, tc := range []struct{ name, typed, want string }{
		{"leading", " ab", edgeRefused},
		{"trailing", "ab ", edgeRefused},
		{"only spaces", "  ", onlySpaces},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPlatform()
			p.display = sh2DisplaySize
			ctx := NewContext(p)
			var got string
			done := false
			until, quit := edgeFlow(t, ctx, func() {
				got, done = syswPassphraseFlow(ctx, &descriptorTheme)
			})
			defer quit()
			until("Passphrase")
			runes(&ctx.Router, tc.typed)
			click(&ctx.Router, Button3)
			until(tc.want)
			if done {
				t.Fatalf("the keypad returned %q", got)
			}
		})
	}
}

// An inner space is part of the passphrase and stays.
func TestKeypadTakesInnerSpaceWhenMaking(t *testing.T) {
	ctx := NewContext(newPlatform())
	runes(&ctx.Router, "a b")
	click(&ctx.Router, Button3)
	if s, ok := syswPassphraseFlow(ctx, &descriptorTheme); s != "a b" || !ok {
		t.Errorf("got (%q, %v), want (\"a b\", true)", s, ok)
	}
}

// The verify legs and SLIP-39 recovery read an existing passphrase.
func TestKeypadTakesEdgeSpaceWhenReading(t *testing.T) {
	ctx := NewContext(newPlatform())
	runes(&ctx.Router, " ab ")
	click(&ctx.Router, Button3)
	if s, ok := passphraseFlow(ctx, &descriptorTheme); s != " ab " || !ok {
		t.Errorf("got (%q, %v), want (\" ab \", true)", s, ok)
	}
}

func TestPayloadPassRecordKeepsEdgeSpace(t *testing.T) {
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	ctx.sysw = sessionHolding("pass:20616220") // " ab "
	var got string
	var ok bool
	frame, drawer, quit := runUITouch(ctx, func() {
		got, ok = syswPassphraseFlow(ctx, &descriptorTheme)
	})
	defer quit()
	if c, found := pumpUntil(frame, "Password from where?", 32); !found {
		t.Fatalf("no offer: %q", c)
	}
	tapNavSlot(t, ctx, drawer(), Button3)
	for range 32 {
		if _, more := frame(); !more {
			break
		}
	}
	if got != " ab " || !ok {
		t.Errorf("got (%q, %v), want the record as recorded", got, ok)
	}
}

func TestBackupWalletKeypadRefusesEdgeSpace(t *testing.T) {
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	mn := bip39FromWords(t, "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about")
	until, quit := edgeFlow(t, ctx, func() { backupWalletFlow(ctx, &descriptorTheme, mn) })
	defer quit()
	until("abandon")
	click(&ctx.Router, Button3)
	until("Add a BIP-39 passphrase?")
	click(&ctx.Router, Down, Button3)
	until("Enter Passphrase")
	runes(&ctx.Router, "ab ")
	click(&ctx.Router, Button3)
	// This program takes no pass: record in either build.
	until("this screen cannot use the passphrase")
}

// The BIP-39 Password program engraves the passphrase itself.
func TestPassphrasePlateKeypadRefusesTypedEdgeSpace(t *testing.T) {
	for _, tc := range []struct{ typed, want string }{
		{"ab ", edgeRefused},
		{" ", onlySpaces},
	} {
		h := newPPHarness(t)
		h.start(func() { engravePassphraseFlow(h.ctx, &descriptorTheme) })
		h.mustReach("/100")
		ftSetText(h, tc.typed)
		h.tapWidget("ok")
		h.mustReach(tc.want)
	}
}

// A record off a tag goes on as recorded; once it is edited on the keypad, the
// edited text is typed text.
func TestPassphrasePlateRecordKeepsEdgeSpaceUntilEdited(t *testing.T) {
	for _, tc := range []struct{ edit, want string }{
		{"", "Seed"},
		{" abc ", edgeRefused},
	} {
		h := newPPHarness(t)
		h.start(func() {
			engravePassphraseFlowFrom(h.ctx, &descriptorTheme, []byte(" ab "), srcNFC)
		})
		h.mustReach("Source")
		h.tapNav(Button3)
		h.mustReach("/100")
		if tc.edit != "" {
			ftSetText(h, tc.edit)
		}
		h.tapWidget("ok")
		h.mustReach(tc.want)
	}
}

// The two new refusals are read without scrolling.
func TestEdgeSpaceRefusalsFitTheModal(t *testing.T) {
	for _, s := range []string{"ab ", " "} {
		for _, record := range []bool{false, true} {
			body := ppEdgeSpaceRefusal(s, record)
			assertModalBodyFits(t, body, errorScreenBody, body)
		}
	}
}

// Removing a space that belongs to an existing wallet's passphrase opens a
// different wallet. The refusal names the way that works, and names a pass:
// record only where one is taken.
func TestEdgeSpaceRefusalNamesTheWayOn(t *testing.T) {
	const byRecord = "If it is part of the passphrase, load the passphrase as a pass: record."
	const noWay = "If it is part of the passphrase, this screen cannot use the passphrase."
	want := byRecord
	if refugiumProfile {
		want = noWay
	}
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	until, quit := edgeFlow(t, ctx, func() { syswPassphraseFlow(ctx, &descriptorTheme) })
	defer quit()
	until("Passphrase")
	runes(&ctx.Router, "ab ")
	click(&ctx.Router, Button3)
	until(want)

	h := newPPHarness(t)
	h.start(func() { engravePassphraseFlow(h.ctx, &descriptorTheme) })
	h.mustReach("/100")
	ftSetText(h, "ab ")
	h.tapWidget("ok")
	h.mustReach(want)
}
