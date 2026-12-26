package gui

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"seedhammer.com/gui/assets"
	"seedhammer.com/gui/op"
	"seedhammer.com/hashlock"
	"seedhammer.com/md"
	"seedhammer.com/sysw"
)

// The anchor phrase and the corpus digests (hashlock/testdata/hashlock-v0.8.json,
// derivation row 0) -- typed on the real keyboard through the real flow.
const (
	hashlockAnchorPhrase = "correct horse battery staple"
	hashlockAnchorHardH  = "3cf5d421caf2a9c8eb9de1d400866ea7d475e6ba978861bb0167a37cb70a4c12"
	hashlockAnchorSHA_H  = "b867db875479bcc0287352cdaa4a1755689b8338777d0915e9acd9f6edbc96cb"
	hashlockMixedPhrase  = "Correct Horse Battery Staple"
)

// composerStateForTest is an empty policy shape with one path being added --
// the minimal state runComposerAddPath's callers need before a path exists.
//
// Wrapper is wsh: a key-less path is wsh-only (composer_shape.go:250, spec
// §4b/C16) and md.ComposeWrapper's zero value is ComposeTr, which REFUSES a
// key-less path outright ("This build will not put a key-less path in
// taproot") -- the very screen these tests drive through never appears under
// the zero-value state.
func composerStateForTest(t *testing.T) *composerState {
	t.Helper()
	return &composerState{list: md.PathList{Wrapper: md.ComposeWsh}}
}

// hashlockKbdFor captures the *PassphraseKeyboard hashlockPhraseFlow registers
// via hookPPWidget, keyed by the harness that is driving it.
//
// sessionHarness (gui/unlock_session_test.go) carries no widgets map of its
// own, and this file does not modify that struct -- so the capture lives here,
// alongside tapPassphraseKey, the only place that reads it.
var hashlockKbdFor = map[*sessionHarness]*PassphraseKeyboard{}

// runComposerAddPath drives composerAddPath (the CREATION entry point, where a
// false from composerHashEdit deletes the path -- spec §4.6) on the touch harness.
//
// p.display is set to sh2DisplaySize: the default 240x240 test display is
// narrower than the passphrase keyboard (340 px), which pushes q/p/a/l off the
// canvas -- reachable by a hit test, unreachable by a finger (the rule
// passphrase_flow_test.go states for exactly this reason).
func runComposerAddPath(t *testing.T, st *composerState, s *syswSession) *sessionHarness {
	t.Helper()
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	ctx.sysw = s
	returned := false
	h := &sessionHarness{t: t, ctx: ctx, done: &returned}
	passphraseWidgetHook = func(name string, w any) {
		if name != "kbd" {
			return
		}
		if k, ok := w.(*PassphraseKeyboard); ok {
			hashlockKbdFor[h] = k
		}
	}
	frame, drawer, quit := runUITouch(ctx, func() {
		composerAddPath(ctx, &descriptorTheme, st)
		returned = true
	})
	h.frame, h.drawer = frame, drawer
	t.Cleanup(func() {
		quit()
		passphraseWidgetHook = nil
		delete(hashlockKbdFor, h)
	})
	return h
}

// runComposerHashEdit drives composerHashEdit ALONE on the touch harness, at an
// existing path, so the row switch can be exercised per row without walking the
// whole add-path flow first. ret receives composerHashEdit's return value.
//
// Same platform setup as runComposerAddPath (sh2DisplaySize, the passphrase
// keyboard hook), because the phrase row leads to the same keyboard.
func runComposerHashEdit(t *testing.T, st *composerState, sess *syswSession, idx int, ret *bool) *sessionHarness {
	t.Helper()
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	ctx.sysw = sess
	returned := false
	h := &sessionHarness{t: t, ctx: ctx, done: &returned}
	passphraseWidgetHook = func(name string, w any) {
		if name != "kbd" {
			return
		}
		if k, ok := w.(*PassphraseKeyboard); ok {
			hashlockKbdFor[h] = k
		}
	}
	frame, drawer, quit := runUITouch(ctx, func() {
		*ret = composerHashEdit(ctx, &descriptorTheme, st, idx)
		returned = true
	})
	h.frame, h.drawer = frame, drawer
	t.Cleanup(func() {
		quit()
		passphraseWidgetHook = nil
		delete(hashlockKbdFor, h)
	})
	return h
}

// composerStateWithPaths is composerStateForTest with n paths already present,
// each key-less and un-hashed -- the shape composerHashEdit edits in place.
func composerStateWithPaths(t *testing.T, n int) *composerState {
	t.Helper()
	st := composerStateForTest(t)
	st.list.Paths = make([]md.SpendPath, n)
	return st
}

// tapRow selects row i of an n-row composerPickScreen page by touch (the
// zero-Button Clickables plateHitPoints already knows how to find,
// unlock_platelist_test.go) and takes it -- the same "tap selects, Button3
// takes" contract composer_pick_touch_test.go exercises directly. A row
// count that does not match what is actually drawn fails loudly rather than
// silently tapping the wrong target.
func (h *sessionHarness) tapRow(i, n int) {
	h.t.Helper()
	pts := plateHitPoints(h.ctx, h.drawer())
	if len(pts) != n {
		h.t.Fatalf("tapRow(%d, %d): the screen drew %d touch targets, not %d", i, n, len(pts), n)
	}
	tap(&h.ctx.Router, h.drawer(), pts[i])
	h.next("after selecting the row")
	h.tapNav(Button3)
}

// pickKind walks SPEC_hashlock_kinds §7.1's kind screen, which sits between the
// §8i rule modal and the material entry on BOTH typed arms.
//
// It asserts the screen is actually there before tapping, so a flow that
// stopped drawing it fails here rather than silently tapping whatever screen
// took its place -- which, on a four-row pick, would have landed somewhere
// plausible.
//
// `row` is an index into composerHashKinds (0 = sha256, the default). Passing 0
// still TAPS row 0 rather than pressing straight through, so the helper proves
// the row is reachable by touch; the default-without-a-tap path is asserted
// once, on its own, by TestComposerHashKindDefaultsToSha256WithoutATap.
func (h *sessionHarness) pickKind(row int) {
	h.t.Helper()
	h.mustReach("32-byte preimage")
	h.tapRow(row, len(composerHashKinds))
}

// holdConfirm holds Button3 (the ConfirmWarningScreen hold gesture) past
// confirmDelay, then RELEASES.
//
// It cannot reuse wipe_guard_test.go's sessionHarness.hold verbatim: that
// helper never sends a release, which is fine for its own callers (one hold
// per test). This route holds SEVERAL ConfirmWarningScreens in sequence (the
// key-less consent, a method warning, the final Hash lock confirm), and
// EventRouter.Events (gui/event.go) tracks exactly ONE pointer contact
// GLOBALLY: while `pointer.pressed` is true it reuses the STALE
// `pointer.pressedTag` instead of hit-testing the current frame. Measured:
// two sequential holds with no release in between "succeeded" (a frame kept
// coming back) but the second one never left 0% progress, because its press
// event was routed to the FIRST screen's now-defunct Clickable, which nobody
// still polls. The release resets `pointer.pressed`, so the NEXT hold's press
// gets a fresh hit test against the CURRENT screen.
//
// Tolerant of the flow ending here (mirrors unlock_session_test.go's
// holdDiscardConfirm): the LAST hold in several of these tests is the one
// that assigns the digest and lets composerAddPath return, so no further
// frame legitimately follows it.
func (h *sessionHarness) holdConfirm() {
	h.t.Helper()
	dims := h.ctx.Platform.DisplaySize()
	sz := assets.NavBtnPrimary.Bounds().Size()
	ys := [3]int{leadingSize, (dims.Y - sz.Y) / 2, dims.Y - leadingSize - sz.Y}
	pos := image.Pt(dims.X-sz.X/2, ys[int(Button3-Button1)]+sz.Y/2)
	d := h.drawer()
	tag, _, hit := d.Hit(pos)
	if !hit {
		h.t.Fatalf("holdConfirm: no touch target at %v", pos)
	}
	if c, ok := tag.(*Clickable); !ok || (c.Button != Button3 && c.AltButton != Button3) {
		h.t.Fatalf("holdConfirm: the target at %v is %v", pos, tag)
	}
	h.ctx.Router.Events(d, PointerEvent{Pressed: true, Entered: true, Pos: pos}.Event())
	h.next("hold press")
	time.Sleep(confirmDelay)
	if c, ok := h.frame(); ok {
		h.content = c
	}
	h.ctx.Router.Events(d, PointerEvent{Pressed: false, Entered: true, Pos: pos}.Event())
	if c, ok := h.frame(); ok {
		h.content = c
	}
}

// waitDone pumps frames until composerAddPath has returned (the *done flag
// runComposerAddPath set is flipped synchronously, before the underlying
// goroutine exits, so the pump's final ok==false confirms it rather than
// racing it).
func (h *sessionHarness) waitDone() {
	h.t.Helper()
	for i := 0; i < 256; i++ {
		if _, ok := h.frame(); !ok {
			if !*h.done {
				h.t.Fatalf("the session ended without composerAddPath returning")
			}
			return
		}
		if *h.done {
			return
		}
	}
	h.t.Fatalf("composerAddPath never returned after 256 frames")
}

// tapPassphraseKey types one character on the harness's registered
// PassphraseKeyboard, cycling pages by touch until the character's page is up
// -- modelled on ppHarness.typeRune (passphrase_flow_test.go), adapted to
// sessionHarness because that is the type runComposerAddPath returns.
func (h *sessionHarness) tapPassphraseKey(r rune) {
	h.t.Helper()
	kbd, ok := hashlockKbdFor[h]
	if !ok {
		h.t.Fatal("no *PassphraseKeyboard was registered for this harness")
	}
	for range len(ppPages) + 1 {
		if tag := ppTagFor(kbd, func(k ppKey) bool { return k.action == ppRune && k.r == r }); tag != nil {
			h.tapAt(h.point(tag, "key "+string(r)))
			h.next("after typing a character")
			return
		}
		cyc := ppTagFor(kbd, func(k ppKey) bool { return k.action == ppPageCycle })
		if cyc == nil {
			h.t.Fatalf("no page-cycle key on keyboard page %d", kbd.page)
		}
		h.tapAt(h.point(cyc, "page-cycle key"))
		h.next("after cycling the keyboard page")
	}
	h.t.Fatalf("%q is not typeable on any keyboard page", string(r))
}

// tapAt and point mirror ppHarness's (passphrase_flow_test.go), adapted to
// sessionHarness: a tap aimed at the centre of a hit area actually drawn,
// failing loudly if that area is undrawn, off-panel, or covered.
func (h *sessionHarness) tapAt(pos image.Point) {
	h.t.Helper()
	tap(&h.ctx.Router, h.drawer(), pos)
}

func (h *sessionHarness) point(tag op.Tag, what string) image.Point {
	h.t.Helper()
	d := h.drawer()
	b, ok := d.TagBounds(tag)
	if !ok {
		h.t.Fatalf("%s: no hit area was drawn -- unreachable by touch", what)
	}
	c := b.Min.Add(b.Max).Div(2)
	screen := image.Rectangle{Max: h.ctx.Platform.DisplaySize()}
	if !c.In(screen) {
		h.t.Fatalf("%s: hit area %v lies off the %v panel -- unreachable by a finger", what, b, screen)
	}
	if hit, _, ok := d.Hit(c); !ok || hit != tag {
		h.t.Fatalf("%s: hit area %v is covered by another target (%v)", what, b, hit)
	}
	return c
}

// typeOnPassphraseKeyboard taps each character of s on the four-page printable
// keyboard.
func typeOnPassphraseKeyboard(t *testing.T, h *sessionHarness, s string) {
	t.Helper()
	for _, r := range s {
		h.tapPassphraseKey(r)
	}
}

// composerTestLock is the fixture form of a hashlock: 32 bytes as the sha256
// lock an md.SpendPath now carries.
//
// EVERY COMPOSER FIXTURE IS sha256 BECAUSE EVERY COMPOSER FLOW IS -- `Which
// hash?` offers no kind, so sha256 is what these fixtures have always meant and
// what keeps their expected strings byte-identical. A test that wants another
// kind calls md.NewHashLock itself and says so at the call site.
//
// It panics rather than taking a *testing.T: 32 is sha256's width, so the refusal
// arm is unreachable, and threading t into the table fixtures below would cost
// every one of them a parameter for a branch that cannot be taken.
func composerTestLock(d [32]byte) *md.HashLock {
	h, ok := md.NewHashLock(md.KindSha256, d[:])
	if !ok {
		panic("gui: composerTestLock: 32 bytes is sha256's width")
	}
	return h
}

// composerTestFlipDigest is a lock with its FIRST DIGEST BYTE flipped, at the
// same kind -- the perturbation a self-check mutation row applies. Rebuilt
// through md.NewHashLock rather than written into the struct, because the
// digest is unexported and a HashLock has no setter by design.
func composerTestFlipDigest(h *md.HashLock) *md.HashLock {
	d := append([]byte(nil), h.Digest()...)
	d[0] ^= 0xff
	out, ok := md.NewHashLock(h.Kind(), d)
	if !ok {
		panic("gui: composerTestFlipDigest: a lock's own digest is its kind's width")
	}
	return out
}

// hashlockHashHex is the full digest in hex, AT THE KIND'S OWN WIDTH -- hexing
// the stored array would print twelve bytes of alloc-gate padding for a 20-byte
// kind.
func hashlockHashHex(h *md.HashLock) string { return hex.EncodeToString(h.Digest()) }

// groupBy inserts a space every n runes -- the corpus's own "grouped" refusal
// shape (hashlock.IsMS1Shaped strips it right back out).
func groupBy(s string, n int) string {
	var b strings.Builder
	for i, r := range s {
		if i > 0 && i%n == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// hashlockCorpusRow is the one field these GUI tests read back from the
// vendored corpus: the derivation row for a given (untouched) phrase.
type hashlockCorpusForGUI struct {
	rows map[string]struct{ SHA256H string }
}

func (c hashlockCorpusForGUI) row(t *testing.T, phrase string) struct{ SHA256H string } {
	t.Helper()
	r, ok := c.rows[phrase]
	if !ok {
		t.Fatalf("the corpus has no derivation row for %q", phrase)
	}
	return r
}

// loadHashlockCorpusForGUI reads hashlock/testdata via a path RELATIVE TO THIS
// PACKAGE (`go test` runs with gui/ as its working directory, and hashlock/ is
// a sibling of it), not a duplicate copy: the hashlock package already owns
// the vendored corpus and its provenance pin (Task 1), and this file reads the
// SAME bytes rather than re-vendoring them.
func loadHashlockCorpusForGUI(t *testing.T) hashlockCorpusForGUI {
	t.Helper()
	raw, err := os.ReadFile("../hashlock/testdata/hashlock-v0.8.json")
	if err != nil {
		t.Fatalf("reading the vendored hashlock corpus: %v", err)
	}
	var doc struct {
		Derivation []struct {
			Phrase  string `json:"phrase"`
			SHA256H string `json:"sha256_h"`
		} `json:"derivation"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parsing the vendored hashlock corpus: %v", err)
	}
	c := hashlockCorpusForGUI{rows: map[string]struct{ SHA256H string }{}}
	for _, r := range doc.Derivation {
		c.rows[r.Phrase] = struct{ SHA256H string }{r.SHA256H}
	}
	return c
}

// Both methods, from the creation entry point, land the corpus digest on the path.
func TestHashlockPhraseRouteSetsTheCorpusDigest(t *testing.T) {
	for _, tc := range []struct {
		name, phrase, method, want string
		methodRow                  int
	}{
		{"hardened anchor", hashlockAnchorPhrase, "hardened", hashlockAnchorHardH, 0},
		{"sha256 anchor", hashlockAnchorPhrase, "sha256", hashlockAnchorSHA_H, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := composerStateForTest(t) // an empty policy shape with one path being added
			h := runComposerAddPath(t, st, composerSessionWith(nil, nil))
			h.mustReach("What can spend on this path?")
			h.choose(1) // A hash, no keys
			h.mustReach("EXPERIMENTAL")
			h.holdConfirm() // key-less path consent (§8a)
			h.mustReach("Type a hashlock phrase")
			h.tapRow(0, 3)               // Type a hashlock phrase (no payload digests)
			h.mustReach("32-byte value") // the §8i rule modal (composerCopyHashRule)
			h.tapNav(Button3)
			h.pickKind(0) // §7.1's kind screen, sha256
			h.mustReach("Hashlock phrase")
			typeOnPassphraseKeyboard(t, h, tc.phrase)
			h.tapNav(Button3) // OK
			h.mustReach("Which method?")
			h.tapRow(tc.methodRow, 2)
			if tc.method == "sha256" {
				h.mustReach("brainwallet")
				h.holdConfirm()
			} else {
				// 28 characters: no hardened warning.
				h.mustReach("Deriving")
			}
			body := h.mustReach("Write down the phrase")
			// Post-impl I-1: the two spec 4.5-normative tokens are produced by
			// production code (hashlockFirst8Last8 and len(phrase)) and were
			// asserted by nothing -- both survived mutation of the whole suite.
			// MUTATION: hashlockFirst8Last8 returning s[:8]+".."+s[:8] -> the
			// first assertion fails; len(phrase)+1 at the call site -> the second.
			// The row names the KIND before the digest (§13.2), so the token
			// under test is "hash <kind> <first8>..<last8>". Asserting the
			// digest alone would still pass if the kind vanished.
			wantTok := "hash " + md.KindSha256.Token() + " " + tc.want[:8] + ".." + tc.want[56:]
			if !strings.Contains(normalizeDrawn(body), normalizeDrawn(wantTok)) {
				t.Errorf("the confirm modal drew %q, want it to contain %q", normalizeDrawn(body), wantTok)
			}
			wantChars := fmt.Sprintf("chars: %d", len(tc.phrase))
			if !strings.Contains(normalizeDrawn(body), normalizeDrawn(wantChars)) {
				t.Errorf("the confirm modal drew %q, want it to contain %q", normalizeDrawn(body), wantChars)
			}
			// H5 §1 item 2: the write-down instruction names the DIGEST too --
			// the operator is asked on the very next screen to compare it
			// against the host, and until now nothing told them to record it.
			// MUTATION: restore "Write down this phrase and the method now." ->
			// this fails.
			// ...and the write-down line names the HASH KIND too, which is the
			// third thing an operator must record to reproduce this digest.
			if !strings.Contains(normalizeDrawn(body), normalizeDrawn("phrase, method, hash kind and digest")) {
				t.Errorf("the confirm modal's write-down line does not name the digest: %q", normalizeDrawn(body))
			}
			h.holdConfirm()
			if got := st.list.Paths[len(st.list.Paths)-1].Hash; got == nil || hashlockHashHex(got) != tc.want {
				t.Fatalf("path hash = %v, want %s", got, tc.want)
			}
		})
	}
}

// The three non-fixed-point rows, typed exactly, derive the corpus digests -- a
// screen-layer fold (case, whitespace, separators) fails here (spec §2, §7.2).
func TestHashlockPhraseRouteDoesNotNormalise(t *testing.T) {
	c := loadHashlockCorpusForGUI(t) // reads hashlock/testdata via the package path
	for _, phrase := range []string{hashlockMixedPhrase, "  a  b ", "correct-horse,battery staple"} {
		row := c.row(t, phrase)
		st := composerStateForTest(t)
		h := runComposerAddPath(t, st, composerSessionWith(nil, nil))
		h.mustReach("What can spend on this path?")
		h.choose(1) // A hash, no keys
		h.mustReach("EXPERIMENTAL")
		h.holdConfirm()
		h.mustReach("Type a hashlock phrase")
		h.tapRow(0, 3)
		h.mustReach("32-byte value") // the §8i rule modal (composerCopyHashRule)
		h.tapNav(Button3)
		h.pickKind(0) // §7.1's kind screen, sha256
		h.mustReach("Hashlock phrase")
		typeOnPassphraseKeyboard(t, h, phrase)
		h.tapNav(Button3)
		h.mustReach("Which method?")
		h.tapRow(1, 2) // sha256: instant
		h.mustReach("brainwallet")
		h.holdConfirm()
		h.mustReach("Write down the phrase")
		h.holdConfirm()
		if got := st.list.Paths[len(st.list.Paths)-1].Hash; got == nil || hashlockHashHex(got) != row.SHA256H {
			t.Fatalf("%q: path hash = %v, want %s", phrase, got, row.SHA256H)
		}
	}
}

// Spec §4.6: Back at every inner step keeps the phrase and never deletes the
// path; only Back at `Which hash?` returns false (and deletes it at creation).
func TestHashlockBackContractKeepsThePath(t *testing.T) {
	st := composerStateForTest(t)
	h := runComposerAddPath(t, st, composerSessionWith(nil, nil))
	h.mustReach("What can spend on this path?")
	h.choose(1) // A hash, no keys
	h.mustReach("EXPERIMENTAL")
	h.holdConfirm()
	h.mustReach("Type a hashlock phrase")
	h.tapRow(0, 3)
	h.mustReach("32-byte value") // the §8i rule modal (composerCopyHashRule)
	h.tapNav(Button3)
	h.pickKind(0) // §7.1's kind screen, sha256
	h.mustReach("Hashlock phrase")
	typeOnPassphraseKeyboard(t, h, hashlockAnchorPhrase)
	h.tapNav(Button3)
	h.mustReach("Which method?")
	h.tapNav(Button1) // Back -> phrase screen, phrase intact
	h.mustReach("Hashlock phrase")
	h.mustReach("28/100")
	h.tapNav(Button3)
	h.mustReach("Which method?")
	h.tapRow(1, 2)
	h.mustReach("brainwallet")
	h.tapNav(Button1) // decline -> method pick, phrase intact
	h.mustReach("Which method?")
	h.tapRow(0, 2)
	h.mustReach("Deriving")
	h.tapNav(Button1) // Back during derivation -> method pick
	h.mustReach("Which method?")
	h.tapRow(1, 2)
	h.mustReach("brainwallet")
	h.holdConfirm()
	h.mustReach("Write down the phrase")
	h.tapNav(Button1) // Back on the confirm -> method pick, nothing assigned
	h.mustReach("Which method?")
	if n := len(st.list.Paths); n != 1 {
		t.Fatalf("path deleted by an inner Back: %d paths", n)
	}
	if st.list.Paths[0].Hash != nil {
		t.Fatalf("hash assigned before HOLD")
	}
	h.tapNav(Button1) // Back at method pick -> phrase screen
	h.mustReach("Hashlock phrase")
	// SPEC_hashlock_kinds §7.1 MOVED THIS LEG ONE SCREEN EARLIER. H2 §4.6 had
	// "Back from the phrase screen -> `Which hash?` (phrase dropped)"; the kind
	// screen now sits in front of it, so Back stops there -- AND THE PHRASE IS
	// STILL DROPPED. That second clause is the one worth a test: a Back that
	// stopped earlier while quietly keeping the phrase would leave typed
	// material alive on a screen the operator thinks they have left.
	h.tapNav(Button1) // Back at phrase screen -> the kind screen, phrase dropped
	h.mustReach("32-byte preimage")
	if n := len(st.list.Paths); n != 1 {
		t.Fatalf("path deleted by Back to the kind screen: %d paths", n)
	}
	h.tapNav(Button1) // Back at the kind screen -> Which hash?; nothing was held
	h.mustReach("Type a hashlock phrase")
	if n := len(st.list.Paths); n != 1 {
		t.Fatalf("path deleted by Back to Which hash?: %d paths", n)
	}
	// AND THE PHRASE IS GONE: re-entering the arm draws an EMPTY phrase screen.
	// The readout is the phrase's own, so a retained phrase would show up in it.
	h.tapRow(0, 3)
	h.mustReach("32-byte value")
	h.tapNav(Button3)
	h.pickKind(0)
	if body := h.mustReach("Hashlock phrase"); uiContains(body, hashlockAnchorPhrase[:8]) {
		t.Errorf("the dropped phrase survived the Back to the kind screen: %q", body)
	}
	// Back out of the re-entry so the final leg below starts where it always
	// did: on `Which hash?`, at creation, with the path still present.
	h.tapNav(Button1) // -> the kind screen
	h.mustReach("32-byte preimage")
	h.tapNav(Button1) // -> `Which hash?`
	h.mustReach("Type a hashlock phrase")
	h.tapNav(Button1) // Back at Which hash? -> false -> creation deletes the path
	h.waitDone()
	if n := len(st.list.Paths); n != 0 {
		t.Fatalf("Back at Which hash? at creation must delete the path: %d paths", n)
	}
}

// Declined SHA-256, then Hardened, with the phrase typed ONCE (spec §7.2).
func TestHashlockDeclineThenHardenedTypesOnce(t *testing.T) {
	st := composerStateForTest(t)
	h := runComposerAddPath(t, st, composerSessionWith(nil, nil))
	h.mustReach("What can spend on this path?")
	h.choose(1) // A hash, no keys
	h.mustReach("EXPERIMENTAL")
	h.holdConfirm()
	h.mustReach("Type a hashlock phrase")
	h.tapRow(0, 3)
	h.mustReach("32-byte value") // the §8i rule modal (composerCopyHashRule)
	h.tapNav(Button3)
	h.pickKind(0) // §7.1's kind screen, sha256
	h.mustReach("Hashlock phrase")
	typeOnPassphraseKeyboard(t, h, hashlockAnchorPhrase)
	h.tapNav(Button3)
	h.mustReach("Which method?")
	h.tapRow(1, 2)
	h.mustReach("brainwallet")
	h.tapNav(Button1)
	h.mustReach("Which method?")
	h.tapRow(0, 2)
	h.mustReach("Deriving")
	h.mustReach("Write down the phrase")
	h.holdConfirm()
	if got := st.list.Paths[0].Hash; got == nil || hashlockHashHex(got) != hashlockAnchorHardH {
		t.Fatalf("hash = %v, want hardened anchor", got)
	}
}

// The §2 refusals through the screen: 101/100 visible and refused; 64 hex; an
// ms1 plate grouped and ungrouped (spec §7.2).
func TestHashlockPhraseRefusalsOnScreen(t *testing.T) {
	const plate = "ms10hashsqw46h2at4w46h2at4w46h2at4w46h2at4w46h2at4w46h2at4w46kzv2ncy60u7z9c"
	for _, tc := range []struct{ name, typed, needle string }{
		{"101 characters", strings.Repeat("k", 101), "at most 100 characters"},
		{"64 hex", hashlockAnchorHardH, "Use the Type a digest row"},
		{"plate ungrouped", plate, "preimage plate, not a phrase"},
		{"plate grouped by 5", groupBy(plate, 5), "preimage plate, not a phrase"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := composerStateForTest(t)
			h := runComposerAddPath(t, st, composerSessionWith(nil, nil))
			h.mustReach("What can spend on this path?")
			h.choose(1) // A hash, no keys
			h.mustReach("EXPERIMENTAL")
			h.holdConfirm()
			h.mustReach("Type a hashlock phrase")
			h.tapRow(0, 3)
			h.mustReach("32-byte value") // the §8i rule modal (composerCopyHashRule)
			h.tapNav(Button3)
			h.pickKind(0) // §7.1's kind screen, sha256
			h.mustReach("Hashlock phrase")
			typeOnPassphraseKeyboard(t, h, tc.typed)
			if tc.name == "101 characters" {
				h.mustReach("101/100")
			}
			h.tapNav(Button3)
			h.mustReach(tc.needle)
		})
	}
}

// The method modals fire on their condition and not otherwise (19 vs 20 chars;
// sha256 always).
func TestHashlockMethodModalsFireOnCondition(t *testing.T) {
	for _, tc := range []struct {
		phrase string
		method int
		warns  bool
	}{
		{"nineteen-characters", 0, true},   // 19 chars, hardened -> 72-days modal
		{"twenty--characters!!", 0, false}, // 20 chars, hardened -> no modal
		{"twenty--characters!!", 1, true},  // sha256 -> always
	} {
		st := composerStateForTest(t)
		h := runComposerAddPath(t, st, composerSessionWith(nil, nil))
		h.mustReach("What can spend on this path?")
		h.choose(1) // A hash, no keys
		h.mustReach("EXPERIMENTAL")
		h.holdConfirm()
		h.mustReach("Type a hashlock phrase")
		h.tapRow(0, 3)
		h.mustReach("32-byte value") // the §8i rule modal (composerCopyHashRule)
		h.tapNav(Button3)
		h.pickKind(0) // §7.1's kind screen, sha256
		h.mustReach("Hashlock phrase")
		typeOnPassphraseKeyboard(t, h, tc.phrase)
		h.tapNav(Button3)
		h.mustReach("Which method?")
		h.tapRow(tc.method, 2)
		if tc.warns {
			h.mustReach("Continue?")
		} else {
			h.mustReach("Deriving")
		}
	}
}

// The relation line, parameterised (r0 fidelity I-5). Round 0 had ONE case whose
// matching record sat at index 0, so `match := 0` in place of `match := -1` was
// indistinguishable from correct code: the loop found a real match at 0 either
// way. Three cases close it.
//
// MUTATIONS:
//   - `match := 0` -> the "neither record matches" case reports `matches hash 1
//     in the payload` instead of the no-match line, and fails.
//   - report `match` rather than `match+1` (1-based off-by-one) -> the "second
//     record matches" case fails, because it is the only one whose answer is not
//     also 1 under the mutation.
//   - `if len(payload) > 0` -> `if true` in hashlockRelationLine -> the "no
//     records at all" case fails on the unwanted no-match line.
func TestHashlockConfirmRelationLine(t *testing.T) {
	const otherDigest = "abababababababababababababababababababababababababababababababab"
	for _, tc := range []struct {
		name     string
		records  []string
		want     string
		unwanted string
	}{
		{
			"the SECOND record matches -- pins the 1-based index",
			[]string{"hash:" + otherDigest, "hash:" + hashlockAnchorSHA_H},
			"matches hash 2 in the payload", "matches hash 1",
		},
		{
			"records are loaded and NEITHER matches",
			[]string{"hash:" + otherDigest, "hash:" + strings.Repeat("cd", 32)},
			"no hash: record in the payload has this digest", "matches hash",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := composerStateForTest(t)
			h := runComposerAddPath(t, st, composerSessionWith(tc.records, nil))
			h.mustReach("What can spend on this path?")
			h.choose(1) // A hash, no keys
			h.mustReach("EXPERIMENTAL")
			h.holdConfirm()
			h.mustReach("Which hash?")
			h.tapRow(len(tc.records), len(tc.records)+3) // the phrase row sits after the payload rows
			h.mustReach("32-byte value")                 // the §8i rule modal (composerCopyHashRule)
			h.tapNav(Button3)
			h.pickKind(0) // §7.1's kind screen, sha256
			h.mustReach("Hashlock phrase")
			typeOnPassphraseKeyboard(t, h, hashlockAnchorPhrase)
			h.tapNav(Button3)
			h.mustReach("Which method?")
			h.tapRow(1, 2)
			h.mustReach("brainwallet")
			h.holdConfirm()
			body := h.mustReach(tc.want)
			if uiContains(body, tc.unwanted) {
				t.Errorf("the confirm modal also drew %q: %q", tc.unwanted, body)
			}
		})
	}

	// With NO hash: records loaded, neither line is drawn at all -- the arm the
	// two cases above cannot reach.
	if got := hashlockRelationLine(nil, hashlockMustLock(t, hashlockAnchorSHA_H)); got != "" {
		t.Errorf("no payload records drew the relation line %q", got)
	}
}

// composerHashEdit dispatches BY LABEL, driven through the screen with two
// payload digests loaded -- the shape that can tell a correct switch from a
// surgical reversion to index arithmetic (r0 fidelity I-1, refined by tests I-2).
//
// With 2 digests the rows are payload 0, payload 1, phrase (2), hex (3), none
// (4). MUTATION: replace the switch's phrase/hex/none arms with
// `case sel == len(rows.digests): // phrase` + `default: st.list.Paths[idx].Hash
// = nil` -- the reversion the plan's own C-4 comment describes. The phrase row
// still lands correctly (it IS len(digests)), so every test that runs with 0
// payload digests still passes; the "hex row opens hex entry" subtest below is
// what fails, because the hex row falls into the clearing arm and
// composerHashEdit returns true with Hash nil instead of drawing the pad.
func TestComposerHashEditDispatchesByRowLabel(t *testing.T) {
	const digestA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const digestB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	sessionOf := func() *syswSession {
		return composerSessionWith([]string{"hash:" + digestA, "hash:" + digestB}, nil)
	}

	t.Run("payload row 2 assigns payload digest 2", func(t *testing.T) {
		st := composerStateWithPaths(t, 1)
		var ret bool
		h := runComposerHashEdit(t, st, sessionOf(), 0, &ret)
		h.mustReach("Which hash?")
		h.tapRow(1, 5)
		h.mustReach("32-byte value") // the §8i rule modal: a payload row TAKES a hash
		h.tapNav(Button3)
		h.waitDone()
		if !ret {
			t.Fatal("composerHashEdit returned false after a payload row was taken")
		}
		if got := st.list.Paths[0].Hash; got == nil || hashlockHashHex(got) != digestB {
			t.Fatalf("hash = %v, want payload digest 2", got)
		}
	})

	t.Run("hex row opens hex entry and does not clear", func(t *testing.T) {
		st := composerStateWithPaths(t, 1)
		var ret bool
		h := runComposerHashEdit(t, st, sessionOf(), 0, &ret)
		h.mustReach("Which hash?")
		h.tapRow(3, 5)
		h.mustReach("32-byte value")
		h.tapNav(Button3)
		h.pickKind(0)
		// The hex pad, NOT a cleared lock and a returned composerHashEdit.
		h.mustReach("0 of 64 hex")
		if *h.done {
			t.Fatal("composerHashEdit returned instead of opening hex entry")
		}
		// BACK FROM THE PAD LANDS ON THE KIND SCREEN, NOT `Which hash?`
		// (SPEC_hashlock_kinds §7.1's Back table). The kind screen is upstream
		// of the material, so stepping back off the pad costs nothing and the
		// kind stays chosen -- an operator checking the width does not have to
		// re-answer the question.
		h.tapNav(Button1)
		h.mustReach("32-byte preimage")
		if st.list.Paths[0].Hash != nil {
			t.Fatal("Back at the hex pad assigned a hash")
		}
		// And one more Back leaves the kind screen for `Which hash?`, with
		// nothing held and nothing discarded.
		h.tapNav(Button1)
		h.mustReach("Which hash?")
		if st.list.Paths[0].Hash != nil {
			t.Fatal("Back at the kind screen assigned a hash")
		}
	})

	t.Run("phrase row opens the phrase screen", func(t *testing.T) {
		st := composerStateWithPaths(t, 1)
		var ret bool
		h := runComposerHashEdit(t, st, sessionOf(), 0, &ret)
		h.mustReach("Which hash?")
		h.tapRow(2, 5)
		h.mustReach("32-byte value")
		h.tapNav(Button3)
		h.pickKind(0)
		h.mustReach("Hashlock phrase")
	})

	t.Run("none row clears without the rule modal", func(t *testing.T) {
		st := composerStateWithPaths(t, 1)
		preset := composerTestLock([32]byte{0x11})
		st.list.Paths[0].Hash = preset
		composerNotePhraseDigest(st, preset)
		var ret bool
		h := runComposerHashEdit(t, st, sessionOf(), 0, &ret)
		h.mustReach("Which hash?")
		h.tapRow(4, 5)
		h.waitDone()
		if !ret {
			t.Fatal("composerHashEdit returned false after `No hash lock`")
		}
		if st.list.Paths[0].Hash != nil {
			t.Fatal("`No hash lock` did not clear the hash")
		}
		// H5 §2: `No hash lock` needs NO bookkeeping. It sets p.Hash to nil and
		// composerAnyPathByPhrase reads p.Hash, so the provenance follows the
		// edit by construction -- which is what let composerHashByPhraseSync and
		// both its call sites be deleted.
		// MUTATION: make composerAnyPathByPhrase report len(st.phraseDigests) > 0
		// instead of walking the paths -> this fails.
		if composerAnyPathByPhrase(st) {
			t.Fatal("the phrase form survived the last hash being cleared")
		}
	})
}

// Spec §4.6 through the CREATION entry point for the row this plan CHANGED:
// `Type a digest`'s Back used to propagate out of composerHashEdit and delete the
// path (composer_shape.go:269-272 at the fork baseline c4a64fc); under §4.6 it
// returns to `Which hash?` with
// the path intact. Round 0 claimed "Task 4's harness tests do" cover this and
// none did (r0 adversarial I-3 = fidelity I-4 = journey I-4).
//
// MUTATION: `return false` in place of `continue` in composerHashEdit's hex arm
// -> measured: `never reached "Type a hashlock phrase"; last frame
// "0123456789ABCDEF0of64hexHashlock"`. It fails EARLIER than at the path count,
// because composerHashEdit's false unwinds composerAddPath, which deletes the
// path and leaves the screen -- so `Which hash?` never comes back at all. The
// path-count assertion below is what states the device consequence.
func TestHashlockHexRowBackKeepsThePath(t *testing.T) {
	st := composerStateForTest(t)
	h := runComposerAddPath(t, st, composerSessionWith(nil, nil))
	h.mustReach("What can spend on this path?")
	h.choose(1) // A hash, no keys
	h.mustReach("EXPERIMENTAL")
	h.holdConfirm()
	h.mustReach("Type a hashlock phrase")
	h.tapRow(1, 3) // Type a digest (no payload digests: phrase 0, hex 1, none 2)
	h.mustReach("32-byte value")
	h.tapNav(Button3)
	h.pickKind(0) // §7.1's kind screen, sha256
	h.mustReach("0 of 64 hex")
	// TWO BACKS NOW, AND C-4's PROPERTY MUST HOLD AT BOTH. §7.1 puts the kind
	// screen between the pad and `Which hash?`, so the leg this test was
	// written for -- a Back that propagated out of composerHashEdit and deleted
	// the path -- has a new place to happen. Asserting the path survives only
	// the outer one would leave the new level ungated.
	h.tapNav(Button1) // Back at the pad -> the kind screen
	h.mustReach("32-byte preimage")
	if n := len(st.list.Paths); n != 1 {
		t.Fatalf("Back at the hex pad deleted the path: %d paths", n)
	}
	h.tapNav(Button1) // Back at the kind screen -> `Which hash?`
	h.mustReach("Type a hashlock phrase")
	if n := len(st.list.Paths); n != 1 {
		t.Fatalf("Back at the kind screen deleted the path: %d paths", n)
	}
	if st.list.Paths[0].Hash != nil {
		t.Fatal("Back at the hex pad assigned a hash")
	}
}

// hashlockDerivingLead is §4.4's lead, as a pure function (r0 adversarial I-4).
//
// The guard itself is not what round 0 got wrong -- `done > 0 && elapsed > 0`
// around the estimate and `done <= 0 || elapsed <= 0` around the zero state are
// the same predicate. What was wrong is WHERE it was evaluated: only inside
// DeriveHardened's callback, whose first call arrives at done = 501, so the zero
// state could never be chosen. The hoisted zero-state FRAME in hashlockDeriveFlow
// is the fix, and TestHashlockDeriveKeepsAwakeUnderTheScreensaver asserts the
// lead is drawn on frame 0.
//
// MUTATION for THIS test: drop the guard and return the estimate unconditionally
// -> the three zero-state rows below fail with
// `= "About -9223372036 seconds left."` (done = 0 divides into the estimate).
func TestHashlockDerivingLead(t *testing.T) {
	zero := composerCopyHashlockDerivingLead()
	for _, tc := range []struct {
		name        string
		done, total int
		elapsed     time.Duration
		want        string
	}{
		{"the zero-state frame", 0, hashlock.Iterations, 0, zero},
		{"zero done, time already passed", 0, hashlock.Iterations, 2 * time.Second, zero},
		{"no elapsed time yet", 500, hashlock.Iterations, 0, zero},
		{"halfway, five seconds in", 50000, 100000, 5 * time.Second, "About 5 seconds left."},
		{"a tenth in, one second", 10000, 100000, time.Second, "About 9 seconds left."},
	} {
		if got := hashlockDerivingLead(tc.done, tc.total, tc.elapsed); got != tc.want {
			t.Errorf("%s: hashlockDerivingLead(%d, %d, %v) = %q, want %q",
				tc.name, tc.done, tc.total, tc.elapsed, got, tc.want)
		}
	}
}

// The hardened derivation must not be parked by the screensaver, and its
// zero-state lead must actually be drawn (r0 adversarial C-1 and I-4).
//
// This is the fork's own F-93 regression shape (run_flow_test.go:671's
// TestRunKeepAwakeDuringDerivationDoesNotParkUnderTheScreensaver), pointed at
// hashlockDeriveFlow BY NAME: that test drives unlockDerive and cannot see this
// screen, and the touch harness the rest of this file uses is structurally blind
// to the class, because runUITouch sets ctx.FrameCallback directly and never
// runs Run's idle loop at all.
//
// The arithmetic: hashlock.Iterations = 100,000 in Step(500) slices is 200
// progress calls, and at p.tickFloor = 1s that is 200 s of bubble time against
// idleTimeout's 180 s (gui/gui.go:3584) -- the crossing happens inside the
// derivation, with margin. The floor is load-bearing for the same reason
// deadlinePlatform documents: with ctx.WakeupAt(time.Now()) every deadline is
// already expired, so without a floor the bubble clock never advances and the
// mutant would pass too.
//
// MUTATIONS, both measured:
//   - delete `ctx.KeepAwake()` from hashlockDeriveFlow's frame closure -> the
//     screensaver activates at 180 s and its branch `continue`s without
//     returning control, so ctx.Frame never returns and mustFinish reports
//     "Run exceeded 100000 ticks without terminating -- flow is probably parked
//     (screensaver?). 180 frames drawn, last = 89%About21secondsleft.Deriving".
//   - delete `ctx.WakeupAt(time.Now())` and keep KeepAwake -> the saver never
//     fires (KeepAwake refreshes a.idle.start every tick), so the PARK check
//     above stays green; what breaks is the CLOCK. Every AppendEvents then waits
//     out Run's own ctx.WakeupAt(idleWakeup) -- three minutes -- so a 10-second
//     derivation takes ten hours and the countdown freezes between slices. The
//     elapsed-time assertion below is what sees it: 9h57m1s against the 201 s a
//     1 s tick floor costs. Measured, and the reason this test asserts on device
//     time and not only on completion.
//   - delete `frame(0, hashlock.Iterations)` (the zero-state frame) -> the lead
//     assertion below fails; the derivation itself still completes.
func TestHashlockDeriveKeepsAwakeUnderTheScreensaver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newDeadlinePlatform()
		p.tickFloor = 1 * time.Second
		var got [32]byte
		var ok bool
		flow := func(ctx *Context, version string) {
			got, ok = hashlockDeriveFlow(ctx, &descriptorTheme, []byte(hashlockAnchorPhrase), hashlockHardened)
			ctx.Done = true
		}
		start := time.Now()
		drawn := mustFinish(t, p, flow, nil)
		elapsed := time.Since(start)
		if !ok {
			t.Fatal("hashlockDeriveFlow returned ok=false -- abandoned or never finished")
		}
		// 201 frames at a 1 s tick floor is 201 s of bubble time. A frame that
		// does not ask to be woken waits out Run's idle deadline instead, which
		// is 3 minutes EACH -- two orders of magnitude, so the bound does not
		// need to be tight to be decisive.
		if elapsed > 10*time.Minute {
			t.Errorf("the derivation took %v of device time; at a %v tick floor and %d frames "+
				"it should take about %v. A frame that omits ctx.WakeupAt(time.Now()) waits out "+
				"Run's idle deadline (3 min) instead of the next 500-iteration slice",
				elapsed, p.tickFloor, len(drawn), time.Duration(len(drawn))*p.tickFloor)
		}
		if want := hashlock.PreimageHardened([]byte(hashlockAnchorPhrase)); got != want {
			t.Error("the derived preimage is not PreimageHardened's (bytes deliberately not logged)")
		}
		if len(drawn) < 200 {
			t.Errorf("only %d frames drawn; 100,000 iterations in 500-step slices is 201", len(drawn))
		}
		if !uiContains(drawn[0], "This takes about 10 seconds") {
			t.Errorf("the first frame is %q, not §4.4's zero-state lead", drawn[0])
		}
		if !uiContains(drawn[len(drawn)-1], "seconds left") {
			t.Errorf("the last frame is %q, not the countdown estimate", drawn[len(drawn)-1])
		}
	})
}

// The reconciliation line is reachable for EVERY policy that has a phrase-set
// hash, including the ordinary mixed one (r0 adversarial I-1 = fidelity I-2 =
// journey I-3). §4.5's drop-order step 2 had moved the line into the §8h form at
// Done, which composerEveryPathHashed guards -- false the moment one path is
// keyed, so on this shape the line was drawn nowhere.
//
// The state here IS that shape: path 0 already carries a hash of its own, and
// path 1 (the one being edited) gets the phrase route. composerEveryPathHashed
// is asserted below, so the test fails loudly if a future edit makes the §8h
// guard true here and the case stops being the one it was written for.
//
// MUTATION: delete the showError(..., composerCopyHashlockReconcile()) call from
// hashlockPhraseRoute -> `never reached "run ms hashlock --kind <kind> with this phrase"`.
func TestHashlockReconcileScreenIsReachableOnAMixedPolicy(t *testing.T) {
	st := composerStateWithPaths(t, 2)
	other := composerTestLock([32]byte{0x11})
	st.list.Paths[0].Hash = other
	st.list.Paths[1].Hash = nil
	if composerEveryPathHashed(st.list) {
		t.Fatal("this test needs a policy §8h's guard REJECTS; it no longer is one")
	}
	var ret bool
	h := runComposerHashEdit(t, st, composerSessionWith(nil, nil), 1, &ret)
	h.mustReach("Type a hashlock phrase")
	h.tapRow(0, 3)
	h.mustReach("32-byte value")
	h.tapNav(Button3)
	h.pickKind(0) // §7.1's kind screen, sha256
	h.mustReach("Hashlock phrase")
	typeOnPassphraseKeyboard(t, h, hashlockAnchorPhrase)
	h.tapNav(Button3)
	h.mustReach("Which method?")
	h.tapRow(1, 2) // sha256: instant
	h.mustReach("brainwallet")
	h.holdConfirm()
	// The other path's hash differs, so §4.5's second relation line fires too
	// (r0 journey I-1). MUTATION: return "" from hashlockOtherPathLine ->
	// `never reached "back up every phrase"`.
	h.mustReach("back up every phrase")
	h.holdConfirm()
	h.mustReach("run ms hashlock --kind sha256 --method sha256 --hashlock-phrase-stdin with this phrase")
	if got := st.list.Paths[1].Hash; got == nil || hashlockHashHex(got) != hashlockAnchorSHA_H {
		t.Fatalf("path 2 hash = %v, want the anchor's sha256 digest", got)
	}
	// r0 tests I-4, now per digest (H5 §2): the set's real insertion, driven
	// through the route rather than built as a struct literal. MUTATION: delete
	// the composerNotePhraseDigest(st, h) call from hashlockPhraseRoute -> this
	// fails.
	if !composerAnyPathByPhrase(st) {
		t.Fatal("the phrase route did not record that this hash was set by phrase")
	}
}

// H5 §1 (F-487): the reconcile screen carries what it asks the operator to
// compare.
//
// The screen says "check the digest matches" -- and the digest had just left
// the panel with the confirm modal, so the check was asked for at the one moment
// the operand was not on screen. It now repeats the token, the method and the
// character count, spelled exactly as the confirm modal spells them, and adds
// what to do when they differ.
//
// HARDENED, deliberately: `3cf5d421..b70a4c12` is a token no other row of this
// file produces, so a screen that echoed the SHA-256 trial's frame could not
// pass, and `method: hardened` is the longer of the two method words.
//
// MUTATIONS:
//   - return the old one-sentence body -> fails at the token.
//   - drop the mismatch sentence -> fails at "If they differ".
//   - pass m.String() where len(phrase) is wanted, or vice versa -> the
//     method/chars line assertion fails.
func TestHashlockReconcileScreenCarriesTheDigestMethodAndChars(t *testing.T) {
	st := composerStateWithPaths(t, 1)
	var ret bool
	h := runComposerHashEdit(t, st, composerSessionWith(nil, nil), 0, &ret)
	h.mustReach("Type a hashlock phrase")
	h.tapRow(0, 3)
	h.mustReach("32-byte value")
	h.tapNav(Button3)
	h.pickKind(0) // §7.1's kind screen, sha256
	h.mustReach("Hashlock phrase")
	typeOnPassphraseKeyboard(t, h, hashlockAnchorPhrase)
	h.tapNav(Button3)
	h.mustReach("Which method?")
	h.tapRow(0, 2) // Hardened: 28 characters, so no §4.3a warning
	h.mustReach("Write down the phrase")
	h.holdConfirm()
	frame := h.mustReach("run ms hashlock --kind sha256 --method hardened --hashlock-phrase-stdin with this phrase")
	for _, want := range []string{
		"hash  sha256 3cf5d421..b70a4c12",
		"method: hardened   chars: 28",
		"If they differ, do not fund this wallet: build it again.",
	} {
		if !strings.Contains(normalizeDrawn(frame), normalizeDrawn(want)) {
			t.Errorf("the reconcile screen does not carry %q.\nFrame: %q", want, normalizeDrawn(frame))
		}
	}
}

// The reconcile screen's first two lines are spelled the way the confirm modal
// spells them (H5 §1 item 1), so the operator compares two screens that read
// alike rather than two that merely mean alike.
//
// A GATE RATHER THAN A COMMENT: the two bodies are separate string literals in
// composer_copy.go -- deliberately, because every operator-facing body is a
// composerCopy* function the AST scan counts and the fit table measures, and a
// shared un-scanned helper would smuggle one past both -- so nothing but this
// keeps them from drifting apart.
//
// MUTATION: change the reconcile body's separator to a single space
// ("method: %s chars: %d") -> this fails.
func TestHashlockReconcileHeaderIsSpelledLikeTheConfirmModal(t *testing.T) {
	const tok, method, chars = "b867db87..edbc96cb", "sha256", 28
	rec := composerCopyHashlockReconcile(tok, method, chars, md.KindSha256)
	con := composerCopyHashlockConfirm(tok, method, chars, "", "", md.KindSha256)
	// The header carries the KIND since SPEC_hashlock_kinds §13.2. The
	// invariant under test is unchanged: reconcile and confirm open the SAME
	// way, so an operator reading one recognises the other.
	head := "hash  " + md.KindSha256.Token() + " " + tok + "\nmethod: " + method + "   chars: 28\n"
	if !strings.HasPrefix(rec, head) {
		t.Errorf("the reconcile body does not open with the shared header:\n got: %q\nwant prefix: %q", rec, head)
	}
	if !strings.HasPrefix(con, head) {
		t.Errorf("the confirm body does not open with the shared header:\n got: %q\nwant prefix: %q", con, head)
	}
}

// The confirm modal's SECOND relation line stays silent when the other path
// carries the SAME digest -- one phrase, not two (r0 journey I-1's other half).
//
// MUTATION: drop the `*p.Hash != h` comparison from hashlockOtherPathLine (warn
// whenever any other path has any hash) -> this fails at the unwanted-text check.
func TestHashlockOtherPathLineIsSilentOnAnEqualHash(t *testing.T) {
	same := hashlockMustLock(t, hashlockAnchorSHA_H)
	st := composerStateWithPaths(t, 2)
	st.list.Paths[0].Hash = same
	if got := hashlockOtherPathLine(st, 1, same); got != "" {
		t.Errorf("an EQUAL hash on another path drew %q, want silence", got)
	}
	if got := hashlockOtherPathLine(st, 0, same); got != "" {
		t.Errorf("the path being edited must not warn about itself: %q", got)
	}
	different := composerTestLock([32]byte{0x11})
	if got := hashlockOtherPathLine(st, 1, different); got != composerCopyHashlockOtherPath() {
		t.Errorf("a DIFFERENT hash on another path drew %q, want the warning", got)
	}
	if got := hashlockOtherPathLine(composerStateWithPaths(t, 2), 1, different); got != "" {
		t.Errorf("no other path carries a hash at all; drew %q", got)
	}
	// Post-impl e2e I-1: with THREE other paths carrying three different hashes
	// (the reasonably complex wallet's shape) the line must still be the same
	// warning and must carry no count -- "two phrases" was wrong here.
	// MUTATION: put a number back into composerCopyHashlockOtherPath -> fails.
	many := composerStateWithPaths(t, 4)
	for i := 0; i < 3; i++ {
		many.list.Paths[i].Hash = composerTestLock([32]byte{byte(0x20 + i)})
	}
	if got := hashlockOtherPathLine(many, 3, different); got != composerCopyHashlockOtherPath() {
		t.Errorf("three other differing hashes drew %q, want the warning", got)
	}
	if strings.ContainsAny(composerCopyHashlockOtherPath(), "0123456789") || strings.Contains(composerCopyHashlockOtherPath(), "two") {
		t.Errorf("the other-path line carries a count: %q", composerCopyHashlockOtherPath())
	}
}

// hashlockMustLock is hashlockMustHex as the sha256 lock the corpus rows mean:
// hashlock/testdata's derivation columns are sha256 digests of a preimage.
func hashlockMustLock(t *testing.T, s string) *md.HashLock {
	t.Helper()
	return composerTestLock(hashlockMustHex(t, s))
}

func hashlockMustHex(t *testing.T, s string) [32]byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 32 {
		t.Fatalf("bad 32-byte hex %q: %v", s, err)
	}
	var out [32]byte
	copy(out[:], b)
	return out
}

// Post-impl I-2 (F-481): the phrase screen must DRAW its readout. Before the
// fix an 8 px CutBottom left the passphrase keyboard's readout budget at 11 px
// (one line needs 19), so PassphraseKeyboard.Layout dropped every rune: no
// asterisks masked, nothing on reveal, while the `show` key stayed live -- the
// dead-control shape the fork removed the gear key for. The readout is
// cleartext now (design/FIX_seed_visible.md: the phrase is a seed, shown as
// typed), so the test looks for the typed characters, not asterisks.
// MUTATION: restore `content, _ = content.CutBottom(8)` in hashlockPhraseFlow
// -> the typed characters are not in the frame and this test fails.
func TestHashlockPhraseScreenDrawsTheReadout(t *testing.T) {
	st := composerStateForTest(t)
	h := runComposerAddPath(t, st, composerSessionWith(nil, nil))
	h.mustReach("What can spend on this path?")
	h.choose(1) // A hash, no keys
	h.mustReach("EXPERIMENTAL")
	h.holdConfirm()
	h.mustReach("Type a hashlock phrase")
	h.tapRow(0, 3)
	h.mustReach("32-byte value")
	h.tapNav(Button3)
	h.pickKind(0) // §7.1's kind screen, sha256
	h.mustReach("Hashlock phrase")
	typeOnPassphraseKeyboard(t, h, "abcdefghij")
	frame := h.mustReach("10/100")
	if !uiHas(frame, "abcdefghij") {
		t.Fatalf("the phrase screen does not draw the 10 typed characters; the readout is not drawn (F-481). frame: %q", normalizeDrawn(frame))
	}
}

// Post-impl N-1: every sentinel hashlock.ValidatePhrase can return has a copy
// arm; the err.Error() fallthrough (a Go error with a package prefix) must be
// unreachable. MUTATION: delete the ErrHex64 case -> this test names it.
func TestHashlockRefusalCopyCoversEverySentinel(t *testing.T) {
	// ErrHex64 is GONE from this list: F-539 retired that refusal in favour of
	// a confirmable warning (composerCopyPhraseLooksLikeDigest), so there is no
	// copy arm for it and there should not be one.
	for _, err := range []error{hashlock.ErrEmpty, hashlock.ErrNotPrintableASCII, hashlock.ErrMS1Shaped, hashlock.ErrTooLong} {
		if got := composerCopyHashlockRefusal(err); got == "" || got == err.Error() {
			t.Errorf("composerCopyHashlockRefusal(%v) = %q: fell through to the Go error", err, got)
		}
	}
}

// Post-impl interruption M-1, re-aimed at the value set (H5 §2). "Remove path"
// was the event that made the composition-wide flag stale, and it needed a
// composerHashByPhraseSync call in composerPathEdit's Remove arm to stay
// honest. With provenance held per DIGEST there is no call to make: the splice
// removes the path, composerAnyPathByPhrase walks the paths that remain, and
// the digest left in the set is simply never matched again.
//
// So this test now drives the WHOLE event: remove the phrase-set path, give the
// survivor a hash typed as 64 hex, and require §8h's PLAIN form -- the exact
// composition F-480 says the flag got wrong in the other direction.
//
// MUTATION: make composerAnyPathByPhrase report len(st.phraseDigests) > 0
// instead of walking the paths -> the removed path's digest is still in the set,
// so the phrase form is drawn for a composition that has no phrase in it and
// this fails.
func TestRemovePathThenAHexHashDrawsThePlainBanner(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		st := &composerState{list: composerTwoPathList(), reg: &seedRegistry{}}
		composerSizeAssignments(st) // nothing seated: the shape guard stays silent
		d := hashlockMustLock(t, hashlockAnchorSHA_H)
		st.list.Paths[0].Hash = d
		composerNotePhraseDigest(st, d) // path 1's hash came from a phrase; path 2 has none
		frame, quit := runUI(ctx, func() { composerPathEdit(ctx, &descriptorTheme, st, 0) })
		defer quit()
		pumpUntil(frame, "Path 1:", 16)
		click(&ctx.Router, Down, Down, Down) // Keys, Time lock, Hash lock -> Remove path
		click(&ctx.Router, Button3)
		for i := 0; i < 8 && len(st.list.Paths) == 2; i++ {
			frame()
		}
		if len(st.list.Paths) != 1 {
			t.Fatalf("Remove path did not remove the path (len %d)", len(st.list.Paths))
		}
		if composerAnyPathByPhrase(st) {
			t.Fatal("the only phrase-set path was removed and the phrase form is still chosen")
		}
		// The survivor gets a hash the operator typed as 64 hex -- a DIFFERENT
		// digest, so nothing in the set matches it. Every path is hashed again,
		// so §8h fires, and it must be the plain form.
		hexed := hashlockMustLock(t, strings.Repeat("5a", 32))
		st.list.Paths[0].Hash = hexed
		if !composerEveryPathHashed(st.list) {
			t.Fatal("this test needs a composition §8h's guard ACCEPTS")
		}
		if got := composerCopyHashEveryPathFor(st); got != composerCopyHashEveryPath() {
			t.Errorf("§8h drew the phrase form for a composition with no phrase-set hash:\n%q", got)
		}
	})
}

// ─── H6 Task 8b: the payload routes (spec §5.1) ──────────────────────────────

// TestComposerHashEditDispatchesTheTwoNewBands drives composerHashEdit BY TOUCH
// through each new band, with one record of every class loaded, so a reversion
// to index arithmetic moves a row and this test taps the wrong one.
//
// MUTATION: dispatch the preimage band on `sel < len(rows.digests)+len(rows.preimages)`
// without subtracting rows.preimageRow -> the wrong record is taken and the
// digest assertion fails.
func TestComposerHashEditDispatchesTheTwoNewBands(t *testing.T) {
	x := composerTestPreimageX()
	xh := composerTestLock(hashlock.DigestSHA256(&x))
	sessionOf := func(t *testing.T) *syswSession {
		return composerSessionWith(nil, []string{
			composerTestPreimageRecord(t, x),
			composerTestPhraseRecord(sysw.HashlockSHA256, hashlockAnchorPhrase),
		})
	}

	// Rows, in §5.1's order: preimage 1, phrase record 1, Type a hashlock
	// phrase, Type a digest, No hash lock.
	//
	// NO hash: RECORD IN THIS FIXTURE, and that is a MEASUREMENT rather than a
	// convenience: the first page of this pick screen holds FIVE rows after the
	// lead and its spacer (TestWhichHashPageHoldsFiveRows), so a sixth would
	// have to be reached by paging and tapRow drives ONE page. The band
	// dispatch is what these rows exercise; the paging is measured on its own.
	const rowCount = 5

	t.Run("the preimage row assigns its digest and HOLDS the material", func(t *testing.T) {
		st := composerStateWithPaths(t, 1)
		var ret bool
		h := runComposerHashEdit(t, st, sessionOf(t), 0, &ret)
		h.mustReach("Which hash?")
		h.tapRow(0, rowCount)
		h.mustReach("32-byte value") // §8i: a preimage row TAKES a hash
		h.tapNav(Button3)
		h.mustReach("preimage record in this payload")
		h.holdConfirm()
		h.waitDone()
		if !ret {
			t.Fatal("composerHashEdit returned false after the preimage row was taken")
		}
		if got := st.list.Paths[0].Hash; got == nil || hashlockHashHex(got) != hashlockAnchorSHA_H {
			t.Fatalf("hash = %v, want the preimage record's digest %s", got, hashlockAnchorSHA_H)
		}
		m, ok := st.hashlockHeld[xh.MapKey()]
		if !ok {
			t.Fatalf("the preimage was not held (%d entries)", len(st.hashlockHeld))
		}
		if m.preimage != x {
			t.Error("the held preimage is not the record's")
		}
		if len(m.phrase) != 0 {
			t.Error("a preimage record carries no phrase, so none may be held for it")
		}
		if m.provenance != hashlockFromPayload {
			t.Errorf("provenance = %v, want hashlockFromPayload", m.provenance)
		}
	})

	t.Run("the phrase-record row derives and never picks a method", func(t *testing.T) {
		st := composerStateWithPaths(t, 1)
		var ret bool
		h := runComposerHashEdit(t, st, sessionOf(t), 0, &ret)
		h.mustReach("Which hash?")
		h.tapRow(1, rowCount)
		h.mustReach("32-byte value")
		h.tapNav(Button3)
		// STRAIGHT to the confirm: no phrase screen, no method pick, no
		// reconcile screen. The method is the RECORD's.
		body := h.mustReach("Write down the phrase")
		if strings.Contains(normalizeDrawn(body), normalizeDrawn("Which method?")) {
			t.Error("a payload phrase reached the method pick; the record names its own method")
		}
		wantTok := "hash " + md.KindSha256.Token() + " " + hashlockAnchorSHA_H[:8] + ".." + hashlockAnchorSHA_H[56:]
		if !strings.Contains(normalizeDrawn(body), normalizeDrawn(wantTok)) {
			t.Errorf("the confirm modal drew %q, want %q", normalizeDrawn(body), wantTok)
		}
		if !strings.Contains(normalizeDrawn(body), normalizeDrawn("method: sha256")) {
			t.Errorf("the confirm modal does not name the RECORD's method: %q", normalizeDrawn(body))
		}
		h.holdConfirm()
		// F-496. THIS FIXTURE CARRIES NO `hash:` RECORD, so nothing in the
		// payload states what the digest should be and nothing has compared the
		// device's derivation to the host's -- the reconciliation screen is the
		// only check on offer and IS drawn. The matching-hash case is the
		// subtest below. (§10.2 used to scope this screen to the phrase route
		// and call the scoping true by construction; the operator's ruling of
		// 2026-09-06 replaced that with a condition.)
		//
		// MUTATION: drop the !payloadStatesDigest guard -> the subtest below
		// fails; invert it -> `never reached "run ms hashlock with this
		// phrase"` here. Neither direction passes both.
		h.mustReach("run ms hashlock --kind sha256 --method sha256 --hashlock-phrase-stdin with this phrase")
		h.tapNav(Button3) // dismiss it, as the phrase route's own test does
		h.waitDone()
		if !ret {
			t.Fatal("composerHashEdit returned false after the phrase-record row was taken")
		}
		if got := st.list.Paths[0].Hash; got == nil || hashlockHashHex(got) != hashlockAnchorSHA_H {
			t.Fatalf("hash = %v, want %s", got, hashlockAnchorSHA_H)
		}
		m, ok := st.hashlockHeld[xh.MapKey()]
		if !ok {
			t.Fatalf("the derived material was not held (%d entries)", len(st.hashlockHeld))
		}
		if string(m.phrase) != hashlockAnchorPhrase || m.method != hashlockSHA256 {
			t.Error("the held material is not the record's phrase and method")
		}
		if m.provenance != hashlockFromPayload {
			t.Errorf("provenance = %v, want hashlockFromPayload", m.provenance)
		}
	})

	// F-496's other branch, in its own fixture because this one cannot hold it:
	// a `hash:` record would be a SIXTH row and the first page holds five
	// (TestWhichHashPageHoldsFiveRows), so the preimage record is dropped to
	// make room. Rows here: payload hash 1, phrase record 1, Type a hashlock
	// phrase, Type a digest, No hash lock.
	//
	// MUTATION: drop the `!payloadStatesDigest(...)` guard -> the screen is
	// drawn here too and this subtest fails; invert it -> the subtest above
	// fails. Neither direction passes both.
	t.Run("a payload phrase the payload already states needs no reconciliation", func(t *testing.T) {
		st := composerStateWithPaths(t, 1)
		var ret bool
		sess := composerSessionWith(
			[]string{"hash:" + hashlockAnchorSHA_H},
			[]string{composerTestPhraseRecord(sysw.HashlockSHA256, hashlockAnchorPhrase)},
		)
		h := runComposerHashEdit(t, st, sess, 0, &ret)
		h.mustReach("Which hash?")
		h.tapRow(1, 5) // band 3's first row: the phrase: record
		h.mustReach("32-byte value")
		h.tapNav(Button3)
		body := h.mustReach("Write down the phrase")
		// The confirm modal says the payload states this digest...
		if !strings.Contains(normalizeDrawn(body), normalizeDrawn("matches hash 1 in the payload")) {
			t.Fatalf("the fixture's hash: record does not match the derived digest: %q",
				normalizeDrawn(body))
		}
		h.holdConfirm()
		// ...so the check has already been made, and a second screen telling the
		// operator to go and make it is noise they learn to page past. The
		// route returns straight to composerAddPath: an error screen would
		// block waiting for a dismissal, so waitDone succeeding IS the
		// assertion, and the content check names what would have been drawn.
		h.waitDone()
		if !ret {
			t.Fatal("composerHashEdit returned false after the phrase-record row was taken")
		}
		if strings.Contains(normalizeDrawn(h.content), normalizeDrawn("run ms hashlock --kind sha256 --method sha256 --hashlock-phrase-stdin with this phrase")) {
			t.Errorf("a payload phrase the payload already states drew the reconciliation screen: %q",
				normalizeDrawn(h.content))
		}
	})

	t.Run("the shipped rows keep their behaviour behind the new bands", func(t *testing.T) {
		st := composerStateWithPaths(t, 1)
		var ret bool
		h := runComposerHashEdit(t, st, sessionOf(t), 0, &ret)
		h.mustReach("Which hash?")
		h.tapRow(3, rowCount) // Type a digest
		h.mustReach("32-byte value")
		h.tapNav(Button3)
		h.pickKind(0)
		h.mustReach("0 of 64 hex")
		if *h.done {
			t.Fatal("`Type a digest` returned instead of opening the pad: C-4's regression")
		}
	})

	t.Run("No hash lock still clears without the rule modal", func(t *testing.T) {
		st := composerStateWithPaths(t, 1)
		st.list.Paths[0].Hash = composerTestLock([32]byte{0x11})
		var ret bool
		h := runComposerHashEdit(t, st, sessionOf(t), 0, &ret)
		h.mustReach("Which hash?")
		h.tapRow(4, rowCount)
		h.waitDone()
		if !ret || st.list.Paths[0].Hash != nil {
			t.Fatal("`No hash lock` behind the two new bands did not clear the hash")
		}
	})
}

// TestWhichHashDoesNotDeriveAtRowBuildTime is §5.1 Step 3's LAZY rule, measured
// rather than asserted structurally: building the row set for a payload holding
// a HARDENED phrase record must not run the 100,000-iteration KDF.
//
// MUTATION: derive at row-build time -> composerHashRows takes about 10 s on
// the device (measured 9,715 it/s) and well over the budget below here.
func TestWhichHashDoesNotDeriveAtRowBuildTime(t *testing.T) {
	s := composerSessionWith(nil, []string{
		composerTestPhraseRecord(sysw.HashlockHardened, hashlockAnchorPhrase),
	})
	st := composerStateWithPaths(t, 1)
	// A single hardened derivation on this host, measured, as the control.
	t0 := time.Now()
	hashlock.PreimageHardened([]byte(hashlockAnchorPhrase))
	kdf := time.Since(t0)
	t1 := time.Now()
	rows := composerHashRows(s, st)
	build := time.Since(t1)
	t.Logf("one hardened derivation %v; composerHashRows %v", kdf, build)
	if len(rows.phrases) != 1 {
		t.Fatalf("the phrase record did not reach the row set: %v", rows.labels)
	}
	if rows.labels[rows.phraseRecRow] != "phrase record 1 (derive to see the digest)" {
		t.Errorf("the underived row does not say so: %q", rows.labels[rows.phraseRecRow])
	}
	if build > kdf/4 {
		t.Errorf("composerHashRows took %v against a %v derivation: the row set is deriving, "+
			"which §5.1 refuses -- three records would be a 30 s stall before a list could be drawn",
			build, kdf)
	}
}

// TestWhichHashPhraseRowShowsTheDigestOnceDerived is §5.1 Step 1's second form:
// after a derivation the row reads `phrase <i>  <first8>..<last8>`, read back
// out of hashlockHeld rather than re-derived.
func TestWhichHashPhraseRowShowsTheDigestOnceDerived(t *testing.T) {
	s := composerSessionWith(nil, []string{
		composerTestPhraseRecord(sysw.HashlockSHA256, hashlockAnchorPhrase),
	})
	st := composerStateWithPaths(t, 1)
	if got := composerHashRows(s, st).labels[0]; got != "phrase record 1 (derive to see the digest)" {
		t.Fatalf("before derivation the row reads %q", got)
	}
	x := hashlock.PreimageSHA256([]byte(hashlockAnchorPhrase))
	h := composerTestLock(hashlock.DigestSHA256(&x))
	composerHoldHashlockMaterial(st, h, hashlockMaterial{
		phrase: []byte(hashlockAnchorPhrase), method: hashlockSHA256,
		preimage: x, provenance: hashlockFromPayload,
	})
	want := "phrase 1  " + md.KindSha256.Token() + " " +
		hashlockAnchorSHA_H[:8] + ".." + hashlockAnchorSHA_H[56:]
	if got := composerHashRows(s, st).labels[0]; got != want {
		t.Errorf("after derivation the row reads %q, want %q", got, want)
	}
}

// TestWhichHashRuleFiresForTheTwoNewBands is §8i's `taking` predicate extended.
//
// MUTATION: restore the shipped three-arm disjunction
// (`sel < len(rows.digests) || sel == rows.phraseRow || sel == rows.hexRow`)
// -> a preimage row and a phrase-record row take a hash with the 32-byte rule
// never stated, and both rows below fail.
func TestWhichHashRuleFiresForTheTwoNewBands(t *testing.T) {
	x := composerTestPreimageX()
	for _, tc := range []struct {
		name string
		row  int
	}{
		{"the preimage band", 0},
		{"the phrase-record band", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := composerStateWithPaths(t, 1)
			var ret bool
			sess := composerSessionWith(nil, []string{
				composerTestPreimageRecord(t, x),
				composerTestPhraseRecord(sysw.HashlockSHA256, hashlockAnchorPhrase),
			})
			h := runComposerHashEdit(t, st, sess, 0, &ret)
			h.mustReach("Which hash?")
			h.tapRow(tc.row, 5)
			h.mustReach("32-byte value")
		})
	}
}

// TestWhichHashPageHoldsFiveRows is the MEASUREMENT the two new bands make
// necessary, and it is a finding as much as a test.
//
// The shipped screen's longest row set was 2 payload digests plus the three
// fixed rows -- five, exactly one page. §5.1 adds two bands, so a payload
// carrying a hash: record, a preimage record and a phrase: record draws SIX,
// and the sixth (`No hash lock`) falls past composerPageLines' content box: the
// row PITCH is 29 px (a 23 px label plus the 6 px gap), the box is 224 px, and
// the lead and its spacer take two pitches before any row is drawn.
//
// That is not a defect -- composerPickScreen pages on Button2 and draws the
// pager icon only when a second page exists -- but it is the fact the plan
// carried no number for, and `No hash lock` is the row an operator reaches for
// to UNDO a lock. So it is measured here and its reachability asserted.
func TestWhichHashPageHoldsFiveRows(t *testing.T) {
	x := composerTestPreimageX()
	sess := composerSessionWith([]string{composerTestHashRecord}, []string{
		composerTestPreimageRecord(t, x),
		composerTestPhraseRecord(sysw.HashlockSHA256, hashlockAnchorPhrase),
	})
	st := composerStateWithPaths(t, 1)
	rows := composerHashRows(sess, st)
	if len(rows.labels) != 6 {
		t.Fatalf("this fixture draws %d rows, not the six the measurement is about: %v",
			len(rows.labels), rows.labels)
	}
	var ret bool
	h := runComposerHashEdit(t, st, sess, 0, &ret)
	content := h.mustReach("Which hash?")
	pts := plateHitPoints(h.ctx, h.drawer())
	t.Logf("six rows: page 1 draws %d touch targets", len(pts))
	if len(pts) != 5 {
		t.Errorf("page 1 draws %d tappable rows, and the measurement recorded in the plan "+
			"is 5. If this moved, every row count in Task 8b moved with it.", len(pts))
	}
	if uiContains(content, "No hash lock") {
		t.Errorf("page 1 already carries `No hash lock`; this measurement is stale.\nFrame: %q", content)
	}
	h.tapNav(Button2) // page
	content = h.mustReach("No hash lock")
	if !uiContains(content, "No hash lock") {
		t.Fatalf("`No hash lock` is not reachable by paging.\nFrame: %q", content)
	}
}

// ─── SPEC_hashlock_kinds §7.1: the kind screen ───────────────────────────────

// TestComposerHashKindScreenDrawsAllFourRows is the gate the lead's length owes
// its shortness to.
//
// composerPickScreen draws the lead as the first body row and pages the rest,
// SILENTLY. A lead one sentence longer pushed `hash160` onto a second page --
// measured, not hypothesised: the first draft of composerCopyHashKindLead ran
// three sentences and this screen drew sha256, hash256 and ripemd160, with the
// fourth kind reachable only by pressing Button2 on a screen that gives no hint
// a second page exists. Every other kind gate in this tree would still have
// passed: the kind was authorable, lowered, engraved and decoded correctly, and
// simply could not be CHOSEN.
//
// MUTATION: add a sentence to composerCopyHashKindLead -> the count drops to 3.
//
// MEASURED MARGIN (sh2DisplaySize, this harness, 2026-09-15). The lead is 61
// characters and draws four rows. Padding it: +20 -> 4 rows, +40 -> 4 rows,
// +60 -> 3 ROWS. So there are between 40 and 60 characters of headroom, which
// is the same order as the modal margin F-185 was re-broken inside -- close
// enough that ANY new sentence here needs this test re-run, not reasoned about.
func TestComposerHashKindScreenDrawsAllFourRows(t *testing.T) {
	st := composerStateWithPaths(t, 1)
	var ret bool
	h := runComposerHashEdit(t, st, composerSessionWith(nil, nil), 0, &ret)
	h.mustReach("Type a hashlock phrase")
	h.tapRow(1, 3) // Type a digest
	h.mustReach("32-byte value")
	h.tapNav(Button3)
	body := h.mustReach("32-byte preimage")

	pts := plateHitPoints(h.ctx, h.drawer())
	if len(pts) != len(composerHashKinds) {
		t.Errorf("the kind screen drew %d tappable rows on its FIRST page, want %d. "+
			"The surplus is behind Button2, on a screen nothing marks as paged.\nFrame: %q",
			len(pts), len(composerHashKinds), body)
	}
	for _, k := range composerHashKinds {
		if !uiContains(body, k.Token()) {
			t.Errorf("the kind screen's first page does not name %s:\n%q", k.Token(), body)
		}
		if !uiContains(body, fmt.Sprintf("%d hex", k.DigestLen()*2)) {
			t.Errorf("%s's row does not state its digest width, which is the bound the "+
				"pad will enforce on the next screen:\n%q", k.Token(), body)
		}
	}
}

// TestComposerHashKindScreenDrawsAllFourRowsFromEveryStart is the gate the
// first version of the one above SHOULD have been.
//
// That test only ever opened the screen at index 0, and two independent review
// lenses then found what it could not see: reopening on `hash160` after a Back
// from the pad drew ONE row, because composerPickScreenFrom started the page AT
// the cursor. One page press then wrapped to row 0 and the in-page clamp moved
// the SELECTION there -- so an operator stepping back to check their kind could
// silently have it reset to sha256.
//
// A gate that exercises only the default value cannot see a bug in restoring a
// non-default one. This opens at every index.
//
// MUTATION: `start := sel` in composerPickScreenFrom -> indices 1..3 each draw
// fewer rows than the list holds.
func TestComposerHashKindScreenDrawsAllFourRowsFromEveryStart(t *testing.T) {
	for i, k := range composerHashKinds {
		t.Run(k.Token(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newPlatform()
				p.display = sh2DisplaySize
				ctx := NewContext(p)
				h := &sessionHarness{t: t, ctx: ctx, done: new(bool)}
				frame, drawer, quit := runUITouch(ctx, func() {
					composerHashKindPick(ctx, &descriptorTheme, k)
				})
				h.frame, h.drawer = frame, drawer
				defer quit()
				body := h.mustReach("32-byte preimage")
				pts := plateHitPoints(h.ctx, h.drawer())
				if len(pts) != len(composerHashKinds) {
					t.Errorf("opened on %s (index %d): %d tappable rows, want %d. A kind "+
						"screen reopened from a Back must show the whole list, not the "+
						"rows from the cursor down.\nFrame: %q",
						k.Token(), i, len(pts), len(composerHashKinds), body)
				}
				for _, want := range composerHashKinds {
					if !uiContains(body, want.Token()) {
						t.Errorf("opened on %s: the first page does not name %s:\n%q",
							k.Token(), want.Token(), body)
					}
				}
			})
		})
	}
}

// TestComposerHashKindDefaultsToSha256WithoutATap is §7.1's "rows default to
// sha256, seeded once per screen".
//
// NO ROW IS TAPPED HERE. An operator who presses straight through takes row 0,
// and row 0 must be sha256 -- the kind every wallet this device could build
// before this cycle used, and the kind the three record grammars carrying no
// kind field still mean. Getting this backwards would silently re-key every
// press-through wallet to whichever kind happened to sit first.
//
// MUTATION: `kind := md.KindSha256` -> `md.KindHash256` in composerHashEdit's
// hex arm. That is the seed composerHashKindPick opens on, and it is what
// actually decides the press-through kind.
//
// NOT "reorder composerHashKinds": that was this comment's first named
// mutation, and running it showed the test passing. The reorder is a SEMANTIC
// NO-OP for the default -- the pick opens on the row holding `initial`, so
// sha256 stays selected wherever it sits in the list. A mutation that applies
// cleanly and changes nothing reads exactly like a test that cannot fail.
func TestComposerHashKindDefaultsToSha256WithoutATap(t *testing.T) {
	st := composerStateWithPaths(t, 1)
	var ret bool
	h := runComposerHashEdit(t, st, composerSessionWith(nil, nil), 0, &ret)
	h.mustReach("Type a hashlock phrase")
	h.tapRow(1, 3)
	h.mustReach("32-byte value")
	h.tapNav(Button3)
	h.mustReach("32-byte preimage")
	h.tapNav(Button3) // take the highlighted row WITHOUT tapping one
	h.mustReach("0 of 64 hex")
	// THE PAD'S WIDTH CANNOT ANSWER THIS, and the first version of this test
	// asserted exactly that and passed under its own named mutation. hash256 is
	// ALSO 64 hex, so "the pad says 64" is true for two of the four kinds --
	// reordering composerHashKinds to put hash256 first left the screen looking
	// identical. Only the LOCK knows which function it committed to, so the
	// entry is completed and the kind read off the policy.
	for _, r := range strings.Repeat("a", 64) {
		h.ctx.Router.Events(nil, RuneEvent{Rune: r}.Event())
		h.next("typing the digest")
	}
	h.tapNav(Button3)
	h.waitDone()
	got := st.list.Paths[0].Hash
	if got == nil {
		t.Fatal("the path holds no hash after a press-through entry")
	}
	if got.Kind() != md.KindSha256 {
		t.Errorf("pressing straight through the kind screen produced a %s lock. The "+
			"seed composerHashEdit opens the pick on is the proposal an operator "+
			"accepts without choosing, and it must be the kind every pre-cycle wallet "+
			"and every kind-less record grammar means", got.Kind().Token())
	}
}

// TestComposerCanBuildARipemd160HashlockOnTheDevice is the question the whole
// cycle exists to answer, asked of the device: CAN AN OPERATOR ACTUALLY DO IT?
//
// Every other gate here checks a part -- the codec lowers four kinds, the record
// grammar parses four tags, the screens name the kind, the pad takes the kind's
// width. All of them passed while `composerHashEdit` still called a pad that
// hardcoded sha256, because no test walked the whole route by touch and looked
// at what the policy ended up holding. This one does, at a kind that did not
// exist on this device before, and it fails if ANY link is still sha256-only.
//
// MUTATION: `md.NewHashLock(md.KindSha256, raw)` in composerHexEntry -> the pad
// refuses 40 bytes at sha256's width, so the entry never returns and the
// HARNESS TIMES OUT: "composerAddPath never returned after 256 frames". An
// earlier version of this comment claimed the failure was "the path holds no
// hash at all"; the mutation is genuinely caught either way, but the message
// quoted was one the test never prints -- checked by running it.
func TestComposerCanBuildARipemd160HashlockOnTheDevice(t *testing.T) {
	const digest40 = "98a20fc25dbcdf236fb0307e3f82cad47fca2e80"
	st := composerStateWithPaths(t, 1)
	var ret bool
	h := runComposerHashEdit(t, st, composerSessionWith(nil, nil), 0, &ret)
	h.mustReach("Type a hashlock phrase")
	h.tapRow(1, 3) // Type a digest
	h.mustReach("32-byte value")
	h.tapNav(Button3)
	h.pickKind(2) // ripemd160
	// THE PAD'S OWN BOUND MOVED WITH THE KIND. A screen still saying "of 64 hex"
	// here would mean the kind reached the label and not the logic.
	if body := h.mustReach("of 40 hex"); !uiContains(body, "0 of 40 hex") {
		t.Fatalf("the pad after a ripemd160 pick is not at 40 hex:\n%q", body)
	}
	for _, r := range digest40 {
		h.ctx.Router.Events(nil, RuneEvent{Rune: r}.Event())
		h.next("typing the digest")
	}
	h.tapNav(Button3)
	// SPEC §8 NOW STANDS BETWEEN THE PAD AND THE ASSIGNMENT, and this journey is
	// exactly its firing condition: a 20-byte kind whose preimage this device
	// never derived. Holding it is part of the journey, not noise -- an operator
	// typing a ripemd160 digest off paper MUST be told nothing here has seen a
	// preimage for it.
	h.mustReach("20-BYTE HASH")
	h.holdConfirm()
	h.waitDone()

	if !ret {
		t.Fatal("composerHashEdit returned false after a complete ripemd160 entry")
	}
	got := st.list.Paths[0].Hash
	if got == nil {
		t.Fatal("the path holds no hash after a complete ripemd160 entry")
	}
	if got.Kind() != md.KindRipemd160 {
		t.Errorf("the path holds a %s lock; the kind chosen on screen did not reach "+
			"the policy", got.Kind().Token())
	}
	if hashlockHashHex(got) != digest40 {
		t.Errorf("the path holds %s, want %s", hashlockHashHex(got), digest40)
	}
	// AND IT LOWERS. A lock the composer accepts but md.Compose cannot encode
	// would be a wallet an operator could build and never engrave.
	st.list.Paths[0].Keys = &md.KeySet{K: 1, N: 1, Sorted: true}
	c, err := md.Compose(st.list)
	if err != nil {
		t.Fatalf("a device-built ripemd160 policy does not compose: %v", err)
	}
	if _, err := c.Chunks(); err != nil {
		t.Fatalf("a device-built ripemd160 policy does not chunk: %v", err)
	}
}

// TestReconcileScreenInstructionReproducesTheDigestItShows IS SPEC §12
// ACCEPTANCE ITEM 7, which had never been executed: "A hash256 wallet survives
// its own reconciliation screen: compose one, follow the screen's instruction
// literally, and the check passes."
//
// It is the gate that would have caught the cycle's worst operator-facing
// defect on day one, and both folds of that screen shipped without it. The
// repo's rule is that nothing closes while one of its own gates has never run.
//
// THE FLAGS ARE PARSED OUT OF THE DRAWN STRING, NOT READ FROM THE VARIABLES.
// That is the whole design. A test that re-derived from `kind` and `method`
// directly would pass no matter what the screen printed; this one re-derives
// from what an operator would actually TYPE, so a flag the screen fails to
// name is a flag this test cannot supply.
//
// WHY IT MATTERS THAT `--method` IS PRESENT: in the host, omitting `--kind`
// lists every kind's digest (it fails safe), while omitting `--method` runs
// `unwrap_or(Method::Hardened)` and silently answers for the wrong derivation.
//
// MUTATION: drop " --method " + method from composerCopyHashlockReconcile ->
// the flag regexp finds nothing and every method: sha256 row fails.
func TestReconcileScreenInstructionReproducesTheDigestItShows(t *testing.T) {
	const phrase = "correct horse battery staple"
	flagRe := func(flag string) *regexp.Regexp {
		return regexp.MustCompile(`--` + flag + `\s+([a-z0-9]+)`)
	}
	for _, m := range []hashlockMethod{hashlockSHA256, hashlockHardened} {
		for _, kind := range composerHashKinds {
			t.Run(m.String()+"/"+kind.Token(), func(t *testing.T) {
				// What the device composed.
				var x [32]byte
				if m == hashlockSHA256 {
					x = hashlock.PreimageSHA256([]byte(phrase))
				} else {
					x = hashlock.PreimageHardened([]byte(phrase))
				}
				lock := hashlockLockOf(kind, &x)
				shown := hashlockFirst8Last8(lock)
				body := composerCopyHashlockReconcile(shown, m.String(), len(phrase), kind)

				// What the operator reads off the screen and types.
				km := flagRe("kind").FindStringSubmatch(body)
				if km == nil {
					t.Fatalf("the reconcile screen names no --kind flag, so the operator "+
						"must guess the hash function:\n%s", body)
				}
				mm := flagRe("method").FindStringSubmatch(body)
				if mm == nil {
					t.Fatalf("the reconcile screen names no --method flag. The host "+
						"defaults it to hardened, so an operator following this "+
						"instruction literally on a %s wallet gets a MISMATCH -- and "+
						"this same screen then tells them not to fund a correct wallet "+
						"and to build it again:\n%s", m.String(), body)
				}

				// Run what they typed. Nothing below reads `kind` or `m`.
				typedKind, ok := md.HashKindFromToken(km[1])
				if !ok {
					t.Fatalf("the screen printed --kind %q, which the host would reject", km[1])
				}
				var typedX [32]byte
				switch mm[1] {
				case "sha256":
					typedX = hashlock.PreimageSHA256([]byte(phrase))
				case "hardened":
					typedX = hashlock.PreimageHardened([]byte(phrase))
				default:
					t.Fatalf("the screen printed --method %q, which the host would reject", mm[1])
				}
				got := hashlockFirst8Last8(hashlockLockOf(typedKind, &typedX))
				if got != shown {
					t.Errorf("FOLLOWING THE SCREEN LITERALLY GIVES A DIFFERENT DIGEST.\n"+
						"screen shows: %s\ntyped command yields: %s\ninstruction: %s\n"+
						"An operator complying exactly would discard a correct wallet "+
						"and re-cut five plates.", shown, got, body)
				}
			})
		}
	}
}

// TestTwentyByteWarningFiresExactlyWhereSpecEightSaysIt is SPEC_hashlock_kinds
// §8, which was a normative section of a GREEN spec with no implementation at
// all -- no code, no copy, no test -- until the journey walk and the
// adversarial lens each found it missing.
//
// §8: "Fires for ripemd160/hash160 when the digest was NOT device-derived:
// payload-supplied and typed digests warn; the phrase route stays silent."
//
// THE SILENT CASES ARE THE HALF WORTH TESTING. A warning that fires everywhere
// is a warning operators learn to hold through, which costs more than it buys
// -- so this asserts the 32-byte kinds and the held-material routes draw
// NOTHING, not merely that the 20-byte ones draw something.
//
// MUTATION: drop the DigestLen() != 20 guard -> the sha256/hash256 rows fail.
// MUTATION: drop the hashlockHeld lookup -> the "held" row fails.
func TestTwentyByteWarningFiresExactlyWhereSpecEightSaysIt(t *testing.T) {
	lockOf := func(t *testing.T, k md.HashKind) *md.HashLock {
		t.Helper()
		raw := bytes.Repeat([]byte{0xc7}, k.DigestLen())
		h, ok := md.NewHashLock(k, raw)
		if !ok {
			t.Fatalf("%s: %d bytes is its own width", k.Token(), k.DigestLen())
		}
		return h
	}
	for _, tc := range []struct {
		name string
		kind md.HashKind
		held bool
		want bool // does §8 fire?
	}{
		{"sha256 is 32 bytes", md.KindSha256, false, false},
		{"hash256 is 32 bytes", md.KindHash256, false, false},
		{"ripemd160, not derived here", md.KindRipemd160, false, true},
		{"hash160, not derived here", md.KindHash160, false, true},
		{"ripemd160 whose preimage this composition holds", md.KindRipemd160, true, false},
		{"hash160 whose preimage this composition holds", md.KindHash160, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newPlatform()
				p.display = sh2DisplaySize
				ctx := NewContext(p)
				st := composerStateWithPaths(t, 1)
				h := lockOf(t, tc.kind)
				if tc.held {
					composerHoldHashlockMaterial(st, h, hashlockMaterial{
						phrase: []byte("x"), method: hashlockSHA256,
						provenance: hashlockFromPhrase,
					})
				}
				var got bool
				var returned bool
				frame, quit := runUI(ctx, func() {
					got = composerWarnTwentyByteUnseen(ctx, &descriptorTheme, st, h)
					returned = true
				})
				defer quit()
				drew := ""
				for i := 0; i < 24 && !returned; i++ {
					c, more := frame()
					if !more {
						break
					}
					drew = c
				}
				fired := uiContains(drew, "20-BYTE HASH")
				if fired != tc.want {
					if tc.want {
						t.Errorf("§8 did not fire for a %s digest the device never derived. "+
							"The operator commits a path to a digest nothing here has seen a "+
							"preimage for, and is told nothing.\nFrame: %q", tc.kind.Token(), drew)
					} else {
						t.Errorf("§8 fired where the spec says it is silent (%s, held=%v). A "+
							"warning that fires everywhere is one operators hold through.\n"+
							"Frame: %q", tc.kind.Token(), tc.held, drew)
					}
				}
				if !tc.want && (!returned || !got) {
					t.Errorf("the silent path did not pass through cleanly: returned=%v got=%v",
						returned, got)
				}
			})
		})
	}
}

// TestBackFromThePadKeepsTheTypedDigest is F-541.
//
// §7.1 put the kind screen behind the pad's Back, so "step back and check which
// kind this is" used to cost the entire entry -- up to 64 characters
// transcribed off paper, discarded for looking. That makes the kind screen
// expensive to consult, which is the opposite of what a screen added to prevent
// kind confusion should be.
//
// The phrase arm already restored its draft (hashlockPhraseFlow takes
// `initial`); the pad did not, so the two arms disagreed about what Back means.
//
// MUTATION: drop `kbd.Fragment = draft` in composerHexEntry -> the re-entry
// assertion fails, because the pad reopens empty.
func TestBackFromThePadKeepsTheTypedDigest(t *testing.T) {
	st := composerStateWithPaths(t, 1)
	var ret bool
	h := runComposerHashEdit(t, st, composerSessionWith(nil, nil), 0, &ret)
	h.mustReach("Type a hashlock phrase")
	h.tapRow(1, 3) // Type a digest
	h.mustReach("32-byte value")
	h.tapNav(Button3)
	h.pickKind(0) // sha256, 64 hex
	h.mustReach("0 of 64 hex")

	const typed = "abcdef0123456789"
	for _, r := range typed {
		h.ctx.Router.Events(nil, RuneEvent{Rune: r}.Event())
		h.next("typing the digest")
	}
	h.mustReach("16 of 64 hex")

	// Back to the kind screen -- the move this test exists for.
	h.tapNav(Button1)
	h.mustReach("32-byte preimage")
	// And forward again, same kind.
	h.tapRow(0, len(composerHashKinds))
	body := h.mustReach("of 64 hex")
	if !uiContains(body, "16 of 64 hex") {
		t.Errorf("the pad reopened without the 16 characters already typed, so checking "+
			"the kind cost the whole entry:\n%q", body)
	}
	if !uiContains(body, typed) {
		t.Errorf("the readout does not carry the typed digest back:\n%q", body)
	}
}

// TestBackFromThePadClampsADraftToANarrowerKind: re-entering at a 20-byte kind
// after typing at a 32-byte one keeps what fits rather than discarding it.
//
// The alternative -- dropping the draft whenever the width shrinks -- would put
// the F-541 cost back on exactly the operator who is switching kinds, which is
// who the kind screen is for.
func TestBackFromThePadClampsADraftToANarrowerKind(t *testing.T) {
	st := composerStateWithPaths(t, 1)
	var ret bool
	h := runComposerHashEdit(t, st, composerSessionWith(nil, nil), 0, &ret)
	h.mustReach("Type a hashlock phrase")
	h.tapRow(1, 3)
	h.mustReach("32-byte value")
	h.tapNav(Button3)
	h.pickKind(0) // sha256: 64 hex
	h.mustReach("0 of 64 hex")
	for _, r := range strings.Repeat("a", 50) {
		h.ctx.Router.Events(nil, RuneEvent{Rune: r}.Event())
		h.next("typing")
	}
	h.mustReach("50 of 64 hex")
	h.tapNav(Button1)
	h.mustReach("32-byte preimage")
	h.tapRow(2, len(composerHashKinds)) // ripemd160: 40 hex
	body := h.mustReach("of 40 hex")
	if !uiContains(body, "40 of 40 hex") {
		t.Errorf("a 50-character draft re-entered at ripemd160 should clamp to 40, the same "+
			"clamp live entry applies:\n%q", body)
	}
	// AND IT SAYS SO (F-570). The first version of this test asserted the count
	// and nothing else, so it PINNED THE DEFECT: `40 of 40 hex` with a lit
	// checkmark over the first 40 characters of a 64-hex digest, silently. A
	// journey walk found it by re-entering at a narrower kind and reading the
	// screen, which is what this assertion now does.
	if !uiContains(body, "extra ignored") {
		t.Errorf("the re-entry clamp dropped 10 characters and said nothing, while drawing "+
			"the two strongest 'you are done' signals the screen has:\n%q", body)
	}
}

// TestThePhraseArmNamesTheKindAndKeepsThePhrase is F-571.
//
// Three screens sat between §7.1's kind screen and the first screen that names
// the kind -- the phrase screen, the method pick, Deriving -- and the only way
// to check which kind was tapped was Back, which dropped every character typed.
// On a 100-character keyboard a six-word diceware phrase is a minute of
// tapping, so the operator was penalised for checking the ONE AXIS this cycle
// exists to disambiguate. That makes them check less, which is the failure the
// kind screen was built to prevent.
//
// MUTATION: drop `for %s` from the counter -> the naming row fails.
// MUTATION: re-declare `phrase` inside composerHashEdit's kind loop -> the
// retention row fails, the screen reopening at 0/100.
func TestThePhraseArmNamesTheKindAndKeepsThePhrase(t *testing.T) {
	st := composerStateWithPaths(t, 1)
	var ret bool
	h := runComposerHashEdit(t, st, composerSessionWith(nil, nil), 0, &ret)
	h.mustReach("Type a hashlock phrase")
	h.tapRow(0, 3) // Type a hashlock phrase
	h.mustReach("32-byte value")
	h.tapNav(Button3)
	h.pickKind(2) // ripemd160 -- NOT the default, so a wrong kind is visible
	body := h.mustReach("Hashlock phrase")
	if !uiContains(body, "ripemd160") {
		t.Errorf("the phrase screen does not say which kind the phrase is for, and the only "+
			"way to look is Back:\n%q", body)
	}

	const typed = "correct horse battery staple"
	typeOnPassphraseKeyboard(t, h, typed)
	h.mustReach("28/100")

	// Back to the kind screen -- the move this test exists for.
	h.tapNav(Button1)
	h.mustReach("32-byte preimage")
	h.tapRow(2, len(composerHashKinds)) // same kind, forward again
	body = h.mustReach("Hashlock phrase")
	if !uiContains(body, "28/100") {
		t.Errorf("checking the kind cost the whole phrase: the screen reopened without the "+
			"28 characters already typed:\n%q", body)
	}
}

// TestTwentyByteWarningIsSilentWhenThePayloadCarriesThePreimage is F-572.
//
// The warning asserts "nothing on this device has seen a preimage for it". Its
// condition was `hashlockHeld` alone -- the COMPOSER'S bookkeeping -- so a
// payload carrying both a hash160 record and the preimage plate for it drew the
// warning while composerPayloadPreimages had already decoded that very preimage
// to build the screen behind the modal. The device was holding the preimage
// while saying it had never seen one.
//
// A warning that is false in a payload the host built correctly teaches
// operators to hold through warnings, which is the hazard the copy's own
// comment names as the reason not to overstate.
//
// MUTATION: delete the composerPayloadPreimages loop in
// composerWarnTwentyByteUnseen -> the first row fails.
// MUTATION: compare the band's stored lock instead of re-deriving at h.Kind()
// -> also fails, because a preimage record's digest is built at sha256 and
// would never match a hash160 lock. That was the first version of this fix and
// it was dead code that looked like a fix.
func TestTwentyByteWarningIsSilentWhenThePayloadCarriesThePreimage(t *testing.T) {
	var x [32]byte
	for i := range x {
		x[i] = byte(0x11 + i)
	}
	h160 := hashlockLockOf(md.KindHash160, &x)

	for _, tc := range []struct {
		name    string
		records []string
		want    bool // does §8 fire?
	}{
		{"the payload carries the preimage", []string{composerTestPreimageRecord(t, x)}, false},
		{"no payload at all", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newPlatform()
				p.display = sh2DisplaySize
				ctx := NewContext(p)
				ctx.sysw = composerSessionWith(nil, tc.records)
				st := composerStateWithPaths(t, 1)
				var got, returned bool
				frame, quit := runUI(ctx, func() {
					got = composerWarnTwentyByteUnseen(ctx, &descriptorTheme, st, h160)
					returned = true
				})
				defer quit()
				drew := ""
				for i := 0; i < 24 && !returned; i++ {
					c, more := frame()
					if !more {
						break
					}
					drew = c
				}
				if fired := uiContains(drew, "20-BYTE HASH"); fired != tc.want {
					if tc.want {
						t.Errorf("§8 did not fire for a hash160 digest nothing here has seen:\n%q", drew)
					} else {
						t.Errorf("§8 says nothing here has seen a preimage for this digest, and "+
							"the payload it is reading CONTAINS that preimage:\n%q", drew)
					}
				}
				if !tc.want && (!returned || !got) {
					t.Errorf("the silent path did not pass through: returned=%v got=%v", returned, got)
				}
			})
		})
	}
}
