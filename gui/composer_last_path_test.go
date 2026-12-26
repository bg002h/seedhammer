package gui

import (
	"fmt"
	"testing"

	"seedhammer.com/md"
)

// Every lock of a wallet from decaying-multisig is a wait in blocks, so the
// order of its paths is the same for every coin and at every block speed. The
// last path may have no lock, or a wait that is too short, but Done does not let
// that pass unseen.

// lastPathAsk begins the question that Done asks.
const lastPathAsk = "can open before another path, or on the same day"

// lockKind opens path row's lock menu and takes the kind that is move rows from
// the highlighted one: "None", or the last kind for a path that opens at a
// height or whose lock is still to be typed.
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
func (w *composerWalk) typeLock(row int, lead, s string) {
	w.t.Helper()
	w.at(lead)
	runes(&w.ctx.Router, s)
	w.at(s)
	w.take(0)
	w.at(composerLockTitle(row))
	w.take(0)
	w.leaveLock()
}

func (w *composerWalk) leaveLock() {
	w.t.Helper()
	w.at("Remove path")
	w.back()
	w.at("Add a spend path")
}

// waitOf gives path row, which has a wait or no lock, a wait in blocks.
func (w *composerWalk) waitOf(row int, blocks string) {
	w.t.Helper()
	w.lockKind(row, 1)
	w.at("Measured how?")
	w.take(0)
	w.typeLock(row, "How many blocks?", blocks)
}

// lastNone and lastWait give Path 3 its first lock. The menu opens on the wait.
func (w *composerWalk) lastNone() {
	w.t.Helper()
	w.lockKind(2, -1)
	w.leaveLock()
}

func (w *composerWalk) lastWait(blocks string) {
	w.t.Helper()
	w.lockKind(2, 0)
	w.at("Measured how?")
	w.take(0)
	w.typeLock(2, "How many blocks?", blocks)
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

// goesOn presses Done, which must ask nothing, and comes back to the paths.
func (w *composerWalk) goesOn(done int) {
	w.t.Helper()
	w.take(done)
	if got := w.at("Wallet tie"); uiContains(got, "Keep it?") {
		w.t.Fatalf("Done asked.\nFrame: %q", got)
	}
	w.back()
	w.at("Add a spend path")
}

// onlyBlocks reads path row's lock menus: no lock or a wait, and a wait in
// blocks. move is where the wait is from the highlighted row.
func (w *composerWalk) onlyBlocks(row, move int) {
	w.t.Helper()
	w.take(row)
	w.at("Remove path")
	w.take(1)
	if got := w.at("What kind of time lock?"); !uiContains(got, "None After a wait") || uiContains(got, "height") {
		w.t.Errorf("Path %d is offered a date or a height.\nFrame: %q", row+1, got)
	}
	w.take(move)
	if got := w.at("Measured how?"); !uiContains(got, "Blocks") || uiContains(got, "Days") {
		w.t.Errorf("Path %d is offered days.\nFrame: %q", row+1, got)
	}
	w.back()
	w.leaveLock()
}

// The two texts of Done for a lock that is no wait in blocks.
func onlyBlocksText(path int, kind md.LockKind) string {
	const days = "Blocks can come days early or late, so beside days the order of the paths is not certain. " +
		"In this wallet every lock counts blocks. "
	const height = "A height is the same for every coin, a wait begins with each coin, so the order of the paths is not certain. " +
		"In this wallet every lock counts blocks from the coin. "
	return map[bool]string{false: days, true: height}[kind == md.LockAfterHeight] +
		fmt.Sprintf("Open Path %d, then Time lock, and choose a wait in blocks.", path)
}

// TestComposerDecayingOffersOnlyBlocks: no path of the template can be given
// days, a date or a height, whatever the payload says. A last path of 26424
// blocks beside 182 days, and one of 184 days beside 26280 blocks, cannot be
// typed: at 585 and 610 seconds a block they open first.
func TestComposerDecayingOffersOnlyBlocks(t *testing.T) {
	for _, now := range []string{"", "1798156800", "1798156800,981000"} {
		for script, name := range []string{"tr", "wsh"} {
			for row, path := range []string{"first path", "182 days beside the last path", "184 days on the last path"} {
				t.Run(fmt.Sprintf("payload %q/%s/%s", now, name, path), func(t *testing.T) {
					var records []string
					if now != "" {
						records = []string{composerRecord("now:", now)}
					}
					w := newTemplateWalk(t, records...)
					w.start(script, templateRowDecaying)
					if row < 2 {
						w.onlyBlocks(row, 1)
						return
					}
					w.onlyBlocks(row, 0)
					w.lastWait("26424")
					w.onlyBlocks(row, 1)
					w.goesOn(5)
				})
			}
		}
	}
}

// TestComposerDecayingRefusesEveryOtherLock: whatever put days, a date or a
// height on a path of such a wallet, Done says why it is refused and where to
// change it, and nothing else makes an address or a plate of it either.
func TestComposerDecayingRefusesEveryOtherLock(t *testing.T) {
	for name, l := range map[string]md.Lock{
		"days":         {Kind: md.LockOlderUnits, Value: composerDaysToUnits(184)},
		"date":         {Kind: md.LockAfterTime, Value: 1814140800},
		"height":       {Kind: md.LockAfterHeight, Value: 1100000},
		"height unset": {Kind: md.LockAfterHeight},
	} {
		for i := range 3 {
			t.Run(fmt.Sprintf("%s on Path %d", name, i+1), func(t *testing.T) {
				st := decayingState(26424)
				st.bound = composerBound{seconds: 1798156800, height: 981000, hasBound: true, hasHeight: true}
				st.list.Paths[i].Lock = &l
				composerSizeAssignments(st)
				if _, err := composerTemplateChunksFor(st); err == nil {
					t.Error("the wallet is composed")
				}
				p := newPlatform()
				p.display = sh2DisplaySize
				ctx := NewContext(p)
				frame, quit := runUI(ctx, func() { composerShapeFlow(ctx, &descriptorTheme, st) })
				defer quit()
				w := &composerWalk{t: t, ctx: ctx, frame: frame}
				w.at("Add a spend path")
				w.take(5)
				w.at(onlyBlocksText(i+1, l.Kind))
				w.take(0)
				w.at("Add a spend path")
			})
		}
	}
}

// TestComposerDecayingAfterOtherPaths: a lock set before the template is chosen
// goes with its path, and one of another template that the person keeps stays
// theirs to choose. The rule begins with the template and ends with it.
func TestComposerDecayingAfterOtherPaths(t *testing.T) {
	const decaying = templateRowDecaying // rows below "Keep my paths", which is highlighted
	for _, tc := range []struct {
		name      string
		start     int
		row, done int
	}{
		{"own paths", 0, 0, 3},
		{"another template", 2, 1, 4}, // simple-timelocked-inheritance
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newTemplateWalk(t)
			w.start(1, tc.start)
			if tc.start == 0 {
				w.take(0) // Add a spend path
				w.at("What can spend on this path?")
				w.take(0)
				w.at("how many keys?")
				w.take(0)
				w.at("how many must sign?")
				w.take(0)
				w.at("Path 1: 1 key")
			}
			w.lockKind(tc.row, 1)
			w.at("Measured how?")
			w.take(1)
			w.typeLock(tc.row, "How many days?", "184")
			w.back()
			w.at(composerPresetKeepRow)
			w.take(0)
			w.at(fmt.Sprintf("Path %d: 1 key + 184 days", tc.row+1))
			w.goesOn(tc.done)

			w.back()
			w.at(composerPresetKeepRow)
			w.take(decaying)
			w.replace()
			if got := w.at("Path 3"); uiContains(got, "184 days") {
				t.Errorf("the lock outlived its path.\nFrame: %q", got)
			}
			w.onlyBlocks(tc.row, 1)
			w.lastWait("26424")
			w.goesOn(5)

			w.back()
			w.at(composerPresetKeepRow)
			w.take(2)
			w.replace()
			w.at("Path 2: 1 key + 26280 blocks")
			w.lockKind(1, 2)
			w.at("Named how?")
			w.take(1)
			w.typeLock(1, "Block height", "1100000")
			w.goesOn(4)
		})
	}
}

// TestComposerOtherListsTakeEveryLock: in "Build my own paths" and in the other
// templates a wait in blocks, one in days, a date and a height stand side by
// side, and Done asks nothing about their order.
func TestComposerOtherListsTakeEveryLock(t *testing.T) {
	for row, name := range []string{composerPresetBlankRow, "plain-multisig", "simple-timelocked-inheritance", "kofn-recovery", "tiered-recovery"} {
		t.Run(name, func(t *testing.T) {
			w := newTemplateWalk(t)
			w.start(1, row)
			paths := []int{0, 1, 2, 2, 2}[row]
			for ; paths < 4; paths++ {
				w.take(paths)
				w.at("What can spend on this path?")
				w.take(0)
				w.at("how many keys?")
				w.take(0)
				w.at("how many must sign?")
				w.take(0)
				w.at(fmt.Sprintf("Path %d: 1 key", paths+1))
			}
			w.waitOf(0, "60000")
			w.lockKind(1, 1)
			w.at("Measured how?")
			w.take(1)
			w.typeLock(1, "How many days?", "300")
			w.lockKind(2, 2)
			w.at("Named how?")
			w.take(0)
			w.typeLock(2, "Date as YYYYMMDD", "20270627")
			w.lockKind(3, 2)
			w.at("Named how?")
			w.take(1)
			w.typeLock(3, "Block height", "1100000")
			w.goesOn(6)
		})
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

// TestComposerDecayingLastPathWaitIsAsked: a wait that is shorter than Path 2's,
// as long, or less than a day longer is asked about. 26280 + 144 blocks is the
// first that is not. A wait of another path that is made longer afterwards counts.
func TestComposerDecayingLastPathWaitIsAsked(t *testing.T) {
	w := newTemplateWalk(t)
	w.start(1, templateRowDecaying)
	w.lastWait("100")
	for _, blocks := range []string{"26279", "26280", "26281", "26423"} {
		w.waitOf(2, blocks)
		w.asked(5, "Path 3 "+lastPathAsk, blocks+" blocks after a coin arrives")
		w.take(0)
		w.at("Add a spend path")
	}
	w.waitOf(2, "26424")
	w.goesOn(5)
	w.waitOf(0, "26281")
	w.asked(5, "Path 3 "+lastPathAsk, "26424 blocks after a coin arrives")
}

// TestComposerDecayingWithAnOldPayload: the payload says block 930000 and the
// chain is at 950000. No height can be typed, so none can look later than it is
// once Path 2 waits longer: the wait of the last path is compared with it.
func TestComposerDecayingWithAnOldPayload(t *testing.T) {
	w := newTemplateWalk(t, composerRecord("now:", "1798156800,930000"))
	w.start(1, templateRowDecaying)
	w.onlyBlocks(2, 0)
	w.lastWait("27281") // 977280 - 950000, and one
	w.goesOn(5)
	w.waitOf(1, "40000")
	w.asked(5, "Path 3 "+lastPathAsk, "27281 blocks after a coin arrives")
	w.take(0)
	w.at("Add a spend path")
	w.waitOf(2, "40144")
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
