package gui

import "testing"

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
// the payload. Without one it cannot be, and that is said and asked.
func TestComposerDecayingLastPathDateIsAsked(t *testing.T) {
	t.Run("payload", func(t *testing.T) {
		// 2026-12-25 00:00 UTC + 26424 blocks is 2027-06-26 12:00.
		w := newTemplateWalk(t, composerRecord("now:", "1798156800,981000"))
		w.start(1, templateRowDecaying)
		w.lastDate(true, "20270626")
		w.asked(5, "Path 3 "+lastPathAsk, "from 2027-06-26 on")
		w.take(0)
		w.at("Add a spend path")
		w.lastDate(false, "20270627")
		w.goesOn(5)
	})
	t.Run("no payload", func(t *testing.T) {
		w := newTemplateWalk(t)
		w.start(1, templateRowDecaying)
		w.lastDate(true, "20300101")
		w.asked(5, "cannot check that Path 3 opens after the other paths", "from 2030-01-01 on")
		w.take(1)
		w.at("Wallet tie")
	})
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

// TestComposerDecayingHeightIsConfirmedAgain: without a payload height nothing
// but the person holds the height to the other paths, so a wait that changes
// after the yes makes Done ask for it again, until it is given.
func TestComposerDecayingHeightIsConfirmedAgain(t *testing.T) {
	w := newTemplateWalk(t)
	w.start(1, templateRowDecaying)
	w.typeHeight(2, "1200000")
	w.take(0)
	w.at("ONE key alone")
	w.take(0)
	w.leaveLock()
	w.goesOn(5)
	w.back()
	w.at("Add a spend path")

	w.lockKind(1, 1) // Path 2: After a wait
	w.at("Measured how?")
	w.take(0)
	w.at("How many blocks?")
	runes(&w.ctx.Router, "26281")
	w.at("26281")
	w.take(0)
	w.at("26281 blocks")
	w.take(0)
	w.leaveLock()

	for range 2 { // Back is no yes: the second Done asks too
		w.take(5)
		w.at("Block 1200000")
		w.at("ONE key alone")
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
	for _, records := range [][]string{nil, {composerRecord("now:", "1798156800,981000")}} {
		w := newTemplateWalk(t, records...)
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
}

// TestComposerLastHeightLiesAfterAnotherPathsHeight: two heights are compared
// like any other two locks, with a payload height and without one, on the pad
// and at Done.
func TestComposerLastHeightLiesAfterAnotherPathsHeight(t *testing.T) {
	for _, records := range [][]string{nil, {composerRecord("now:", "1798156800,981000")}} {
		w := newTemplateWalk(t, records...)
		w.start(1, templateRowDecaying)
		w.typeHeightOf(0, "1100000")
		w.take(0)
		w.at("Path 1 lock")
		w.take(0)
		w.leaveLock()
		if got := w.typeHeight(2, "1100143"); !uiContains(got, "Type block 1100144 or later") {
			t.Fatalf("Path 3 may open on the day of Path 1.\nFrame: %q", got)
		}
		w.back()
		w.leaveLock()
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
}
