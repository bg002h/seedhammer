package gui

import (
	"bytes"
	"math/rand/v2"
	"strings"
	"testing"

	"seedhammer.com/md"
)

// A template of the composer must not carry an example value that a person can
// take over unseen and that cuts a wallet which does not do what the
// template's name says. Two did: hashlock-gated carried a hash whose preimage
// nobody has, and decaying-multisig the fixed block 1000000.

// The rows of "Start from?" under wsh and tr.
const (
	templateRowHashlock = 5
	templateRowDecaying = 6
)

// newTemplateWalk is newComposerWalk with a payload; no records, no payload.
func newTemplateWalk(t *testing.T, records ...string) *composerWalk {
	t.Helper()
	p := newEngravedAwarePlatform()
	p.engraver = newEngraver()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	if len(records) > 0 {
		ctx.sysw = composerSessionWith(records, nil)
	}
	done := new(bool)
	frame, quit := runUI(ctx, func() {
		composerFlow(ctx, &descriptorTheme)
		*done = true
	})
	t.Cleanup(quit)
	return &composerWalk{t: t, ctx: ctx, frame: frame, done: done}
}

// start picks script row s and template row n and stops on the path list.
func (w *composerWalk) start(s, n int) string {
	w.t.Helper()
	w.at("Which script?")
	w.take(s)
	w.at("Start from?")
	w.take(n)
	return w.at("Spend paths")
}

// typeHash walks Path 1 -> Hash lock -> Type a digest -> sha256 and types it.
func (w *composerWalk) typeHash(hex string) {
	w.t.Helper()
	w.take(0) // Path 1
	w.at("Remove path")
	w.take(2) // Hash lock
	w.at(composerHashRowHex)
	w.take(1) // Type a digest (no payload hash: phrase, digest, none)
	w.at("32-byte value")
	w.take(0) // the rule, read
	w.at("sha256")
	w.take(0)
	w.at("0 of 64")
	runes(&w.ctx.Router, hex)
	w.at("64 of 64")
	w.take(0)
	w.at("Remove path")
	w.back()
	w.at("Spend paths")
}

// typeHeight walks the last path's lock menu to the height pad, by the words
// of the refusal, and types s without leaving the pad.
func (w *composerWalk) typeHeight(row int, s string) string {
	w.t.Helper()
	w.take(row)
	w.at("Remove path")
	w.take(1) // Time lock
	w.at("What kind of time lock?")
	w.take(0) // opens on After a date or height
	w.at("Named how?")
	w.take(0) // opens on A block height
	w.at("Block height")
	runes(&w.ctx.Router, s)
	return w.at(s)
}

// TestComposerTemplateExampleHashIsRefusedAtDone: hashlock-gated's own hash
// never passes Done, typed by hand it is refused as well, and following the
// words of the refusal leads on.
func TestComposerTemplateExampleHashIsRefusedAtDone(t *testing.T) {
	for script, name := range []string{"tr", "wsh"} {
		t.Run(name, func(t *testing.T) {
			w := newTemplateWalk(t)
			w.start(script, templateRowHashlock)
			w.at("Path 1: 1 key + hash")
			w.take(4) // Path 1, Path 2, Add, Change, Done
			w.at("Path 1 has the template's example hash")
			w.take(0)
			w.at("Path 1: 1 key + hash")

			w.typeHash(strings.Repeat("a8", 32))
			w.take(4)
			w.at("Path 1 has the template's example hash")
			w.take(0)
			w.at("Path 1: 1 key + hash")

			w.typeHash(strings.Repeat("a8", 31) + "a9")
			w.take(4)
			w.at("Wallet tie")
		})
	}
}

// TestComposerDecayingTemplateAsksForItsHeight: the last path starts without a
// height, the row says so, Done refuses and names the way, and that way opens
// on the height pad.
func TestComposerDecayingTemplateAsksForItsHeight(t *testing.T) {
	for script, name := range []string{"tr", "wsh"} {
		t.Run(name, func(t *testing.T) {
			w := newTemplateWalk(t)
			if got := w.start(script, templateRowDecaying); !uiContains(got, "Path 3: 1 key + block (type a height)") {
				t.Fatalf("the row does not say that a height must be typed.\nFrame: %q", got)
			}
			w.take(5) // three paths, Add, Change, Done
			w.at("Path 3 needs a block height")
			w.take(0)
			w.at("Spend paths")

			w.typeHeight(2, "1200000")
			w.take(0)
			// No payload height: the sentence stands beside the height, and Back
			// takes the height away again.
			w.at("Block 1200000")
			got := w.at("ONE key alone")
			for _, want := range []string{"for every coin, old or new", "after the other paths"} {
				if !uiContains(got, want) {
					t.Errorf("the screen does not say %q.\nFrame: %q", want, got)
				}
			}
			w.back()
			w.at("Remove path")
			w.back()
			w.at("Path 3: 1 key + block (type a height)")

			w.typeHeight(2, "1200000")
			w.take(0)
			w.at("ONE key alone")
			w.take(0)
			w.at("Remove path")
			w.back()
			w.at("Path 3: 1 key + block 1200000")
			w.take(5)
			w.at("Wallet tie")
		})
	}
}

// TestComposerDecayingHeightIsHeldToThePayloadsHeight: with a height in the
// payload the pad refuses what opens on or before the day of the other paths
// and names the first height it takes. Done asks again, because a wait of
// another path can be made longer afterwards.
func TestComposerDecayingHeightIsHeldToThePayloadsHeight(t *testing.T) {
	// 981000 + 26280 + 144 = 1007424
	now := composerRecord("now:", "1798156800,981000")
	w := newTemplateWalk(t, now)
	w.start(1, templateRowDecaying)
	got := w.typeHeight(2, "1007423")
	if !uiContains(got, "Type block 1007424 or later") {
		t.Fatalf("a height one block too early is not refused by name.\nFrame: %q", got)
	}
	w.take(0) // refused: the pad stays
	if got := w.at("Block height"); uiContains(got, "Remove path") {
		t.Fatalf("the pad took a refused height.\nFrame: %q", got)
	}
	w.back()
	w.at("Remove path")
	w.back()
	w.at("Spend paths")

	if got := w.typeHeight(2, "1007424"); uiContains(got, "or later") {
		t.Fatalf("the height it named is refused.\nFrame: %q", got)
	}
	w.take(0)
	// The sentence stands here too, on the one screen that reads the height back.
	if got := w.at("the packed height was 981000"); !uiContains(got, "ONE key alone, for every coin, old or new") {
		t.Errorf("the screen does not say what the path does.\nFrame: %q", got)
	}
	w.take(0)
	w.at("Remove path")
	w.back()
	w.at("Path 3: 1 key + block 1007424")

	// Path 2's wait, one block longer.
	w.take(1)
	w.at("Remove path")
	w.take(1)
	w.at("What kind of time lock?")
	w.take(1)
	w.at("Measured how?")
	w.take(0)
	w.at("How many blocks?")
	runes(&w.ctx.Router, "26281")
	w.at("26281")
	w.take(0)
	w.at("26281 blocks")
	w.take(0)
	w.at("Remove path")
	w.back()
	w.at("Path 2: 1 key + 26281 blocks")
	w.take(5)
	w.at("at block 1007425 or later")
}

// TestComposerExampleHashIsRefusedUnderEveryKind: the bytes are the example
// under any kind, one other byte is a hash of the person's own, and
// composerCompose refuses by itself, without Done before it.
func TestComposerExampleHashIsRefusedUnderEveryKind(t *testing.T) {
	for _, kind := range composerHashKinds {
		st := &composerState{list: composerTwoPathList()}
		composerSizeAssignments(st)
		b := bytes.Repeat([]byte{0xa8}, kind.DigestLen())
		refused := func() bool {
			h, ok := md.NewHashLock(kind, b)
			if !ok {
				t.Fatalf("%s: no hash of %d bytes", kind.Token(), len(b))
			}
			st.list.Paths[1].Hash = h
			_, err := composerTemplateChunksFor(st)
			if said := composerTemplateRefusal(st) != ""; said != (err != nil) {
				t.Errorf("%s: Done refuses %v, composerCompose says %v", kind.Token(), said, err)
			}
			return err != nil
		}
		if !refused() {
			t.Errorf("%s: the example hash is accepted", kind.Token())
		}
		b[len(b)-1]++
		if refused() {
			t.Errorf("%s: a hash one byte away from the example is refused", kind.Token())
		}
	}
}

// heightRuleState is the decaying template at payload height tip, with its
// height typed.
func heightRuleState(tip, height uint32) *composerState {
	st := &composerState{asksHeight: true,
		bound: composerBound{seconds: 1798156800, height: tip, hasBound: true, hasHeight: true}}
	for _, p := range composerPresets(md.ComposeWsh) {
		if p.name == "decaying-multisig" {
			st.list = p.list
		}
	}
	st.list.Paths[2].Lock = composerPresetAfter(height)
	return st
}

// TestComposerHeightRuleAtItsBorder: the border is one day, 144 blocks, after
// the last of the other paths opens.
func TestComposerHeightRuleAtItsBorder(t *testing.T) {
	lock := func(k md.LockKind, v uint32) *md.Lock { return &md.Lock{Kind: k, Value: v} }
	for _, tc := range []struct {
		name         string
		first, other *md.Lock
		earliest     uint32
	}{
		{"the template's waits", lock(md.LockOlderBlocks, 13140), lock(md.LockOlderBlocks, 26280), 981000 + 26280 + 144},
		{"a wait one block shorter", lock(md.LockOlderBlocks, 13140), lock(md.LockOlderBlocks, 26279), 981000 + 26279 + 144},
		{"a wait one block longer", lock(md.LockOlderBlocks, 13140), lock(md.LockOlderBlocks, 26281), 981000 + 26281 + 144},
		{"the first path waits longest", lock(md.LockOlderBlocks, 30000), lock(md.LockOlderBlocks, 26280), 981000 + 30000 + 144},
		// 512 s: less than one block, counted as one.
		{"one unit of 512 s", nil, lock(md.LockOlderUnits, 1), 981000 + 1 + 144},
		{"75 units, 64 blocks exactly", nil, lock(md.LockOlderUnits, 75), 981000 + 64 + 144},
		{"a date ten days after the payload", nil, lock(md.LockAfterTime, 1798156800+864000), 981000 + 1440 + 144},
		{"a date before the payload", nil, lock(md.LockAfterTime, 1798156800-1), 981000 + 144},
		{"no lock on the others", nil, nil, 981000 + 144},
	} {
		for _, d := range []struct {
			height  uint32
			refused bool
		}{
			{tc.earliest - 144, true}, {tc.earliest - 1, true}, {tc.earliest, false}, {tc.earliest + 1, false},
		} {
			st := heightRuleState(981000, d.height)
			st.list.Paths[0].Lock, st.list.Paths[1].Lock = tc.first, tc.other
			if earliest, ok := composerEarliestHeight(st, 2); !ok || earliest != uint64(tc.earliest) {
				t.Errorf("%s: the earliest height is %d (%v), want %d", tc.name, earliest, ok, tc.earliest)
			}
			if got := composerTemplateRefusal(st) != ""; got != d.refused {
				t.Errorf("%s: height %d refused = %v, want %v", tc.name, d.height, got, d.refused)
			}
		}
	}

	st := heightRuleState(981000, 1000000)
	st.asksHeight = false
	if got := composerTemplateRefusal(st); got != "" {
		t.Errorf("a list the person built is held to the template's rule: %q", got)
	}
	st = heightRuleState(981000, 1000000)
	st.bound.hasHeight = false
	if got := composerTemplateRefusal(st); got != "" {
		t.Errorf("a payload without a height bounds one: %q", got)
	}
	// Another path's height holds the last path's back and not the other way,
	// with a payload height and without one.
	for _, hasHeight := range []bool{true, false} {
		for _, tc := range []struct {
			other, last uint32
			refused     bool
		}{
			{1100000, 1007424, true}, {1100000, 1100143, true}, {1100000, 1100144, false}, {981001, 1007424, false},
		} {
			st := heightRuleState(981000, tc.last)
			st.bound.hasHeight = hasHeight
			st.lastPath = 3
			st.list.Paths = append(st.list.Paths, md.SpendPath{Keys: composerPresetKeys(1, 1), Lock: composerPresetAfter(tc.other)})
			if got := composerTemplateRefusal(st); (got != "") != tc.refused {
				t.Errorf("payload height %v, last path at %d beside a path at %d: %q", hasHeight, tc.last, tc.other, got)
			}
			if earliest, ok := composerEarliestHeight(st, 3); ok {
				t.Errorf("a path that is not the last is held to block %d", earliest)
			}
		}
	}
}

// lastPathAnswer names what composerLastPathQuestion says for st.
func lastPathAnswer(st *composerState) string {
	switch q := composerLastPathQuestion(st); {
	case q == "":
		return "nothing"
	case strings.Contains(q, lastPathAsk):
		return "early"
	case strings.Contains(q, "cannot check"):
		return "unchecked"
	default:
		return q
	}
}

// TestComposerLastPathRuleAtItsBorder: a wait or a date of the last path is
// asked about up to one day after the last of the other paths, like a height,
// and what the payload gives no height or time for is said to be unchecked.
func TestComposerLastPathRuleAtItsBorder(t *testing.T) {
	const now, tip = 1798156800, 981000
	lock := func(k md.LockKind, v uint32) *md.Lock { return &md.Lock{Kind: k, Value: v} }
	blocks, units := func(v uint32) *md.Lock { return lock(md.LockOlderBlocks, v) }, func(v uint32) *md.Lock { return lock(md.LockOlderUnits, v) }
	date, height := func(v uint32) *md.Lock { return lock(md.LockAfterTime, v) }, func(v uint32) *md.Lock { return lock(md.LockAfterHeight, v) }
	full := composerBound{seconds: now, height: tip, hasBound: true, hasHeight: true}
	timeOnly := composerBound{seconds: now, hasBound: true}
	for _, tc := range []struct {
		name        string
		b           composerBound
		last, other *md.Lock
		want        string
	}{
		{"no lock", full, nil, blocks(26280), "early"},
		{"no lock on either", full, nil, nil, "early"},
		{"no lock, no payload, other at a date", composerBound{}, nil, date(now), "early"},
		{"wait, 1 before", full, blocks(26423), blocks(26280), "early"},
		{"wait, on it", full, blocks(26424), blocks(26280), "nothing"},
		{"wait, on it, no payload", composerBound{}, blocks(26424), blocks(26280), "nothing"},
		// 26424 blocks are 15854400 s, 30965.6 units.
		{"wait in units, 1 before", full, units(30965), blocks(26280), "early"},
		{"wait in units, on it", full, units(30966), blocks(26280), "nothing"},
		{"date, 1 s before", full, date(now + 15854399), blocks(26280), "early"},
		{"date, on it", full, date(now + 15854400), blocks(26280), "nothing"},
		{"date, on it, payload without a height", timeOnly, date(now + 15854400), blocks(26280), "nothing"},
		{"date, no payload", composerBound{}, date(now + 15854400), blocks(26280), "unchecked"},
		{"date in the past", full, date(now - 1), nil, "early"},
		{"wait beside a unit of 512 s, 1 before", full, blocks(144), units(1), "early"},
		{"wait beside a unit of 512 s, on it", full, blocks(145), units(1), "nothing"},
		{"wait beside a date, 1 before", full, blocks(1583), date(now + 864000), "early"},
		{"wait beside a date, on it", full, blocks(1584), date(now + 864000), "nothing"},
		{"wait beside a date, no payload", composerBound{}, blocks(1584), date(now + 864000), "unchecked"},
		{"wait beside a date, no payload, less than a day", composerBound{}, blocks(143), date(now + 864000), "early"},
		{"wait beside a height, 1 before", full, blocks(1583), height(tip + 1440), "early"},
		{"wait beside a height, on it", full, blocks(1584), height(tip + 1440), "nothing"},
		{"wait beside a height, payload without one", timeOnly, blocks(1584), height(tip + 1440), "unchecked"},
		{"a height is not asked about", full, height(tip), blocks(26280), "nothing"},
	} {
		st := heightRuleState(tip, 1)
		st.bound = tc.b
		st.list.Paths[0].Lock, st.list.Paths[1].Lock, st.list.Paths[2].Lock = nil, tc.other, tc.last
		if got := lastPathAnswer(st); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
		st.asksHeight = false
		if got := lastPathAnswer(st); got != "nothing" {
			t.Errorf("%s, a list the person built: %s", tc.name, got)
		}
	}
	st := heightRuleState(tip, 1)
	st.list.Paths = st.list.Paths[2:]
	st.list.Paths[0].Lock = nil
	if got := lastPathAnswer(st); got != "nothing" {
		t.Errorf("one path alone: %s", got)
	}
}

// TestComposerLastPathQuestionFits: the longest question leaves both answers on
// its first page, and the longest sentence next to a height is drawn whole.
func TestComposerLastPathQuestionFits(t *testing.T) {
	ctx := NewContext(newPlatform())
	for _, keys := range []*md.KeySet{nil, composerPresetKeys(1, 1), composerPresetKeys(8, 9)} {
		for _, l := range []*md.Lock{nil, composerPresetOlder(65535), {Kind: md.LockOlderUnits, Value: 65535}, {Kind: md.LockAfterTime, Value: composerDateCeilingUnix}} {
			for _, lead := range []string{composerCopyLastPathEarly(8, md.SpendPath{Keys: keys, Lock: l}), composerCopyLastPathUnchecked(8, md.SpendPath{Keys: keys, Lock: l})} {
				_, shown, _ := composerPickPageLayout(ctx, &descriptorTheme, sh2DisplaySize, lead, composerLastPathRows, 0)
				if shown != composerPickRowBase+len(composerLastPathRows) {
					t.Errorf("%d lines of the page are drawn for %q", shown, lead)
				}
			}
		}
		echo := composerLockEcho(md.Lock{Kind: md.LockAfterHeight, Value: 499999999}, composerBound{height: 499999999, hasHeight: true})
		echo = append(echo, composerCopyHeightOneKey(keys))
		if _, shown, _ := composerPageLines(ctx, &descriptorTheme, sh2DisplaySize, echo, 0, -1); shown != len(echo) {
			t.Errorf("%d of %d lines next to a height are on its first page", shown, len(echo))
		}
	}
}

// packedNow is one moment the payload may have been packed at.
type packedNow struct{ seconds, height int64 }

// opensAt is the time on the clock at which a coin that arrives at n can be
// spent under l.
func (n packedNow) opensAt(l *md.Lock) int64 {
	if l == nil {
		return n.seconds
	}
	switch v := int64(l.Value); l.Kind {
	case md.LockOlderBlocks:
		return n.seconds + 600*v
	case md.LockOlderUnits:
		return n.seconds + 512*v
	case md.LockAfterTime:
		return max(n.seconds, v)
	default:
		return max(n.seconds, n.seconds+600*(v-n.height))
	}
}

// TestComposerHeightRuleAgainstASecondCalculation: 500 random sets, every path
// with any of the four kinds of lock or none, under payloads with a height and a
// time, a time alone, or neither. The second calculation puts each path on the
// clock and compares the times; where the payload is silent it does so for many
// moments, and only an answer that holds at all of them is one.
func TestComposerHeightRuleAgainstASecondCalculation(t *testing.T) {
	const day = 24 * 60 * 60
	rnd := rand.New(rand.NewPCG(20261225, 2))
	seen := map[string]int{}
	for n := range 500 {
		tip := 900000 + rnd.Uint32N(200000)
		st := heightRuleState(tip, 1)
		from := packedNow{int64(st.bound.seconds), int64(tip)}
		random := func(kinds int) *md.Lock {
			switch rnd.IntN(kinds) {
			case 0:
				return &md.Lock{Kind: md.LockOlderBlocks, Value: 1 + rnd.Uint32N(65535)}
			case 1:
				return &md.Lock{Kind: md.LockOlderUnits, Value: 1 + rnd.Uint32N(65535)}
			case 2:
				return &md.Lock{Kind: md.LockAfterTime, Value: st.bound.seconds + rnd.Uint32N(40000000)}
			case 3:
				return &md.Lock{Kind: md.LockAfterHeight, Value: tip + 1 + rnd.Uint32N(80000)}
			}
			return nil
		}
		paths := st.list.Paths
		paths[0].Lock, paths[1].Lock, paths[2].Lock = random(5), random(5), random(5)
		if last := paths[2].Lock; last != nil && n%2 == 0 { // near the border, where the two could part
			var border int64 // seconds from now
			for _, p := range paths[:2] {
				border = max(border, from.opensAt(p.Lock)-from.seconds+day)
			}
			near := func(from, unit, most int64) uint32 {
				return uint32(min(max(from+border/unit-1+rnd.Int64N(4), 1), most))
			}
			switch last.Kind {
			case md.LockOlderBlocks:
				last.Value = near(0, 600, 65535)
			case md.LockOlderUnits:
				last.Value = near(0, 512, 65535)
			case md.LockAfterTime:
				last.Value = near(from.seconds, 1, 1<<31-1)
			case md.LockAfterHeight:
				last.Value = near(from.height, 600, 499999999)
			}
		}
		nows := []packedNow{from}
		switch rnd.IntN(4) {
		case 0:
			st.bound = composerBound{}
		case 1:
			st.bound.height, st.bound.hasHeight = 0, false
		}
		if !st.bound.hasHeight {
			nows = nil
			for _, h := range []int64{0, from.height, from.height + 40000, from.height + 90000, 499999999} {
				if st.bound.hasBound {
					nows = append(nows, packedNow{from.seconds, h})
					continue
				}
				for _, s := range []int64{int64(composerDateFloorUnix), from.seconds, from.seconds + 20000000, from.seconds + 90000000} {
					nows = append(nows, packedNow{s, h})
				}
			}
		}

		// The last path at a height is refused beside a later path. Without a
		// payload height only another height is known to be later.
		refused := false
		isHeight := func(l *md.Lock) bool { return l != nil && l.Kind == md.LockAfterHeight }
		for _, other := range paths[:2] {
			if isHeight(paths[2].Lock) && (st.bound.hasHeight || isHeight(other.Lock)) {
				refused = refused || from.opensAt(paths[2].Lock) < from.opensAt(other.Lock)+day
			}
		}
		// The last path of another kind is early at some of the moments, or all.
		some, all := false, true
		for _, now := range nows {
			last := now.opensAt(paths[2].Lock)
			early := last < now.opensAt(paths[0].Lock)+day || last < now.opensAt(paths[1].Lock)+day
			some, all = some || early, all && early
		}
		want := "nothing"
		switch {
		case isHeight(paths[2].Lock):
		case all && !(paths[2].Lock != nil && paths[2].Lock.Kind == md.LockAfterTime && !st.bound.hasBound):
			want = "early"
		case some: // a date with no time to count from is never more than this
			want = "unchecked"
		}

		what := []string{composerPathLine(paths[0], 0), composerPathLine(paths[1], 1), composerPathLine(paths[2], 2)}
		if got := composerTemplateRefusal(st) != ""; got != refused {
			t.Errorf("set %d: refused = %v, the second calculation says %v\n%+v %q", n, got, refused, st.bound, what)
		}
		if got := lastPathAnswer(st); got != want {
			t.Errorf("set %d: Done asks %q, the second calculation says %q\n%+v %q", n, got, want, st.bound, what)
		}
		switch {
		case refused:
			seen["refused"]++
		case isHeight(paths[2].Lock):
			seen["height taken"]++
		default:
			seen[want]++
		}
	}
	t.Logf("%v", seen)
	for _, k := range []string{"refused", "height taken", "nothing", "early", "unchecked"} {
		if seen[k] < 25 {
			t.Errorf("%d of 500 sets are %q; the sets no longer test every answer", seen[k], k)
		}
	}
}

// TestComposerTemplatesCarryNoFixedDateOrHeight: a date or height written into
// this firmware goes stale. A template may ask for one, never bring one.
func TestComposerTemplatesCarryNoFixedDateOrHeight(t *testing.T) {
	for _, w := range composerWrapperOrder {
		for _, p := range composerPresets(w) {
			for i, path := range p.list.Paths {
				if path.Lock == nil {
					continue
				}
				if k := path.Lock.Kind; (k == md.LockAfterHeight || k == md.LockAfterTime) && path.Lock.Value != 0 {
					t.Errorf("%s/%s path %d brings %s", composerWrapperName(w), p.name, i+1, composerLockShort(*path.Lock))
				}
			}
		}
	}
}
