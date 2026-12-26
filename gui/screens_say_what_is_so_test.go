package gui

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"seedhammer.com/gui/assets"
	"seedhammer.com/gui/op"
)

// Screens whose words must name what this machine does and has.

// holdWarning runs a hold-to-confirm warning and reports its result.
func holdWarning(ctx *Context, body string, res *ConfirmResult) func() {
	return func() {
		w := &ConfirmWarningScreen{Title: "Warning", Body: body, Icon: assets.IconHammer}
		for !ctx.Done {
			d, r := w.Layout(ctx, &descriptorTheme, ctx.Platform.DisplaySize())
			if r != ConfirmNone {
				*res = r
				return
			}
			ctx.Frame(op.Layer(d, op.Color(&ctx.B, descriptorTheme.Background)))
		}
	}
}

// TestAWarningIsConfirmedOnlyAfterItsEnd: a warning longer than the panel is not
// held through from its first page. The button scrolls until the end was shown.
func TestAWarningIsConfirmedOnlyAfterItsEnd(t *testing.T) {
	const end = "THE LAST WORDS"
	for _, tc := range []struct {
		name string
		body string
		long bool
	}{{"long", modalFiller(1100) + ". " + end, true}, {"short", end, false}} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newPlatform()
				p.display = sh2DisplaySize
				ctx := NewContext(p)
				res := ConfirmNone
				frame, quit := runUI(ctx, holdWarning(ctx, tc.body, &res))
				defer quit()
				frame()
				hold := func() {
					press(&ctx.Router, Button3)
					frame()
					time.Sleep(confirmDelay)
					frame()
					frame()
				}
				hold()
				if done := res == ConfirmYes; done == tc.long {
					t.Fatalf("held on the first page: confirmed = %v", done)
				}
				for n := 0; tc.long && res == ConfirmNone; n++ {
					if n == 12 {
						t.Fatal("the button never confirms")
					}
					ctx.Router.Events(nil, ButtonEvent{Button: Button3}.Event())
					frame()
					hold()
				}
			})
		})
	}
}

// TestStoppingBeforeACutSaysThatThePlateIsWhole: Back at a plate that the needle
// has not touched does not have it thrown away.
func TestStoppingBeforeACutSaysThatThePlateIsWhole(t *testing.T) {
	ctx := NewContext(newPlatform())
	ctx.sysw = sessionWith(txEven...)
	cands, _ := payloadTransactions(ctx)
	plates, titles, err := planTransactionTextPlates(ctx.Platform, cands[0])
	if err != nil {
		t.Fatal(err)
	}
	c2 := NewContext(newPlatform())
	frame, quit := runUI(c2, func() { engraveTransactionPlates(c2, &descriptorTheme, plates, titles) })
	defer quit()
	frame()
	click(&c2.Router, Button1)
	got, ok := pumpUntil(frame, "Stopped at plate 1", 32)
	if !ok || !uiContains(got, "was not cut") || !uiContains(got, "plate 1") {
		t.Errorf("the stop screen: %q", got)
	}
	if uiContains(got, "DISCARD") || uiContains(got, "half cut") {
		t.Errorf("a whole plate is called half cut: %q", got)
	}
	// After the first plate the machine may still hold that one, and it was cut.
	if uiContains(got, "The plate in the machine was not cut") || !uiContains(got, "Plate 1 was not cut.") {
		t.Errorf("the sentence does not name the plate that was not cut: %q", got)
	}
}

// singleSigAtForm drives the single key program to "Which md1?".
func singleSigAtForm(t *testing.T, ctx *Context, frame func() (string, bool)) {
	t.Helper()
	frame()
	click(&ctx.Router, Button3) // 12 WORDS
	frame()
	driveWords(&ctx.Router, abandonAboutPhrase())
	for _, s := range []string{"Wallet Type", "passphrase", "Engrave Mode"} {
		if c, ok := pumpUntil(frame, s, 160); !ok {
			t.Fatalf("did not reach %q; got %q", s, c)
		}
		click(&ctx.Router, Button3)
	}
	if c, ok := pumpUntil(frame, "Which md1?", 64); !ok {
		t.Fatalf("did not reach the choice of the md1; got %q", c)
	}
}

// TestBackInSingleSigGoesBack: from the choice of the md1 to the question before
// it, and from the plate count and the template's warning to the choice; the seed
// stays.
func TestBackInSingleSigGoesBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := NewContext(newPlatform())
		done := false
		frame, quit := runUI(ctx, func() { engraveSingleSigFlow(ctx, &descriptorTheme); done = true })
		defer quit()
		singleSigAtForm(t, ctx, frame)
		step := func(b Button, want string) {
			t.Helper()
			click(&ctx.Router, b)
			if c, ok := pumpUntil(frame, want, 64); !ok {
				t.Fatalf("did not reach %q (left the program: %v); got %q", want, done, c)
			}
		}
		step(Button1, "Engrave Mode")
		step(Button3, "Which md1?")
		step(Button3, "Plates To Cut")
		step(Button1, "Which md1?")
		click(&ctx.Router, Down)
		frame()
		step(Button3, "Template-only md1")
		if c, ok := pumpUntil(frame, templateWarningLines()[0], 16); !ok {
			t.Fatalf("no warning of the template; got %q", c)
		}
		step(Button1, "Which md1?")
		step(Button1, "Engrave Mode")
	})
}

// TestTheTemplateWarningNamesNoRestoreDoc: the program shows no restore document
// for a template.
func TestTheTemplateWarningNamesNoRestoreDoc(t *testing.T) {
	if s := multisigBuildExperimentalWarningBody(true); strings.Contains(s, "restore doc") || !strings.Contains(s, "keys you just reviewed") {
		t.Errorf("template: %q", s)
	}
	if s := multisigBuildExperimentalWarningBody(false); !strings.Contains(s, "restore doc") {
		t.Errorf("full policy: %q", s)
	}
}

// TestARefusedSeatingNamesAWayThatExists: the screen has no control that skips the
// key cards.
func TestARefusedSeatingNamesAWayThatExists(t *testing.T) {
	for _, err := range []error{errSeatOtherWallet, errSeatSlotUnfilled} {
		s := seatRefusalMessage(err).Error()
		if strings.Contains(s, "or continue") || strings.Contains(s, "skip") || !strings.Contains(s, "start again with the policy card alone") {
			t.Errorf("%v: %q", err, s)
		}
	}
}

// TestAPartOfACardSaysThatTheWalletWasNotChecked: one string of several cannot be
// asked what the whole card is asked.
func TestAPartOfACardSaysThatTheWalletWasNotChecked(t *testing.T) {
	chunks := forkBuiltChunks(t, "keyed_wsh_timelock_hashlock")
	for name, tc := range map[string]struct {
		s    string
		want bool
	}{"a chunk of an md1": {chunks[1], true}, "a whole md1": {"md1pu3hssqqyq8d3sssqrqcqqu3k7nkx2qktgv", false}, "a chunk of an mk1": {"mk1ppzg69ppsnz4v7cjv3qfjhf76k4t5pt96u0psdrqfqvll8qh7h5athg83uwje5l4wv2xvcs55r3l5", false}} {
		ctx := NewContext(newPlatform())
		frame, quit := runUI(ctx, func() { mdmkFlow(ctx, &descriptorTheme, mdmkText(tc.s)) })
		got, _ := pumpUntil(frame, "Choose action", 16)
		if uiContains(got, "The wallet was not checked.") != tc.want {
			t.Errorf("%s: want the line: %v; the screen reads %q", name, tc.want, got)
		}
		quit()
	}
}

// TestAddressIsReadFromATag: the machine reads an address from an NFC tag.
func TestAddressIsReadFromATag(t *testing.T) {
	ctx := NewContext(newPlatform())
	frame, quit := runUI(ctx, func() { scanAddressFlow(ctx, &descriptorTheme) })
	defer quit()
	got, _ := frame()
	if !uiContains(got, "Hold the address tag to the reader.") || uiContains(got, "QR") {
		t.Errorf("the screen reads %q", got)
	}
}

// TestBuildNamesItsSourceOfCards: the refusal without a payload is true with a
// reader and without one.
func TestBuildNamesItsSourceOfCards(t *testing.T) {
	s := buildSupplyRefusal(cosignerSourceNoPayload, 0, 2, false)
	if strings.Contains(s, "no card reader") || !strings.Contains(s, "takes key cards from a payload only") {
		t.Errorf("%q", s)
	}
}
