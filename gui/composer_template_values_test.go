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
	if got := w.at("the packed height was 981000"); uiContains(got, "ONE key alone") {
		t.Errorf("the sentence for a payload without a height is on this screen.\nFrame: %q", got)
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
	// Two paths at a fixed height do not hold each other back.
	st = heightRuleState(981000, 1007424)
	st.list.Paths = append(st.list.Paths, md.SpendPath{Keys: composerPresetKeys(1, 1), Lock: composerPresetAfter(1007424)})
	if got := composerTemplateRefusal(st); got != "" {
		t.Errorf("two paths at one allowed height: %q", got)
	}
}

// TestComposerHeightRuleAgainstASecondCalculation: 500 random sets. The second
// calculation asks each path on its own, in seconds, and never forms the
// earliest height.
func TestComposerHeightRuleAgainstASecondCalculation(t *testing.T) {
	rnd := rand.New(rand.NewPCG(20261225, 2))
	refused := 0
	for n := range 500 {
		tip := 900000 + rnd.Uint32N(200000)
		st := heightRuleState(tip, tip+1+rnd.Uint32N(80000))
		for i := range 2 {
			var l *md.Lock
			switch rnd.IntN(4) {
			case 0:
				l = &md.Lock{Kind: md.LockOlderBlocks, Value: 1 + rnd.Uint32N(65535)}
			case 1:
				l = &md.Lock{Kind: md.LockOlderUnits, Value: 1 + rnd.Uint32N(65535)}
			case 2:
				l = &md.Lock{Kind: md.LockAfterTime, Value: st.bound.seconds + rnd.Uint32N(40000000)}
			}
			st.list.Paths[i].Lock = l
		}
		if n%4 == 0 { // near the border, where the two could part
			e, _ := composerEarliestHeight(st, 2)
			st.list.Paths[2].Lock.Value = uint32(e) - 2 + rnd.Uint32N(4)
		}

		// The last path must open a full day after each other path does.
		dayBefore := (int64(st.list.Paths[2].Lock.Value) - 144 - int64(tip)) * 600
		want := false
		for _, p := range st.list.Paths[:2] {
			var opens int64
			if p.Lock != nil {
				switch p.Lock.Kind {
				case md.LockOlderBlocks:
					opens = int64(p.Lock.Value) * 600
				case md.LockOlderUnits:
					opens = int64(p.Lock.Value) * 512
				case md.LockAfterTime:
					opens = int64(p.Lock.Value) - int64(st.bound.seconds)
				}
			}
			want = want || dayBefore < opens
		}
		if want {
			refused++
		}
		if got := composerTemplateRefusal(st) != ""; got != want {
			t.Errorf("set %d: refused = %v, the second calculation says %v\ntip %d, %s, %s, %s", n, got, want, tip,
				composerPathLine(st.list.Paths[0], 0), composerPathLine(st.list.Paths[1], 1), composerPathLine(st.list.Paths[2], 2))
		}
	}
	if refused < 100 || refused > 400 {
		t.Errorf("%d of 500 sets are refused; the sets no longer test both answers", refused)
	}
}

// TestComposerTemplatesCarryNoFixedDateOrHeight:a date or height written into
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
