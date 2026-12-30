package gui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"

	"seedhammer.com/md"
)

// A judge of decaying-multisig's rule beside the real screens. It knows the keys
// pressed, the frames drawn and the policy the device then writes, and nothing
// of composer_presets.go. The order of the paths is judged on a chain whose
// blocks come every 400 to 900 seconds.

type judgedPath struct {
	blocks int64 // the wait; 0 without a lock, -1 while the template's is not set
	k, n   int
}

type pathJudge struct {
	*composerWalk
	st      *composerState
	rnd     *rand.Rand
	paths   []judgedPath
	named   int // the index of the path that the template left open, or -1
	spacing int64
	seen    map[string]int
	chunks  []string // the policy of the wallet that went on
}

func (j *pathJudge) fail(format string, args ...any) {
	j.t.Helper()
	j.t.Fatalf("%s\n%d s a block, last path %d of %+v", fmt.Sprintf(format, args...), j.spacing, j.last()+1, j.paths)
}

func (j *pathJudge) last() int {
	if j.named >= 0 {
		return j.named
	}
	return len(j.paths) - 1
}

// opens is how many seconds after the coin's block the first block comes that
// takes a spend on l (BIP 65, 68, 112 and 113), for a coin that arrives in block
// 981000 at time 1798156800. The clock of a block is that of the block six back.
func (j *pathJudge) opens(l md.Lock) int64 {
	v, blocks := int64(l.Value), int64(1)
	up := func(seconds int64) int64 { return (max(seconds, 0) + j.spacing - 1) / j.spacing }
	switch l.Kind {
	case md.LockOlderBlocks:
		blocks = v
	case md.LockOlderUnits:
		blocks = up(v * 512)
	case md.LockAfterHeight:
		blocks = v + 1 - 981000
	case md.LockAfterTime:
		blocks = up(v+1-1798156800) + 6
	}
	return max(blocks, 1) * j.spacing
}

// lead is how many blocks the last path opens after the last of the others; true
// when it is the only one.
func (j *pathJudge) lead() (int64, bool) {
	most := int64(-1)
	for i, p := range j.paths {
		if i != j.last() {
			most = max(most, p.blocks, 0)
		}
	}
	return max(j.paths[j.last()].blocks, 0) - most, most < 0
}

func (j *pathJudge) list() {
	j.t.Helper()
	j.at("slots:")
}

func (j *pathJudge) add() {
	j.t.Helper()
	j.take(len(j.paths))
	j.at("What can spend on this path?")
	j.take(0)
	j.at("how many keys?")
	j.take(0)
	j.at("how many must sign?")
	j.take(0)
	j.paths = append(j.paths, judgedPath{k: 1, n: 1})
	j.list()
}

func (j *pathJudge) remove(i int) {
	j.t.Helper()
	j.take(i)
	j.at("Remove path")
	j.take(3)
	j.paths = slices.Delete(j.paths, i, i+1)
	switch {
	case i == j.named:
		j.named = -1
	case i < j.named:
		j.named--
	}
	j.list()
}

func (j *pathJudge) up(i int) {
	j.t.Helper()
	j.take(i)
	j.at("Move up")
	j.take(4)
	j.paths[i-1], j.paths[i] = j.paths[i], j.paths[i-1]
	switch j.named {
	case i:
		j.named--
	case i - 1:
		j.named++
	}
	j.list()
}

func (j *pathJudge) keys(i, k, n int) {
	j.t.Helper()
	p := &j.paths[i]
	j.take(i)
	j.at("Remove path")
	j.take(0)
	j.at("how many keys?")
	j.take(n - p.n)
	j.at("how many must sign?")
	j.take(k - map[bool]int{true: p.k, false: 1}[p.k <= n])
	j.at("Remove path")
	j.back()
	p.k, p.n = k, n
	j.list()
}

// give gives path i a wait, or no lock for 0, and reads what else is offered.
func (j *pathJudge) give(i int, blocks int64) {
	j.t.Helper()
	was := j.paths[i].blocks
	j.take(i)
	j.at("Remove path")
	j.take(1)
	if got := j.at("What kind of time lock?"); uiContains(got, "height") {
		j.fail("Path %d is offered a date or a height.\nFrame: %q", i+1, got)
	}
	// The menu opens on the wait, also on one that is still to be typed.
	j.take(map[bool]int{true: 1}[blocks > 0] - map[bool]int{true: 1}[was != 0])
	if blocks == 0 && was > 0 {
		j.at("Keep the lock Remove the lock")
		j.take(1)
	}
	if blocks > 0 {
		if got := j.at("Measured how?"); uiContains(got, "Days") {
			j.fail("Path %d is offered days.\nFrame: %q", i+1, got)
		}
		j.take(0)
		j.at("How many blocks?")
		s := strconv.FormatInt(blocks, 10)
		runes(&j.ctx.Router, s)
		j.at(s)
		j.take(0)
		j.at(composerLockTitle(i))
		if j.rnd.IntN(16) == 0 { // Back takes the wait away again
			j.back()
			blocks = was
		} else {
			j.take(0)
		}
	}
	j.at("Remove path")
	j.back()
	j.paths[i].blocks = blocks
	j.list()
}

// near gives path i a wait that puts the last path within a few blocks of the
// border, on it, or beside another path's.
func (j *pathJudge) near(i int) {
	most := int64(0)
	for k, p := range j.paths {
		if k != j.last() {
			most = max(most, p.blocks)
		}
	}
	off := []int64{0, 1, 144, 144, 144}[j.rnd.IntN(5)] + j.rnd.Int64N(5) - 2
	blocks := most + off
	if i != j.last() {
		blocks = j.paths[j.last()].blocks - off
	}
	j.give(i, min(max(blocks, 0), 65535))
}

func (j *pathJudge) change() {
	i := j.rnd.IntN(len(j.paths))
	switch n := j.rnd.IntN(12); {
	case n == 0 && len(j.paths) < 6:
		j.add()
	case n == 1 && len(j.paths) > 1:
		j.remove(i)
	case n == 2 && i > 0:
		j.up(i)
	case n == 3:
		of := 1 + j.rnd.IntN(3)
		j.keys(i, 1+j.rnd.IntN(of), of)
	case n < 6:
		j.give(i, j.rnd.Int64N(65536)*j.rnd.Int64N(2))
	case n < 8:
		j.near(i)
	default:
		j.near(j.last())
	}
}

// done presses Done, holds what it says to the calculation and reports whether
// the wallet goes on. keep is the person's answer to the question.
func (j *pathJudge) done(keep bool) bool {
	j.t.Helper()
	lead, alone := j.lead()
	unset := slices.IndexFunc(j.paths, func(p judgedPath) bool { return p.blocks < 0 })
	if lead > 140 && lead < 148 {
		j.seen["at the border"]++
	}
	j.take(len(j.paths) + 2)
	asked := false
	for {
		got, ok := j.frame()
		switch {
		case !ok:
			if unset >= 0 || !alone && lead < 144 && !asked {
				j.fail("the wallet goes on, and nothing was said")
			}
			j.wallet(asked || alone)
			return true
		case uiContains(got, "In this wallet every lock counts blocks"):
			if unset < 0 || !uiContains(got, onlyBlocksText(unset+1, md.LockAfterHeight)) {
				j.fail("every lock is a wait in blocks.\nFrame: %q", got)
			}
			j.seen["refused: no wait typed"]++
			j.take(0)
			j.list()
			return false
		case uiContains(got, "Keep it?"):
			if unset >= 0 || alone || lead >= 144 {
				j.fail("asked, and the last path opens %d blocks after the others.\nFrame: %q", lead, got)
			}
			j.seen["asked"]++
			if asked = keep; !keep {
				j.take(0)
				j.list()
				return false
			}
			j.take(1)
		case uiContains(got, "Sorted keys, or your order?"):
			j.take(0)
		}
	}
}

// wallet judges the policy that the device writes: it holds the waits that were
// typed and no other lock, and its last path opens after every other one, unless
// the person kept it as it is.
func (j *pathJudge) wallet(kept bool) {
	j.t.Helper()
	composerSizeAssignments(j.st)
	chunks, err := composerTemplateChunksFor(j.st)
	if err != nil {
		j.fail("the wallet that went on is not composed: %v", err)
	}
	shape, err := md.PolicyShapeChunks(chunks)
	if err != nil || !shape.Complete {
		j.fail("the policy cannot be read back: %v", err)
	}
	var typed []int64
	for _, p := range j.paths {
		if p.blocks > 0 {
			typed = append(typed, p.blocks)
		}
	}
	var last, others int64
	taken := false
	for _, b := range shape.Branches {
		for _, l := range b.Locks {
			i := slices.Index(typed, int64(l.Value))
			if i < 0 {
				j.fail("nobody typed %+v", l)
			}
			typed = slices.Delete(typed, i, i+1)
			if !taken && int64(l.Value) == j.paths[j.last()].blocks {
				last, taken = j.opens(l), true
			} else {
				others = max(others, j.opens(l))
			}
		}
	}
	if len(typed) > 0 {
		j.fail("%v are not in the policy", typed)
	}
	if last <= others && !kept {
		j.fail("the last path opens %d s after the others", last-others)
	}
	j.chunks = chunks
	j.seen[map[bool]string{true: "wallet, kept or one path", false: "wallet, nothing asked"}[kept]]++
}

// judgeLastPaths builds n random wallets from the template on the real screens,
// hands each that goes on to wallet, and counts what the device said.
func judgeLastPaths(t *testing.T, rnd *rand.Rand, n int, wallet func(*pathJudge)) map[string]int {
	seen := map[string]int{}
	for range n {
		var records []string
		switch rnd.IntN(3) {
		case 0:
			records = []string{composerRecord("now:", "1798156800")}
		case 1:
			records = []string{composerRecord("now:", fmt.Sprintf("1798156800,%d", 1+rnd.Int64N(499999999)))}
		}
		p := newEngravedAwarePlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		if records != nil {
			ctx.sysw = composerSessionWith(records, nil)
		}
		j := &pathJudge{rnd: rnd, seen: seen, named: 2, spacing: 400 + rnd.Int64N(501),
			st:    &composerState{reg: &seedRegistry{}, bound: composerBoundFrom(ctx.sysw)},
			paths: []judgedPath{{13140, 2, 2}, {26280, 1, 1}, {-1, 1, 1}}}
		goesOn := false
		frame, quit := runUI(ctx, func() {
			composerStartStep(ctx, &descriptorTheme, j.st, false)
			goesOn = composerShapeFlow(ctx, &descriptorTheme, j.st)
		})
		j.composerWalk = &composerWalk{t: t, ctx: ctx, frame: frame, done: new(bool)}
		j.start(rnd.IntN(2), templateRowDecaying)
		j.list()
		ended := false
		for try := 0; try < 5 && !ended; try++ {
			for range rnd.IntN(4) {
				j.change()
			}
			ended = j.done(rnd.IntN(2) == 0)
		}
		if ended != goesOn {
			j.fail("the screens ended: %v, the wallet goes on: %v", ended, goesOn)
		}
		if ended {
			wallet(j)
		} else {
			seen["given up"]++
		}
		quit()
	}
	return seen
}

// TestComposerLastPathJudged: 500 random wallets from the template. None goes on
// whose last path opens first or together with another, unless the person was
// asked and kept it, and no wallet that is right is refused or asked about.
func TestComposerLastPathJudged(t *testing.T) {
	seen := judgeLastPaths(t, rand.New(rand.NewPCG(20261225, 5)), 500, func(*pathJudge) {})
	t.Logf("%v", seen)
	for k, least := range map[string]int{"at the border": 100, "wallet, nothing asked": 100,
		"wallet, kept or one path": 50, "asked": 50, "refused: no wait typed": 50} {
		if seen[k] < least {
			t.Errorf("%q came up %d times; the walks no longer test it", k, seen[k])
		}
	}
}
