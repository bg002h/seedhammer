package gui

import (
	"image"
	"strings"
	"testing"

	"seedhammer.com/md"
)

// driveComposerLockPad opens the lock editor of a one-key path, picks the pad
// `kind`/`unit` names, types `typed` and presses the forward button. It returns
// the pad as it stood before that press and the lock that was stored, if any.
func driveComposerLockPad(t *testing.T, bound composerBound, kind, unit int, lead, typed string) (pad string, lock *md.Lock) {
	t.Helper()
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	st := &composerState{reg: &seedRegistry{}, bound: bound, list: md.PathList{
		Wrapper: md.ComposeWsh,
		Paths:   []md.SpendPath{{Keys: &md.KeySet{K: 1, N: 1, Sorted: true}}},
	}}
	done := false
	frame, quit := runUI(ctx, func() {
		composerLockEdit(ctx, &descriptorTheme, st, 0)
		done = true
	})
	defer quit()
	pumpUntil(frame, "What kind of time lock?", 16)
	for range kind {
		click(&ctx.Router, Down)
	}
	click(&ctx.Router, Button3)
	pumpUntil(frame, map[int]string{1: "Measured how?", 2: "Named how?"}[kind], 16)
	for range unit {
		click(&ctx.Router, Down)
	}
	click(&ctx.Router, Button3)
	if got, ok := pumpUntil(frame, lead, 16); !ok {
		t.Fatalf("the pad %q never drew.\nLast frame: %q", lead, got)
	}
	runes(&ctx.Router, typed)
	for range 4 {
		pad, _ = frame()
	}
	click(&ctx.Router, Button3)
	for range 6 {
		if _, ok := frame(); !ok || done {
			break
		}
	}
	if !done {
		click(&ctx.Router, Button3) // the read-back, where there is one
		for range 6 {
			if _, ok := frame(); !ok || done {
				break
			}
		}
	}
	return pad, st.list.Paths[0].Lock
}

// TestComposerWaitFieldNeverDropsADigit (F-523): 0365 in the days field was cut
// to 036 and stored a 36 day lock. A typed digit is taken, or the field refuses
// and says so; no shortened number can be accepted.
//
// MUTATION: cut the fragment back to maxDigits in composerDigitEntry.
func TestComposerWaitFieldNeverDropsADigit(t *testing.T) {
	const days, blocks = 1, 0
	for _, tc := range []struct {
		unit  int
		lead  string
		typed string
		want  uint32 // the stored value; 0 is "refused"
		says  string // on the pad
	}{
		{days, "How many days?", "365", composerDaysToUnits(365), "365 days"},
		{days, "How many days?", "0365", composerDaysToUnits(365), "365 days"},
		{days, "How many days?", "3650", 0, "Relative locks reach at most"},
		{days, "How many days?", "12345", 0, "Relative locks reach at most"},
		{days, "How many days?", "0000000000365", 0, composerCopyTooManyDigits()},
		// The full field holds a number the band would take; the 8th key is refused.
		{days, "How many days?", "00003655", 0, composerCopyTooManyDigits()},
		{blocks, "How many blocks?", "01000", 1000, "1000 blocks"},
		{blocks, "How many blocks?", "010000", 10000, "10000 blocks"},
		{blocks, "How many blocks?", "655350", 0, "Relative locks reach at most"},
		{blocks, "How many blocks?", "00000000001000", 0, composerCopyTooManyDigits()},
	} {
		t.Run(tc.lead+tc.typed, func(t *testing.T) {
			pad, lock := driveComposerLockPad(t, composerBound{}, 1, tc.unit, tc.lead, tc.typed)
			if !uiContains(pad, tc.says) {
				t.Errorf("after typing %s the pad does not say %q.\nFrame: %q", tc.typed, tc.says, pad)
			}
			switch {
			case tc.want == 0 && lock != nil:
				t.Errorf("typing %s stored a lock of %d; it must be refused", tc.typed, lock.Value)
			case tc.want != 0 && lock == nil:
				t.Errorf("typing %s stored nothing, want %d", tc.typed, tc.want)
			case tc.want != 0 && lock.Value != tc.want:
				t.Errorf("typing %s stored %d, want %d: a typed digit was dropped", tc.typed, lock.Value, tc.want)
			}
		})
	}
}

// TestComposerAbsoluteFieldsNeverDropADigit is the same rule on the date and
// the height pads: nine digits are no date, and are not cut to one.
func TestComposerAbsoluteFieldsNeverDropADigit(t *testing.T) {
	const date, height = 0, 1
	if _, lock := driveComposerLockPad(t, composerBound{}, 2, date, "Date as YYYYMMDD", "20300101"); lock == nil {
		t.Fatal("control: a legal date was not stored")
	}
	if _, lock := driveComposerLockPad(t, composerBound{}, 2, date, "Date as YYYYMMDD", "203001011"); lock != nil {
		t.Errorf("nine digits were stored as the date %d", lock.Value)
	}
	if _, lock := driveComposerLockPad(t, composerBound{}, 2, height, "Block height", "9050000000"); lock != nil {
		t.Errorf("a ten digit height was stored as %d", lock.Value)
	}
	if _, lock := driveComposerLockPad(t, composerBound{}, 2, height, "Block height", "0000905000"); lock == nil || lock.Value != 905000 {
		t.Errorf("0000905000 stored %+v, want block 905000", lock)
	}
}

// TestComposerFullPadStillTakesABackspace, by touch: a tap on a grey digit key
// does nothing, and the backspace after it still works.
func TestComposerFullPadStillTakesABackspace(t *testing.T) {
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	frame, quit := runPadFrames(ctx, func() {
		composerDigitEntry(ctx, &descriptorTheme, "Path 1 lock", "How many days?", 3, composerDaysBandEcho)
	})
	defer quit()

	kbd := NewKeyboard(ctx, composerDigitKeys)
	_, ksz := kbd.Layout(ctx, &descriptorTheme)
	origin := image.Pt((sh2DisplaySize.X-ksz.X)/2, sh2DisplaySize.Y-8-ksz.Y)
	if _, minX, _ := padGeometry(ctx, sh2DisplaySize); minX != origin.X {
		t.Fatalf("the pad starts at x=%d, this test taps from x=%d", minX, origin.X)
	}
	at := func(r rune) image.Point {
		for _, row := range kbd.keys {
			for _, k := range row {
				if k.r == r {
					return origin.Add(k.pos).Add(kbd.widest.Div(2))
				}
			}
		}
		t.Fatalf("the pad has no key %q", r)
		return image.Point{}
	}
	f, ok := frame()
	tapKey := func(r rune) {
		t.Helper()
		if !ok {
			t.Fatal("the pad returned")
		}
		tap(&ctx.Router, f.d, at(r))
		f, ok = frame()
	}
	full := strings.Repeat("0", 3+composerDigitSlack)
	for _, r := range full {
		tapKey(r)
	}
	if !uiContains(f.txt, composerCopyTooManyDigits()) {
		t.Fatalf("%d digits do not fill the field.\nFrame: %q", len(full), f.txt)
	}
	tapKey('5')
	if uiContains(f.txt, full+"5") || !uiContains(f.txt, composerCopyTooManyDigits()) {
		t.Errorf("a digit was taken by a full field.\nFrame: %q", f.txt)
	}
	tapKey('⌫')
	if uiContains(f.txt, composerCopyTooManyDigits()) {
		t.Errorf("the backspace after a refused digit did nothing.\nFrame: %q", f.txt)
	}
	tapKey('5')
	if !uiContains(f.txt, full[1:]+"5") {
		t.Errorf("the freed place does not take a digit.\nFrame: %q", f.txt)
	}
}

// TestComposerFullPadFitsThePanel: the longest fragment the pad holds is drawn
// on one line, and the pad geometry gate covers the refusal under it.
func TestComposerFullPadFitsThePanel(t *testing.T) {
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	widest := strings.Repeat("0", 9+composerDigitSlack)
	sz := ctx.Styles.word.Measure(1<<20, "%s", widest)
	if budget := sh2DisplaySize.X - 50; sz.X > budget {
		t.Errorf("%d digits draw %d px wide in a %d px field", len(widest), sz.X, budget)
	}
}

func TestZeroWaitShowsMinimum(t *testing.T) {
	for _, s := range []string{"0", "00"} {
		for _, echo := range []func(string) (string, bool){composerDaysBandEcho, composerBlocksBandEcho} {
			want, _ := echo("")
			if got, ok := echo(s); ok || got != want {
				t.Errorf("zero wait: %q, want %q", got, want)
			}
			for _, valid := range []string{"1", "2"} {
				if _, ok := echo(valid); !ok {
					t.Errorf("refused %s", valid)
				}
			}
		}
	}
}
