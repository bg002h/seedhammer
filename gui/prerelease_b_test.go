package gui

import (
	"strings"
	"testing"

	qr "github.com/seedhammer/kortschak-qr"
	"seedhammer.com/backup"
	"seedhammer.com/font/constant"
	"seedhammer.com/gui/op"
)

// Back on the engraving screen must lead out of it. Two flows opened the same
// screen again, for ever: only pulling the plug left them.

func TestBackLeavesTheEngravingScreenOfACodex32Plate(t *testing.T) {
	ctx := NewContext(newPlatform())
	// BIP-93 test vector 1, a published test secret.
	s := backup.SeedString{
		Title: "TEST",
		Seed:  "ms10testsxxxxxxxxxxxxxxxxxxxxxxxxxx4nzvca9cmczlw",
		Font:  constant.Font,
	}
	ended, result := false, true
	frame, quit := runUI(ctx, func() {
		result = backupSeedStringFlow(ctx, &descriptorTheme, s)
		ended = true
	})
	defer quit()
	if refugiumProfile {
		// This build first asks which plate to cut: take the first row.
		if _, ok := pumpUntil(frame, "TEXT ONLY", 32); !ok {
			t.Fatal("no plate question")
		}
		click(&ctx.Router, Button3)
	}
	if got, ok := pumpUntil(frame, "Insert a blank plate", 64); !ok {
		t.Fatalf("the engraving screen never came; last frame %q", got)
	}
	click(&ctx.Router, Button1)
	for i := 0; i < 32 && !ended; i++ {
		if _, ok := frame(); !ok {
			break
		}
	}
	if !ended {
		t.Fatal("Back on the engraving screen opens the engraving screen again")
	}
	if result {
		t.Error("Back must lead to the string's own confirm screen (false), not count as engraved")
	}
}

func TestBackLeavesTheEngravingScreenOfASLIP39Share(t *testing.T) {
	ctx := NewContext(newPlatform())
	share := parseFixtureShare(t, slip39Vec3[0])
	ended := false
	frame, quit := runUI(ctx, func() {
		engraveSLIP39Verbatim(ctx, &descriptorTheme, share)
		ended = true
	})
	defer quit()
	if got, ok := pumpUntil(frame, "Insert a blank plate", 64); !ok {
		t.Fatalf("the engraving screen never came; last frame %q", got)
	}
	click(&ctx.Router, Button1)
	for i := 0; i < 32 && !ended; i++ {
		if _, ok := frame(); !ok {
			break
		}
	}
	if !ended {
		t.Fatal("Back on the engraving screen opens the engraving screen again")
	}
}

// A tag `command: FOREVERLAURA!` held to the default build opens this program.
// The tag alone must not start the motors, and Back must stop them.
func TestATagAloneDoesNotMoveTheHeadAndBackStopsIt(t *testing.T) {
	ctx := NewContext(newPlatform())
	ended := false
	frame, quit := runUI(ctx, func() {
		qaEngraveFlow(ctx)
		ended = true
	})
	defer quit()
	content, _ := frame()
	if uiContains(content, "FOREVER, LAURA!") {
		t.Error("the motors run and nobody was asked")
	} else {
		click(&ctx.Router, Button3)
	}
	if got, ok := pumpUntil(frame, "FOREVER, LAURA!", 16); !ok {
		t.Fatalf("the motor test never came; last frame %q", got)
	}
	click(&ctx.Router, Button1)
	for i := 0; i < 32 && !ended; i++ {
		if _, ok := frame(); !ok {
			break
		}
	}
	if !ended {
		t.Fatal("Back does not stop the motor test")
	}
}

// The start screen is the only place where a person can see which of the two
// builds the machine runs. Run it with -tags refugium.
func TestTheStartScreenNamesTheRefugiumBuild(t *testing.T) {
	var shown string
	for range runWithFlow(newPlatform(), "v0.0.0-bg1a2b3c4", func(ctx *Context, version string) {
		shown = version
		for !ctx.Done {
			ctx.Frame(op.Op{})
		}
	}, nil) {
		if shown != "" {
			break
		}
	}
	if named := strings.Contains(shown, "Refugium"); named != refugiumProfile {
		t.Errorf("Refugium build: %v; the start screen says %q", refugiumProfile, shown)
	}
}

// The words after the cut are followed as they stand. Measured with mt 0.6.0:
// the hex of two QR plates joined second half first is refused by `mt inspect`,
// and `mt verify` refuses one string of a set of five.
func TestTheWordsAfterTheCutWorkAsWritten(t *testing.T) {
	c := txCandidate{tx: evenTx(t), confirmed: true}
	screen := strings.Join(transactionPostCutLines(c, true, 3), " ")
	if strings.Contains(screen, "Order does not matter") {
		t.Errorf("QR plates: the hex joined in another order is not the transaction: %q", screen)
	}
	if !strings.Contains(screen, "in plate order") {
		t.Errorf("QR plates: the screen must say in which order to join: %q", screen)
	}
	for _, plateHasQR := range []bool{true, false} {
		if legend := transactionLegend(c, 3, qr.M, plateHasQR); strings.Contains(legend, "any order") {
			t.Errorf("the steel says any order: %q", legend)
		}
	}
	text := strings.Join(transactionPostCutLines(c, false, 2), " ")
	if strings.Contains(text, "Type one string") {
		t.Errorf("text plates: `mt verify` refuses one string of a set: %q", text)
	}
	if !strings.Contains(text, "Type every string into `mt verify`") {
		t.Errorf("text plates: the screen must ask for every string: %q", text)
	}
}
