// package gui implements the SeedHammer controller user interface.
package gui

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"log"
	"math"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	qr "github.com/seedhammer/kortschak-qr"
	"seedhammer.com/address"
	"seedhammer.com/backup"
	"seedhammer.com/bezier"
	"seedhammer.com/bip32"
	"seedhammer.com/bip380"
	"seedhammer.com/bip39"
	"seedhammer.com/bspline"
	"seedhammer.com/codex32"
	"seedhammer.com/engrave"
	"seedhammer.com/font/constant"
	"seedhammer.com/font/sh"
	"seedhammer.com/gui/assets"
	"seedhammer.com/gui/layout"
	"seedhammer.com/gui/op"
	"seedhammer.com/gui/text"
	"seedhammer.com/gui/widget"
	"seedhammer.com/image/alpha4"
	"seedhammer.com/md"
	"seedhammer.com/nonstandard"
	"seedhammer.com/seal"
	"seedhammer.com/seedqr"
	slip39words "seedhammer.com/slip39"
	"seedhammer.com/sysw"
)

var ErrTooLarge = errors.New("backup: data does not fit plate")

// safetyMargin is the distance in mm that must be kept free of
// engraving.
const safetyMargin = 3

const (
	cornerRadius    = 5
	buttonPadX      = 6
	buttonPadY      = 1
	keyCornerRadius = 3
	keyLineWidth    = 1
	keyPadX         = 3
	keyPadY         = 4
)

type Context struct {
	// sysw is the systemwide payload session, or nil. See sysw_session.go.
	sysw *syswSession
	// syswBundleSeeds are cards taken from the payload, consumed by
	// bundleGatherFlow. Empty when none was offered or taken.
	//
	// A SLICE since S1: the supplied-md1 and Engrave Bundle paths still seed a
	// single "first card" and keep scanning, but the Build path takes the WHOLE
	// cosigner set from the payload — that is S1's deliverable — and every one
	// of those records has to reach the same offer() a scanned card takes.
	syswBundleSeeds []string
	Platform        Platform
	Styles          Styles
	Wakeup          time.Time
	Done            bool
	FrameCallback   func(op.Op)
	B               op.Buffer

	Router EventRouter

	// wipe is §10.2.4's residency seam, installed and uninstalled by
	// unlockSecretSession. See wipe_guard.go.
	wipe *wipeGuard

	// keepAwake holds off the screensaver for the current tick only -- Run
	// reads and clears it once per tick (run_flow.go), and it is ignored
	// while §10.2.4's timer is armed, so a screen can never use it to
	// postpone a wipe. Set by KeepAwake().
	keepAwake bool
}

func (c *Context) Frame(op op.Op) {
	if f := c.FrameCallback; f != nil {
		f(op)
	}
	c.B.Reset()
}

func NewContext(pl Platform) *Context {
	c := &Context{
		Platform: pl,
		Styles:   NewStyles(),
	}
	return c
}

func (c *Context) WakeupAt(t time.Time) {
	if c.Wakeup.IsZero() || t.Before(c.Wakeup) {
		c.Wakeup = t
	}
}

// KeepAwake holds off the screensaver for the current tick. F-93: a
// derivation produces no events, so without this the screensaver would park
// the flow permanently once idleTimeout is crossed mid-derivation.
func (c *Context) KeepAwake() {
	c.keepAwake = true
}

func (c *Context) Reset() {
	c.Wakeup = time.Time{}
	c.keepAwake = false
	// Immediately wake up to process remaining events.
	if c.Router.Reset() {
		c.Wakeup = time.Now()
	}
}

type InputTracker struct {
	Pressed [MaxButton]bool
	clicked [MaxButton]bool
	repeats [MaxButton]time.Time
}

func (t *InputTracker) Next(c *Context, filters ...Filter) (Event, bool) {
	now := time.Now()
	for _, btn := range []Button{Up, Down, Right, Left} {
		if !t.Pressed[btn] {
			t.repeats[btn] = time.Time{}
			continue
		}
		wakeup := t.repeats[btn]
		if wakeup.IsZero() {
			wakeup = now.Add(repeatStartDelay)
		}
		repeat := !now.Before(wakeup)
		if repeat {
			wakeup = now.Add(repeatDelay)
		}
		t.repeats[btn] = wakeup
		c.WakeupAt(wakeup)
		if repeat {
			return ButtonEvent{Button: btn, Pressed: true}.Event(), true
		}
	}

	e, ok := c.Router.Next(filters...)
	if !ok {
		return Event{}, false
	}
	if e, ok := e.AsButton(); ok {
		if int(e.Button) < len(t.clicked) {
			t.clicked[e.Button] = !e.Pressed && t.Pressed[e.Button]
			t.Pressed[e.Button] = e.Pressed
		}
	}
	return e, true
}

const widestWord = "TOMORROW"

type program int

const (
	backupWallet program = iota
	// engravePassphrase is position 2 of 7 (spec D7/§6). Inserted here, not
	// appended, so bip85Derive stays the last navigable program and the
	// wrap/pager sites keyed to it need no change.
	engravePassphrase
	// engraveText is position 3 of 8 (spec 7.2). Inserted here, not appended,
	// so bip85Derive stays the last navigable program and the wrap/pager sites
	// keyed to it need no change.
	engraveText
	engraveXpub
	engraveBundle
	engraveSingleSig
	engraveMultisig
	// walletPolicy is the 10th navigable program (plan D5), and since the
	// composer it has TWO doors: prove a wallet policy that came from OUTSIDE
	// this device, or "Build a new policy" and AUTHOR one here. It is still not
	// a rename of Multisig and still not an extension of Bundle.
	//
	// WHY IT IS ITS OWN PROGRAM. Engrave Bundle can already gather and engrave a
	// supplied md1; what it cannot do is PROVE it. Its review screen reads
	// "N cards verified" plus a per-card label, which says the chunks reassembled
	// and nothing about which wallet the operator is about to commit to steel.
	// Engrave Multisig proves more, but its question is "am I in this policy",
	// not "is this the right policy", and it can author exactly one shape: a
	// sortedmulti k-of-n under wsh, sh(wsh) or sh, from a seed.
	//
	// THE OLD SENTENCE HERE IS RETIRED, NOT MOVED. It said that bolting proof
	// onto either program "would drag a seed requirement or a plate census into
	// a flow that needs neither". This program now takes a seed and cuts a plate
	// census itself, by C12 and C10, so the sentence became false the day the
	// composer landed. A stale premise left standing under a heading that reads
	// as reasoning is the defect this rewrite exists to avoid, not a wording
	// preference.
	//
	// What it authors is what Multisig Build cannot: arbitrary tr and wsh
	// policies as an ordered list of spend paths, with locks, hashlocks and
	// key-less paths (SPEC_wallet_policy_composer.md). C7 deprecates Multisig
	// Build in its favour BY COMMENT ONLY, with no enforcement.
	//
	// INSERTED mid-enum, not appended, per the house rule on loadPayload just
	// below: this program is UNCONDITIONAL, so bip85Derive stays the bound
	// StartScreen.lastNav() returns and unlockPayload stays the conditional
	// last. Appending it would put an unconditional program after a conditional
	// one and break that bound.
	//
	// Placed beside the other ENGRAVE programs rather than after Load Payload:
	// the carousel reads as a list of things to make, and a utility sitting
	// between two of them is a seam an operator has to step over.
	walletPolicy
	// engraveTransaction cuts an already-signed Bitcoin transaction to steel:
	// mt1 strings as packed TEXT plates, or the raw bytes as QR plates
	// (gui/transaction.go). Inserted mid-enum per the house rule on
	// unconditional programs, before loadPayload, so bip85Derive stays the
	// bound StartScreen.lastNav() returns and unlockPayload stays the
	// conditional last. Placed beside the other ENGRAVE programs: the
	// carousel reads as a list of things to make.
	engraveTransaction
	// loadPayload is UNCONDITIONAL and therefore inserted mid-enum per the house
	// rule, before bip85Derive, so bip85Derive stays the bound StartScreen.lastNav
	// returns and unlockPayload stays the last navigable program. Two
	// conditionally-visible trailing entries cannot both be expressed as one
	// bound, which is why this one is always shown and reports an empty region
	// itself. It is NOT the Sealed Payload: different container, different
	// region, and that one is frozen except for the v2 amendment (S1b §14.11).
	loadPayload
	bip85Derive
	// unlockPayload is APPENDED, not inserted, and it is the one program whose
	// visibility is CONDITIONAL (§10.1: absent payload -> the feature is
	// invisible). For an unconditional program the house rule is the opposite —
	// insert mid-enum so bip85Derive stays the boundary — but for a conditional
	// one the calculus inverts: inserted mid-enum, conditional visibility means
	// the carousel must SKIP an interior index in both wrap directions, and
	// layoutMainPager fills dot int(page), which would then point at the wrong
	// dot. Appended, the whole conditionality collapses to one runtime bound:
	// StartScreen.lastNav.
	unlockPayload
	qaProgram
)

// Compile-time guard (t5-M1): unlockPayload MUST remain the LAST navigable
// program, immediately before the non-navigable qaProgram. It is CONDITIONALLY
// shown (§10.1) -- StartScreen.lastNav() is bip85Derive when no payload is
// present and unlockPayload when one is -- which is exactly why it must be
// last: the wrap and pager sites take lastNav as a BOUND, and a bound only
// works if the conditional entry is at the END of the range. Several sites are
// keyed to it (the StartScreen prog wrap at m.prog>m.lastNav(), the
// npage/npages bounds, layoutMainPlates' case list). If a future program is
// inserted between unlockPayload and qaProgram (or qaProgram is reordered)
// without updating those lockstep sites, this array length is no longer 1 (or
// underflows negative) and the build fails. Keep these in lockstep.
var _ [1]struct{} = [qaProgram - unlockPayload]struct{}{}

type richText struct {
	Content op.Op
	Y       int
}

func (r *richText) Add(b *op.Buffer, style text.Style, width int, col color.RGBA, str string) {
	r.Addf(b, style, width, col, "%s", str)
}

func (r *richText) Addf(b *op.Buffer, style text.Style, width int, col color.RGBA, format string, args ...any) {
	m := style.Face.Metrics()
	offy := r.Y + m.Ascent.Ceil()
	lheight := style.LineHeight()
	l := &text.Layout{
		MaxWidth: width,
		Style:    style,
	}
	for {
		g, ok := l.Next(format, args...)
		if !ok {
			break
		}
		if g.Rune == '\n' {
			offy += lheight
			continue
		}
		off := image.Pt(g.Dot.Round(), offy)
		r.Content = op.Layer(
			r.Content,
			op.Compose(
				op.Color(b, col),
				op.Glyph(b, style.Face, g.Rune),
			).Offset(off),
		)
	}
	r.Y = offy + m.Descent.Ceil()
}

// deriveSeedHook hands over the 64-byte BIP-39 seed at the moment it is
// allocated, immediately AFTER `defer clear(seed)` is registered (in
// bip32.MasterKey, which deriveMasterKey hands this hook to), so a test
// holds the SAME backing array the defer will zero and can read it after
// deriveMasterKey returns. nil in production.
//
// It exists because the seed is a local of a function that returns neither it
// nor anything aliasing it, so no caller can observe the wipe -- which is
// exactly why the wipe was deletable with the whole suite green (F-94). This is
// the seam F-94's own entry specifies ("a var deriveSeedHook func([]byte) fired
// beside seed := bip39.MnemonicSeed(...) would do the same for the seed, with
// no unsafe"), and the same in-file style as bip85PkeyHook and
// unlockMnemonicParsedHook.
var deriveSeedHook func([]byte)

// deriveMasterKeyHook hands over the derived BIP-32 master key on the success
// path, so a test can assert the CALLER zeroed it. nil in production.
//
// The key is deriveMasterKey's return value, so this function cannot scrub it;
// both callers do (masterFingerprintFor through bip32.MasterFingerprint's
// `defer mk.Zero()`, and SeedScreen's validity probe), and neither was pinned
// (F-94). One seam covers both because
// there is exactly one place a master key is derived.
var deriveMasterKeyHook func(*hdkeychain.ExtendedKey)

func deriveMasterKey(m bip39.Mnemonic, net *chaincfg.Params, password string) (*hdkeychain.ExtendedKey, bool) {
	// The derivation, and the wipe of the 64-byte BIP-39 seed on every exit,
	// live in bip32.MasterKey so the backup package shares them (F-702 F5).
	// deriveSeedHook is handed through and fires there, right after the wipe
	// is deferred, exactly as it did here. The returned key is the CALLER's to
	// Zero -- this function cannot, it is the return value.
	mk, ok := bip32.MasterKey(m, net, password, deriveSeedHook)
	if !ok {
		// NewMaster rejected the seed (1 in 2^127, see bip32.MasterKey); the
		// key is nil, the same (nil, false) as before the move.
		return nil, false
	}
	if deriveMasterKeyHook != nil {
		deriveMasterKeyHook(mk)
	}
	return mk, true
}

type ErrorScreen struct {
	Title string
	Body  string
	w     Warning
	ok    Clickable
	// back dismisses exactly as `ok` does. It is a second Clickable rather than
	// `ok.AltButton = Button1` because a NavButton is also the TOUCH target: an
	// AltButton has no drawn region, so it would leave the affordance invisible
	// and untappable, which is most of what F-440 was.
	back Clickable
}

// Layout draws the modal and reports whether it was dismissed.
//
// BACK DISMISSES, AND SAYS SO (F-440, from the bench 2026-08-29). This bound
// `ok` to Button3 and nothing else, so the back button was wired to nothing on
// every dismiss-only modal in the firmware -- 143 showError/showNotice call
// sites, all reached through here. EventRouter.Reset discards a head event no
// filter matched, so the presses were not queued either; they were dropped,
// frame after frame, in silence. An operator who backed out of an engrave met
// "Bundle Incomplete" (gui/bundle_flow.go) and reported the device hung.
// Measured before the fix: thirty Button1 presses changed nothing, and one
// Button3 press dismissed it.
//
// WHY THIS IS SAFE AT ALL 143, and it was checked rather than assumed: this
// function returns ONE boolean, carrying no "which button", and all five of its
// caller loops are `if dismissed { return/break }`. There is exactly one exit
// and it leads to exactly one place, so BACK cannot skip anything -- there is
// nothing to skip. Every screen that must FORCE an acknowledgment is a
// ConfirmWarningScreen instead: a different type, with a cancel/confirm pair and
// a hold-to-confirm delay, and untouched here.
//
// IT SHORT-CIRCUITS, AND THAT IS DELIBERATE -- it consumes at most ONE click.
// Draining both unconditionally looked tidier and was wrong: the router is a
// single queue whose head is consumed by the first matching filter, so a frame
// that polled `ok` and then `back` swallowed a Button1 press queued BEHIND the
// dismissing Button3 -- a press meant for the screen underneath. Measured:
// TestRecoverRejectsNonCodex32 enqueues `Button3, Button3, Button1` (OK the
// entry, dismiss the modal, Back out of recovery) and hung forever, because the
// modal ate the Back that was to leave the flow. So a pending event is LEFT for
// whoever comes next, which is also why this returns before ctx.Frame and
// therefore before Router.Reset: nothing is discarded on the way out.
func (s *ErrorScreen) Layout(ctx *Context, th *Colors, dims image.Point) (op.Op, bool) {
	s.ok.Button = Button3
	s.back.Button = Button1
	if s.ok.Clicked(ctx) || s.back.Clicked(ctx) {
		return op.Op{}, true
	}
	nav, _ := layoutNavigation(&ctx.B, th, dims,
		NavButton{Clickable: &s.back, Style: StyleSecondary, Icon: assets.IconBack},
		NavButton{Clickable: &s.ok, Style: StylePrimary, Icon: assets.IconCheckmark},
	)
	content := s.w.Layout(ctx, th, dims, s.Title, s.Body)
	return op.Layer(nav, content), false
}

type ConfirmWarningScreen struct {
	Title string
	Body  string
	Icon  image.RGBA64Image

	cancelBtn  Clickable
	confirmBtn Clickable
	pressed    bool
	warning    Warning
	confirm    ConfirmDelay
	// read is set once the end of the body was on the panel.
	read bool
}

type Warning struct {
	scroll  int
	txtclip int
	// more is whether the last Layout left a part of the body below the panel.
	more bool

	// F-208 / R-I: the on-screen scroll arrows. Bound to Up/Down so they
	// inherit pointer routing (gui/widget.go:70) and press-and-hold
	// auto-repeat (gui/widget.go:48) for free -- "Scrolling itself needs no
	// new machinery" (SPEC_s6b_pre_flash_cycle.md §5 point 4). The SH2 has no
	// directional buttons (gui/modal_fits_test.go), so these Clickables' own
	// op.Input regions, drawn in Layout, are the only way an Up/Down event
	// can ever originate on real hardware.
	arrowUp   Clickable
	arrowDown Clickable
}

type ConfirmResult int

const (
	ConfirmNone ConfirmResult = iota
	ConfirmNo
	ConfirmYes
)

type ConfirmDelay struct {
	timeout time.Time
}

func (c *ConfirmDelay) Start(ctx *Context, delay time.Duration) {
	c.timeout = time.Now().Add(delay)
}

func (c *ConfirmDelay) Progress(ctx *Context) float32 {
	if c.timeout.IsZero() {
		return 0.
	}
	now := time.Now()
	d := c.timeout.Sub(now)
	if d <= 0 {
		return 1.
	}
	ctx.Platform.Wakeup()
	return 1. - float32(d.Seconds()/confirmDelay.Seconds())
}

const confirmDelay = 1 * time.Second

func (w *Warning) Layout(ctx *Context, th *Colors, dims image.Point, title, txt string) op.Op {
	bodyClip := warningBodyClip(dims)
	body, bodysz := widget.Labelw(&ctx.B, ctx.Styles.body, bodyClip.Dx(), th.Text, txt)
	w.txtclip = bodyClip.Dy()

	// GATE 5.1 / R-E, R-D: checked against the PANEL (dims.Y), not
	// bodyClip.Dy(). fadeClip stays a stubbed no-op in this cycle (R-E), so
	// the body is not actually clipped to bodyClip -- `maxScroll > 0` and
	// `bodysz.Y > bodyClip.Dy()` both disagree with what the panel really
	// shows (REQUIREMENTS_s6b_pre_flash_cycle.md R-E,
	// SPEC_s6b_pre_flash_cycle.md §5.1).
	//
	// ONE PREDICATE PER DIRECTION, not one for both (§5.1, normative): a
	// single shared predicate renders an arrow pointing at content that does
	// not exist on its own side -- the up arrow at scroll==0, the down arrow
	// at max scroll -- a false claim under R-D, and it is the same failure
	// that killed the original arrow proposal. Tapping the up arrow at
	// scroll==0 also visibly does nothing (scroll clamps to 0), teaching the
	// operator the arrows don't work, which discredits the down arrow at the
	// moment it matters.
	//
	// showUp needs no geometry and so cannot drift with the fadeClip stub.
	// showDown is COUPLED to that stub and must be revisited when the real
	// clip mask is restored.
	showUp := scrollArrowUpVisible(w.scroll)
	showDown := scrollArrowDownVisible(bodyClip, bodysz, dims, w.scroll)

	w.arrowUp.Button = Up
	w.arrowDown.Button = Down
	// Each handler is gated on its OWN direction's predicate, exactly as
	// P5 gated both handlers on the shared one -- unlike Button1-3/Center,
	// Up/Down have no physical button on this hardware to route around the
	// gate, so there is no SeedScreen-style "guard the handler, not only the
	// layout" hazard here (gui.go, SeedScreen.Draw's editBtn comment) for
	// this Button pair.
	if showUp && w.arrowUp.Clicked(ctx) {
		w.scroll -= w.txtclip / 2
	}
	if showDown && w.arrowDown.Clicked(ctx) {
		w.scroll += w.txtclip / 2
	}
	// I1 (S6b whole-diff review): when a direction hides, this frame's op
	// tree carries no input region for it (the `if showX { ... }` guards
	// below), so the router can never again deliver that Clickable's
	// release -- EventRouter.Events looks up the pressed tag's bounds in
	// THIS frame, finds nothing (the region is gone), nils the tag, and
	// Reset() discards the eventual release event because no filter is
	// left to protect it (gui/event.go). Without this, w.arrowDown.Pressed
	// stays true forever, and press-and-hold's own auto-repeat
	// (gui/widget.go's Clickable.Next) later fires with no finger on the
	// panel the moment the arrow reappears -- pinning every overflowing
	// safety modal at full scroll
	// (TestI1StaleArrowPressGhostRepeatsWithNoFinger, scroll_arrows_test.go).
	//
	// BOTH fields, not just Pressed: Next's own repeat-check reads c.repeat
	// (the next scheduled auto-repeat wakeup) as soon as Pressed is next
	// true, with no requirement that IT was the call that set Pressed --
	// clearing only Pressed here left c.repeat holding the ORIGINAL hold's
	// wakeup, long since passed, so the very next GENUINE tap on the
	// recovered arrow (a real press then a quick release, not a hold) read
	// that stale, overdue wakeup on the press and fired once immediately as
	// an "overdue repeat", then fired AGAIN on its own release -- one tap,
	// two scrolls (TestI1FreshTapAfterRecoveryScrollsExactlyOnce). Zeroing
	// c.repeat here is the same invariant Next() itself restores after a
	// REAL release (`if !c.Pressed { c.repeat = time.Time{} }`) -- this is
	// that invariant, applied where Next() cannot reach because it is never
	// called while hidden.
	if !showUp {
		w.arrowUp.Pressed = false
		w.arrowUp.repeat = time.Time{}
	}
	if !showDown {
		w.arrowDown.Pressed = false
		w.arrowDown.repeat = time.Time{}
	}

	maxScroll := bodysz.Y - (bodyClip.Dy() - 2*scrollFadeDist)
	if w.scroll > maxScroll {
		w.scroll = maxScroll
	}
	if w.scroll < 0 {
		w.scroll = 0
	}
	w.more = scrollArrowDownVisible(bodyClip, bodysz, dims, w.scroll)
	body = body.Offset(image.Pt(bodyClip.Min.X, bodyClip.Min.Y+scrollFadeDist-w.scroll))
	body = fadeClip(&ctx.B, body, image.Rectangle(bodyClip))

	titleOp, _ := layoutTitle(ctx, dims.X, th.Text, title)

	var arrows op.Op
	if showUp || showDown {
		centerX := bodyClip.Min.X + bodyClip.Dx()/2
		var arrowOps []op.Op
		if showUp {
			topChip := image.Rectangle{
				Min: image.Pt(centerX-arrowChipWidth/2, bodyClip.Min.Y),
				Max: image.Pt(centerX-arrowChipWidth/2+arrowChipWidth, bodyClip.Min.Y+scrollFadeDist),
			}
			arrowOps = append(arrowOps, scrollArrow(&ctx.B, th, topChip, &w.arrowUp, assets.ArrowUp))
		}
		if showDown {
			bottomChip := image.Rectangle{
				Min: image.Pt(centerX-arrowChipWidth/2, bodyClip.Max.Y-scrollFadeDist),
				Max: image.Pt(centerX-arrowChipWidth/2+arrowChipWidth, bodyClip.Max.Y),
			}
			arrowOps = append(arrowOps, scrollArrow(&ctx.B, th, bottomChip, &w.arrowDown, assets.ArrowDown))
		}
		arrows = op.Layer(arrowOps...)
	}

	return op.Layer(
		arrows,
		body,
		titleOp,
		op.Color(&ctx.B, th.Background),
	)
}

// warningBodyClip is Warning.Layout's body clip rectangle, factored out so it
// has a name a test can call directly. P5 (SPEC_s6b_pre_flash_cycle.md §5
// point 2, IMPLEMENTATION_PLAN_s6b.md "must not change body width from 417")
// must not change its width: R-I's decoupling of F-192's modal-fit sweep from
// the arrows depends on it staying 417, and a change here would void that
// sweep's measurements.
func warningBodyClip(dims image.Point) image.Rectangle {
	const btnMargin = 4
	const boxMargin = 6
	btnOff := assets.NavBtnPrimary.Bounds().Dx() + btnMargin
	return image.Rectangle{
		Min: image.Pt(boxMargin, leadingSize),
		Max: image.Pt(dims.X-btnOff, dims.Y-boxMargin),
	}
}

// arrowChipWidth is the visible background chip's width (SPEC_s6b_pre_flash_-
// cycle.md §5 point 3: "The chip is opaque and mandatory"). Its height is
// exactly scrollFadeDist:
// GATE 5.3 depends on the chip never reaching past the fade band into the
// window where legitimate body text draws (bodyClip.Min.Y+scrollFadeDist ..
// bodyClip.Max.Y-scrollFadeDist).
const arrowChipWidth = 36

// arrowTouchPad grows the invisible touch target past the visible chip on
// every side -- R-I constraint 2: "a 15x9 icon needs a finger-sized target
// behind it," the same way op.Input(buf, t).Clip(...) already separates a nav
// button's touch region from its drawn mask.
const arrowTouchPad = 12

// scrollArrowUpVisible is GATE 5.1's UP predicate (SPEC_s6b_pre_flash_cycle.md
// §5.1, normative): `w.scroll > 0`. There is content above the drawn body
// iff the body has been scrolled down from the top at all -- true regardless
// of the fadeClip stub, which is why this needs no geometry input and cannot
// drift with it (unlike scrollArrowDownVisible below).
func scrollArrowUpVisible(scroll int) bool {
	return scroll > 0
}

// scrollArrowDownVisible is GATE 5.1's DOWN predicate
// (SPEC_s6b_pre_flash_cycle.md §5.1, normative):
// `bodyClip.Min.Y + scrollFadeDist + bodysz.Y - w.scroll > dims.Y`, i.e.
// content is off the PANEL, not merely past bodyClip. See the R-E comment at
// its call site in Warning.Layout: this predicate is COUPLED to the
// stubbed-no-op fadeClip and must be revisited when the real clip mask is
// restored.
func scrollArrowDownVisible(bodyClip image.Rectangle, bodysz, dims image.Point, scroll int) bool {
	return bodyClip.Min.Y+scrollFadeDist+bodysz.Y-scroll > dims.Y
}

// scrollArrow draws one F-208 scroll arrow: an opaque background chip (R-I:
// "without a background they can land on a glyph"), the icon centred in it,
// and an invisible touch target larger than either. NOT routed through
// layoutNavigation -- Up and Down sort before Button1 in the Button enum, and
// layoutNavigation indexes clk.Button-Button1 into a [3]int, which goes
// negative for either.
func scrollArrow(buf *op.Buffer, th *Colors, chip image.Rectangle, clk *Clickable, icon image.Image) op.Op {
	touch := chip.Inset(-arrowTouchPad)
	iconSz := icon.Bounds().Size()
	iconPos := chip.Min.Add(image.Pt((chip.Dx()-iconSz.X)/2, (chip.Dy()-iconSz.Y)/2))
	return op.Layer(
		op.Input(buf, clk).Clip(touch),
		op.Compose(op.Color(buf, th.Text), op.Mask(buf, icon).Offset(iconPos)),
		op.Compose(op.Color(buf, th.Background), op.RoundedRect2(buf, chip, cornerRadius)),
	)
}

func (s *ConfirmWarningScreen) Layout(ctx *Context, th *Colors, dims image.Point) (op.Op, ConfirmResult) {
	cancelBtn := s.cancelBtn.For(Button1)
	confirmBtn := s.confirmBtn.For(Button3, Center)
	if cancelBtn.Clicked(ctx) {
		return op.Op{}, ConfirmNo
	}
	// Until the end of the text was on the panel, the button scrolls to it and
	// confirms nothing.
	content := s.warning.Layout(ctx, th, dims, s.Title, s.Body)
	s.read = s.read || !s.warning.more
	for {
		if _, ok := confirmBtn.Next(ctx); !ok {
			break
		}
		if confirmBtn.Pressed != s.pressed {
			s.pressed = confirmBtn.Pressed
			switch {
			case !s.pressed:
				s.confirm = ConfirmDelay{}
			case s.read:
				s.confirm.Start(ctx, confirmDelay)
			default:
				s.warning.scroll += s.warning.txtclip / 2
				ctx.Platform.Wakeup()
			}
		}
	}
	progress := s.confirm.Progress(ctx)
	if progress == 1 {
		return op.Op{}, ConfirmYes
	}
	icon := s.Icon
	if !s.read {
		icon = assets.IconRight
	}
	nav, _ := layoutNavigation(&ctx.B, th, dims, []NavButton{
		{Clickable: cancelBtn, Style: StyleSecondary, Icon: assets.IconBack},
		{Clickable: confirmBtn, Style: StylePrimary, Icon: icon, Progress: progress},
	}...)
	return op.Layer(nav, content), ConfirmNone
}

type ProgressImage struct {
	Progress float32
	Src      image.RGBA64Image
}

func (p *ProgressImage) Op(buf *op.Buffer) op.MaskOp {
	return op.ParamImageMask(buf, progressImageGen, []any{p.Src}, []uint32{math.Float32bits(p.Progress)})
}

func (p *ProgressImage) At(x, y int) color.Color {
	return p.RGBA64At(x, y)
}

func (p *ProgressImage) RGBA64At(x, y int) color.RGBA64 {
	b := p.Bounds()
	c := b.Max.Add(b.Min).Div(2)
	d := image.Pt(x, y).Sub(c)
	angle := float32(math.Atan2(float64(d.X), float64(d.Y)))
	angle = math.Pi - angle
	if angle > 2*math.Pi*p.Progress {
		return color.RGBA64{}
	}
	return p.Src.RGBA64At(x, y)
}

func (p *ProgressImage) ColorModel() color.Model {
	return p.Src.ColorModel()
}

func (p *ProgressImage) Bounds() image.Rectangle {
	return p.Src.Bounds()
}

var progressImageGen = op.RegisterParameterizedImage(func() op.ParameterizedImage {
	img := new(ProgressImage)
	return func(args []uint32, refs []any) image.Image {
		img.Src = refs[0].(image.RGBA64Image)
		img.Progress = math.Float32frombits(args[0])
		return img
	}
})

func NewErrorScreen(err error) *ErrorScreen {
	switch {
	case errors.Is(err, ErrTooLarge):
		return &ErrorScreen{
			Title: "Too Large",
			Body:  "The descriptor cannot fit any plate size.",
		}
	default:
		return &ErrorScreen{
			Title: "Error",
			Body:  err.Error(),
		}
	}
}

func validateDescriptor(params engrave.Params, desc *bip380.Descriptor) ([]string, []Plate, error) {
	enc := desc.Encode()
	qrc, err := qr.Encode(desc.EncodeNoChecksum(), qr.L)
	if err != nil {
		return nil, nil, err
	}
	const qrScale = 3
	type textEngraving struct {
		Label     string
		Paragraph backup.Paragraph
	}

	engravings := []textEngraving{
		{
			"TEXT + QR",
			backup.Paragraph{Text: enc, QR: qrc, QRScale: qrScale},
		},
		{
			"TEXT ONLY",
			backup.Paragraph{Text: enc},
		},
		{
			"QR ONLY",
			backup.Paragraph{QR: qrc, QRScale: qrScale},
		},
	}
	var validLabels []string
	var validEngravings []Plate

	var lastErr error
	title := ""
	if descriptorOnTestNetwork(desc) {
		title = testNetworkTitle
	}
	for _, e := range engravings {
		descPlate := backup.Text{
			Paragraphs: []backup.Paragraph{e.Paragraph},
			Font:       sh.Font,
			Title:      title,
		}
		if plateMarkHook != nil {
			plateMarkHook(descPlate.Title, descPlate.Footer)
		}
		plan, err := backup.EngraveText(params, descPlate)
		if err != nil {
			lastErr = err
			continue
		}
		plate, err := toPlate(plan, params)
		if err != nil {
			lastErr = err
			continue
		}
		validLabels = append(validLabels, e.Label)
		validEngravings = append(validEngravings, plate)
	}
	if len(validEngravings) == 0 {
		return nil, nil, lastErr
	}
	return validLabels, validEngravings, nil
}

type Plate struct {
	// Duration is the plate's whole tick count -- uint64, not uint, because
	// the firmware target is 32 bits and the widest real plate is past
	// MaxUint32. See bspline.Attributes.Duration for the measurements.
	Duration uint64
	Spline   bspline.Curve
	// Conf is the motion config the Spline was PLANNED with, snapshotted so the
	// run cannot disagree with the plan.
	//
	// The per-knot tick counts in Spline already encode the velocity, so the cut
	// itself is governed by the plan whatever the platform says later. The
	// resume-after-interruption path is the exception: it has to synthesise
	// catch-up motion, and reading the platform for that would compute it at a
	// different feed than the plate was planned at. Harmless while there is one
	// immutable config in the system; wrong the moment a feed is selectable.
	//
	// A ZERO Conf IS A PROGRAMMING ERROR, and a loud one: Jerk=0 divides by zero
	// inside SafePointer.Resume, i.e. mid-job with the needle down. toPlate
	// always sets it, so the only way there is a hand-built Plate literal. Not
	// hypothetical -- one in gui_test.go did exactly that and panicked the suite
	// the first time this field existed. Deliberately NOT defended by falling
	// back to the platform's config: that would restore the silent plan/run
	// divergence this field exists to remove, and a quiet wrong feed is worse
	// than a crash.
	Conf engrave.StepperConfig
	// id identifies this plate to gui/engraved_hook.go, and is ZERO for every
	// plate that did not come from validateMdmk.
	//
	// AN ID AND NOT THE TEXT, deliberately and permanently. Putting the
	// md1/mk1/ms1 string here would be the obvious way to let a walk report
	// what was engraved, and it would break §10.2.2: unlock_session.go clears
	// the decrypted record BEFORE building the engrave screen precisely because
	// this struct carries nothing the record can be read back out of -- geometry
	// and, since this field, a number. A string field would hold
	// seed-derived text -- unwipeable, since Go strings cannot be zeroed -- for
	// the whole ~21-minute cut, and the comment defending that clear would
	// quietly have become false. A number carries nothing.
	//
	// Unexported because nothing outside this package may set it: an id the
	// hook never announced would be attributed to whatever string was announced
	// last, which is exactly the mis-attribution the id exists to prevent.
	id uint64
}

// plateTextSeq numbers the plates validateMdmk builds, so a finished plate can
// be matched to the string it rendered.
//
// Monotonic and never reused, because the failure it guards is silent:
// recycling an id would let a plate cut an hour ago claim a string validated
// since. uint64 at one increment per engraving variant per validated string
// cannot wrap in any life this machine has.
var plateTextSeq uint64

func engraveSeed(params engrave.Params, m bip39.Mnemonic, mfp uint32) (Plate, error) {
	return engraveSeedTitled(params, m, mfp, "")
}

// seedPlateHook is a test-only seam on each words plate laid out. nil in
// production.
var seedPlateHook func(title string, mfp uint32)

// engraveSeedTitled is engraveSeed with a line under the words.
func engraveSeedTitled(params engrave.Params, m bip39.Mnemonic, mfp uint32, title string) (Plate, error) {
	if seedPlateHook != nil {
		seedPlateHook(title, mfp)
	}
	qrc, err := qr.Encode(string(seedqr.QR(m)), qr.M)
	if err != nil {
		return Plate{}, err
	}
	words := make([]string, len(m))
	for i, w := range m {
		words[i] = bip39.LabelFor(w)
	}
	seedDesc := backup.Seed{
		Title:             title,
		Mnemonic:          words,
		ShortestWord:      bip39.ShortestWord,
		LongestWord:       bip39.LongestWord,
		QR:                qrc,
		MasterFingerprint: mfp,
		Font:              constant.Font,
	}
	seedSide, err := backup.EngraveSeed(params, seedDesc)
	if err != nil {
		return Plate{}, err
	}
	return toPlate(seedSide, params)
}

// masterFingerprintFailHook, when non-nil and returning true, makes
// masterFingerprintFor report failure without deriving anything. nil in
// production.
//
// It exists to reach unlockEngraveMnemonic's THIRD early return -- the
// "Couldn't derive the fingerprint for this seed" leg, the one residue F-87
// still has after two of the three were pinned. That leg is gated on
// hdkeychain.NewMaster rejecting the derived key, a 1-in-2^127 event no
// fixture can produce and no Platform, mnemonic or network argument can force,
// so the leg is unreachable from a test without a seam and its share of
// `defer clear(m)` stays unpinned.
//
// This is the ONE seam in this file that changes behaviour rather than merely
// observing it, so the direction matters: it fails CLOSED. Non-nil, the machine
// refuses to derive a fingerprint and shows an error; it cannot make the device
// engrave a DIFFERENT fingerprint or a different seed, which is what a seam
// that substituted the seed or the returned value could do.
var masterFingerprintFailHook func() bool

func masterFingerprintFor(m bip39.Mnemonic, network *chaincfg.Params, password string) (uint32, error) {
	if masterFingerprintFailHook != nil && masterFingerprintFailHook() {
		return 0, errors.New("masterFingerprintFailHook: forced failure")
	}
	mk, ok := deriveMasterKey(m, network, password)
	if !ok {
		return 0, errors.New("failed to derive mnemonic master key")
	}
	// The master PRIVATE key is scrubbed on every exit, by
	// bip32.MasterFingerprint's `defer mk.Zero()` (moved there for F-702 F5).
	// The fingerprint is a uint32 computed from the PUBLIC key before that
	// defer runs, so this cannot race the return value -- the same "capture
	// BEFORE zeroing master" ordering derive.go:31 spells out. Note derive.go's
	// R0-C1 warning does NOT bite here: that one is about Neuter ALIASING
	// chainCode/parentFP, and nothing aliased is serialised after this point.
	return bip32.MasterFingerprint(mk)
}

// passphraseFlow lets the user enter a BIP-39 passphrase on the PassphraseKeyboard.
// Returns (passphrase, true) on accept (possibly ""), or ("", false) on Back.
func passphraseFlow(ctx *Context, th *Colors) (string, bool) {
	return passphraseFlowTitled(ctx, th, "Enter Passphrase")
}

// passphraseFlowTitled is passphraseFlow under a caller-chosen title, so a flow
// asking for SEVERAL per-seed passphrases (SPEC 4.1) can say which seed each one
// belongs to. A passphrase entered against the wrong seed mints a key no row of
// SPEC 4.3 can catch, because there is no card to cross-check a new-seed slot
// against.
func passphraseFlowTitled(ctx *Context, th *Colors, title string) (string, bool) {
	return passphraseKeypad(ctx, th, title, false, false)
}

// passphraseNewFlowTitled is the keypad where the passphrase goes into a plate
// or card: it refuses a space at either end (ppEdgeSpaceRefusal). The steps
// that only read an existing passphrase use passphraseFlow. record says that
// the program also takes a pass: record, which the refusal then names.
func passphraseNewFlowTitled(ctx *Context, th *Colors, title string, record bool) (string, bool) {
	return passphraseKeypad(ctx, th, title, true, record)
}

// noPassphraseConfirm asks before OK on an empty pad goes on without a
// passphrase. It opens on the way back to the pad, so a second press of the
// same button does not answer it.
func noPassphraseConfirm(ctx *Context, th *Colors, title string) bool {
	cs := &ChoiceScreen{Title: title, Lead: "No passphrase?", Choices: []string{"Type a passphrase", "No passphrase"}}
	sel, ok := cs.Choose(ctx, th)
	return ok && sel == 1
}

func passphraseKeypad(ctx *Context, th *Colors, title string, making, record bool) (string, bool) {
	kbd := NewPassphraseKeyboard(ctx)
	backBtn := &Clickable{Button: Button1}
	okBtn := &Clickable{Button: Button3}
	for !ctx.Done {
		for kbd.Update(ctx) {
		}
		if backBtn.Clicked(ctx) {
			return "", false
		}
		if okBtn.Clicked(ctx) {
			if making {
				if msg := ppEdgeSpaceRefusal(kbd.Fragment, record); msg != "" {
					showError(ctx, th, "Passphrase", msg)
					continue
				}
			}
			if kbd.Fragment == "" && !noPassphraseConfirm(ctx, th, title) {
				continue
			}
			return kbd.Fragment, true
		}
		dims := ctx.Platform.DisplaySize()
		screen := layout.Rectangle{Max: dims}
		_, content := screen.CutTop(leadingSize)
		content, _ = content.CutBottom(8)
		kbdOp, kbdsz := kbd.Layout(ctx, th)
		kbdOp = kbdOp.Offset(content.S(kbdsz))
		nav, _ := layoutNavigation(&ctx.B, th, dims, []NavButton{
			{Clickable: backBtn, Style: StyleSecondary, Icon: assets.IconBack},
			{Clickable: okBtn, Style: StylePrimary, Icon: assets.IconCheckmark},
		}...)
		titleOp, _ := layoutTitle(ctx, dims.X, th.Text, title)
		ctx.Frame(op.Layer(kbdOp, nav, titleOp, op.Color(&ctx.B, th.Background)))
	}
	return "", false
}

func showSeedError(ctx *Context, th *Colors, ss *SeedScreen, mnemonic bip39.Mnemonic, err error) {
	errScr := NewErrorScreen(err)
	for !ctx.Done {
		dims := ctx.Platform.DisplaySize()
		d, dismissed := errScr.Layout(ctx, th, dims)
		if dismissed {
			return
		}
		main := ss.Draw(ctx, th, dims, mnemonic)
		ctx.Frame(op.Layer(d, main))
	}
}

func isEmptyMnemonic(m bip39.Mnemonic) bool {
	for _, w := range m {
		if w != -1 {
			return false
		}
	}
	return true
}

func emptySLIP39Mnemonic(nwords int) slip39words.Mnemonic {
	m := make(slip39words.Mnemonic, nwords)
	for i := range m {
		m[i] = -1
	}
	return m
}

func emptyBIP39Mnemonic(nwords int) bip39.Mnemonic {
	m := make(bip39.Mnemonic, nwords)
	for i := range m {
		m[i] = -1
	}
	return m
}

const scrollFadeDist = 16

func fadeClip(b *op.Buffer, o op.Op, r image.Rectangle) op.Op {
	// op.ParamImageOp(ops, scrollMask, true, r, nil, nil)
	return o.Offset(image.Pt(0, 0))
}

// var scrollMask = op.RegisterParameterizedImage(func(args op.ImageArguments, x, y int) color.RGBA64 {
// 	alpha := 0xffff
// 	if d := y - args.Bounds.Min.Y; d < scrollFadeDist {
// 		alpha = 0xffff * d / scrollFadeDist
// 	} else if d := args.Bounds.Max.Y - y; d < scrollFadeDist {
// 		alpha = 0xffff * d / scrollFadeDist
// 	}
// 	a16 := uint16(alpha)
// 	return color.RGBA64{A: a16}
// })

const wordKeys = "qwertyuiop\nasdfghjkl\nzxcvbnm"

// wordEntryOpts is per-INVOCATION, because the checksum gate is a property of
// the CALL and not of the keyboard.
//
// Seed entry wants the gate: it catches a mistyped last word before anything is
// derived. Passphrase entry must not have it — §8b — and the cost of getting
// that wrong is not subtle: refreshCands masks the final slot to
// bip39.LastWordCandidates, 128 of 2048, so 15 of every 16 uniformly generated
// 12-word passphrases would be permanently unopenable (R1-C2).
type wordEntryOpts struct {
	// checksumGate restricts the final slot to checksum-valid words.
	checksumGate bool
	// terminator draws a `done` affordance in the free nav slot, for entry
	// whose length is not known in advance (§8c).
	//
	// A NAV BUTTON, NOT A KEY. The word path builds NewKeyboard, which has no
	// opt-in parameter, and its rune() would feed a `done` rune into Fragment
	// and panic in bip39.ClosestWord. Button2 is unused by this flow — Button1
	// is back and Button3 is ok — and (*Keyboard).Update filters only the
	// arrows, Center and runes, so a nav-slot button structurally cannot reach
	// Fragment.
	terminator bool
	// resuming draws the SAME `done` affordance, but only while every slot is
	// already filled -- the state a Back into a completed entry lands in.
	//
	// It exists because "going back should lose nothing" (2026-08-19 operator
	// directive) was NOT true without it, and measurably so: the commit path
	// below skips filled slots and confirms on running off the end, so an
	// operator returning to a full 12-word entry could only get out of it
	// FORWARDS by retyping word 1. Eleven words survived the Back and one did
	// not, which is a strange contract to explain and a pointless thing to
	// retype.
	//
	// It does not weaken §8c's rule that `done` "cannot appear where a length is
	// already known": here the length is known AND satisfied, and the button
	// confirms exactly the words the operator already confirmed once. A partial
	// resume never draws it, so a short mnemonic still cannot be terminated
	// early.
	resuming bool
	// titlePrefix names WHOSE words these are, keeping the "Word N of M" counter
	// rather than replacing it the way the `title` parameter does.
	//
	// It exists for SPEC 4.1's per-seed entry: from S4 a flow can ask for several
	// seeds, and the word screen is the long one, so it is where an operator is
	// most likely to lose track of which seed they are typing. `title` could not
	// serve, because it takes the counter with it -- and on a 24-word entry the
	// counter is the only progress the screen shows.
	//
	// THE ZERO VALUE IS BYTE-IDENTICAL to before, like `title`'s own contract.
	titlePrefix string
}

// inputWordsFlow returns how many words were actually entered, and whether
// entry TERMINATED rather than being abandoned.
//
// It RETURNS the count because §2.2 item 8 records its having no return value
// as one of the five obstacles to arbitrary-N entry: without it a caller cannot
// tell a 7-word passphrase from a 24-word one abandoned early.
//
// AND IT RETURNS `done` BECAUSE THE COUNT ALONE CANNOT SEPARATE THE TWO WAYS OF
// LEAVING (§8c). Back and the `done` button both left with entered() and nothing
// else, so backing out with three words filled was indistinguishable from
// finishing at three: the caller ran a ~31 s KDF on a passphrase the operator
// meant to abandon, and the failure read as "wrong passphrase".
//
//	done == true   the terminator was pressed, or every slot was filled
//	done == false  Back, or ctx.Done unwound the flow
//
// ctx.Done is a false as deliberately as Back is: the machine is shutting down
// or a screen above unwound, and neither is an operator saying "use this".
// The count is honest in every case — it counts FILLED slots — so a caller that
// only wants the words is unaffected, which is why the five existing non-test
// callers invoke this in statement position and need no edit.
func inputWordsFlow(ctx *Context, th *Colors, mnemonic bip39.Mnemonic, selected int, title string, opt wordEntryOpts) (int, bool) {
	kbd := NewKeyboard(ctx, wordKeys)
	wordLabel := ""
	backBtn := &Clickable{Button: Button1}
	okBtn := &Clickable{Button: Button3}
	doneBtn := &Clickable{Button: Button2}
	// entered counts FILLED slots, which is the honest answer at every exit —
	// backing out, running off the end, or pressing done part way.
	entered := func() int {
		n := 0
		for _, w := range mnemonic {
			if w != -1 {
				n++
			}
		}
		return n
	}
	layoutWord := func(buf *op.Buffer, n int, word string) (op.Op, image.Point) {
		style := ctx.Styles.word
		return widget.Labelf(buf, style, th.Background, "%2d: %s", n, word)
	}
	_, longest := layoutWord(nil, 24, widestWord)
	var nvalid int
	var cands []bip39.Word
	candsFor := -1
	// The gate is conditional on the CALL. With it off, cands is never
	// populated, so onLastWord is false forever and no mask is applied.
	onLastWord := func() bool {
		return opt.checksumGate && selected == len(mnemonic)-1 && cands != nil
	}
	updateKeys := func(frag string) int {
		if onLastWord() {
			return updateValidCandidateKeys(cands, frag, kbd.allKeys)
		}
		return updateValidBIP39Keys(frag, kbd.allKeys)
	}
	completeWord := func(frag string, nv int) (bip39.Word, bool) {
		if onLastWord() {
			return completeCandidateWord(cands, frag, nv)
		}
		return completeBIP39Word(frag, nv)
	}
	// refreshCands (re)computes the last-word candidate set and applies its key
	// mask the first time the last word is observed. Called both at the top of
	// the loop and right after advancing into the last word on accept, so the
	// candidate restriction applies on the SAME frame (no one-frame full-
	// keyboard flash).
	refreshCands := func() {
		if !opt.checksumGate {
			return
		}
		if selected == len(mnemonic)-1 && candsFor != selected {
			cands = bip39.LastWordCandidates(mnemonic)
			candsFor = selected
			nvalid = updateKeys(kbd.Fragment)
			wordLabel = kbd.Fragment
			if cw, ok := completeWord(kbd.Fragment, nvalid); ok {
				wordLabel = bip39.LabelFor(cw)
			}
		}
	}
	for !ctx.Done {
		refreshCands()
		for kbd.Update(ctx) {
			nvalid = updateKeys(kbd.Fragment)
			wordLabel = kbd.Fragment
			if completedWord, ok := completeWord(wordLabel, nvalid); ok {
				wordLabel = bip39.LabelFor(completedWord)
			}
		}
		if backBtn.Clicked(ctx) {
			return entered(), false
		}
		// §8c: `done` ends variable-length entry. Only drawn when the caller
		// asked for it, so it cannot appear where a length is already known.
		if (opt.terminator || (opt.resuming && entered() == len(mnemonic))) && doneBtn.Clicked(ctx) {
			return entered(), true
		}
		for okBtn.Clicked(ctx) {
			w, ok := completeWord(kbd.Fragment, nvalid)
			if !ok {
				continue
			}
			kbd.Clear()
			wordLabel = ""
			nvalid = updateValidBIP39Keys("", kbd.allKeys)
			mnemonic[selected] = w
			for {
				selected++
				if selected == len(mnemonic) {
					// Ran off the end: every slot is filled, which is entry
					// finishing of its own accord — done, not abandoned.
					return entered(), true
				}
				if mnemonic[selected] == -1 {
					break
				}
			}
			refreshCands()
		}
		dims := ctx.Platform.DisplaySize()

		screen := layout.Rectangle{Max: dims}
		_, content := screen.CutTop(leadingSize)
		content, _ = content.CutBottom(8)

		kbdOp, kbdsz := kbd.Layout(ctx, th)
		kbdOp = kbdOp.Offset(content.S(kbdsz))

		r := image.Rectangle{Max: longest}
		r.Min.Y -= 3 + buttonPadY
		r.Max.Y += buttonPadY
		r.Min.X -= buttonPadX
		r.Max.X += buttonPadX
		top, _ := content.CutBottom(kbdsz.Y)
		wordOff := top.Center(longest)
		word, _ := layoutWord(&ctx.B, selected+1, wordLabel)
		txtBg := op.Layer(
			word,
			op.Compose(
				op.Color(&ctx.B, th.Text),
				op.RoundedRect2(&ctx.B, r, cornerRadius),
			),
		).Offset(wordOff)

		var countOp op.Op
		if len(kbd.Fragment) > 0 || onLastWord() {
			noun := "matches"
			if nvalid == 1 {
				noun = "match"
			}
			cl, csz := widget.Labelf(&ctx.B, ctx.Styles.word, th.Text, "%d %s", nvalid, noun)
			countY := wordOff.Y + longest.Y + 8
			if lim := top.Max.Y - csz.Y; countY > lim { // clamp so the count never overlaps the keyboard
				countY = lim
			}
			countOp = cl.Offset(image.Pt((dims.X-csz.X)/2, countY))
		}

		navBtns := []NavButton{{Clickable: backBtn, Style: StyleSecondary, Icon: assets.IconBack}}
		// DRAWN AND HANDLED BY THE SAME CONDITION. The paragraph below is why:
		// an undrawn Clickable installs no touch target, so a `done` that is
		// accepted but not drawn is unreachable on the machine.
		if opt.terminator || (opt.resuming && entered() == len(mnemonic)) {
			// §8c's terminator is a SCREEN-LEVEL button, and drawing it is what
			// makes it one. layoutNavigation is also what installs the touch
			// target (op.Input, gui.go:2053), and this panel is driven by
			// touch — so an undrawn Clickable is not a button with no icon, it
			// is a button that cannot be pressed at all. Stage 5c added the
			// Clickable and its handler and never drew it, which left `done`
			// unreachable on the machine and §8c's confirmation dead code.
			navBtns = append(navBtns, NavButton{Clickable: doneBtn, Style: StyleSecondary, Icon: assets.IconRight})
		}
		nav, _ := layoutNavigation(&ctx.B, th, dims, navBtns...)
		if _, ok := completeWord(kbd.Fragment, nvalid); ok {
			nav2, _ := layoutNavigation(&ctx.B, th, dims, []NavButton{{Clickable: okBtn, Style: StylePrimary, Icon: assets.IconCheckmark}}...)
			nav = op.Layer(
				nav,
				nav2,
			)
		}
		// Additive title contract: empty title renders the existing dynamic
		// "Word N of M" line byte-identically; a non-empty title (e.g. the Seed
		// XOR "Part i of n") replaces it, like inputSLIP39Flow.
		var titleOp op.Op
		if title == "" {
			if opt.titlePrefix != "" {
				titleOp, _ = layoutTitlef(ctx, dims.X, th.Text, "%s word %d of %d",
					opt.titlePrefix, selected+1, len(mnemonic))
			} else {
				titleOp, _ = layoutTitlef(ctx, dims.X, th.Text, "Word %d of %d", selected+1, len(mnemonic))
			}
		} else {
			titleOp, _ = layoutTitle(ctx, dims.X, th.Text, title)
		}
		ctx.Frame(op.Layer(
			kbdOp,
			txtBg,
			countOp,
			nav,
			titleOp,
			op.Color(&ctx.B, th.Background),
		))
	}
	// ctx.Done: the machine is unwinding, which is not an operator finishing.
	return entered(), false
}

func inputCodex32Flow(ctx *Context, th *Colors, title string) (any, bool) {
	obj, _, ok := inputCodex32FlowCorrected(ctx, th, title)
	return obj, ok
}

// inputCodex32FlowCorrected is inputCodex32Flow for a caller that checks a plate:
// it also reports how many letters of the accepted string are the device's
// correction and not what the holder typed.
func inputCodex32FlowCorrected(ctx *Context, th *Colors, title string) (any, int, bool) {
	kbd := newCodex32Keyboard(ctx)
	backBtn := &Clickable{Button: Button1}
	okBtn := &Clickable{Button: Button3} // OK when valid; "Fix?" when invalid-in-window
	var corrected []int                  // positions; one that is typed again drops out
	for !ctx.Done {
		for kbd.Update(ctx) {
			corrected = slices.DeleteFunc(corrected, func(p int) bool { return p >= len(kbd.Fragment) })
		}
		frag := kbd.Fragment
		parsed, perr := codex32.ParsePrefix(frag)
		obj, valid, msErr := validateMStar(frag, parsed)
		inWin := codex32.MStarInWindow(frag)

		if backBtn.Clicked(ctx) {
			break
		}
		// Always drain Button3 (avoid a queue-head block in direct-call tests);
		// act on it as OK when valid, or as "Fix?" when invalid-in-window.
		clicked3 := okBtn.Clicked(ctx)
		if valid && clicked3 {
			return obj, len(corrected), true
		}
		if !valid && inWin && clicked3 {
			res, ok := codex32.Correct(frag)
			if !ok {
				showError(ctx, th, "No correction", "No fix within 4 changes - check your typing")
			} else if confirmCorrectionFlow(ctx, th, res, strings.ToLower(parsed.HRP)) {
				kbd.Fragment = res.Corrected // accept; next frame re-validates → OK
				for _, e := range res.Edits {
					if !slices.Contains(corrected, e.Pos) {
						corrected = append(corrected, e.Pos)
					}
				}
			}
			continue
		}
		dims := ctx.Platform.DisplaySize()

		screen := layout.Rectangle{Max: dims}
		_, content := screen.CutTop(leadingSize)
		content, _ = content.CutBottom(8)

		kbdOp, kbdsz := kbd.Layout(ctx, th)
		kbdOp = kbdOp.Offset(content.S(kbdsz))

		word, frgSize := widget.Labelw(&ctx.B, ctx.Styles.word, dims.X-50, th.Background, frag)
		frgSize.X = max(frgSize.X, 100)
		r := image.Rectangle{Max: frgSize}
		r.Min.Y -= 3
		r.Max.Y += buttonPadY
		r.Min.X -= buttonPadX
		r.Max.X += buttonPadX
		top, _ := content.CutBottom(kbdsz.Y)
		wordOff := top.Center(frgSize)
		word = op.Layer(
			word,
			op.Compose(
				op.Color(&ctx.B, th.Text),
				op.RoundedRect2(&ctx.B, r, cornerRadius),
			),
		).Offset(wordOff)

		var infoOps []op.Op
		lineY := wordOff.Y + frgSize.Y + 8
		addLine := func(s string) {
			if s == "" {
				return
			}
			lbl, sz := widget.Label(&ctx.B, ctx.Styles.body, th.Text, s)
			y := lineY
			if lim := top.Max.Y - sz.Y; y > lim {
				y = lim
			}
			infoOps = append(infoOps, lbl.Offset(image.Pt((dims.X-sz.X)/2, y)))
			lineY = y + sz.Y + 4
		}
		addLine(mstarStatusLine(frag, parsed))
		if fb := mstarFeedback(frag, parsed, perr, msErr, valid); fb != "" {
			addLine(fb)
		} else if strings.EqualFold(parsed.HRP, "ms") || parsed.HRP == "" {
			addLine(codex32FieldLine(parsed)) // ms-only header line
		}

		navBtns := []NavButton{{Clickable: backBtn, Style: StyleSecondary, Icon: assets.IconBack}}
		switch {
		case valid:
			navBtns = append(navBtns, NavButton{Clickable: okBtn, Style: StylePrimary, Icon: assets.IconCheckmark})
		case inWin:
			navBtns = append(navBtns, NavButton{Clickable: okBtn, Style: StylePrimary, Icon: assets.IconEdit}) // "Fix?"
		}
		nav, _ := layoutNavigation(&ctx.B, th, dims, navBtns...)
		titleOp, _ := layoutTitle(ctx, dims.X, th.Text, title)

		frameOps := []op.Op{kbdOp, word}
		frameOps = append(frameOps, infoOps...)
		frameOps = append(frameOps, nav, titleOp, op.Color(&ctx.B, th.Background))
		ctx.Frame(op.Layer(frameOps...))
	}
	return nil, 0, false
}

func inputSLIP39Flow(ctx *Context, th *Colors, mnemonic slip39words.Mnemonic, selected int, title string) bool {
	kbd := NewKeyboard(ctx, wordKeys)
	wordLabel := ""
	backBtn := &Clickable{Button: Button1}
	okBtn := &Clickable{Button: Button3}
	layoutWord := func(b *op.Buffer, n int, word string) (op.Op, image.Point) {
		style := ctx.Styles.word
		return widget.Labelf(b, style, th.Background, "%2d: %s", n, word)
	}
	const (
		widestWord = "WITHDRAW"
	)
	_, longest := layoutWord(nil, len(mnemonic), widestWord)
	var nvalid int
	for !ctx.Done {
		for kbd.Update(ctx) {
			nvalid = updateValidSLIP39Keys(kbd.Fragment, kbd.allKeys)
			wordLabel = kbd.Fragment
			if completedWord, complete := completeSLIP39Word(wordLabel, nvalid); complete {
				wordLabel = slip39words.LabelFor(completedWord)
			}
		}
		if backBtn.Clicked(ctx) {
			break
		}
		for okBtn.Clicked(ctx) {
			w, complete := completeSLIP39Word(kbd.Fragment, nvalid)
			if !complete {
				continue
			}
			kbd.Clear()
			wordLabel = ""
			nvalid = updateValidSLIP39Keys("", kbd.allKeys)
			mnemonic[selected] = w
			for {
				selected++
				if selected == len(mnemonic) {
					return true
				}
				if mnemonic[selected] == -1 {
					break
				}
			}
		}
		dims := ctx.Platform.DisplaySize()
		screen := layout.Rectangle{Max: dims}
		_, content := screen.CutTop(leadingSize)
		content, _ = content.CutBottom(8)

		kbdOp, kbdsz := kbd.Layout(ctx, th)
		kbdOp = kbdOp.Offset(content.S(kbdsz))

		word, _ := layoutWord(&ctx.B, selected+1, wordLabel)
		r := image.Rectangle{Max: longest}
		r.Min.Y -= 3
		r.Max.Y += buttonPadY
		r.Min.X -= buttonPadX
		r.Max.X += buttonPadX
		top, _ := content.CutBottom(kbdsz.Y)
		word = op.Layer(
			word,
			op.Compose(
				op.Color(&ctx.B, th.Text),
				op.RoundedRect2(&ctx.B, r, cornerRadius),
			),
		).Offset(top.Center(longest))

		nav, _ := layoutNavigation(&ctx.B, th, dims, []NavButton{{Clickable: backBtn, Style: StyleSecondary, Icon: assets.IconBack}}...)
		if _, complete := completeSLIP39Word(kbd.Fragment, nvalid); complete {
			nav2, _ := layoutNavigation(&ctx.B, th, dims, []NavButton{{Clickable: okBtn, Style: StylePrimary, Icon: assets.IconCheckmark}}...)
			nav = op.Layer(nav, nav2)
		}
		titleOp, _ := layoutTitle(ctx, dims.X, th.Text, title)

		ctx.Frame(op.Layer(
			kbdOp,
			word,
			nav,
			titleOp,
			op.Color(&ctx.B, th.Background),
		))
	}
	return false
}

type Keyboard struct {
	Fragment string

	keys      [][]keyboardKey
	widest    image.Point
	backspace image.Point
	size      image.Point

	row, col int
	inp      InputTracker

	allKeys []keyboardKey
}

type keyboardKey struct {
	r        rune
	disabled bool
	pos      image.Point
	clk      Clickable
}

func NewKeyboard(ctx *Context, alphabet string) *Keyboard {
	// Add backspace and end row.
	alphabet += "⌫\n"

	k := new(Keyboard)
	k.widest = ctx.Styles.keyboard.Measure(math.MaxInt, "W")
	bsb := assets.KeyBackspace.Bounds()
	bsWidth := bsb.Min.X*2 + bsb.Dx()
	k.backspace = image.Pt(max(bsWidth, k.widest.X), k.widest.Y)
	bgbnds := image.Rectangle{Max: k.widest}
	bgbnds.Min.X -= keyPadX
	bgbnds.Max.X += keyPadX
	bgbnds.Min.Y -= keyPadY
	bgbnds.Max.Y += keyPadY
	const margin = 2
	bgsz := bgbnds.Size().Add(image.Pt(margin, margin))
	longest := 0
	prevIdx := 0
	for _, r := range alphabet {
		if r == '\n' {
			row := k.allKeys[prevIdx:]
			prevIdx = len(k.allKeys)
			k.keys = append(k.keys, row)
			longest = max(longest, len(row))
			continue
		}
		k.allKeys = append(k.allKeys, keyboardKey{r: r})
	}
	maxw := longest*bgsz.X - margin
	allKeys := k.allKeys[:]
	for i, row := range k.keys {
		n := len(row)
		if i == len(k.keys)-1 {
			// Center row without the backspace key.
			n--
		}
		w := bgsz.X*n - margin
		off := image.Pt((maxw-w)/2, 0)
		k.keys[i] = allKeys[:len(row)]
		allKeys = allKeys[len(row):]
		for j := range row {
			pos := image.Pt(j*bgsz.X, i*bgsz.Y)
			pos = pos.Add(off)
			pos = pos.Sub(bgbnds.Min)
			k.keys[i][j].pos = pos
		}
	}
	k.size = image.Point{
		X: maxw,
		Y: len(k.keys)*bgsz.Y - margin,
	}
	k.Clear()
	return k
}

func (k *Keyboard) Clear() {
	k.Fragment = ""
	k.row = len(k.keys) / 2
	k.col = len(k.keys[k.row]) / 2
}

func completeSLIP39Word(frag string, nvalid int) (slip39words.Word, bool) {
	w, ok := slip39words.ClosestWord(frag)
	if !ok {
		return -1, false
	}
	// The word is complete if it's in the word list or is the only option.
	return w, nvalid == 1 || frag == slip39words.LabelFor(w)
}

func completeBIP39Word(frag string, nvalid int) (bip39.Word, bool) {
	w, ok := bip39.ClosestWord(frag)
	if !ok {
		return -1, false
	}
	// The word is complete if it's in the word list or is the only option.
	return w, nvalid == 1 || frag == bip39.LabelFor(w)
}

func updateValidBIP39Keys(frag string, keys []keyboardKey) int {
	mask := ^uint32(0)
	w, valid := bip39.ClosestWord(frag)
	if !valid {
		panic("invalid fragment")
	}
	nvalid := 0
	for ; w < bip39.NumWords; w++ {
		bip39w := bip39.LabelFor(w)
		if !strings.HasPrefix(bip39w, frag) {
			break
		}
		nvalid++
		suffix := bip39w[len(frag):]
		if len(suffix) > 0 {
			idx := unicode.ToLower(rune(suffix[0])) - 'a'
			mask &^= 1 << idx
		}
	}
	if nvalid == 1 {
		mask = ^uint32(0)
	}
	updateValidKeys(mask, keys)
	return nvalid
}

func updateValidSLIP39Keys(frag string, keys []keyboardKey) int {
	mask := ^uint32(0)
	w, valid := slip39words.ClosestWord(frag)
	if !valid {
		panic("invalid fragment")
	}
	nvalid := 0
	for ; w < slip39words.NumWords; w++ {
		bip39w := slip39words.LabelFor(w)
		if !strings.HasPrefix(bip39w, frag) {
			break
		}
		nvalid++
		suffix := bip39w[len(frag):]
		if len(suffix) > 0 {
			idx := unicode.ToLower(rune(suffix[0])) - 'a'
			mask &^= 1 << idx
		}
	}
	if nvalid == 1 {
		mask = ^uint32(0)
	}
	updateValidKeys(mask, keys)
	return nvalid
}

// completeCandidateWord reports completion against a fixed candidate set
// (the checksum-valid last words). Unlike completeBIP39Word it never
// completes on a non-candidate label, so a checksum-invalid final word can
// never be accepted.
func completeCandidateWord(cands []bip39.Word, frag string, nvalid int) (bip39.Word, bool) {
	for _, w := range cands {
		if frag == bip39.LabelFor(w) {
			return w, true
		}
	}
	if nvalid == 1 {
		for _, w := range cands {
			if strings.HasPrefix(bip39.LabelFor(w), frag) {
				return w, true
			}
		}
	}
	return -1, false
}

// updateValidCandidateKeys restricts the keyboard to letters that extend the
// fragment toward one of the candidate words, mirroring updateValidBIP39Keys
// but over a fixed candidate set. Returns the number of still-matching
// candidates.
func updateValidCandidateKeys(cands []bip39.Word, frag string, keys []keyboardKey) int {
	mask := ^uint32(0)
	nvalid := 0
	for _, w := range cands {
		label := bip39.LabelFor(w)
		if !strings.HasPrefix(label, frag) {
			continue
		}
		nvalid++
		suffix := label[len(frag):]
		if len(suffix) > 0 {
			idx := unicode.ToLower(rune(suffix[0])) - 'a'
			mask &^= 1 << idx
		}
	}
	if nvalid == 1 {
		mask = ^uint32(0)
	}
	updateValidKeys(mask, keys)
	return nvalid
}

func updateValidKeys(mask uint32, keys []keyboardKey) {
	for i := range keys {
		key := &keys[i]
		idx := key.r - 'a'
		if idx < 0 || idx >= 32 {
			continue
		}
		key.disabled = mask&(1<<idx) != 0
	}
}

func (k *Keyboard) Valid(key keyboardKey) bool {
	if key.r == '⌫' {
		return len(k.Fragment) > 0
	}
	return !key.disabled
}

func (k *Keyboard) Update(ctx *Context) bool {
	k.adjust(k.keys[k.row][k.col].r == '⌫')
	for i, row := range k.keys {
		for j := range row {
			key := &row[j]
			if k.Valid(*key) && key.clk.Clicked(ctx) {
				k.row, k.col = i, j
				k.rune()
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
			switch e.Button {
			case Left:
				next := k.col
				for {
					next--
					if next == -1 {
						next = len(k.keys[k.row]) - 1
					}
					if !k.Valid(k.keys[k.row][next]) {
						continue
					}
					k.col = next
					k.adjust(true)
					break
				}
			case Right:
				next := k.col
				for {
					next++
					if next == len(k.keys[k.row]) {
						next = 0
					}
					if !k.Valid(k.keys[k.row][next]) {
						continue
					}
					k.col = next
					k.adjust(true)
					break
				}
			case Up:
				n := len(k.keys)
				next := k.row
				for {
					next = (next - 1 + n) % n
					if k.adjustCol(next) {
						k.adjust(true)
						break
					}
				}
			case Down:
				n := len(k.keys)
				next := k.row
				for {
					next = (next + 1) % n
					if k.adjustCol(next) {
						k.adjust(true)
						break
					}
				}
			case Center:
				k.rune()
				return true
			}
		}
		if e, ok := e.AsRune(); ok {
			r := unicode.ToLower(e.Rune)
			for i, row := range k.keys {
				for j, key := range row {
					if key.r == r && k.Valid(key) {
						k.row, k.col = i, j
						k.rune()
						return true
					}
				}
			}
		}
	}
	return false
}

func (k *Keyboard) rune() {
	r := k.keys[k.row][k.col].r
	if r == '⌫' {
		_, n := utf8.DecodeLastRuneInString(k.Fragment)
		k.Fragment = k.Fragment[:len(k.Fragment)-n]
	} else {
		k.Fragment = k.Fragment + string(unicode.ToUpper(r))
	}
}

// adjust resets the row and column to the nearest valid key, if any.
func (k *Keyboard) adjust(allowBackspace bool) {
	dist := int(1e6)
	current := k.keys[k.row][k.col].pos
	found := false
	for i, row := range k.keys {
		j := 0
		for _, key := range row {
			if !k.Valid(key) || key.r == '⌫' && !allowBackspace {
				j++
				continue
			}
			p := key.pos
			d := p.Sub(current)
			d2 := d.X*d.X + d.Y*d.Y
			if d2 < dist {
				dist = d2
				k.row, k.col = i, j
				found = true
			}
			j++
		}
	}
	// Only if no other key was found, select backspace.
	if !found {
		k.row = len(k.keys) - 1
		k.col = len(k.keys[k.row]) - 1
	}
}

// adjustCol sets the column to the one nearest the x position.
func (k *Keyboard) adjustCol(row int) bool {
	dist := int(1e6)
	found := false
	x := k.keys[k.row][k.col].pos.X
	for i, r := range k.keys[row] {
		if !k.Valid(r) {
			continue
		}
		p := k.keys[row][i].pos
		found = true
		k.row = row
		d := p.X - x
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

func (k *Keyboard) Layout(ctx *Context, th *Colors) (op.Op, image.Point) {
	var content op.Op
	for i, row := range k.keys {
		for j, key := range row {
			valid := k.Valid(key)
			bgsz := k.widest
			if key.r == '⌫' {
				bgsz = k.backspace
			}
			bgcol := th.Text
			style := ctx.Styles.keyboard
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
			bgr := image.Rectangle{Max: bgsz}
			inpOp := op.Input(&ctx.B, &k.keys[i][j].clk).Clip(bgr)
			var keyOp op.Op
			var sz image.Point
			if key.r == '⌫' {
				icn := assets.KeyBackspace
				sz = image.Pt(k.backspace.X, icn.Bounds().Dy())
				keyOp = op.Compose(
					op.Color(&ctx.B, col),
					op.Mask(&ctx.B, icn),
				)
			} else {
				keyOp, sz = widget.Labelf(&ctx.B, style, col, "%c", unicode.ToUpper(key.r))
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
			btnOp := op.Layer(
				inpOp,
				keyOp,
				op.Compose(
					bgOp,
					mask,
				),
			).Offset(k.keys[i][j].pos)
			content = op.Layer(
				content, btnOp,
			)
		}
	}
	return content, k.size
}

func mulAlpha(col color.RGBA, a uint8) color.RGBA {
	col.R = uint8(uint(col.R) * uint(a) / 255)
	col.G = uint8(uint(col.G) * uint(a) / 255)
	col.B = uint8(uint(col.B) * uint(a) / 255)
	col.A = uint8(uint(col.A) * uint(a) / 255)
	return col
}

type ChoiceScreen struct {
	Title   string
	Lead    string
	Choices []string
	// BackIcon overrides the Button1 glyph. The ZERO VALUE keeps assets.IconBack,
	// so all 52 existing call sites are unaffected by construction.
	//
	// It exists because on ONE screen Back is not "step back" but "irreversibly
	// destroy a decrypted seed record": unlockSecretPlate treats Back and Skip
	// alike and its deferred WipeSecretAt then zeroes the record, at a recovery
	// cost of twelve words and a ~31 s KDF. Drawing that under the same glyph
	// every other screen uses for a harmless step back is the one place this
	// firmware would teach an operator that Back is safe. The plate list one file
	// over already made the opposite call for a strictly SMALLER loss -- a
	// payload, not a seed -- and named the reason in its own code.
	BackIcon *alpha4.Image
	// Initial is the row the highlight starts on. The ZERO VALUE is row 0, so
	// all existing call sites are unaffected by construction -- the same
	// contract BackIcon above is built on.
	//
	// It exists because a picker that always opens on row 0 is not showing a
	// SETTING, it is proposing one, and the two are indistinguishable to
	// whoever opened it. The composer's script picker was the case: an operator
	// who opened "Change the script" to see which wrapper was in force, and
	// left by the forward button that advances every other screen in the flow,
	// committed row 0 and rebuilt the wallet as Taproot. Nothing downstream
	// reported it -- the path list is byte-identical under every wrapper and
	// the Review never names the script -- so the wrong wallet reached the
	// plate with no signal at any point after the tap.
	//
	// Preselecting what is in force makes ✓ a no-op and turns the screen into
	// somewhere the setting can be READ, which is what it was opened for.
	Initial  int
	children []Choice
	choice   int
	// seeded records that Initial has been applied, so it is applied ONCE per
	// screen value and not on every Choose.
	//
	// This distinction is load-bearing. Several screens keep one ChoiceScreen
	// and call Choose again when the operator steps Back into it, and they rely
	// on the highlight still sitting where it was left -- that is what "Back
	// preserves entered values" means for a picker. Re-seeding from Initial on
	// every call would throw the operator's own last answer away every time
	// they stepped back, which is a smaller version of the very bug Initial
	// exists to fix. Five tests caught exactly that when this was unguarded.
	seeded bool
}

type Choice struct {
	Size  image.Point
	W     op.Op
	click Clickable
}

func (s *ChoiceScreen) Choose(ctx *Context, th *Colors) (int, bool) {
	// Seeded once per screen value, so a Back that re-enters this picker keeps
	// the operator's own selection instead of resetting to Initial.
	//
	// Clamped rather than trusted: an out-of-range Initial would otherwise
	// return an index its caller cannot map, and a picker that hands back a row
	// that does not exist is worse than one that opens in the wrong place.
	if !s.seeded {
		s.seeded = true
		s.choice = s.Initial
		if s.choice < 0 || s.choice >= len(s.Choices) {
			s.choice = 0
		}
	}
	inp := new(InputTracker)
	cancelBtn := &Clickable{Button: Button1}
	chooseBtn := &Clickable{Button: Button3, AltButton: Center}
frames:
	for !ctx.Done {
		switch {
		case cancelBtn.Clicked(ctx):
			break frames
		case chooseBtn.Clicked(ctx):
			return s.choice, true
		}
		for i := range s.children {
			c := &s.children[i]
			if c.click.Clicked(ctx) {
				s.choice = i
			}
		}
		for {
			e, ok := inp.Next(ctx, ButtonFilter(Up), ButtonFilter(Down))
			if !ok {
				break
			}
			if e, ok := e.AsButton(); ok {
				switch e.Button {
				case Up:
					if e.Pressed {
						if s.choice > 0 {
							s.choice--
						}
					}
				case Down:
					if e.Pressed {
						if s.choice < len(s.Choices)-1 {
							s.choice++
						}
					}
				}
			}
		}

		dims := ctx.Platform.DisplaySize()
		backIcon := s.BackIcon
		if backIcon == nil {
			backIcon = assets.IconBack
		}
		nav, _ := layoutNavigation(&ctx.B, th, dims, []NavButton{
			{Clickable: cancelBtn, Style: StyleSecondary, Icon: backIcon},
			{Clickable: chooseBtn, Style: StylePrimary, Icon: assets.IconCheckmark},
		}...)
		content := s.Draw(ctx, th, dims)
		ctx.Frame(op.Layer(nav, content))
	}
	return 0, false
}

func (s *ChoiceScreen) Draw(ctx *Context, th *Colors, dims image.Point) op.Op {
	r := layout.Rectangle{Max: dims}
	_, bottom := r.CutTop(leadingSize)
	leadOp, sz := widget.Labelw(&ctx.B, ctx.Styles.lead, dims.X-2*8, th.Text, s.Lead)
	content, lead := bottom.CutBottom(leadingSize)
	leadOp = leadOp.Offset(lead.Center(sz))

	content = content.Shrink(16, 0, 16, 0)

	if len(s.children) != len(s.Choices) {
		s.children = make([]Choice, len(s.Choices))
	}
	maxW := 0
	for i, c := range s.Choices {
		style := ctx.Styles.button
		col := th.Text
		if i == s.choice {
			col = th.Background
		}
		o, sz := widget.Label(&ctx.B, style, col, c)
		s.children[i].Size = sz
		s.children[i].W = o
		if sz.X > maxW {
			maxW = sz.X
		}
	}

	h := 0
	var children op.Op
	for i := range s.children {
		c := &s.children[i]
		xoff := (maxW-c.Size.X)/2 + buttonPadX
		pos := image.Pt(xoff, h)
		txt := c.W
		bg := image.Rectangle{Max: c.Size}
		bg.Min.X -= xoff
		bg.Max.X += xoff
		bg.Min.Y -= buttonPadY
		bg.Max.Y += buttonPadY
		if i == s.choice {
			txt = op.Layer(
				txt,
				op.Compose(
					op.Color(&ctx.B, th.Text),
					op.RoundedRect2(&ctx.B, bg, cornerRadius),
				),
			)
		}
		children = op.Layer(
			children,
			txt.Offset(pos),
			op.Input(&ctx.B, &c.click).Clip(bg).Offset(pos),
		)
		h += c.Size.Y
	}
	title, _ := layoutTitle(ctx, dims.X, th.Text, s.Title)

	return op.Layer(
		leadOp,
		children.Offset(content.Center(image.Pt(maxW, h))),
		title,
		op.Color(&ctx.B, th.Background),
	)
}

func uiFlow(ctx *Context, version string) {
	th := &descriptorTheme
	// BEFORE ANYTHING ELSE, in the Refugium build: a platform that could not
	// turn its tag reader's field off gets one non-secret screen and nothing
	// more -- no payload offer, no start screen (Refugium plan F7 §4.2). This
	// runs at the top of every session, so a wipe cannot step past it.
	if refugiumProfile {
		if platformNFCFault(ctx.Platform) != nil {
			nfcFaultScreen(ctx, th)
			return
		}
	}
	// §10.1 detection. Probed ONCE, here, not per frame: the region cannot
	// change while the GUI runs (writing it requires picotool and a reboot),
	// and "absent -> the feature is invisible" is a startup property.
	//
	// F-79: the READER is retained, the BYTES are not. XIPReader.Read allocates
	// the whole 65,536-byte region and at most 16,450 of it can ever be
	// meaningful (§6.2's caps); holding that for the GUI's lifetime is ~14% of
	// free heap, and payload-present PLUS a running engrave is the one
	// configuration hardware has never driven to completion.
	//
	// Note the asymmetry and PRESERVE it: §10.1's absent/present decision is
	// deliberately coarse, asking only "are the first 8 bytes MNEMBLOB". A blob
	// that is present but violates §6.2 still shows the menu entry, and
	// unlockPayloadFlow then reports "payload unreadable". Collapsing the two
	// would hide a tampered payload behind an invisible menu entry, which is
	// precisely the signal §2.2 item 4 exists to raise.
	var payloadReader seal.Reader
	if r := ctx.Platform.PayloadReader(); r != nil && r.Probe() {
		payloadReader = r
	}

	// The SYSTEMWIDE payload, offered once at boot. Separate from the Sealed
	// Payload above in every way that matters -- different container, different
	// region (0x10D00000), different program -- and the Sealed Payload's format is
	// frozen except for the narrow v2 amendment (S1b §14.11), which this program
	// does not touch.
	//
	// Offered, not imposed: syswLoadFlow asks before reading, and a machine with
	// no payload never sees a prompt at all. The operator can also reach it any
	// time from the `Load Payload` carousel entry, which is why declining here
	// costs nothing.
	// G-P3.15 / SPEC §3.3, WHICH RULED THE MENU APPEARS IMMEDIATELY AFTER A
	// SUCCESSFUL LOAD. This called syswLoadFlow directly and returned to the
	// carousel, so syswPayloadMenu -- documented as "the Load Payload carousel
	// entry" -- was reachable ONLY by navigating there afterwards, never at the
	// moment the ruling names. A gate that says "the menu exists and lists what
	// the payload holds" passes on the menu alone while the ruled behaviour
	// stays untrue; this is the second half of it.
	//
	// BACK is the exit, as §3.3 requires, and syswPayloadMenu's ChoiceScreen
	// returns ok=false on cancel -- so a machine whose operator does not want
	// the menu is one button from the carousel, and a machine with no payload
	// never sees it at all.
	if syswLoadFlow(ctx, th, ctx.Platform.SyswReader(), true) {
		syswPayloadMenu(ctx, th)
	}

	s := &StartScreen{
		Version:    version,
		hasPayload: payloadReader != nil,
	}
	// !ctx.Done, not a bare loop. ctx.Done is set exactly when the frame
	// consumer stops ranging, and StartScreen.Flow then returns immediately
	// without drawing -- so a bare loop spins at full tilt and never yields
	// another frame, which hangs the shutdown instead of ending it. Every
	// other flow in this file already reads !ctx.Done.
	for !ctx.Done {
		act, ok := s.Flow(ctx, th)
		if !ok {
			continue
		}
		obj := act.scan
		if obj == nil {
			switch act.prog {
			case qaProgram:
				// Gated so qaEngraveFlow does not link into the Refugium build
				// (F7 §4.1, round 3 N-3). No tag reaches it there anyway: the
				// only producer is the default build's FOREVERLAURA! command.
				if !refugiumProfile {
					qaEngraveFlow(ctx)
				}
				continue
			case engraveXpub:
				deriveXpubFlow(ctx, th)
				continue
			case engraveBundle:
				bundleFlow(ctx, th)
				continue
			case engraveSingleSig:
				engraveSingleSigFlow(ctx, th)
				continue
			case engraveMultisig:
				engraveMultisigFlow(ctx, th)
				continue
			case walletPolicy:
				walletPolicyFlow(ctx, th)
				continue
			case engraveTransaction:
				engraveTransactionFlow(ctx, th)
				continue
			case loadPayload:
				syswPayloadMenu(ctx, th)
				continue
			case bip85Derive:
				bip85DeriveFlow(ctx, th)
				continue
			case unlockPayload:
				unlockPayloadFlow(ctx, th, payloadReader)
				continue
			case engravePassphrase:
				engravePassphraseFlow(ctx, th)
				continue
			case engraveText:
				engraveTextFlow(ctx, th)
				continue
			case backupWallet:
				mnemonic, ok := newInputFlow(ctx, th)
				if !ok {
					continue
				}
				obj = mnemonic
			}
		}
		if !engraveObjectFlow(ctx, th, obj) {
			s.Status = scanUnknownFormat
		}
	}
}

type StartScreen struct {
	Version string
	Status  scanStatus
	// hasPayload is §10.1's detection result, set once by uiFlow from the
	// Platform.PayloadReader probe.
	//
	// A BOOL rather than a `lastNav program` field, deliberately: StartScreen
	// is constructed as new(StartScreen) at sixteen sites across the suite, and
	// a zero-valued program field would mean backupWallet -- collapsing the
	// carousel to a single entry everywhere the screen is built that way. The
	// zero value has to mean "no payload", and this is the only shape in which
	// it does.
	hasPayload  bool
	prog        program
	scanTimeout time.Time
}

// lastNav is the LAST NAVIGABLE program, and the bound every wrap and pager
// site takes (§10.1). unlockPayload is appended after bip85Derive and shown
// only when a payload is present, so the entire conditionality of the menu
// entry is this one value.
func (m *StartScreen) lastNav() program {
	if m.hasPayload {
		return unlockPayload
	}
	return bip85Derive
}

type startScreenAction struct {
	prog program
	scan any
}

const scanStatusTimeout = 1 * time.Second

func (m *StartScreen) Flow(ctx *Context, th *Colors) (startScreenAction, bool) {
	// One loop, one shape, one backoff -- see startScanner (F-126). A nil
	// reader is handled there and yields a channel that never delivers.
	scans, stopScanner := startScanner(ctx, ctx.nfcReader())
	defer stopScanner()
	selectBtn := &Clickable{Button: Button3, AltButton: Center}
	// The program pager must be driveable by TOUCH, not just by Left/Right
	// button events: SeedHammer II has no directional buttons at all -- its
	// only production input is the ft6x36 capacitive panel, which emits
	// PointerEvents. Clickable.Next routes both ButtonFilter(c.Button) and
	// PointerFilter(c), so binding the arrows to Left/Right keeps the button
	// path (and the existing tests) working while making them touchable.
	prevBtn := &Clickable{Button: Left}
	nextBtn := &Clickable{Button: Right}
	for !ctx.Done {
		if selectBtn.Clicked(ctx) {
			return startScreenAction{prog: m.prog}, true
		}
		select {
		case scan := <-scans:
			if time.Now().Before(m.scanTimeout) {
				m.Status = max(m.Status, scan.Status)
			} else {
				m.Status = scan.Status
			}
			m.scanTimeout = time.Now().Add(scanStatusTimeout)
			if scan.Object == nil && scan.Status == scanIdle {
				break
			}
			if cnt := scan.Object; cnt != nil {
				if cmd, ok := cnt.(debugCommand); ok {
					// The arm lives in a build-tag pair (debugcmd_default.go,
					// debugcmd_refugium.go) so the Refugium build carries
					// neither command (Refugium plan F7 §4.1).
					switch res, act := handleDebugCommand(ctx, m, cmd); res {
					case debugReturn:
						return act, true
					case debugStay:
						continue
					}
				}
				return startScreenAction{scan: cnt}, true
			}
		default:
		}
		for prevBtn.Clicked(ctx) {
			m.prog--
			if m.prog < 0 {
				m.prog = m.lastNav()
			}
		}
		for nextBtn.Clicked(ctx) {
			m.prog++
			if m.prog > m.lastNav() {
				m.prog = 0
			}
		}
		dims := ctx.Platform.DisplaySize()
		nav, _ := layoutNavigation(&ctx.B, th, dims,
			NavButton{Clickable: selectBtn, Style: StylePrimary, Icon: assets.IconCheckmark},
		)
		content := m.draw(ctx, th, dims, prevBtn, nextBtn)
		ctx.Frame(op.Layer(nav, content))
	}
	return startScreenAction{}, false
}

func (m *StartScreen) draw(ctx *Context, th *Colors, dims image.Point, prevBtn, nextBtn *Clickable) op.Op {
	var titleTxt string
	switch m.prog {
	case backupWallet:
		titleTxt = "Backup Wallet"
	case engravePassphrase:
		titleTxt = "BIP-39 Password"
	case engraveText:
		titleTxt = "Engrave Text"
	case engraveXpub:
		titleTxt = "Account Xpub"
	case engraveBundle:
		titleTxt = "Engrave Bundle"
	case engraveSingleSig:
		titleTxt = "Engrave Single-Sig"
	case engraveMultisig:
		titleTxt = "Engrave Multisig"
	case walletPolicy:
		titleTxt = "Wallet Policy"
	case engraveTransaction:
		titleTxt = "Engrave Transaction"
	case loadPayload:
		titleTxt = "Load Payload"
	case bip85Derive:
		titleTxt = "BIP-85 Child Seed"
	case unlockPayload:
		titleTxt = "Sealed Payload"
	}

	title, _ := layoutTitle(ctx, dims.X, th.Text, titleTxt)

	r := layout.Rectangle{Max: dims}
	content, sz := m.layout(&ctx.B, th, dims.X, prevBtn, nextBtn)
	content = content.Offset(r.Center(sz))

	// The version label is measured BEFORE the pager is placed, because the
	// pager's room depends on it. F-154: both live in the bottom strip, the
	// pager was centred on the FULL width, and the version text is anchored to
	// the right edge — so every program added pushed the dot row further into
	// the text until they overlapped. Measured on the emulator's own
	// framebuffer at ten programs: two dots drawn around "Fi" and "rm" of
	// "Firmware: …", enclosing the letters.
	//
	// Centring on the full width is what is wrong, not the spacing. At 480px
	// with the version text starting near x=306 the pager can be at most ~132px
	// however tightly the dots are packed, and ten 13px dots do not fit in that
	// even edge to edge. So the pager is centred in the room it ACTUALLY has.
	ver, versz := widget.Labelw(&ctx.B, ctx.Styles.debug, 200, th.Text, m.Version)
	ver = ver.Offset(r.SE(versz.Add(image.Pt(4, 0))))

	inner, sz := layoutMainPager(&ctx.B, th, m.prog, m.lastNav())
	_, middle := r.CutBottom(leadingSize)
	// Room = everything left of the version label, less a gap the width of one
	// space. If the pager is wider than that it is centred on the screen as
	// before: an overflowing row is a layout that has run out, and shoving it
	// left would only trade an overlap with the text for one with the logo.
	pagerRegion := middle
	if room := middle.Max.X - versz.X - 4 - 4; sz.X <= room-middle.Min.X {
		pagerRegion.Max.X = room
	}
	inner = inner.Offset(pagerRegion.Center(sz))
	sttxt := ""
	if time.Now().Before(m.scanTimeout) {
		ctx.WakeupAt(m.scanTimeout)
		switch m.Status {
		case scanFailed:
			sttxt = "Scan error"
		case scanOverflow:
			sttxt = "Content too large"
		case scanStarted:
			sttxt = "Scanning..."
		case scanUnknownFormat:
			sttxt = "Unknown format"
		}
	}
	subt, sz := widget.Labelw(&ctx.B, ctx.Styles.subtitle, 300, th.Text, sttxt)
	subt = subt.Offset(r.S(sz).Sub(image.Pt(0, 16)))

	logo, sz := widget.Labelw(&ctx.B, ctx.Styles.debug, 100, th.Text, "SeedHammer")
	logo = logo.Offset(r.SW(sz).Add(image.Pt(3, 0)))
	return op.Layer(
		title,
		content,
		inner,
		subt,
		ver, logo,
		op.Color(&ctx.B, th.Background),
	)
}

func layoutTitle(ctx *Context, width int, col color.RGBA, title string) (op.Op, image.Rectangle) {
	return layoutTitlef(ctx, width, col, "%s", title)
}

func layoutTitlef(ctx *Context, width int, col color.RGBA, format string, args ...any) (op.Op, image.Rectangle) {
	const margin = 8
	lbl, sz := widget.Labelwf(&ctx.B, ctx.Styles.title, width-2*16, col, format, args...)
	pos := image.Pt((width-sz.X)/2, margin)
	return lbl.Offset(pos), image.Rectangle{
		Min: pos,
		Max: pos.Add(sz),
	}
}

type ButtonStyle int

const (
	StyleNone ButtonStyle = iota
	StyleSecondary
	StylePrimary
)

type NavButton struct {
	Clickable *Clickable
	Style     ButtonStyle
	Icon      image.Image
	Progress  float32
}

func layoutNavigation(buf *op.Buffer, th *Colors, dims image.Point, btns ...NavButton) (op.Op, image.Rectangle) {
	navsz := assets.NavBtnPrimary.Bounds().Size()
	button := func(buf *op.Buffer, b NavButton, t op.Tag, pressed bool) op.Op {
		if b.Style == StyleNone {
			return op.Op{}
		}
		content := op.Input(buf, t).Clip(assets.NavBtnPrimary.Bounds())
		if b.Progress == 0 && pressed {
			content = op.Layer(
				content,
				op.Compose(
					op.Color(buf, color.RGBA{A: theme.activeMask}),
					op.Mask(buf, assets.NavBtnPrimary),
				),
			)
		}
		const offset = 9
		var icn op.MaskOp
		if b.Progress > 0 {
			icn = (&ProgressImage{
				Progress: b.Progress,
				Src:      assets.IconProgress,
			}).Op(buf)
		} else {
			icn = op.Mask(buf, b.Icon)
		}
		content = op.Layer(
			content,
			op.Compose(
				op.Color(buf, th.Text),
				icn.Offset(image.Pt(offset, offset)),
			),
		)
		switch b.Style {
		case StyleSecondary:
			content = op.Layer(
				content,
				op.Compose(
					op.Color(buf, th.Text),
					op.Mask(buf, assets.NavBtnSecondary),
				),
				op.Compose(
					op.Color(buf, th.Background),
					op.Mask(buf, assets.NavBtnPrimary),
				),
			)
		case StylePrimary:
			content = op.Layer(
				content,
				op.Compose(
					op.Color(buf, th.Primary),
					op.Mask(buf, assets.NavBtnPrimary),
				),
			)
		}
		return content
	}
	btnsz := assets.NavBtnPrimary.Bounds().Size()
	ys := [3]int{
		leadingSize,
		(dims.Y - btnsz.Y) / 2,
		dims.Y - leadingSize - btnsz.Y,
	}
	var r image.Rectangle
	var content op.Op
	for _, b := range btns {
		clk := b.Clickable
		idx := int(clk.Button - Button1)
		pressed := clk.Pressed && clk.Entered
		bop := button(buf, b, clk, pressed)
		y := ys[idx]
		pos := image.Pt(dims.X-btnsz.X, y)
		content = op.Layer(content, bop.Offset(pos))
		r = r.Union(image.Rectangle{
			Min: pos,
			Max: pos.Add(navsz),
		})
	}
	return content, r
}

func (m *StartScreen) layout(buf *op.Buffer, th *Colors, width int, prevBtn, nextBtn *Clickable) (op.Op, image.Point) {
	const margin = 16

	left := op.Compose(
		op.Color(buf, th.Text),
		op.Mask(buf, assets.ArrowLeft),
	)
	var h layout.Align
	leftsz := h.Add(assets.ArrowLeft.Bounds().Size())
	leftPos := image.Pt(margin, h.Y(leftsz))
	left = left.Offset(leftPos)

	right := op.Compose(
		op.Color(buf, th.Text),
		op.Mask(buf, assets.ArrowRight),
	)
	rightsz := h.Add(assets.ArrowRight.Bounds().Size())
	rightPos := image.Pt(width-margin-rightsz.X, h.Y(rightsz))
	right = right.Offset(rightPos)

	plates, sz := layoutMainPlates(buf, m.prog)
	contentsz := h.Add(sz)

	content := plates.Offset(image.Pt((width-contentsz.X)/2, 8+h.Y(contentsz)))
	npage := int(m.lastNav()) + 1
	if npage > 1 {
		// The arrow glyphs are only a few pixels wide -- far too small to hit
		// with a fingertip, and on SeedHammer II touch is the ONLY input. Give
		// each arrow a touch target spanning the full height of the pager row
		// and running out to the screen edge, so the whole left/right margin
		// steps the program.
		leftHit := image.Rectangle{
			Max: image.Pt(leftPos.X+leftsz.X+margin, h.Size.Y),
		}
		rightHit := image.Rectangle{
			Min: image.Pt(rightPos.X-margin, 0),
			Max: image.Pt(width, h.Size.Y),
		}
		content = op.Layer(content,
			left, op.Input(buf, prevBtn).Clip(leftHit),
			right, op.Input(buf, nextBtn).Clip(rightHit),
		)
	}

	return content, image.Pt(width, h.Size.Y)
}

func layoutMainPlates(buf *op.Buffer, page program) (op.Op, image.Point) {
	switch page {
	case backupWallet, engravePassphrase, engraveText, engraveXpub, engraveBundle, engraveSingleSig, engraveMultisig, walletPolicy, engraveTransaction, loadPayload, bip85Derive, unlockPayload:
		img := assets.Hammer
		o := op.Image(buf, img)
		return o, img.Bounds().Size()
	}
	panic("invalid page")
}

// layoutMainPager draws one dot per navigable program, filling dot int(page).
//
// lastNav is a PARAMETER rather than a package constant because the last
// navigable program is now a runtime value (§10.1): layoutMainPager is a free
// function and cannot see StartScreen.lastNav().
func layoutMainPager(buf *op.Buffer, th *Colors, page, lastNav program) (op.Op, image.Point) {
	npages := int(lastNav) + 1
	const space = 4
	if npages <= 1 {
		return op.Op{}, image.Point{}
	}
	sz := assets.CircleFilled.Bounds().Size()
	var content op.Op
	for i := range npages {
		mask := assets.Circle
		if i == int(page) {
			mask = assets.CircleFilled
		}
		content = op.Layer(content,
			op.Compose(
				op.Color(buf, th.Text),
				op.Mask(buf, mask),
			).Offset(image.Pt((sz.X+space)*i, 0)),
		)
	}
	return content, image.Pt((sz.X+space)*npages-space, sz.Y)
}

func engraveObjectFlow(ctx *Context, th *Colors, obj any) bool {
	switch scan := obj.(type) {
	case bip39.Mnemonic:
		backupWalletFlow(ctx, th, scan)
	case slip39words.Share:
		return engraveSLIP39(ctx, th, scan)
	case codex32.String:
		return engraveCodex32(ctx, th, scan)
	case *bip380.Descriptor:
		descriptorScanFlow(ctx, th, scan)
		return descriptorScanRead(scan)
	case mdmkText:
		mdmkFlow(ctx, th, scan)
	case mtText:
		// A scanned chunk enters the transaction program's gather, so it is
		// never dropped and never engraved alone.
		engraveTransactionFlowSeeded(ctx, th, string(scan))
	case freeTextScan:
		// §5.3's two new record forms, arriving the way §2.1 says everything
		// else already may. Both are srcNFC by construction -- this switch is
		// only ever reached from a scan -- and each program's own acceptance
		// screen states that (F3) before anything is entered.
		engraveTextFlowFrom(ctx, th, string(scan), srcNFC)
	case passScan:
		engravePassphraseFlowFrom(ctx, th, scan, srcNFC)
	default:
		return false
	}
	return true
}

// validateMdmk lays out an md1/mk1 string as TEXT+QR / TEXT / QR-ONLY plates,
// mirroring validateDescriptor but engraving the string verbatim (the QR
// payload is the string itself). Modes that don't fit a plate are dropped; an
// error is returned only if none fit.
// validateMdmk renders s as every engraving variant that fits a plate.
//
// It takes the Platform rather than engrave.Params because it needs both: the
// params come from the platform at every one of its call sites, production and
// test alike, and the platform is also who gui/engraved_hook.go offers the
// rendered text to. Passing both would have made the second derivable from the
// first and let them disagree.
//
// title and footer are S6b spec 1.1/1.3's plate marking, PLUMBED THROUGH
// VERBATIM: validateMdmk learns nothing about flows or predicates (R-A/R-B are
// enforced at the CALLER, not here) -- it just carries whatever the caller
// supplies into every variant's backup.Text, which is what makes the marking
// render identically in TEXT+QR, TEXT ONLY and QR ONLY (title/footer are plate
// rows, not paragraph content). Every caller but engraveSingleSigFlow (gui/singlesig.go) passes
// "", "" -- Go has no default parameters.
func validateMdmk(pl Platform, s, title, footer string) ([]string, []Plate, error) {
	return validateMdmkStrings(pl, []string{s}, title, footer)
}

// validateMdmkStrings is validateMdmk over a PACKED plate: the strings
// bundlePlatePlan put on one plate, as separate paragraphs, verbatim (I-4).
//
// A ONE-STRING PLATE IS BYTE-FOR-BYTE WHAT IT ALWAYS WAS -- the three variants,
// the same paragraph, the same order -- which is what keeps every non-bundle
// caller (mdmkFlow, unlockEngraveFlow, deriveXpubFlow) and their goldens
// unchanged.
//
// A PACKED PLATE IS OFFERED TEXT ONLY, and the QR variants are dropped rather
// than tried, because on a multi-paragraph plate they are WRONG rather than
// large. EngraveText advances a paragraph by its TEXT lines only, while a code
// occupies twelve rows from two rows below that paragraph's top, so paragraph
// n's code is drawn across paragraphs n+1 onward; and a text-less paragraph's
// code is centered on the PLATE, so a QR-ONLY packed plate stacks every code on
// one spot. Both lay out INSIDE the plate, so toPlate reports a fit for them --
// offering either would cut overlapping ink on steel with the fit check
// agreeing. Since F-434 backup.EngraveText REFUSES that arrangement outright
// (backup.ErrMultiParagraphQR), so dropping the variants here is a deliberate
// choice and no longer the only thing standing between a packed plate and an
// overlaid code. (Measured at the shipped font on three 85-char md1 chunks:
// paragraph 0's code spans y 67840..311040, paragraphs 1 and 2 start at 122880
// and 202240.) The mt sibling reaches the same arrangement from the other
// direction: planTransactionTextPlates packs TEXT-ONLY paragraphs and puts the
// codes on plates of their own.
func validateMdmkStrings(pl Platform, strs []string, title, footer string) ([]string, []Plate, error) {
	return validateMdmkStringsMode(pl, strs, title, footer, false)
}

// kitTextOnlyLayout is the kit door's plate layout (SPEC_systemwide_payloads.md
// 14e, Q10): TEXT ONLY, whatever the number of strings, registered and
// announced exactly as validateMdmkStrings' plates are.
func kitTextOnlyLayout(pl Platform, strs []string, title, footer string) ([]string, []Plate, error) {
	return validateMdmkStringsMode(pl, strs, title, footer, true)
}

// plateMarkHook is a test-only seam on the marking of each md1, mk1, ms1, mr1 and
// descriptor plate laid out. nil in production.
var plateMarkHook func(title, footer string)

// validateMdmkStringsMode is validateMdmkStrings with the kit door's one
// switch: textOnly drops the QR variants of a one-string plate.
func validateMdmkStringsMode(pl Platform, strs []string, title, footer string, textOnly bool) ([]string, []Plate, error) {
	if plateMarkHook != nil {
		plateMarkHook(title, footer)
	}
	params := pl.EngraverParams()
	const qrScale = 3
	type textEngraving struct {
		Label      string
		Paragraphs []backup.Paragraph
	}
	var engravings []textEngraving
	var seedQR engrave.Engraving
	if len(strs) == 1 && (textOnly || noMS1QR(strs[0])) {
		// No QR of an ms1 string in the Refugium build. An ms1 seed card's
		// TEXT + QR is the SeedQR plate instead, cut ahead of TEXT ONLY.
		engravings = []textEngraving{
			{"TEXT ONLY", []backup.Paragraph{{Text: strs[0]}}},
		}
		if !textOnly {
			c, err := codex32.New(strs[0])
			if err == nil && ms1SeedQRReason(c) == "" {
				seedQR, err = unlockCodex32SeedQRPlan(params, c, title)
				if err != nil {
					return nil, nil, err
				}
				if seedStringPlanHook != nil {
					seedStringPlanHook(seedQR)
				}
			}
		}
	} else if len(strs) == 1 {
		qrc, err := qr.Encode(strs[0], qr.L)
		if err != nil {
			return nil, nil, err
		}
		engravings = []textEngraving{
			{"TEXT + QR", []backup.Paragraph{{Text: strs[0], QR: qrc, QRScale: qrScale}}},
			{"TEXT ONLY", []backup.Paragraph{{Text: strs[0]}}},
			{"QR ONLY", []backup.Paragraph{{QR: qrc, QRScale: qrScale}}},
		}
	} else {
		engravings = []textEngraving{
			{"TEXT ONLY", bundlePlateParagraphs(strs)},
		}
	}
	var validLabels []string
	var validEngravings []Plate
	var lastErr error
	if seedQR != nil {
		if p, err := toPlate(seedQR, params); err != nil {
			lastErr = err
		} else {
			validLabels = append(validLabels, "TEXT + QR")
			validEngravings = append(validEngravings, p)
		}
	}
	for _, e := range engravings {
		plate := backup.Text{
			Paragraphs: e.Paragraphs,
			Font:       sh.Font,
			Title:      title,
			Footer:     footer,
		}
		plan, err := backup.EngraveText(params, plate)
		if err != nil {
			lastErr = err
			continue
		}
		p, err := toPlate(plan, params)
		if err != nil {
			lastErr = err
			continue
		}
		validLabels = append(validLabels, e.Label)
		validEngravings = append(validEngravings, p)
	}
	if len(validEngravings) == 0 {
		return nil, nil, lastErr
	}
	// Number the variants, and offer the text all of them render. Every variant
	// gets its OWN id because the operator has not chosen yet and any of the
	// three may be the one that is cut; announcing one id would make the census
	// depend on which variant they picked.
	for i := range validEngravings {
		plateTextSeq++
		validEngravings[i].id = plateTextSeq
	}
	// The plates, not an id slice: lifting the ids out allocates, and
	// gui/engraved_hook.go does it in a file the firmware never compiles.
	//
	// ONE CENSUS ENTRY PER PLATE, whatever the plate holds: the recorder maps a
	// finished plate id to the text that plate carries, and the walk gates
	// compare its length against the census screen's claim -- which is
	// len(bundlePlatePlan(...)). A packed plate that announced one entry per
	// STRING would put those two out of step by exactly the packing.
	//
	// THE STRINGS GO OVER WHOLE and the joining happens inside
	// gui/engraved_hook.go, for that file's own recorded reason: a join here
	// would allocate on the DEVICE, per validated plate, to build a string
	// nothing on the device reads.
	notifyPlateText(pl, validEngravings, strs)
	return validLabels, validEngravings, nil
}

// mdmkFlow lets the operator pick an engraving variant for an md1/mk1 string
// and engrave it. For mk1 (only) it also offers "Inspect key" — gather the
// chunk set, decode, and display the account metadata (read-only) before
// engraving. md1 behaviour is unchanged until T2c.
func mdmkFlow(ctx *Context, th *Colors, s mdmkText) {
	str := string(s)
	if text, unread := unreadString(str); unread {
		showError(ctx, th, "Engrave", text)
		return
	}
	// Only a string that is a complete card names its network.
	cardTest, err := testNetworkCards(completeCards(str))
	if err != nil {
		showError(ctx, th, "Engrave", err.Error())
		return
	}
	// A string that is a whole wallet card is asked what every road asks.
	if !loadedCardsGate(ctx, th, completeCards(str)) || !checkRunGate(ctx, th, "Engrave", completeCards(str)) {
		return
	}
	test, mark := slices.Contains(cardTest, true), ""
	if test {
		mark = testNetworkTitle
	}
	labels, engravings, err := validateMdmk(ctx.Platform, str, mark, "")
	if err != nil {
		// Only reached if no engraving variant fits a plate (rare for an md1/mk1
		// string). Return silently — like backupSeedStringFlow, NOT like
		// descriptorFlow (whose ErrorScreen "Too Large" copy is descriptor-specific).
		return
	}
	isMK := hasMKPrefix(str)
	isMD := !isMK && hasMDPrefix(str)
	title, lead, choices := "Engrave", "Choose engraving", labels
	inspect := isMK || isMD
	if isMK {
		title, lead = "mk1 key", "Choose action"
		choices = append([]string{"Inspect key"}, labels...)
	} else if isMD {
		title, lead = "md1 descriptor", "Choose action"
		if h, err := md.ParseChunkHeader(str); err == nil && h.TotalChunks > 1 {
			lead = fmt.Sprintf("Part %d of %d of a card. The wallet was not checked. Choose action", h.ChunkIndex+1, h.TotalChunks)
		}
		choices = append([]string{"Inspect descriptor"}, labels...)
	}
	cs := &ChoiceScreen{Title: title, Lead: lead, Choices: choices}
	for {
		choice, ok := cs.Choose(ctx, th)
		if !ok {
			return
		}
		if inspect && choice == 0 {
			if isMK {
				if card, ok := mk1GatherFlow(ctx, th, str); ok {
					mk1DisplayFlow(ctx, th, card)
				}
			} else { // isMD
				tpl, err := md.Decode(str)
				switch {
				case err == nil:
					md1DisplayFlow(ctx, th, tpl)
				case errors.Is(err, md.ErrChunkedUnsupported):
					// A chunked (multi-part) md1: gather the rest of the set, then
					// reassemble + expand + display/verify (#10b). The chunked-flag
					// condition — not a fixed line — anchors this arm.
					md1GatherFlow(ctx, th, str)
				default:
					showError(ctx, th, "md1 descriptor", unreadCardOr(err, "Can't decode this descriptor."))
				}
			}
			continue
		}
		idx := choice
		if inspect {
			idx-- // skip the prepended Inspect entry
		}
		if test {
			if !testNetworkWarning(ctx, th, testNetworkWarningBody) {
				continue
			}
			test = false // once
		}
		if NewEngraveScreen(ctx, engravings[idx]).Engrave(ctx, &engraveTheme) {
			return
		}
	}
}

func backupWalletFlow(ctx *Context, th *Colors, mnemonic bip39.Mnemonic) {
	ss := new(SeedScreen)
	for {
		if !ss.Confirm(ctx, th, mnemonic) {
			return
		}
		mfp, err := masterFingerprintFor(mnemonic, &chaincfg.MainNetParams, "") // bare (won't fail post-Confirm)
		if err != nil {
			showSeedError(ctx, th, ss, mnemonic, err)
			continue
		}
		// Optional passphrase. Fresh ChoiceScreen each iteration (choice defaults to 0=Skip).
		ppChoice := &ChoiceScreen{Title: "Passphrase", Lead: "Add a BIP-39 passphrase?", Choices: []string{"Skip", "Add passphrase"}}
		pass, answered := "", false
		for !answered {
			sel, ok := ppChoice.Choose(ctx, th)
			if !ok {
				break
			}
			if sel == 0 {
				answered = true
				break
			}
			pass, answered = passphraseNewFlowTitled(ctx, th, "Enter Passphrase", false) // Back on the keyboard: ask again
		}
		if !answered {
			continue // Back on the question -> re-Confirm
		}
		note := ""
		if pass != "" {
			passFp, err := masterFingerprintFor(mnemonic, &chaincfg.MainNetParams, pass)
			if err != nil {
				showSeedError(ctx, th, ss, mnemonic, err)
				continue
			}
			chosen := false
			for !chosen {
				fpChoice := &ChoiceScreen{
					Title: "Engrave fingerprint",
					Choices: []string{
						"No passphrase " + fmt.Sprintf("%.8X", mfp), // index 0 = safer default
						"Passphrase " + fmt.Sprintf("%.8X", passFp),
					},
				}
				sel, ok := fpChoice.Choose(ctx, th)
				if !ok {
					break
				}
				if sel == 0 {
					chosen = true
				} else if note, chosen = passphraseNoteChoice(ctx, th, passphraseNoteWordsLead); chosen {
					mfp = passFp // Back on the note question: the fingerprints again
				}
			}
			if !chosen {
				continue // Back from fp choice -> re-Confirm
			}
		}
		plate, err := engraveSeedTitled(ctx.Platform.EngraverParams(), mnemonic, mfp, note)
		if err != nil {
			showSeedError(ctx, th, ss, mnemonic, err)
			continue
		}
		if NewEngraveScreen(ctx, plate).Engrave(ctx, &engraveTheme) {
			// §7: the word-plate verify, offered AFTER the cut and REGARDLESS OF
			// SOURCE — §7.1 says there is no gate the device can honestly
			// evaluate, and the menu carries its own `skip` row so offering it
			// is not forcing it. The baseline is the mnemonic this flow just
			// engraved, still in scope here; nothing reads the session (§7.4).
			plateVerifyFlow(ctx, th, mnemonic)
			return
		}
	}
}

// backupSeedStringFlow returns false when the person went Back: at the Refugium
// build's ms1 plate question, or on the engraving screen.
func backupSeedStringFlow(ctx *Context, th *Colors, s backup.SeedString) bool {
	params := ctx.Platform.EngraverParams()
	var p engrave.Engraving
	var err error
	if noMS1QR(s.Seed) {
		c, perr := codex32.New(s.Seed)
		if perr != nil {
			return true
		}
		withQR, ok := ms1PlateChoice(ctx, th, c)
		if !ok {
			return ctx.Done
		}
		if withQR {
			p, err = unlockCodex32SeedQRPlan(params, c, s.Title)
		} else {
			p, err = engraveSeedStringPlate(params, s)
		}
	} else {
		p, err = engraveSeedStringPlate(params, s)
	}
	if errors.Is(err, backup.ErrSeedQRMismatch) {
		showError(ctx, th, "Secret", seedQRMismatchText)
		return true
	}
	if err != nil {
		return true
	}
	if seedStringPlanHook != nil {
		seedStringPlanHook(p)
	}
	plate, err := toPlate(p, params)
	if err != nil {
		return true
	}
	// Back leads out. Opening the screen again would leave only the plug.
	return NewEngraveScreen(ctx, plate).Engrave(ctx, &engraveTheme) || ctx.Done
}

func descriptorFlow(ctx *Context, th *Colors, desc *bip380.Descriptor) {
	// The plate says the path that the addresses use: a program that restores
	// from a text without one reads another wallet (hunt-w-me F2).
	desc, added := address.WithPaths(desc)
	ds := &DescriptorScreen{
		Descriptor: desc,
		pathAdded:  added,
	}
	for {
		plate, ok := ds.Confirm(ctx, th)
		if !ok {
			break
		}
		completed := NewEngraveScreen(ctx, plate).Engrave(ctx, &engraveTheme)
		if completed {
			return
		}
	}
}

func newInputFlow(ctx *Context, th *Colors) (any, bool) {
	// Backup Wallet takes a mnemonic or a codex32 secret; it REFUSES a
	// passphrase, because it engraves the mnemonic itself and the passphrase is
	// never engraved and never in the QR (§3.3.2).
	if body, ok := syswOffer(ctx, th, sysw.ClassMnemonic, "Seed from where?"); ok {
		if m, err := bip39.ParseMnemonic(body); err == nil {
			return m, true
		}
	}
	// §3.3.2 admits ClassCodex32Secret here too, and this is the one program
	// that already has a carrier for it: the typed menu's `M*1 STRING` row
	// returns the same codex32.String that engraveObjectFlow's case expects
	// (plan stage 13a). The other three seam programs admit the cell as well and
	// CANNOT serve it — §3.1's seam signature returns bip39.Mnemonic, which
	// carries no codex32 secret. The spec records that inconsistency (§3.3.2)
	// and nothing here papers over it.
	//
	// It is a SECOND offer rather than a widened first one because syswOffer
	// takes one class: the operator sees this screen only when the payload holds
	// an ms1 AND either holds no seed or declined it.
	if body, ok := syswOffer(ctx, th, sysw.ClassCodex32Secret, "Seed from where?"); ok {
		if s, err := codex32.New(body); err == nil {
			return s, true
		}
	}
	for {
		cs := &ChoiceScreen{
			Title:   "Input Seed",
			Lead:    "Choose number of words",
			Choices: []string{"12 WORDS", "24 WORDS", "M*1 STRING", "SLIP-39", "SEED XOR"},
		}
		for {
			choice, ok := cs.Choose(ctx, th)
			if !ok {
				return nil, false
			}
			switch choice {
			case 0, 1:
				mnemonic := emptyBIP39Mnemonic([]int{12, 24}[choice])
				inputWordsFlow(ctx, th, mnemonic, 0, "", wordEntryOpts{checksumGate: true})
				if !isEmptyMnemonic(mnemonic) {
					return mnemonic, true
				}
			case 2:
				obj, ok := inputCodex32Flow(ctx, th, "Input m*1 string")
				if ok {
					return obj, true
				}
			case 3:
				n := slip39LengthPick(ctx, th)
				if n == 0 {
					break // back from the word-count picker
				}
				mnemonic := emptySLIP39Mnemonic(n)
				if ok := inputSLIP39Flow(ctx, th, mnemonic, 0, "Input SLIP-39 Share"); !ok {
					break
				}
				share := new(strings.Builder)
				for i, w := range mnemonic {
					if i > 0 {
						share.WriteByte(' ')
					}
					share.WriteString(slip39words.LabelFor(w))
				}
				s, err := slip39words.ParseShare(share.String())
				if err != nil {
					showError(ctx, th, "Invalid SLIP-39 share", slip39words.Describe(err))
					break
				}
				return s, true
			case 4:
				// SEED XOR combine returns a recovered bip39.Mnemonic that rides
				// the existing engraveObjectFlow case bip39.Mnemonic: path. The
				// mandatory fingerprint gate lives inside combineSeedXORFlow.
				m, ok := combineSeedXORFlow(ctx, th)
				if ok {
					return m, true
				}
			}
		}
	}
}

type SeedScreen struct {
	// NoEdit suppresses the edit affordance. Zero value is EDITABLE, so every
	// existing caller keeps today's behaviour; only a payload-sourced seed sets
	// it. For a TYPED seed, editing a word is a typo fix. For an authoritative
	// one it is corruption, and because Confirm's caller then derives a
	// fingerprint from whatever is on screen, the resulting plate is internally
	// self-consistent and does not restore the payload's wallet.
	NoEdit bool

	selected int
	words    []Clickable
}

func (s *SeedScreen) Confirm(ctx *Context, th *Colors, mnemonic bip39.Mnemonic) bool {
	inp := new(InputTracker)
	backBtn := &Clickable{Button: Button1}
	editBtn := &Clickable{Button: Button2, AltButton: Center}
	confirmBtn := &Clickable{Button: Button3}
events:
	for !ctx.Done {
		for i := range s.words {
			c := &s.words[i]
			if c.Clicked(ctx) {
				s.selected = i
			}
		}
		if backBtn.Clicked(ctx) {
			if isEmptyMnemonic(mnemonic) {
				break
			}
			confirm := &ConfirmWarningScreen{
				Title: strings.ToTitle("Discard Seed?"),
				Body:  "Going back will discard the seed.\n\nHold button to confirm.",
				Icon:  assets.IconDiscard,
			}
			for !ctx.Done {
				dims := ctx.Platform.DisplaySize()
				d, res := confirm.Layout(ctx, th, dims)
				switch res {
				case ConfirmNo:
					continue events
				case ConfirmYes:
					return false
				}
				main := s.Draw(ctx, th, dims, mnemonic)
				ctx.Frame(op.Layer(d, main))
			}
		}
		// The guard is on the CLICK HANDLER, not only on the layout below
		// (R0 round 1, I1). Skipping the nav slot alone does NOT close the
		// route: Filter.matches (gui/event.go:155-159) gates a buttonEvent on
		// button identity alone, with no bounds check, so editBtn.Clicked keeps
		// consuming ButtonFilter(Button2) and ButtonFilter(Center) whether or
		// not anything was drawn for it.
		if !s.NoEdit && editBtn.Clicked(ctx) {
			inputWordsFlow(ctx, th, mnemonic, s.selected, "", wordEntryOpts{checksumGate: true})
			continue
		}
		if confirmBtn.Clicked(ctx) {
			if !isMnemonicComplete(mnemonic) {
				continue
			}
			showErr := func(scr *ErrorScreen) {
				for !ctx.Done {
					dims := ctx.Platform.DisplaySize()
					d, dismissed := scr.Layout(ctx, th, dims)
					if dismissed {
						break
					}
					main := s.Draw(ctx, th, dims, mnemonic)
					ctx.Frame(op.Layer(d, main))
				}
			}
			if !mnemonic.Valid() {
				scr := &ErrorScreen{
					Title: "Invalid Seed",
				}
				var words []string
				for _, w := range mnemonic {
					words = append(words, bip39.LabelFor(w))
				}
				if nonstandard.ElectrumSeed(strings.Join(words, " ")) {
					scr.Body = "Electrum seeds are not supported."
				} else {
					scr.Body = "The seed phrase is invalid.\n\nCheck the words and try again."
				}
				showErr(scr)
				continue
			}
			// A VALIDITY PROBE: only `ok` is wanted, but deriveMasterKey returns a
			// live master private key regardless. Discarding it into _ left
			// seed-equivalent material unscrubbed on the seed-entry path.
			mk, ok := deriveMasterKey(mnemonic, &chaincfg.MainNetParams, "")
			if ok {
				mk.Zero()
			}
			if !ok {
				showErr(&ErrorScreen{
					Title: "Invalid Seed",
					Body:  "The seed is invalid.",
				})
				continue
			}
			return true
		}
		for {
			e, ok := inp.Next(ctx, ButtonFilter(Up), ButtonFilter(Down))
			if !ok {
				break
			}
			if e, ok := e.AsButton(); ok {
				switch e.Button {
				case Down:
					if e.Pressed && s.selected < len(mnemonic)-1 {
						s.selected++
					}
				case Up:
					if e.Pressed && s.selected > 0 {
						s.selected--
					}
				}
			}
		}

		dims := ctx.Platform.DisplaySize()
		navBtns := []NavButton{
			{Clickable: backBtn, Style: StyleSecondary, Icon: assets.IconBack},
		}
		// ...and the slot is skipped too, so the icon disappears rather than
		// sitting there doing nothing.
		if !s.NoEdit {
			navBtns = append(navBtns,
				NavButton{Clickable: editBtn, Style: StyleSecondary, Icon: assets.IconEdit})
		}
		nav, _ := layoutNavigation(&ctx.B, th, dims, navBtns...)
		if isMnemonicComplete(mnemonic) {
			nav2, _ := layoutNavigation(&ctx.B, th, dims, []NavButton{
				{Clickable: confirmBtn, Style: StylePrimary, Icon: assets.IconCheckmark},
			}...)
			nav = op.Layer(nav, nav2)
		}
		content := s.Draw(ctx, th, dims, mnemonic)

		ctx.Frame(op.Layer(
			nav,
			content,
		))
	}
	return false
}

func isMnemonicComplete(m bip39.Mnemonic) bool {
	if slices.Contains(m, -1) {
		return false
	}
	return len(m) > 0
}

func (s *SeedScreen) Draw(ctx *Context, th *Colors, dims image.Point, mnemonic bip39.Mnemonic) op.Op {
	if len(s.words) != len(mnemonic) {
		s.words = make([]Clickable, len(mnemonic))
	}

	style := ctx.Styles.word
	longestPrefix := style.Measure(math.MaxInt, "24: ")
	layoutWord := func(b *op.Buffer, col color.RGBA, n int, word string) (op.Op, image.Point) {
		numOp, prefix := widget.Labelf(b, style, col, "%d: ", n)
		numOp = numOp.Offset(image.Pt(longestPrefix.X-prefix.X, 0))
		txtOp, txt := widget.Label(b, style, col, word)
		txtOp = txtOp.Offset(image.Pt(longestPrefix.X, 0))
		return op.Layer(numOp, txtOp), image.Pt(longestPrefix.X+txt.X, txt.Y)
	}

	y := 0
	_, longest := layoutWord(nil, color.RGBA{}, 24, widestWord)
	r := layout.Rectangle{Max: dims}
	navw := assets.NavBtnPrimary.Bounds().Dx()
	list := r.Shrink(leadingSize, 0, 0, 0)
	content := list.Shrink(scrollFadeDist, navw, scrollFadeDist, navw)
	lineHeight := longest.Y + 2
	linesPerPage := content.Dy() / lineHeight
	scroll := s.selected - linesPerPage/2
	maxScroll := len(mnemonic) - linesPerPage
	if scroll > maxScroll {
		scroll = maxScroll
	}
	if scroll < 0 {
		scroll = 0
	}
	largeScreen := dims.X >= 480
	if largeScreen {
		scroll = 0
	}
	off := content.Min.Add(image.Pt(0, -scroll*lineHeight))
	var m op.Op
	for i, w := range mnemonic {
		col := th.Text
		if i == s.selected {
			col = th.Background
		}
		r := image.Rectangle{Max: longest}
		word := bip39.LabelFor(w)
		w, _ := layoutWord(&ctx.B, col, i+1, word)
		inp := op.Input(&ctx.B, &s.words[i]).Clip(r)
		wordOp := op.Layer(
			w,
			inp,
		)
		if i == s.selected {
			col = th.Background
			r.Min.Y -= 3
			r.Max.Y += buttonPadY
			r.Min.X -= buttonPadX
			r.Max.X += buttonPadX
			wordOp = op.Layer(
				wordOp,
				op.Compose(
					op.Color(&ctx.B, th.Text),
					op.RoundedRect2(&ctx.B, r, cornerRadius),
				),
			)
		}
		pos := image.Pt(0, y).Add(off)
		m = op.Layer(
			m,
			wordOp.Offset(pos),
		)
		y += lineHeight
		// TODO: hack to show words on two columns in
		// touch mode.
		if largeScreen && i == 11 {
			y = 0
			off.X += longest.X + 16
		}
	}
	m = fadeClip(&ctx.B, m, image.Rectangle(list))
	title, _ := layoutTitle(ctx, dims.X, th.Text, "Engrave Seed")
	return op.Layer(
		m,
		title,
		op.Color(&ctx.B, th.Background),
	)
}

type DescriptorScreen struct {
	Descriptor *bip380.Descriptor
	// testNetworkAccepted: the operator went on past the test-network warning.
	testNetworkAccepted bool
	// pathAdded: a key named no path, and Descriptor says the one added.
	pathAdded bool
}

const descriptorPathAdded = "Path added: a key had none, so the plate says /<0;1>/* there."

func (s *DescriptorScreen) Confirm(ctx *Context, th *Colors) (Plate, bool) {
	showErr := func(errScreen *ErrorScreen) {
		for !ctx.Done {
			dims := ctx.Platform.DisplaySize()
			d, dismissed := errScreen.Layout(ctx, th, dims)
			if dismissed {
				break
			}
			main := s.Draw(ctx, th, dims)
			ctx.Frame(op.Layer(d, main))
		}
	}
	backBtn := &Clickable{Button: Button1}
	addrBtn := &Clickable{Button: Button2}
	confirmBtn := &Clickable{Button: Button3}
	// Hoisted out of the frame loop: address.Supported→Receive(desc,0) runs
	// secp256k1 derivation (allocating); computing it per-frame would break the
	// TestAllocs 0-alloc gate. Once, here. (spec §2 inv. 2/6, §4.1.)
	supported := address.Supported(s.Descriptor)
	// F-530: A POLICY REFUSAL, KEPT SEPARATE FROM THE CAPABILITY ANSWER.
	//
	// address.Supported asks "can this device derive it" and the answer here is
	// yes -- address.Receive returns a perfectly good address for a descriptor
	// with a repeated key. Folding the refusal into Supported would erase that
	// distinction, and the F-531 review is explicit about why it matters: a
	// capability gap is measured by its absence, a policy refusal has a working
	// deriver underneath it, and a test that cannot tell them apart stops
	// gating either.
	//
	// BOTH BRANCHES OF THE BUTTON, because both derive. "Verify an address"
	// runs address.Find and answers "Controlled by this descriptor" -- an
	// endorsement of one specific address the operator is about to send to,
	// which is a stronger claim than merely listing addresses, not a weaker one.
	_, _, reusesAKey := descriptorRepeatsAKey(s.Descriptor)
	for !ctx.Done {
		if backBtn.Clicked(ctx) {
			break
		}
		// Drain Button2 every frame; act only when supported (queue-head idiom).
		if addrBtn.Clicked(ctx) && supported && !reusesAKey {
			cs := &ChoiceScreen{Title: "Addresses", Lead: "Choose", Choices: []string{"Show addresses", "Verify an address"}}
			switch choice, ok := cs.Choose(ctx, th); {
			case !ok:
			case choice == 0:
				descriptorAddressFlow(ctx, th, s.Descriptor)
			default:
				verifyAddressFlow(ctx, th, s.Descriptor)
			}
			continue
		}
		if confirmBtn.Clicked(ctx) {
			labels, engravings, err := validateDescriptor(ctx.Platform.EngraverParams(), s.Descriptor)
			if err != nil {
				showErr(NewErrorScreen(err))
				continue
			}
			if !s.testNetworkAccepted && descriptorOnTestNetwork(s.Descriptor) {
				if !testNetworkWarning(ctx, th, testNetworkWarningBody) {
					continue
				}
				s.testNetworkAccepted = true
			}
			cs := &ChoiceScreen{
				Title:   "Engrave",
				Lead:    "Choose engraving",
				Choices: labels,
			}
			choice, ok := cs.Choose(ctx, th)
			if ok {
				e := engravings[choice]
				return e, true
			}
		}

		dims := ctx.Platform.DisplaySize()
		// Fixed 3-element literal (non-escaping → 0-alloc). The address button is
		// StyleNone when unsupported (rendered empty) — NOT an append chain
		// (which would heap-alloc and break TestAllocs on this benchmarked screen).
		addrStyle := StyleSecondary
		if !supported || reusesAKey {
			addrStyle = StyleNone
		}
		nav, _ := layoutNavigation(&ctx.B, th, dims, []NavButton{
			{Clickable: backBtn, Style: StyleSecondary, Icon: assets.IconBack},
			{Clickable: addrBtn, Style: addrStyle, Icon: assets.IconInfo},
			{Clickable: confirmBtn, Style: StylePrimary, Icon: assets.IconCheckmark},
		}...)
		content := s.Draw(ctx, th, dims)
		ctx.Frame(op.Layer(nav, content))
	}
	return Plate{}, false
}

func (s *DescriptorScreen) Draw(ctx *Context, th *Colors, dims image.Point) op.Op {
	const infoSpacing = 8

	desc := s.Descriptor

	// Title.
	r := layout.Rectangle{Max: dims}

	btnw := assets.NavBtnPrimary.Bounds().Dx()
	body := r.Shrink(leadingSize, btnw, 0, btnw)

	var bodytxt richText

	bodyst := ctx.Styles.body
	subst := ctx.Styles.subtitle

	// F-530: THE WARNING LEADS, above every line a scanned artefact controls.
	//
	// It used to sit last, after Title/Type/Script, and review I-1 pushed it off
	// the bottom with a Title -- an unbounded string out of the scanned payload
	// (nonstandard/parse.go's BlueWallet `Name:` and JSON `label`). At 200
	// characters the funds sentence itself was cut mid-clause, leaving
	// "2-of-3 multisig", a fragment, and an empty Button2: the silent refusal
	// this block exists to prevent, restored by a field the attacker supplies.
	// The plate is still engravable from this screen, so that decision was
	// being made with no warning at all.
	//
	// Nothing can push it down now, because nothing is above it. That is a
	// stronger guarantee than any length budget, which is why the ordering is
	// the fix and the Title cap below is only the belt.
	_, _, reused := descriptorRepeatsAKey(desc)
	if reused {
		bodytxt.Add(&ctx.B, bodyst, body.Dx(), th.Text, composerCopyDescriptorRepeatsAKey())
		bodytxt.Add(&ctx.B, bodyst, body.Dx(), th.Text, composerCopyNoAddressesDuplicateKeys())
		bodytxt.Y += infoSpacing
	}
	// Above the scanned Title, for the same reason.
	if s.pathAdded {
		bodytxt.Add(&ctx.B, bodyst, body.Dx(), th.Text, descriptorPathAdded)
		bodytxt.Y += infoSpacing
	}

	if desc.Title != "" {
		bodytxt.Add(&ctx.B, subst, body.Dx(), th.Text, "Title")
		// TRUNCATED FOR DISPLAY ONLY (review I-1). The descriptor keeps its
		// full Title -- this changes what this screen draws, not what is
		// engraved. An unbounded scanned string on a screen that neither
		// scrolls nor clips pushes whatever follows it into nowhere, and Type
		// and Script are worth protecting too.
		bodytxt.Add(&ctx.B, bodyst, body.Dx(), th.Text, truncateForDisplay(desc.Title, maxTitleDrawn))
		bodytxt.Y += infoSpacing
	}
	bodytxt.Add(&ctx.B, subst, body.Dx(), th.Text, "Type")
	testnet := any("") // TODO: TinyGo allocates without explicit interface conversion.
	if len(desc.Keys) > 0 && desc.Keys[0].Network != &chaincfg.MainNetParams {
		testnet = " (testnet)"
	}
	switch desc.Type {
	case bip380.Singlesig:
		bodytxt.Addf(&ctx.B, bodyst, body.Dx(), th.Text, "Singlesig%s", testnet)
	default:
		bodytxt.Addf(&ctx.B, bodyst, body.Dx(), th.Text, "%d-of-%d multisig%s", desc.Threshold, len(desc.Keys), testnet)
	}
	bodytxt.Y += infoSpacing
	bodytxt.Add(&ctx.B, subst, body.Dx(), th.Text, "Script")
	bodytxt.Add(&ctx.B, bodyst, body.Dx(), th.Text, desc.Script.String())

	bodyOp := bodytxt.Content.Offset(body.Min.Add(image.Pt(0, scrollFadeDist)))

	title, _ := layoutTitle(ctx, dims.X, th.Text, "Engrave Descriptor")
	return op.Layer(
		bodyOp,
		title,
		op.Color(&ctx.B, th.Background),
	)
}

func NewEngraveScreen(ctx *Context, plate Plate) *EngraveScreen {
	return &EngraveScreen{
		duration: plate.Duration,
		// The plate's OWN config, never the platform's: see Plate.Conf.
		job: newEngraverJob(ctx.Platform, plate.Spline, plate.Conf, 0),
		id:  plate.id,
	}
}

type EngraveScreen struct {
	// duration is uint64 for the reason Plate.Duration is: see
	// bspline.Attributes.Duration.
	duration uint64
	job      *engraveJob
	// id is the plate's, carried so a COMPLETED engrave can be matched to the
	// string it rendered. Zero for every plate that did not come from
	// validateMdmk, and gui/engraved_hook.go requires a consumer to ignore
	// those rather than guess. See Plate.id for why this is a number.
	id uint64
	// started is whether the needle was sent off once.
	started bool
}

func (s *EngraveScreen) Engrave(ctx *Context, th *Colors) bool {
	defer func() {
		s.job.Stop()
		// F-108: the job is abandoned once this returns -- Start() has no caller
		// outside this function's loop, and every Engrave call site builds a
		// fresh EngraveScreen. Terminal-only; see releaseResumeState.
		s.job.releaseResumeState()
	}()
	inp := new(InputTracker)
	backBtn := &Clickable{Button: Button1}
	selectBtn := &Clickable{Button: Button3, AltButton: Center}
frames:
	for !ctx.Done {
		for backBtn.Clicked(ctx) {
			st := s.job.Status()
			if st.State != engraveRunning {
				break frames
			}
			s.job.Stop()
		}
		switch s.job.Status().State {
		case engraveDone:
			if selectBtn.Clicked(ctx) {
				// The ONE place an engrave is finished AND accepted. Not when
				// the job reaches engraveDone: the operator still has to
				// confirm, and can leave with Back instead -- which is a plate
				// that ran and was not taken. gui/engraved_hook.go; a no-op in
				// the firmware, which does not contain the interface.
				notifyPlateEngraved(ctx.Platform, s.id)
				return true
			}
		default:
			if _, ok := selectBtn.Next(ctx); !ok {
				break
			}
			if !selectBtn.Pressed {
				break
			}
			confirm := new(ConfirmDelay)
			confirm.Start(ctx, confirmDelay)
			inp.Pressed[selectBtn.Button] = false
			selectBtn.Pressed = false
			for !ctx.Done {
				p := confirm.Progress(ctx)
				if p == 1. {
					s.started = true
					s.job.Start()
					break
				}
				for {
					_, ok := selectBtn.Next(ctx)
					if !ok {
						break
					}
					if !selectBtn.Pressed {
						continue frames
					}
				}
				dims := ctx.Platform.DisplaySize()
				nav := s.drawNav(&ctx.B, th, dims, p, backBtn, selectBtn)
				content := s.draw(ctx, th, dims)
				ctx.Frame(op.Layer(nav, content))
			}
		}

		if s.job.Status().State == engraveRunning {
			// Update progress twice a second.
			ctx.WakeupAt(time.Now().Add(time.Second / 2))
		}

		dims := ctx.Platform.DisplaySize()
		nav := s.drawNav(&ctx.B, th, dims, 0, backBtn, selectBtn)
		content := s.draw(ctx, th, dims)

		ctx.Frame(op.Layer(nav, content))
	}
	return false
}

// engraveRemaining is the countdown the engrave screen shows while a job runs:
// the ticks still to cut, rounded UP to whole seconds and formatted "MMM:SS".
//
// It is a function rather than four lines inside draw so the arithmetic can be
// asserted at durations no test can reach by actually engraving. Two things
// are load-bearing here and neither is visible from the call site:
//
//   - EVERY OPERAND IS 64-BIT. The firmware target is RP2350, where uint is 32
//     bits, and a plate's tick count no longer fits there. See the measured
//     table below: speed alone tops out at 0.155x MaxUint32 -- 6.4x of
//     headroom, which is why the speed slice needed nothing -- and passes
//     multiply that by 7.8x, carrying all three proof patterns over. On device
//     the wrapped CONSTPROOF! value displayed 80 minutes for a
//     seven-and-a-half-hour job.
//
//   - THE SUBTRACTION SATURATES. completed is what the driver reported, and a
//     job resumed after an interruption also cuts synthesised catch-up motion
//     (SafePointer.Resume) that the planned duration never counted, so it can
//     legitimately run PAST duration. Unsigned, duration-completed would then
//     wrap to something near 2^64 and the screen would read a number of hours
//     with ten digits in it. Clamping to zero shows "0:00" and stalls there,
//     which is wrong by at most the catch-up and is honest about the sign.
//
// Engraving itself never consults either number: the job goroutine signals
// completion on its error channel. This is the operator's estimate, not a
// control input.
//
// Measured over the proof patterns the settings screen unlocks, as a fraction
// of MaxUint32 (4,294,967,295 ticks, 6h13m at 192,000 ticks/s):
//
//	                8.0mm/s x1  1.0mm/s x1  1.0mm/s x8
//	CONSTPROOF!         0.045x      0.155x      1.216x  (5,221,685,814 = 453m)
//	TEXTPROOF!          0.042x      0.154x      1.198x  (5,143,579,063 = 446m)
//	BOTHPROOF!          0.038x      0.130x      1.018x  (4,371,747,550 = 379m)
//
// The 7.8x rather than 8x is travel: the move between glyphs is cut once
// however many times each glyph is struck.
func engraveRemaining(duration, completed uint64, ticksPerSecond uint) string {
	var rem uint64
	if duration > completed {
		rem = duration - completed
	}
	tps := uint64(ticksPerSecond)
	if tps == 0 {
		// A zero-tick machine is a programming error, not an input; report it
		// rather than dividing by zero mid-job with the needle down.
		return "--:--"
	}
	remSec := (rem + tps - 1) / tps
	return fmt.Sprintf("%d:%.2d", remSec/60, remSec%60)
}

func (s *EngraveScreen) draw(ctx *Context, th *Colors, dims image.Point) op.Op {
	r := layout.Rectangle{Max: dims}

	const margin = 8
	_, content := r.CutTop(leadingSize)

	st := s.job.Status()
	var contentOp op.Op
	switch st.State {
	default:
		content := content.Shrink(0, margin, 0, margin)
		content, _ = content.CutBottom(leadingSize)
		var bodysz image.Point
		var bodyOp op.Op
		switch st.State {
		case engraveIdle:
			const body = "Insert a blank plate and close the lock.\n\nHold button to start the engraving process. The process is loud, use hearing protection."
			bodyOp, bodysz = widget.Labelw(&ctx.B, ctx.Styles.lead, content.Dx(), th.Text, body)
		case engraveDone:
			const body = "Engraving completed successfully."
			bodyOp, bodysz = widget.Labelw(&ctx.B, ctx.Styles.lead, content.Dx(), th.Text, body)
		case engraveStopped:
			const body = "Engraving paused.\nHold button to resume."
			bodyOp, bodysz = widget.Labelw(&ctx.B, ctx.Styles.lead, content.Dx(), th.Text, body)
		case engraveStopping:
			const body = "Engraving stopping..."
			bodyOp, bodysz = widget.Labelw(&ctx.B, ctx.Styles.lead, content.Dx(), th.Text, body)
		case engraveFailed:
			bodyOp, bodysz = widget.Labelwf(&ctx.B, ctx.Styles.lead, content.Dx(), th.Text,
				"Engraving failed.\nHold button to retry.\n\nError: %s", st.Error)
		}
		contentOp = bodyOp.Offset(content.Center(bodysz))
	case engraveRunning:
		middle, lead := content.CutBottom(leadingSize)
		tps := ctx.Platform.EngraverParams().TicksPerSecond
		remOp, sz := widget.Label(&ctx.B, ctx.Styles.progress, th.Text,
			engraveRemaining(s.duration, st.Completed, tps))
		remOp = remOp.Offset(middle.Center(sz))
		const leadTxt = "Engraving plate"
		leadOp, leadsz := widget.Labelw(&ctx.B, ctx.Styles.lead, dims.X-2*margin, th.Text, leadTxt)
		leadOp = leadOp.Offset(lead.Center(leadsz))
		contentOp = op.Layer(remOp, leadOp)
	}
	title, _ := layoutTitle(ctx, dims.X, th.Text, "Engrave Plate")
	return op.Layer(
		contentOp,
		title,
		op.Color(&ctx.B, th.Background),
	)
}

func (s *EngraveScreen) drawNav(b *op.Buffer, th *Colors, dims image.Point, progress float32, backBtn, selectBtn *Clickable) op.Op {
	st := s.job.Status()
	var nav op.Op
	switch st.State {
	case engraveRunning:
		nav, _ = layoutNavigation(b, th, dims, NavButton{Clickable: backBtn, Style: StyleSecondary, Icon: assets.IconLeft})
	case engraveDone:
		nav, _ = layoutNavigation(b, th, dims, NavButton{
			Clickable: selectBtn,
			Style:     StylePrimary,
			Icon:      assets.IconRight,
		})
	case engraveStopping:
		nav, _ = layoutNavigation(b, th, dims, NavButton{Clickable: backBtn, Style: StyleSecondary, Icon: assets.IconBack})
	default:
		nav, _ = layoutNavigation(b, th, dims,
			NavButton{Clickable: backBtn, Style: StyleSecondary, Icon: assets.IconBack},
			NavButton{Clickable: selectBtn, Style: StylePrimary, Icon: assets.IconHammer, Progress: progress},
		)
	}
	return nav
}

type Platform interface {
	LockBoot() error
	AppendEvents(deadline time.Time, evts []Event) []Event
	Wakeup()
	Engraver(stall bool) (Engraver, error)
	NFCReader() io.ReadCloser
	// PayloadReader returns a reader for the §5 payload region, or nil if this
	// platform has none. nil is not an error: the emulator and the test
	// platform have no XIP flash, and §10.1 makes the feature invisible when no
	// payload is readable, which is the same operator-visible outcome.
	//
	// It exists so gui never names a build-tagged type: seal.XIPReader is
	// tinygo-only and seal.FileReader is the host stand-in.
	PayloadReader() seal.Reader
	// SyswReader returns a reader for the SYSTEMWIDE region (0x10D00000), or
	// nil if this platform has none. nil is a SUPPORTED value, not a stub —
	// the same contract PayloadReader has, and for the same reason: the
	// emulator and the test platform have no XIP flash, and a feature that is
	// invisible when no payload is readable is the same operator-visible
	// outcome.
	SyswReader() sysw.Reader
	EngraverParams() engrave.Params
	DisplaySize() image.Point
	// Dirty begins a refresh of the content
	// specified by r.
	Dirty(r image.Rectangle) error
	// NextChunk returns the next chunk of the refresh.
	NextChunk() (draw.RGBA64Image, bool)
	Features() Features
	HardwareVersion() string
}

type Features int

const (
	FeatureSecureBoot Features = 1 << iota
	// FeatureNFC: this platform has a tag reader at all.
	//
	// IT IS A CAPABILITY BIT RATHER THAN AN `NFCReader() != nil` PROBE, because
	// probing COSTS a tag. cmd/emu's reader() hands out the pending record and
	// marks it consumed (it says so at the method), so asking "is there a
	// reader" merely to decide whether to draw a SCAN row would eat the
	// operator's tag before they had chosen anything. §13 D9 needs that question
	// answered, and this is the only way to answer it for free.
	//
	// It reports the READER, not a tag: a machine with a reader and nothing held
	// to it still has the source, exactly as a machine with an empty region
	// still has a SyswReader.
	FeatureNFC
)

func (f Features) Has(feat Features) bool {
	return f&feat != 0
}

type EngraverStats struct {
	StallSpeed       int
	XSpeed, YSpeed   int
	XLoad, YLoad     int
	XStalls, YStalls int
	Error            error
}

const idleTimeout = 3 * time.Minute

func Run(pl Platform, version string) func(yield func() bool) {
	return runWithFlow(pl, version, uiFlow, nil)
}

type runtimeStats struct {
	mallocs uint64
	buf     [200]byte
}

func (r *runtimeStats) Dump(drawTime, layoutTime time.Duration) {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	dm := mem.Mallocs - r.mallocs
	r.mallocs = mem.Mallocs
	format := "frame: %dms layout: %dms draw: %dms mem %d allocs %d total %d\n"
	// Cast values to int to avoid a TinyGo allocation for larger integers.
	args := []any{int(drawTime.Milliseconds()), int(layoutTime.Milliseconds()), int((drawTime - layoutTime).Milliseconds()),
		uint(mem.HeapInuse), uint(dm), uint(mem.Mallocs - mem.Frees)}
	f := new(text.Formatter)
	buf := r.buf[:0]
	for {
		r, ok := f.Next(format, args...)
		if !ok {
			break
		}
		buf = utf8.AppendRune(buf, r)
	}
	log.Writer().Write(buf)
}

func rgb(c uint32) color.RGBA {
	return color.RGBA{A: 0xff, R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c)}
}

func toPlate(plan engrave.Engraving, params engrave.Params) (Plate, error) {
	size := SquarePlate
	sz := size.Dims(params.Millimeter)
	spline := engrave.PlanEngraving(params.StepperConfig, plan)
	attrs := bspline.Measure(spline)
	safetyMargin := bezier.Pt(safetyMargin*params.Millimeter, safetyMargin*params.Millimeter)
	if !attrs.Bounds.In(bspline.Bounds{Min: safetyMargin, Max: sz.Sub(safetyMargin)}) {
		return Plate{}, ErrTooLarge
	}
	return Plate{
		Duration: attrs.Duration,
		Spline:   spline,
		Conf:     params.StepperConfig,
	}, nil
}

type PlateSize int

const (
	SquarePlate PlateSize = iota
)

func (p PlateSize) Dims(mm int) bezier.Point {
	switch p {
	case SquarePlate:
		return bezier.Pt(85*mm, 85*mm)
	}
	panic("unreachable")
}

type scanResult struct {
	Object any
	Status scanStatus
}

type scanStatus int

const (
	scanIdle scanStatus = iota
	scanStarted
	scanOverflow
	scanUnknownFormat
	scanFailed
)
