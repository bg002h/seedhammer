package gui

import (
	"testing"
	"time"

	"seedhammer.com/gui/widget"
	"seedhammer.com/md"
)

// composerWalk drives composerFlow on a machine with no payload.
type composerWalk struct {
	t     *testing.T
	ctx   *Context
	frame func() (string, bool)
	done  *bool
}

func newComposerWalk(t *testing.T) *composerWalk {
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	done := new(bool)
	frame, quit := runUI(ctx, func() {
		composerFlow(ctx, &descriptorTheme)
		*done = true
	})
	t.Cleanup(quit)
	return &composerWalk{t: t, ctx: ctx, frame: frame, done: done}
}

func (w *composerWalk) at(want string) string {
	w.t.Helper()
	got, ok := pumpUntil(w.frame, want, 24)
	if !ok {
		w.t.Fatalf("never reached %q.\nLast frame: %q", want, got)
	}
	return got
}

// take moves the highlight down n rows and presses forward; a negative n moves
// it up.
func (w *composerWalk) take(n int) {
	for ; n > 0; n-- {
		click(&w.ctx.Router, Down)
	}
	for ; n < 0; n++ {
		click(&w.ctx.Router, Up)
	}
	click(&w.ctx.Router, Button3)
}

func (w *composerWalk) back() { click(&w.ctx.Router, Button1) }

// replace answers the question before paths are replaced with a held button.
func (w *composerWalk) replace() {
	w.t.Helper()
	w.at("YOUR PATHS WILL BE REPLACED")
	press(&w.ctx.Router, Button3)
	w.frame()
	time.Sleep(confirmDelay)
	w.frame()
}

// template starts a wsh composition from preset row n and stops on its paths.
func (w *composerWalk) template(n int) {
	w.t.Helper()
	w.at("Which script?")
	w.take(1) // Taproot -> Segwit
	w.at("Start from?")
	w.take(n)
	w.at("Spend paths")
}

// TestComposerBlankRowStartsEmpty (F-524): "Build my own paths" left a chosen
// template's paths in place. It starts empty, every time. The way back to the
// paths already there is a row of its own, and that row is the one highlighted,
// so going back and forward again still loses nothing.
//
// MUTATION: return replace=false for the blank row in composerPresetPick, or
// open the picker on row 0.
func TestComposerBlankRowStartsEmpty(t *testing.T) {
	w := newComposerWalk(t)
	w.template(1) // plain-multisig
	w.at("Path 1: 2-of-3")

	w.back()
	if got := w.at("Start from?"); !uiContains(got, composerPresetKeepRow) {
		t.Fatalf("no row leads back to the paths already there.\nFrame: %q", got)
	}
	w.take(0)
	w.at("Path 1: 2-of-3")

	w.back()
	w.at("Start from?")
	w.take(-7) // to the first row, Build my own paths
	w.replace()
	if got := w.at("Add a spend path"); uiContains(got, "Path 1") {
		t.Errorf("%q kept the template's paths.\nFrame: %q", composerPresetBlankRow, got)
	}

	w.back()
	if got := w.at("Start from?"); uiContains(got, composerPresetKeepRow) {
		t.Errorf("with no paths there is nothing to keep, and the row is offered.\nFrame: %q", got)
	}
}

// TestComposerStartRowsFitThePanel: ChoiceScreen neither clips nor scrolls, so
// the longest form of the picker has to fit between the title and the lead.
func TestComposerStartRowsFitThePanel(t *testing.T) {
	assertChoiceLabelFits(t, composerPresetKeepRow)
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	rows := []string{composerPresetBlankRow, composerPresetKeepRow}
	for _, pr := range composerPresets(md.ComposeWsh) {
		rows = append(rows, pr.name)
	}
	h := 0
	for _, r := range rows {
		_, sz := widget.Label(&ctx.B, ctx.Styles.button, descriptorTheme.Text, r)
		h += sz.Y
	}
	if room := sh2DisplaySize.Y - 2*leadingSize; h > room {
		t.Errorf("%d rows draw %d px high in %d px", len(rows), h, room)
	}
}
