package gui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"sort"
	"strconv"
	"testing"
	"time"

	"seedhammer.com/md"
)

// A second calculation of decaying-multisig's rule, beside the real screens. It
// shares nothing with composer_presets.go: a chain grows by a block every ten
// minutes from the block that a coin arrives in, and each lock is tried at each
// block until it opens. The chain's height and time are always there; whether the
// payload says them is another matter, and only the device has to live with that.

// setLock is a lock as this calculation keeps it. kind is "none", "blocks",
// "units", "date" or "height"; a height of 0 is still to be typed.
type setLock struct {
	kind  string
	value int64
}

type setPath struct {
	last bool // the path that the template left open
	lock setLock
	k, n int
}

// lockSet is one wallet under construction on the screens, and the moment it is
// built at.
type lockSet struct {
	*composerWalk
	st               *composerState
	rnd              *rand.Rand
	paths            []setPath
	time, height     int64 // of the block that the coin arrives in
	hasTime, hasHigh bool  // what of it the payload says
	near             bool  // at Done, once
	yes              map[string]bool
	seen             map[string]int
}

func (s *lockSet) opens(l setLock) int64 {
	return int64(sort.Search(1<<30, func(k int) bool {
		n := int64(k)
		switch l.kind {
		case "blocks":
			return n >= l.value
		case "units":
			return n*600 >= l.value*512
		case "date":
			return s.time+n*600 >= l.value
		case "height":
			return s.height+n >= l.value
		}
		return true
	}))
}

// last is the path that must open after the others: the template's own, or the
// end of the list once that one is gone.
func (s *lockSet) last() int {
	if i := slices.IndexFunc(s.paths, func(p setPath) bool { return p.last }); i >= 0 {
		return i
	}
	return len(s.paths) - 1
}

// others is the block, counted from the coin's, at which the last of the other
// paths opens; false with no other path.
func (s *lockSet) others() (int64, bool) {
	most := int64(-1)
	for i, p := range s.paths {
		if i != s.last() {
			most = max(most, s.opens(p.lock))
		}
	}
	return most, most >= 0
}

// counted is whether the payload says what l is counted from.
func (s *lockSet) counted(l setLock) bool {
	return (l.kind != "date" || s.hasTime) && (l.kind != "height" || s.hasHigh)
}

func (s *lockSet) fail(format string, args ...any) {
	s.t.Helper()
	s.t.Fatalf("%s\nblock %d (payload %v) at %d (payload %v), last path %d of %+v", fmt.Sprintf(format, args...),
		s.height, s.hasHigh, s.time, s.hasTime, s.last()+1, s.paths)
}

// any pumps until one of wants is drawn and returns its place, or -1 once the
// flow has ended.
func (s *lockSet) any(wants ...string) (string, int) {
	s.t.Helper()
	got := ""
	for range 24 {
		var ok bool
		if got, ok = s.frame(); !ok {
			return got, -1
		}
		for i, want := range wants {
			if uiContains(got, want) {
				return got, i
			}
		}
	}
	s.fail("none of %q is drawn.\nFrame: %q", wants, got)
	return "", 0
}

// list waits for the path list and holds it to what was done on the screens.
func (s *lockSet) list() {
	s.t.Helper()
	s.at("slots:") // the rows below can be on the next page
	if len(s.st.list.Paths) != len(s.paths) {
		s.fail("the device has %d paths", len(s.st.list.Paths))
	}
	kinds := map[md.LockKind]string{md.LockOlderBlocks: "blocks", md.LockOlderUnits: "units", md.LockAfterTime: "date", md.LockAfterHeight: "height"}
	for i, p := range s.st.list.Paths {
		has := setLock{kind: "none"}
		if p.Lock != nil {
			has = setLock{kinds[p.Lock.Kind], int64(p.Lock.Value)}
		}
		if has != s.paths[i].lock || int(p.Keys.K) != s.paths[i].k || int(p.Keys.N) != s.paths[i].n {
			s.fail("the device's path %d is %q", i+1, composerPathLine(p, i))
		}
	}
}

func (s *lockSet) yesTo(i int) string {
	return fmt.Sprint(s.paths[i].lock.value, s.paths[i].k, s.paths[i].n)
}

// tooEarly holds a refusal that names the first right block to the calculation.
func (s *lockSet) tooEarly(got string, height int64) {
	s.t.Helper()
	others, any := s.others()
	if first := s.height + others + 144; !any || !s.hasHigh || height >= first || !uiContains(got, fmt.Sprintf("block %d or later", first)) {
		s.fail("height %d is refused, and block %d is right.\nFrame: %q", height, first, got)
	}
}

func (s *lockSet) noneLate(got string) {
	s.t.Helper()
	if others, any := s.others(); !any || !s.hasHigh || s.height+others+144 <= 499999999 {
		s.fail("a block is late enough: %d.\nFrame: %q", s.height+others+144, got)
	}
}

// give gives path i the lock l on the screens, as far as the device takes it.
func (s *lockSet) give(i int, l setLock) {
	s.t.Helper()
	atHeight := s.paths[i].lock.kind == "height"
	at := map[bool]int{true: 2}[atHeight]
	s.take(i)
	s.at("Remove path")
	s.take(1)
	s.at("What kind of time lock?")
	leave := func(took bool) {
		s.at("Remove path")
		s.back()
		if took {
			s.paths[i].lock = l
			if l.kind == "height" && i == s.last() {
				s.yes[s.yesTo(i)] = true
			}
		}
	}
	typed := strconv.FormatInt(l.value, 10)
	switch l.kind {
	case "none":
		s.take(0 - at)
		leave(true)
		return
	case "blocks", "units":
		s.take(1 - at)
		s.at("Measured how?")
		if l.kind == "blocks" {
			s.take(0)
			s.at("How many blocks?")
		} else {
			days := l.value * 512 / 86400
			typed = strconv.FormatInt(days, 10)
			s.take(1)
			s.at("How many days?")
		}
		runes(&s.ctx.Router, typed)
		s.at(typed)
	case "date", "height":
		s.take(2 - at)
		s.at("Named how?")
		row, what, pad := 0, "date", "eight digits, YYYYMMDD" // what the empty pad says
		if l.kind == "height" {
			row, what, pad = 1, "block height", "1 to 499999999"
		} else {
			typed = time.Unix(l.value, 0).UTC().Format("20060102")
		}
		if atHeight {
			row--
		}
		s.take(row)
		got, n := s.any("choose a wait", pad, "No block height is late enough")
		if n == 0 {
			if s.counted(l) || !uiContains(got, notCounted(i+1, i == s.last(), what)) {
				s.fail("path %d is refused %+v.\nFrame: %q", i+1, l, got)
			}
			s.seen["not taken: not counted"]++
			s.take(0)
			leave(false)
			return
		}
		if !s.counted(l) {
			s.fail("path %d is offered %+v", i+1, l)
		}
		runes(&s.ctx.Router, typed)
		got = s.at(typed)
		refused := true
		switch {
		case uiContains(got, "before this payload was packed"):
			if l.value >= map[string]int64{"date": s.time, "height": s.height}[l.kind] {
				s.fail("%+v is not before the payload.\nFrame: %q", l, got)
			}
			s.seen["not taken: before the payload"]++
		case uiContains(got, "or later"):
			if i != s.last() {
				s.fail("path %d is held to the last path's rule.\nFrame: %q", i+1, got)
			}
			s.tooEarly(got, l.value)
			s.seen["not taken: too early"]++
		case uiContains(got, "late enough"):
			if i != s.last() {
				s.fail("path %d is held to the last path's rule.\nFrame: %q", i+1, got)
			}
			s.noneLate(got)
			s.seen["not taken: none late enough"]++
		default:
			refused = false
		}
		if refused {
			s.back()
			leave(false)
			return
		}
	}
	s.take(0)
	s.at(composerLockTitle(i))
	s.take(0)
	leave(true)
}

// lockAt is a lock of that kind that opens k blocks from now, a day or two later
// where it is typed in days.
func (s *lockSet) lockAt(kind string, k int64) setLock {
	k = max(k, 1)
	switch kind {
	case "blocks":
		return setLock{kind, min(k, 65535)}
	case "units":
		return setLock{kind, (min(k/144+1, 388)*86400 + 511) / 512}
	case "date": // at midnight
		return setLock{kind, min((s.time+k*600)/86400+1, 24855) * 86400}
	case "height":
		return setLock{kind, min(s.height+k, 499999999)}
	}
	return setLock{kind: "none"}
}

// border puts the last path 144 blocks after the last of the others, give or
// take three, with any two kinds of lock that the payload can count.
func (s *lockSet) border() {
	others, any := s.others()
	if !any {
		return
	}
	kinds := []string{"blocks", "units"}
	if s.hasTime {
		kinds = append(kinds, "date")
	}
	if s.hasHigh {
		kinds = append(kinds, "height", "height")
	}
	i, kind := s.last(), kinds[s.rnd.IntN(len(kinds))]
	if kind == "blocks" || kind == "height" {
		s.give(i, s.lockAt(kind, others+141+s.rnd.Int64N(7)))
		return
	}
	// A day is too coarse, so the other path moves to the place.
	s.give(i, s.lockAt(kind, others+144))
	s.list()
	for j, p := range s.paths {
		if j != i && s.opens(p.lock) == others {
			kind := "blocks"
			if s.hasHigh && s.rnd.IntN(2) == 0 {
				kind = "height"
			}
			s.give(j, s.lockAt(kind, s.opens(s.paths[i].lock)-147+s.rnd.Int64N(7)))
			return
		}
	}
}

func (s *lockSet) add() {
	s.t.Helper()
	s.take(len(s.paths))
	s.at("What can spend on this path?")
	s.take(0)
	s.at("how many keys?")
	s.take(0)
	s.at("how many must sign?")
	s.take(0)
	s.paths = append(s.paths, setPath{lock: setLock{kind: "none"}, k: 1, n: 1})
}

func (s *lockSet) remove(i int) {
	s.t.Helper()
	s.take(i)
	s.at("Remove path")
	s.take(3)
	s.paths = slices.Delete(s.paths, i, i+1)
}

func (s *lockSet) up(i int) {
	s.t.Helper()
	s.take(i)
	s.at("Move up")
	s.take(4)
	s.paths[i-1], s.paths[i] = s.paths[i], s.paths[i-1]
}

func (s *lockSet) keys(i, k, n int) {
	s.t.Helper()
	p := &s.paths[i]
	s.take(i)
	s.at("Remove path")
	s.take(0)
	s.at("how many keys?")
	s.take(n - p.n)
	s.at("how many must sign?")
	s.take(k - map[bool]int{true: p.k, false: 1}[p.k <= n])
	s.at("Remove path")
	s.back()
	p.k, p.n = k, n
}

// change makes one random change.
func (s *lockSet) change() {
	i := s.rnd.IntN(len(s.paths))
	switch n := s.rnd.IntN(10); {
	case n == 0 && len(s.paths) < 6:
		s.add()
	case n == 1 && len(s.paths) > 1:
		s.remove(i)
	case n == 2 && i > 0:
		s.up(i)
	case n == 3:
		of := 1 + s.rnd.IntN(3)
		s.keys(i, 1+s.rnd.IntN(of), of)
	default:
		if s.rnd.IntN(2) == 0 {
			i = s.last()
		}
		kind := []string{"none", "blocks", "units", "date", "height", "height"}[s.rnd.IntN(6)]
		s.give(i, s.lockAt(kind, s.rnd.Int64N(65535)))
	}
	s.list()
}

// done presses Done, holds the answer to the calculation and says whether the
// wallet goes on. keep is the person's answer to the question.
func (s *lockSet) done(keep bool) bool {
	s.t.Helper()
	last := s.last()
	lock := s.paths[last].lock
	others, any := s.others()
	gap := s.opens(lock) - others
	if any && gap > 140 && gap < 148 && s.counted(lock) && !s.near {
		s.near = true
		s.seen["at the border"]++
	}
	s.take(len(s.paths) + 2)
	asked := false
	for {
		got, n := s.any("choose a wait", "needs a block height", "or later. Open Path", "late enough", "Keep it?", "for every coin, old or new", "Sorted keys, or your order?")
		switch n {
		case -1:
			for i, p := range s.paths {
				if !s.counted(p.lock) || p.lock == (setLock{kind: "height"}) {
					s.fail("path %d goes on with %+v", i+1, p.lock)
				}
			}
			if any && gap < 144 && !asked {
				s.fail("the last path opens %d blocks after another, and nothing was asked", gap)
			}
			if lock.kind == "height" && !s.yes[s.yesTo(last)] {
				s.fail("nobody said yes to block %d", lock.value)
			}
			s.seen[map[bool]string{true: "wallet, answered yes", false: "wallet, nothing asked"}[asked]]++
			return true
		case 0:
			i := slices.IndexFunc(s.paths, func(p setPath) bool { return !s.counted(p.lock) })
			if i < 0 {
				s.fail("every lock can be counted.\nFrame: %q", got)
			}
			if !uiContains(got, notCounted(i+1, i == last, map[string]string{"date": "date", "height": "block height"}[s.paths[i].lock.kind])) {
				s.fail("path %d is not what is refused.\nFrame: %q", i+1, got)
			}
			s.seen["refused: not counted"]++
		case 1:
			if lock != (setLock{kind: "height"}) || !s.hasHigh {
				s.fail("no height is missing.\nFrame: %q", got)
			}
			s.seen["refused: no height typed"]++
		case 2:
			s.tooEarly(got, lock.value)
			s.seen["refused: too early"]++
		case 3:
			s.noneLate(got)
			s.seen["refused: none late enough"]++
		case 4:
			// Where both locks are in seconds the device compares those, so it can
			// ask about the 144th block itself.
			if lock.kind == "height" || !any || gap > 144 {
				s.fail("asked, and the last path opens %d blocks after the others.\nFrame: %q", gap, got)
			}
			asked = keep
			s.seen["asked"]++
			if keep {
				s.take(1)
				continue
			}
		case 5:
			if lock.kind != "height" || s.yes[s.yesTo(last)] {
				s.fail("the yes was given before.\nFrame: %q", got)
			}
			s.yes[s.yesTo(last)] = true
			s.seen["height read back at Done"]++
			s.take(0)
			continue
		case 6:
			s.take(0)
			continue
		}
		s.take(0) // the refusal, read, or "Go back"
		s.list()
		return false
	}
}

// runLockSets builds n random wallets from the template on the real screens and
// counts what the device said.
func runLockSets(t *testing.T, rnd *rand.Rand, n int) map[string]int {
	seen := map[string]int{}
	for set := range n {
		s := &lockSet{rnd: rnd, seen: seen, yes: map[string]bool{},
			time: 1798156800 + rnd.Int64N(3)*rnd.Int64N(30000000), height: 900000 + rnd.Int64N(200000)}
		if rnd.IntN(4) == 0 {
			s.height = 499999999 - rnd.Int64N(70000)
		}
		var records []string
		switch rnd.IntN(4) {
		case 0:
		case 1:
			s.hasTime = true
			records = []string{composerRecord("now:", fmt.Sprint(s.time))}
		default:
			s.hasTime, s.hasHigh = true, true
			records = []string{composerRecord("now:", fmt.Sprintf("%d,%d", s.time, s.height))}
		}
		seen[fmt.Sprintf("payload height %v time %v", s.hasHigh, s.hasTime)]++
		p := newEngravedAwarePlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		if records != nil {
			ctx.sysw = composerSessionWith(records, nil)
		}
		s.st = &composerState{reg: &seedRegistry{}, bound: composerBoundFrom(ctx.sysw)}
		wallet := false
		frame, quit := runUI(ctx, func() {
			composerStartStep(ctx, &descriptorTheme, s.st, false)
			wallet = composerShapeFlow(ctx, &descriptorTheme, s.st)
		})
		s.composerWalk = &composerWalk{t: t, ctx: ctx, frame: frame, done: new(bool)}
		s.start(rnd.IntN(2), templateRowDecaying)
		s.paths = []setPath{
			{lock: setLock{"blocks", 13140}, k: 2, n: 2},
			{lock: setLock{"blocks", 26280}, k: 1, n: 1},
			{lock: setLock{"height", 0}, k: 1, n: 1, last: true},
		}
		s.list()

		near := set%10 < 7 // some of them have one path only
		for size := 1 + rnd.IntN(6); size != len(s.paths); s.list() {
			if size < len(s.paths) {
				s.remove(rnd.IntN(len(s.paths)))
			} else {
				s.add()
			}
		}
		for range rnd.IntN(5) {
			s.change()
		}
		ended := false
		for try := 0; try < 4 && !ended; try++ {
			s.change()
			if near {
				s.border()
				s.list()
			}
			if j := rnd.IntN(len(s.paths)); j != s.last() && rnd.IntN(3) == 0 {
				// another path's wait, changed after the last path was typed
				s.give(j, s.lockAt("blocks", s.opens(s.paths[s.last()].lock)-147+rnd.Int64N(7)))
				s.list()
			}
			if rnd.IntN(4) == 0 { // the yes to a height was for other keys
				s.keys(s.last(), 1, 1+rnd.IntN(2))
				s.list()
			}
			ended = s.done(rnd.IntN(2) == 0)
		}
		seen[fmt.Sprintf("%d paths", len(s.paths))]++
		if ended != wallet {
			s.fail("the screens ended: %v, the wallet goes on: %v", ended, wallet)
		}
		if !ended {
			seen["given up"]++
		}
		quit()
	}
	return seen
}

// TestComposerLastPathAgainstASecondCalculation: 500 random wallets from the
// template. None goes on whose last path opens less than 144 blocks after
// another one, unless the person was asked and kept it, and no lock is refused
// that can be counted and is right.
func TestComposerLastPathAgainstASecondCalculation(t *testing.T) {
	seen := runLockSets(t, rand.New(rand.NewPCG(20261225, 4)), 500)
	t.Logf("%v", seen)
	if seen["at the border"] < 250 {
		t.Errorf("only %d of 500 sets are at the border", seen["at the border"])
	}
	for _, k := range []string{"wallet, nothing asked", "wallet, answered yes", "asked",
		"refused: not counted", "refused: too early", "refused: none late enough", "refused: no height typed",
		"height read back at Done", "not taken: not counted", "not taken: too early", "not taken: none late enough"} {
		if seen[k] < 5 {
			t.Errorf("%q came up %d times; the sets no longer test it", k, seen[k])
		}
	}
}
