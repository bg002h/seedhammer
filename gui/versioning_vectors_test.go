package gui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"seedhammer.com/internal/versionrule"
	"seedhammer.com/sysw"
)

// versioningMrRead is what the device says about an mr1 card: the kit verdict
// of a payload holding its strings, as the kit screen words it.
func versioningMrRead(strs []string) error {
	kit := sysw.EvaluateKit(strs)
	if kit.Eligible {
		return nil
	}
	text := kitSentence(kit.Refusal, strs)
	// The device's usual beginning, and nothing after the codec's text.
	for i := range strs {
		if rest, ok := strings.CutPrefix(text, fmt.Sprintf("Record %d of this payload: ", i+1)); ok {
			text = rest
		}
	}
	return fmt.Errorf("%s", text)
}

// The device has no mr1 corrector, so a repair row checks only that the string
// is refused as given and that the corrected string is refused by name.
func versioningMrRow(r versionrule.Row) error {
	switch r.Result {
	case "ok":
		return versioningMrRead(r.Strings)
	case "version", "mismatch", "field", "kind", "reserved", "tie", "any":
		return r.Refused(versioningMrRead(r.Strings))
	case "repair":
		if versioningMrRead(r.Strings) == nil {
			return fmt.Errorf("read as given")
		}
		return r.Refused(versioningMrRead(r.Corrected))
	}
	return fmt.Errorf("unknown result %s", r.Result)
}

// versioningCardReaderRows are the card readers' rows (coordinator ruling,
// 12-22): their strings have good `mr1` framing and content a card reader
// refuses. The device reads framing only, so it accepts the strings, and it
// must not say that the card's content was checked. No other row is handled
// apart.
var versioningCardReaderRows = []string{
	"mr1-old-1",
	"mr1-content-chunk-flag",
	"mr1-carried-md1-version-2",
}

// versioningMrCardReader asserts what the device does with a card reader's row:
// the framing is accepted, and no screen of the kit walk (door, list, first
// plate, end) says that the card's content was checked.
func versioningMrCardReader(t *testing.T, r versionrule.Row) error {
	t.Helper()
	if err := versioningMrRead(r.Strings); err != nil {
		return fmt.Errorf("the framing is refused: %w", err)
	}
	p, e := kitRunPlatform()
	ctx := NewContext(p)
	ctx.sysw = sessionWith(r.Strings...)
	frame, drawer, quit := runUITouch(ctx, func() { syswPayloadMenu(ctx, &descriptorTheme) })
	defer quit()
	var screens []string
	see := func(want string) error {
		c, ok := pumpUntil(frame, want, 64)
		if !ok {
			return fmt.Errorf("no %q screen; got %q", want, c)
		}
		screens = append(screens, c)
		return nil
	}
	if err := see("ENGRAVE KIT"); err != nil {
		return err
	}
	click(&ctx.Router, Button3)
	if err := see("Start at:"); err != nil {
		return err
	}
	kitSelectCard(t, ctx, frame, drawer, 1)
	click(&ctx.Router, Button3)
	if err := see("Choose engraving"); err != nil {
		return err
	}
	kitCut(t, ctx, frame, e)
	if err := see("of this kit"); err != nil {
		return err
	}
	for _, c := range screens {
		for _, word := range []string{"check", "verif", "valid", "intact"} {
			if uiContains(c, word) {
				return fmt.Errorf("a screen says %q: %q", word, c)
			}
		}
	}
	return nil
}

func TestVersioningVectors(t *testing.T) {
	rows, err := versionrule.Load("../testdata/version-rule.tsv", "mr1")
	if err != nil {
		t.Fatal(err)
	}
	wrong, cardReader := 0, 0
	for _, r := range rows {
		var err error
		if slices.Contains(versioningCardReaderRows, r.ID) {
			cardReader++
			err = versioningMrCardReader(t, r)
		} else {
			err = versioningMrRow(r)
		}
		if err != nil {
			wrong++
			t.Errorf("%s: %v", r.ID, err)
		}
	}
	if cardReader != len(versioningCardReaderRows) {
		t.Errorf("%d card readers' rows, want %v", cardReader, versioningCardReaderRows)
	}
	t.Logf("mr1: %d rows, %d wrong; %v are card readers' rows", len(rows), wrong, versioningCardReaderRows)
}
