package gui

import (
	"fmt"
	"testing"
)

// The last path of decaying-multisig may be given no lock, a wait or a date
// instead of the block height the template asks for. That is free, but Done does
// not let it pass unseen when the path can open before another one.

// lastPathAsk begins the question that Done asks.
const lastPathAsk = "can open before another path, or on the same day"

// lockKind opens path row's lock menu and takes the kind that is move rows from
// the highlighted one, which is the height for a path that opens at one and
// "None" for every other.
func (w *composerWalk) lockKind(row, move int) {
	w.t.Helper()
	w.take(row)
	w.at("Remove path")
	w.take(1) // Time lock
	w.at("What kind of time lock?")
	w.take(move)
}

// typeLock types s on the pad that asks for lead, reads the lock back and goes
// to the path list.
func (w *composerWalk) typeLock(lead, s string) {
	w.t.Helper()
	w.at(lead)
	runes(&w.ctx.Router, s)
	w.at(s)
	w.take(0)
	w.at("Path 3 lock")
	w.take(0)
	w.leaveLock()
}

func (w *composerWalk) leaveLock() {
	w.t.Helper()
	w.at("Remove path")
	w.back()
	w.at("Add a spend path")
}

// lastNone, lastWait and lastDate give Path 3 that lock. fromHeight is whether
// the path still opens at a height, which is where its menu then opens.
func (w *composerWalk) lastNone() {
	w.t.Helper()
	w.lockKind(2, -2)
	w.leaveLock()
}

func (w *composerWalk) lastWait(fromHeight bool, blocks string) {
	w.t.Helper()
	w.lockKind(2, map[bool]int{true: -1, false: 1}[fromHeight])
	w.at("Measured how?")
	w.take(0)
	w.typeLock("How many blocks?", blocks)
}

func (w *composerWalk) lastDate(fromHeight bool, date string) {
	w.t.Helper()
	w.lockKind(2, map[bool]int{true: 0, false: 2}[fromHeight])
	w.at("Named how?")
	w.take(map[bool]int{true: -1, false: 0}[fromHeight])
	w.typeLock("Date as YYYYMMDD", date)
}

// asked presses Done and reads the question.
func (w *composerWalk) asked(done int, want ...string) {
	w.t.Helper()
	w.take(done)
	got := w.at("Keep it?")
	// In this order: the callers answer by the row.
	for _, s := range append(want, "ONE key alone", "Go back Yes, keep it") {
		if !uiContains(got, s) {
			w.t.Errorf("the question does not say %q.\nFrame: %q", s, got)
		}
	}
}

// goesOn presses Done, which must ask nothing.
func (w *composerWalk) goesOn(done int) {
	w.t.Helper()
	w.take(done)
	if got := w.at("Wallet tie"); uiContains(got, "Keep it?") {
		w.t.Fatalf("Done asked.\nFrame: %q", got)
	}
}

// TestComposerDecayingLastPathWithoutALockIsAsked: "None" is asked about at
// Done, the highlighted answer and Back both lead back to the paths, and only
// the other answer goes on.
func TestComposerDecayingLastPathWithoutALockIsAsked(t *testing.T) {
	for script, name := range []string{"tr", "wsh"} {
		t.Run(name, func(t *testing.T) {
			w := newTemplateWalk(t)
			w.start(script, templateRowDecaying)
			w.lastNone()
			w.asked(5, "Path 3 "+lastPathAsk, "at any time")
			w.take(0) // the highlighted answer
			w.at("Add a spend path")
			w.asked(5)
			w.back()
			w.at("Add a spend path")
			w.asked(5)
			w.take(1)
			w.at("Wallet tie")
		})
	}
}

// TestComposerDecayingLastPathWaitIsAsked: 26280 + 144 blocks is the first wait
// that lies a day after Path 2, and it asks nothing. No payload is needed to
// compare two waits.
func TestComposerDecayingLastPathWaitIsAsked(t *testing.T) {
	w := newTemplateWalk(t)
	w.start(1, templateRowDecaying)
	w.lastWait(true, "26423")
	w.asked(5, "Path 3 "+lastPathAsk, "26423 blocks after a coin arrives")
	w.take(0)
	w.at("Add a spend path")
	w.lastWait(false, "26424")
	w.goesOn(5)
}

// TestComposerDecayingLastPathDateIsAsked: a date is compared from the time in
// the payload.
func TestComposerDecayingLastPathDateIsAsked(t *testing.T) {
	// 2026-12-25 00:00 UTC + 26424 blocks is 2027-06-26 12:00.
	w := newTemplateWalk(t, composerRecord("now:", "1798156800,981000"))
	w.start(1, templateRowDecaying)
	w.lastDate(true, "20270626")
	w.asked(5, "Path 3 "+lastPathAsk, "from 2027-06-26 on")
	w.take(0)
	w.at("Add a spend path")
	w.lastDate(false, "20270627")
	w.goesOn(5)
}

// TestComposerDecayingLastPathIsFollowed: the question is about the path that
// the template left open, wherever the person moves it, and about the end of the
// list once that path is removed.
func TestComposerDecayingLastPathIsFollowed(t *testing.T) {
	w := newTemplateWalk(t)
	w.start(1, templateRowDecaying)
	w.lastNone()
	w.take(2)
	w.at("Remove path")
	w.take(4) // Move up
	w.at("Path 2: 1 key")
	w.asked(5, "Path 2 "+lastPathAsk)
	w.take(0)
	w.at("Add a spend path")
	w.take(0)
	w.at("Remove path")
	w.take(3)
	w.at("Path 2: 1 key + 26280 blocks")
	w.asked(4, "Path 1 "+lastPathAsk)
	w.take(0)
	w.at("Add a spend path")
	w.take(0)
	w.at("Remove path")
	w.take(3)
	w.at("Path 1: 1 key + 26280 blocks")
	w.goesOn(3)
}

// notCounted is what the lock menu and Done say of a lock that the payload gives
// nothing to count from: path is the row, what is "block height" or "date".
func notCounted(path int, last bool, what string) string {
	s := fmt.Sprintf("whether the last path opens after Path %d. ", path)
	if last {
		s = fmt.Sprintf("whether Path %d opens after the other paths. ", path)
	}
	return "This device has no current " + what + ", so it cannot tell " + s +
		fmt.Sprintf("Open Path %d, then Time lock, and choose a wait.", path)
}

// notTaken asks for a height (or a date) on path row and reads why it is not
// taken. atHeight is whether the path opens at a height, typed or not, which is
// where its menus then open. It ends on the path list.
func (w *composerWalk) notTaken(row int, atHeight bool, what, want string) {
	w.t.Helper()
	w.lockKind(row, map[bool]int{true: 0, false: 2}[atHeight])
	w.at("Named how?")
	move := map[string]int{"date": 0, "block height": 1}[what]
	if atHeight {
		move--
	}
	w.take(move)
	if got := w.at("choose a wait"); !uiContains(got, want) {
		w.t.Fatalf("the screen does not say %q.\nFrame: %q", want, got)
	}
	w.take(0)
	w.leaveLock()
}

// doneRefuses presses Done, reads the refusal and goes back to the paths.
func (w *composerWalk) doneRefuses(done int, want string) {
	w.t.Helper()
	w.take(done)
	w.at(want)
	w.take(0)
	w.at("Add a spend path")
}

// TestComposerLockThatCannotBeCountedIsNotTaken: without a height in the payload
// no path of the template takes a block, so no block is ever compared with a
// wait that nothing here knows the end of. The last path takes a wait instead.
func TestComposerLockThatCannotBeCountedIsNotTaken(t *testing.T) {
	for _, tc := range []struct {
		name    string
		records []string
	}{
		{"no payload", nil},
		{"payload time", []string{composerRecord("now:", "1798156800")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newTemplateWalk(t, tc.records...)
			w.start(1, templateRowDecaying)
			w.notTaken(0, false, "block height", notCounted(1, false, "block height"))
			w.at("Path 1: 2-of-2 + 13140 blocks")
			w.notTaken(1, false, "block height", notCounted(2, false, "block height"))
			w.at("Path 2: 1 key + 26280 blocks")
			w.notTaken(2, true, "block height", notCounted(3, true, "block height"))
			w.at("Path 3: 1 key + block (type a height)")
			w.doneRefuses(5, notCounted(3, true, "block height"))

			w.lastWait(true, "26424")
			w.goesOn(5)
		})
	}
}

// TestComposerDateThatCannotBeCountedIsNotTaken: the same for a date, which
// needs the payload's time and no height.
func TestComposerDateThatCannotBeCountedIsNotTaken(t *testing.T) {
	w := newTemplateWalk(t)
	w.start(1, templateRowDecaying)
	w.notTaken(0, false, "date", notCounted(1, false, "date"))
	w.at("Path 1: 2-of-2 + 13140 blocks")
	w.notTaken(2, true, "date", notCounted(3, true, "date"))
	w.at("Path 3: 1 key + block (type a height)")

	w = newTemplateWalk(t, composerRecord("now:", "1798156800"))
	w.start(1, templateRowDecaying)
	w.lastDate(true, "20270627") // 2026-12-25 + 26424 blocks is 2027-06-26 12:00
	w.goesOn(5)
}

// TestComposerNoHeightIsLateEnough: where the block that would be right is past
// the last one a lock can name, the pad and Done name no block.
func TestComposerNoHeightIsLateEnough(t *testing.T) {
	w := newTemplateWalk(t, composerRecord("now:", "1798156800,499999000"))
	w.start(1, templateRowDecaying)
	const done = "No block height is late enough for Path 3 to open after the other paths. Choose shorter locks on the other paths."
	w.doneRefuses(5, done)
	got := w.typeHeight(2, "499999999")
	if !uiContains(got, "No block height is late enough. Choose shorter locks on the other paths.") {
		t.Errorf("the pad does not say so.\nFrame: %q", got)
	}
	if uiContains(got, "or later") {
		t.Errorf("the pad names a block.\nFrame: %q", got)
	}
	w.take(0) // refused: the pad stays
	w.at("Block height")
	w.back()
	w.leaveLock()

	// Shorter waits: 499999000 + 700 + 144.
	for row := range 2 {
		w.waitOf(row, "700")
	}
	if got := w.typeHeight(2, "499999843"); !uiContains(got, "Type block 499999844 or later") {
		t.Errorf("the pad does not name the block.\nFrame: %q", got)
	}
	w.back()
	w.leaveLock()
	w.typeHeight(2, "499999844")
	w.take(0)
	w.at("ONE key alone")
	w.take(0)
	w.leaveLock()
	w.goesOn(5)
	w.back()
	w.at("Add a spend path")
	w.waitOf(1, "26280") // typed before, too early now, and past every block
	w.doneRefuses(5, done)
}

// waitOf gives path row, which has a wait, another one in blocks.
func (w *composerWalk) waitOf(row int, blocks string) {
	w.t.Helper()
	w.lockKind(row, 1)
	w.at("Measured how?")
	w.take(0)
	w.at("How many blocks?")
	runes(&w.ctx.Router, blocks)
	w.at(blocks)
	w.take(0)
	w.at(blocks + " blocks")
	w.take(0)
	w.leaveLock()
}

// keysOf gives path row n keys, k of which sign, from n0 and k0.
func (w *composerWalk) keysOf(row, k0, n0, k, n int) {
	w.t.Helper()
	w.take(row)
	w.at("Remove path")
	w.take(0)
	w.at("how many keys?")
	w.take(n - n0)
	w.at("how many must sign?")
	w.take(k - min(k0, n))
	w.leaveLock()
}

// TestComposerDecayingHeightIsConfirmedAgain: the yes to a height was given to
// "2 of its 3 keys". Once the path has other keys Done reads the height back
// again, with who spends now, until the person says yes.
func TestComposerDecayingHeightIsConfirmedAgain(t *testing.T) {
	w := newTemplateWalk(t, composerRecord("now:", "1798156800,981000"))
	w.start(1, templateRowDecaying)
	w.keysOf(2, 1, 1, 2, 3)
	w.typeHeight(2, "1007424")
	w.take(0)
	w.at("2 of its 3 keys, for every coin, old or new")
	w.take(0)
	w.leaveLock()
	w.goesOn(5)
	w.back()
	w.at("Add a spend path")

	w.keysOf(2, 2, 3, 1, 1)
	for range 2 { // Back is no yes: the second Done asks too
		w.take(5)
		w.at("Block 1007424")
		w.at("ONE key alone, for every coin, old or new")
		w.back()
		w.at("Add a spend path")
	}
	w.take(5)
	w.at("ONE key alone")
	w.take(0)
	w.at("Wallet tie")
	w.back()
	w.at("Add a spend path")
	w.goesOn(5) // said once, it holds
	w.back()
	w.at("Add a spend path")

	// Another path's wait is compared, so it asks nothing.
	w.waitOf(1, "26000")
	w.goesOn(5)
}

// typeHeightOf gives path row, which opens at no height yet, the height s, up
// to the pad.
func (w *composerWalk) typeHeightOf(row int, s string) string {
	w.t.Helper()
	w.lockKind(row, 2)
	w.at("Named how?")
	w.take(1)
	w.at("Block height")
	runes(&w.ctx.Router, s)
	return w.at(s)
}

// TestComposerHeightOfAnotherPathIsNotHeld: "after the other paths" is the
// template's rule for its last path alone. Said of Path 1 it leads the person to
// a list whose last path, ONE key alone, opens first.
func TestComposerHeightOfAnotherPathIsNotHeld(t *testing.T) {
	w := newTemplateWalk(t, composerRecord("now:", "1798156800,981000"))
	w.start(1, templateRowDecaying)
	if got := w.typeHeightOf(0, "990000"); uiContains(got, "or later") {
		t.Fatalf("Path 1 is told to open after the last path.\nFrame: %q", got)
	}
	w.take(0)
	if got := w.at("Path 1 lock"); uiContains(got, "after the other paths") {
		t.Errorf("Path 1 is told to open after the other paths.\nFrame: %q", got)
	}
	w.take(0)
	w.leaveLock()
	w.typeHeight(2, "1007424")
	w.take(0)
	w.at("ONE key alone")
	w.take(0)
	w.leaveLock()
	w.goesOn(5)
}

// TestComposerLastHeightLiesAfterAnotherPathsHeight: two heights are compared
// like any other two locks, on the pad and at Done.
func TestComposerLastHeightLiesAfterAnotherPathsHeight(t *testing.T) {
	w := newTemplateWalk(t, composerRecord("now:", "1798156800,981000"))
	w.start(1, templateRowDecaying)
	w.typeHeightOf(0, "1100000")
	w.take(0)
	w.at("Path 1 lock")
	w.take(0)
	w.leaveLock()
	// 1007424 lies after Path 2 alone.
	for _, early := range []string{"1007424", "1100143"} {
		if got := w.typeHeight(2, early); !uiContains(got, "Type block 1100144 or later") {
			t.Fatalf("Path 3 may open on the day of Path 1.\nFrame: %q", got)
		}
		w.take(0) // refused: the pad stays
		w.at("Block height")
		w.back()
		w.leaveLock()
	}
	w.typeHeight(2, "1100144")
	w.take(0)
	w.at("ONE key alone")
	w.take(0)
	w.leaveLock()

	w.typeHeight(0, "1100001")
	w.take(0)
	w.at("Path 1 lock")
	w.take(0)
	w.leaveLock()
	w.take(5)
	w.at("Path 3 opens at block 1100144. It must open after the other paths: at block 1100145 or later")
}
