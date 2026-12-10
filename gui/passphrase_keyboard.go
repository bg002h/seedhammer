package gui

import (
	"image"
	"math"
	"strings"
	"unicode/utf8"

	"seedhammer.com/gui/assets"
	"seedhammer.com/gui/op"
	"seedhammer.com/gui/widget"
)

// (R0 C-1/C-2: NO "fmt" — Layout uses widget.Labelf, not stdlib fmt; NO
// "seedhammer.com/gui/layout" — this widget references no layout.* symbol.)

// Passphrase keyboard pages (case-preserving, printable-ASCII).
const (
	ppPageLower   = "qwertyuiop\nasdfghjkl\nzxcvbnm"
	ppPageUpper   = "QWERTYUIOP\nASDFGHJKL\nZXCVBNM"
	ppPageSymbols = "1234567890\n-/:;()&$@\"\n.,?!'+=_#"
	// The 13 printable-ASCII symbols the first three pages omit.
	ppPageSymbols2 = "%*<>[]{}\n\\^`|~"
)

var ppPages = [4]string{ppPageLower, ppPageUpper, ppPageSymbols, ppPageSymbols2}

// ppPageCycleLabel[p] is the cap shown on page p (it names the NEXT page).
var ppPageCycleLabel = [4]string{"ABC", "?123", "#+=", "abc"}

type ppAction int

const (
	ppRune      ppAction = iota // commit k.r (space is ppRune with r==' ')
	ppPageCycle                 // page = (page+1) % len(ppPages)
	ppReveal                    // toggle revealed
	ppBackspace                 // delete last rune
	ppSettings                  // open the engraving settings screen
)

type ppKey struct {
	r      rune   // literal char for ppRune (case as-stored); 0 otherwise
	label  string // cap for special keys (page-cycle/space); "" → render %c r
	action ppAction
	pos    image.Point // top-left within the page grid
	size   image.Point // cell glyph extent (per-key; function row varies)
	clk    Clickable
}

// ppReadoutGap separates the masked readout from the key grid. See its use in
// Layout: the budget the readout is clamped to is MaxHeight - grid - this.
const ppReadoutGap = 8

type PassphraseKeyboard struct {
	Fragment string

	// MaxHeight bounds the whole block (readout + gap + grid). The readout's
	// height grows with the passphrase, so without a bound the block is simply
	// taller than the space the caller reserved -- and since it is bottom-
	// aligned and drawn by op.Layer ON TOP, the overflow silently covers
	// whatever is above it. Reserving a band in the CALLER cannot prevent this:
	// bottom alignment is Max.Y-size.Y, and CutTop leaves Max.Y untouched, so
	// the reservation does not move the block by even a pixel. The bound has to
	// reach the thing whose height varies. 0 means unbounded.
	MaxHeight   int
	page        int
	revealed    bool
	settingsReq bool // set by ppSettings, cleared by Settings()

	// seed marks a keyboard that takes a seed (NewSeedKeyboard and the
	// free-text keyboards): its readout is cleartext from the first character,
	// it has no reveal key, and Clear keeps it cleartext. Brian 2026-12-09: "A
	// user must be able to see a seed they type anywhere and everywhere.
	// Otherwise they will make a mistake." (design/FIX_seed_visible.md).
	seed bool

	pages [4][][]ppKey
	size  [4]image.Point

	row, col int
	inp      InputTracker
}

// NewPassphraseKeyboard builds the page grids (each = the page's letter/symbol
// rows + a shared-shape function row) with per-key positions, adapting
// NewKeyboard's cell-sizing + row-centering.
func NewPassphraseKeyboard(ctx *Context) *PassphraseKeyboard {
	return newPPKeyboard(ctx, false, false, false)
}

// NewSeedKeyboard is NewPassphraseKeyboard for a value that is a seed -- the
// hashlock phrase (design/FIX_seed_visible.md). The readout is cleartext from
// the first character and the function row has no reveal key (page-cycle,
// space, backspace). Passphrase keyboards are not seed keyboards: they keep
// their masked default and their `show` key.
func NewSeedKeyboard(ctx *Context) *PassphraseKeyboard {
	return newPPKeyboard(ctx, false, false, true)
}

// NewTextKeyboard is NewSeedKeyboard plus a newline key and the gear
// key that opens the engraving settings screen, for the free-text plate. It is
// a seed keyboard (design/FIX_seed_visible.md, D7): a seed phrase is typed into
// a free-text box, so its readout is cleartext and it has no show/hide key.
//
// The newline key is a PER-INSTANCE opt-in, not a fourth shared page entry,
// because PassphraseKeyboard is also NewAddressKeyboard and BIP-85 index
// entry, and passphrase.ValidatePassphrase rejects '\n' with ErrNonASCII -- an
// unconditional key would give the passphrase program a key that types
// something OK then refuses.
//
// The gear key is gated the same way, and for a sharper reason: a passphrase
// screen offering engraving settings is not merely useless, it is a defect
// (see TestGearIsNotOnThePassphraseKeyboard).
func NewTextKeyboard(ctx *Context) *PassphraseKeyboard {
	return newPPKeyboard(ctx, true, true, true)
}

// NewLineKeyboard is NewTextKeyboard WITHOUT the gear, for the Title and Footer
// fields.
//
// Those two screens are ftLineEntryFlow, which never calls Settings(): it has no
// engraving settings of its own and the values the gear edits belong to the
// plate, which the Text screen owns. Built as a text keyboard, the gear was
// drawn there, was tappable, and did NOTHING AT ALL -- a live-looking control
// that swallows the press, on the machine where the next thing the operator
// approves is cut into steel. Compare the newline key, which these screens do
// keep: it is also inherited, but pressing it produces an explicit error rather
// than silence, which is why it stays and the gear goes.
//
// Removing it, rather than wiring it up, is deliberate and NOT a placeholder:
// whether the Title and Footer screens should reach engraving settings is a
// question for the operator, and drawing a dead key is the one answer that is
// wrong under every outcome. See TestGearIsNotOnTheTitleOrFooterScreens.
func NewLineKeyboard(ctx *Context) *PassphraseKeyboard {
	return newPPKeyboard(ctx, true, false, true)
}

func newPPKeyboard(ctx *Context, newline, settings, seed bool) *PassphraseKeyboard {
	k := new(PassphraseKeyboard)
	k.seed = seed
	style := ctx.Styles.keyboard
	cell := style.Measure(math.MaxInt, "W") // uniform letter-cell glyph extent
	const margin = 2
	letterW := cell.X + 2*keyPadX + margin
	rowH := cell.Y + 2*keyPadY + margin

	for p := 0; p < len(ppPages); p++ {
		var rows [][]ppKey
		for _, line := range strings.Split(ppPages[p], "\n") {
			var row []ppKey
			for _, r := range line {
				row = append(row, ppKey{r: r, action: ppRune, size: cell})
			}
			rows = append(rows, row)
		}
		// Function row: page-cycle, space (a ppRune with r==' '), reveal, backspace.
		fr := []ppKey{
			{label: ppPageCycleLabel[p], action: ppPageCycle},
			{r: ' ', label: "space", action: ppRune},
			{label: "show", action: ppReveal}, // label re-derived from revealed in Layout
			{action: ppBackspace},
		}
		if seed {
			// A seed keyboard has no reveal key: its readout is always
			// cleartext. Removed, not hidden, so no dead control is drawn.
			fr = append(fr[:2], fr[3])
		}
		if newline {
			// APPENDED, never inserted: passphrase_keyboard_test.go:200 asserts
			// the reveal key (on a keyboard that has one) is at index 2, and that assertion is worth more
			// than the key ordering.
			//
			// Labelled "nl". NOT "\u21b5": measured, that rune is 0px wide in
			// ctx.Styles.keyboard, which leaves an 8px tap target a synthetic
			// touch test would still pass and a finger would not find.
			fr = append(fr, ppKey{r: '\n', label: "nl", action: ppRune})
		}
		if settings {
			// APPENDED for the same reason newline is: the reveal key's index
			// (on a keyboard that has one) is asserted, and that assertion is worth more than the key order.
			fr = append(fr, ppKey{action: ppSettings})
		}
		for i := range fr {
			fr[i].size = ppKeyExtent(ctx, fr[i], cell)
		}
		rows = append(rows, fr)

		// Position: letter rows use the uniform letterW; the function row uses
		// per-key widths. Each row is horizontally centered in maxw.
		maxw := 0
		for _, row := range rows[:len(rows)-1] {
			if w := len(row) * letterW; w > maxw {
				maxw = w
			}
		}
		if w := ppRowWidth(fr, margin); w > maxw {
			maxw = w
		}
		y := 0
		for ri, row := range rows {
			if ri < len(rows)-1 { // letter row (uniform letterW)
				w := len(row) * letterW
				x := (maxw - w) / 2
				for j := range row {
					row[j].pos = image.Pt(x+j*letterW+keyPadX, y+keyPadY)
					row[j].size = cell
				}
			} else { // function row (per-key widths)
				w := ppRowWidth(row, margin)
				x := (maxw - w) / 2
				for j := range row {
					cw := row[j].size.X + 2*keyPadX + margin
					row[j].pos = image.Pt(x+keyPadX, y+keyPadY)
					x += cw
				}
			}
			y += rowH
		}
		k.pages[p] = rows
		k.size[p] = image.Pt(maxw, y-margin)
	}
	k.Clear()
	return k
}

// NewAddressKeyboard builds a PassphraseKeyboard that renders its readout in
// cleartext (a public address is not a secret). k.revealed MUST be set AFTER
// NewPassphraseKeyboard: its trailing Clear() resets revealed to false, so
// setting it earlier would be overwritten.
func NewAddressKeyboard(ctx *Context) *PassphraseKeyboard {
	k := NewPassphraseKeyboard(ctx)
	k.revealed = true
	return k
}

// ppKeyExtent measures a function key's glyph extent (label, or the backspace icon).
func ppKeyExtent(ctx *Context, key ppKey, cell image.Point) image.Point {
	switch key.action {
	case ppBackspace:
		b := assets.KeyBackspace.Bounds()
		return image.Pt(b.Min.X*2+b.Dx(), cell.Y) // R0 I-1: include the Min.X margin (matches NewKeyboard gui.go:868)
	case ppSettings:
		b := assets.IconGear.Bounds()
		return image.Pt(b.Min.X*2+b.Dx(), cell.Y) // sized as ppBackspace is, above
	case ppReveal:
		// The reveal cap toggles "show"/"hide" at render time, so size the cell to
		// the WIDER of the two — else a wider label would overflow/clip its tap
		// target (exec-review M-1).
		w := ctx.Styles.keyboard.Measure(math.MaxInt, "%s", "show").X
		if h := ctx.Styles.keyboard.Measure(math.MaxInt, "%s", "hide").X; h > w {
			w = h
		}
		return image.Pt(w, cell.Y)
	default:
		lbl := key.label
		if lbl == "" {
			lbl = string(key.r)
		}
		return image.Pt(ctx.Styles.keyboard.Measure(math.MaxInt, "%s", lbl).X, cell.Y)
	}
}

func ppRowWidth(row []ppKey, margin int) int {
	w := 0
	for _, key := range row {
		w += key.size.X + 2*keyPadX + margin
	}
	return w
}

func (k *PassphraseKeyboard) Clear() {
	k.Fragment = ""
	k.page = 0
	k.revealed = k.seed // a seed keyboard stays cleartext; every other starts masked
	rows := k.pages[k.page]
	k.row = len(rows) / 2
	k.col = len(rows[k.row]) / 2
}

// Valid: backspace valid iff Fragment non-empty; everything else always.
func (k *PassphraseKeyboard) Valid(key ppKey) bool {
	if key.action == ppBackspace {
		return k.Fragment != ""
	}
	return true
}

// commit applies a key's action.
func (k *PassphraseKeyboard) commit(key ppKey) {
	switch key.action {
	case ppRune:
		k.Fragment += string(key.r) // NO ToUpper — case preserved
	case ppBackspace:
		if k.Fragment != "" {
			_, n := utf8.DecodeLastRuneInString(k.Fragment)
			k.Fragment = k.Fragment[:len(k.Fragment)-n]
		}
	case ppPageCycle:
		k.page = (k.page + 1) % len(ppPages)
		rows := k.pages[k.page]
		k.row = len(rows) / 2
		k.col = len(rows[k.row]) / 2
	case ppReveal:
		if !k.seed { // no seed keyboard draws this key; never mask a seed
			k.revealed = !k.revealed
		}
	case ppSettings:
		k.settingsReq = true
	}
}

// Settings reports and CLEARS a pending gear press. A latch rather than a
// callback, because Update already returns to a caller that owns the screen
// stack -- opening a screen from inside the keyboard's own update would nest
// frame loops.
func (k *PassphraseKeyboard) Settings() bool {
	req := k.settingsReq
	k.settingsReq = false
	return req
}

func (k *PassphraseKeyboard) keys() [][]ppKey { return k.pages[k.page] }

func (k *PassphraseKeyboard) Update(ctx *Context) bool {
	k.adjust()
	cur := k.keys()
	for i, row := range cur {
		for j := range row {
			key := &row[j]
			if k.Valid(*key) && key.clk.Clicked(ctx) {
				k.row, k.col = i, j
				k.commit(*key)
				return true
			}
		}
	}
	for {
		e, ok := k.inp.Next(ctx, ButtonFilter(Left), ButtonFilter(Right), ButtonFilter(Up), ButtonFilter(Down), ButtonFilter(Center), RuneFilter())
		if !ok {
			break
		}
		if e, ok := e.AsButton(); ok {
			if !e.Pressed {
				continue
			}
			cur = k.keys()
			switch e.Button {
			case Left:
				k.moveCol(-1)
			case Right:
				k.moveCol(+1)
			case Up:
				k.moveRow(-1)
			case Down:
				k.moveRow(+1)
			case Center:
				k.commit(cur[k.row][k.col])
				return true
			}
		}
		if e, ok := e.AsRune(); ok {
			// Cross-page, case-sensitive, no page switch.
			for _, page := range k.pages {
				for _, row := range page {
					for _, key := range row {
						if key.action == ppRune && key.r == e.Rune {
							k.commit(key)
							return true
						}
					}
				}
			}
		}
	}
	return false
}

func (k *PassphraseKeyboard) moveCol(d int) {
	row := k.keys()[k.row]
	next := k.col
	for {
		next = (next + d + len(row)) % len(row)
		if k.Valid(row[next]) {
			k.col = next
			k.adjust()
			return
		}
		if next == k.col { // full loop, none valid (shouldn't happen)
			return
		}
	}
}

func (k *PassphraseKeyboard) moveRow(d int) {
	rows := k.keys()
	n := len(rows)
	next := k.row
	for {
		next = (next + d + n) % n
		if k.adjustCol(next) {
			k.adjust()
			return
		}
		if next == k.row {
			return
		}
	}
}

// adjust / adjustCol: same nearest-valid-key logic as Keyboard (gui.go:1157-1209),
// over the ACTIVE page's grid (k.keys()), using ppKey.pos. No allowBackspace param
// (R0 I-2): Valid already excludes an empty-Fragment backspace, so the shared
// keyboard's allowBackspace plumbing is vestigial here.
func (k *PassphraseKeyboard) adjust() {
	rows := k.keys()
	dist := int(1e6)
	current := rows[k.row][k.col].pos
	found := false
	for i, row := range rows {
		for j, key := range row {
			if !k.Valid(key) {
				continue
			}
			d := key.pos.Sub(current)
			if d2 := d.X*d.X + d.Y*d.Y; d2 < dist {
				dist = d2
				k.row, k.col = i, j
				found = true
			}
		}
	}
	if !found {
		k.row = len(rows) - 1
		k.col = len(rows[k.row]) - 1
	}
}

func (k *PassphraseKeyboard) adjustCol(row int) bool {
	rows := k.keys()
	dist := int(1e6)
	found := false
	x := rows[k.row][k.col].pos.X
	for i, key := range rows[row] {
		if !k.Valid(key) {
			continue
		}
		found = true
		k.row = row
		d := rows[row][i].pos.X - x
		if d < 0 {
			d = -d
		}
		if d < dist {
			dist = d
			k.col = i
		}
	}
	return found
}

// Layout renders the masked/revealed readout above the active page's key grid.
// The returned image.Point is the COMBINED extent (readout + grid).
func (k *PassphraseKeyboard) Layout(ctx *Context, th *Colors) (op.Op, image.Point) {
	// Readout: masked '*'×len (default) or cleartext.
	shown := k.Fragment
	if !k.revealed {
		shown = strings.Repeat("*", utf8.RuneCountInString(k.Fragment))
	}
	// The readout wraps at the GRID width. Unbounded (math.MaxInt) it grows
	// wider than the grid, and since Layout reports max(readout, grid) as its
	// size while drawing the grid at x=0, a caller centring on that size slides
	// the GRID sideways. Measured, not reasoned: at 100 characters -- exactly
	// what passphrase.MaxLen permits -- the combined width reached 600px and
	// the grid's left edge landed at x=-60 on the 480px SeedHammer II panel,
	// taking q/a/z and the page-cycle key off the glass. Touch is the only
	// input the machine has, so those keys were simply gone. See
	// TestPassphraseKeyboardStaysOnPanel.
	// ppReadoutGap, package level since H5 §3: the phrase screen's geometry gate
	// measures the readout budget with the SAME number Layout divides by, rather
	// than a copy of it.
	// Clamp the readout to the height that actually exists, keeping the TAIL:
	// the tail is what was just typed, and it is the end of a passphrase that
	// an operator is checking as they enter it. Dropping the head is safe only
	// because the n/100 counter -- which this clamp is what keeps visible --
	// reports the true length, and the confirm screen shows the value whole.
	if k.MaxHeight > 0 {
		avail := k.MaxHeight - k.size[k.page].Y - ppReadoutGap
		w := k.size[k.page].X
		if ctx.Styles.word.Measure(w, "%s", shown).Y > avail {
			// Binary search the number of leading runes to drop. Height is
			// monotonic in that count, and Measure allocates nothing, so this
			// stays off the frame's allocation budget.
			r := []rune(shown)
			lo, hi := 0, len(r)
			for lo < hi {
				mid := (lo + hi) / 2
				if ctx.Styles.word.Measure(w, "%s", string(r[mid:])).Y > avail {
					lo = mid + 1
				} else {
					hi = mid
				}
			}
			shown = string(r[lo:])
		}
	}
	readoutOp, readoutSz := widget.Labelw(&ctx.B, ctx.Styles.word, k.size[k.page].X, th.Text, shown)

	gridY := readoutSz.Y + ppReadoutGap
	var content op.Op
	rows := k.keys()
	for i, row := range rows {
		for j, key := range row {
			valid := k.Valid(key)
			bgcol := th.Text
			col := th.Text
			active := false
			switch {
			case !valid:
				bgcol = mulAlpha(bgcol, theme.inactiveMask)
				col = bgcol
			case i == k.row && j == k.col:
				active = true
				col = th.Background
			}
			bgsz := key.size
			bgr := image.Rectangle{Max: bgsz}
			inpOp := op.Input(&ctx.B, &k.pages[k.page][i][j].clk).Clip(bgr)
			var keyOp op.Op
			var sz image.Point
			switch {
			case key.action == ppBackspace:
				icn := assets.KeyBackspace
				sz = image.Pt(bgsz.X, icn.Bounds().Dy())
				keyOp = op.Compose(op.Color(&ctx.B, col), op.Mask(&ctx.B, icn))
			case key.action == ppSettings:
				icn := assets.IconGear
				sz = image.Pt(bgsz.X, icn.Bounds().Dy())
				keyOp = op.Compose(op.Color(&ctx.B, col), op.Mask(&ctx.B, icn))
			case key.label != "" && key.action == ppReveal:
				lbl := "show"
				if k.revealed {
					lbl = "hide"
				}
				keyOp, sz = widget.Labelf(&ctx.B, ctx.Styles.keyboard, col, "%s", lbl)
			case key.label != "":
				keyOp, sz = widget.Labelf(&ctx.B, ctx.Styles.keyboard, col, "%s", key.label)
			default:
				keyOp, sz = widget.Labelf(&ctx.B, ctx.Styles.keyboard, col, "%c", key.r) // NO ToUpper
			}
			keyOp = keyOp.Offset(bgsz.Sub(sz).Div(2))
			bgr.Min.X -= keyPadX
			bgr.Max.X += keyPadX
			bgr.Min.Y -= keyPadY
			bgr.Max.Y += keyPadY
			bgOp := op.Color(&ctx.B, bgcol)
			var mask op.MaskOp
			if active {
				mask = op.RoundedRect2(&ctx.B, bgr, keyCornerRadius)
			} else {
				mask = op.RoundedOutline2(&ctx.B, bgr, keyCornerRadius, keyLineWidth)
			}
			btnOp := op.Layer(inpOp, keyOp, op.Compose(bgOp, mask)).Offset(key.pos.Add(image.Pt(0, gridY)))
			content = op.Layer(content, btnOp)
		}
	}
	combined := image.Pt(max(readoutSz.X, k.size[k.page].X), gridY+k.size[k.page].Y)
	full := op.Layer(content, readoutOp.Offset(image.Pt((combined.X-readoutSz.X)/2, 0)))
	return full, combined
}
