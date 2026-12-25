package gui

import (
	"bytes"
	"slices"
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
			w := newTemplateWalk(t, composerRecord("now:", "1798156800,981000"))
			if got := w.start(script, templateRowDecaying); !uiContains(got, "Path 3: 1 key + block (type a height)") {
				t.Fatalf("the row does not say that a height must be typed.\nFrame: %q", got)
			}
			w.take(5) // three paths, Add, Change, Done
			w.at("Path 3 needs a block height")
			w.take(0)
			w.at("Spend paths")

			w.typeHeight(2, "1200000")
			w.take(0)
			// The sentence stands beside the height, and Back takes the height away
			// again.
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
	// The payload can change after the height was typed: Done refuses it then, and
	// so does everything that an address or a plate comes from.
	st = heightRuleState(981000, 1007424)
	composerSizeAssignments(st)
	if _, err := composerTemplateChunksFor(st); err != nil || composerTemplateRefusal(st) != "" {
		t.Errorf("a height on the border is refused: %v %q", err, composerTemplateRefusal(st))
	}
	st.bound.height, st.bound.hasHeight = 0, false
	if got := composerTemplateRefusal(st); got != notCounted(3, true, "block height") {
		t.Errorf("a height that nothing counts: %q", got)
	}
	if _, err := composerTemplateChunksFor(st); err == nil {
		t.Error("a height that nothing counts is composed")
	}
	if earliest, ok := composerEarliestHeight(st, 2); ok {
		t.Errorf("without a payload height block %d is named", earliest)
	}

	// Another path's height holds the last path's back and not the other way.
	for _, tc := range []struct {
		other, last uint32
		refused     bool
	}{
		{1100000, 1007424, true}, {1100000, 1100143, true}, {1100000, 1100144, false}, {981001, 1007424, false},
	} {
		st := heightRuleState(981000, tc.last)
		st.lastPath = 3
		st.list.Paths = append(st.list.Paths, md.SpendPath{Keys: composerPresetKeys(1, 1), Lock: composerPresetAfter(tc.other)})
		if got := composerTemplateRefusal(st); (got != "") != tc.refused {
			t.Errorf("last path at %d beside a path at %d: %q", tc.last, tc.other, got)
		}
		if earliest, ok := composerEarliestHeight(st, 3); ok {
			t.Errorf("a path that is not the last is held to block %d", earliest)
		}
	}

	// The last block that a lock can name is taken, and past it none is named.
	for _, tc := range []struct {
		tip, height uint32
		want        string
	}{
		{composerHeightCeiling - 26424, composerHeightCeiling, ""},
		{composerHeightCeiling - 26423, composerHeightCeiling, composerCopyRefuseNoHeightLateEnough(3)},
		{composerHeightCeiling - 26423, 0, composerCopyRefuseNoHeightLateEnough(3)},
		{composerHeightCeiling - 26424, 0, composerCopyRefuseNoHeight(3)},
	} {
		if got := composerTemplateRefusal(heightRuleState(tc.tip, tc.height)); got != tc.want {
			t.Errorf("height %d at payload height %d: %q, want %q", tc.height, tc.tip, got, tc.want)
		}
	}
}

// TestComposerHeightYesIsForItsKeys: the yes to a height is for how many keys
// sign, of how many, or for a path without keys.
func TestComposerHeightYesIsForItsKeys(t *testing.T) {
	var yes []string
	for _, keys := range []*md.KeySet{nil, composerPresetKeys(1, 1), composerPresetKeys(1, 2), composerPresetKeys(2, 2), composerPresetKeys(2, 3)} {
		st := heightRuleState(981000, 1007424)
		st.list.Paths[2].Keys = keys
		got := composerHeightConfirmation(st, 2, *st.list.Paths[2].Lock)
		if slices.Contains(yes, got) {
			t.Errorf("%q is also the yes for other keys than %+v", got, keys)
		}
		yes = append(yes, got)
	}
}

// lastPathAnswer names what Done says for st about a last path without a height.
func lastPathAnswer(st *composerState) string {
	if strings.Contains(composerTemplateRefusal(st), "so it cannot tell whether") {
		return "not counted"
	}
	switch q := composerLastPathQuestion(st); {
	case q == "":
		return "nothing"
	case strings.Contains(q, lastPathAsk):
		return "early"
	default:
		return q
	}
}

// TestComposerLastPathRuleAtItsBorder: a wait or a date of the last path is
// asked about up to one day after the last of the other paths, like a height,
// and what the payload gives no height or time for is refused, on the last path
// and beside it.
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
		{"no lock, no payload, other at a date", composerBound{}, nil, date(now), "not counted"},
		{"wait, 1 before", full, blocks(26423), blocks(26280), "early"},
		{"wait, on it", full, blocks(26424), blocks(26280), "nothing"},
		{"wait, on it, no payload", composerBound{}, blocks(26424), blocks(26280), "nothing"},
		// 26424 blocks are 15854400 s, 30965.6 units.
		{"wait in units, 1 before", full, units(30965), blocks(26280), "early"},
		{"wait in units, on it", full, units(30966), blocks(26280), "nothing"},
		{"date, 1 s before", full, date(now + 15854399), blocks(26280), "early"},
		{"date, on it", full, date(now + 15854400), blocks(26280), "nothing"},
		{"date, on it, payload without a height", timeOnly, date(now + 15854400), blocks(26280), "nothing"},
		{"date, no payload", composerBound{}, date(now + 15854400), blocks(26280), "not counted"},
		{"date in the past", full, date(now - 1), nil, "early"},
		{"wait beside a unit of 512 s, 1 before", full, blocks(144), units(1), "early"},
		{"wait beside a unit of 512 s, on it", full, blocks(145), units(1), "nothing"},
		{"wait beside a date, 1 before", full, blocks(1583), date(now + 864000), "early"},
		{"wait beside a date, on it", full, blocks(1584), date(now + 864000), "nothing"},
		{"wait beside a date, no payload", composerBound{}, blocks(1584), date(now + 864000), "not counted"},
		{"wait beside a date, no payload, less than a day", composerBound{}, blocks(143), date(now + 864000), "not counted"},
		{"wait beside a height, 1 before", full, blocks(1583), height(tip + 1440), "early"},
		{"wait beside a height, on it", full, blocks(1584), height(tip + 1440), "nothing"},
		{"wait beside a height, payload without one", timeOnly, blocks(1584), height(tip + 1440), "not counted"},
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
			lead := composerCopyLastPathEarly(8, md.SpendPath{Keys: keys, Lock: l})
			_, shown, _ := composerPickPageLayout(ctx, &descriptorTheme, sh2DisplaySize, lead, composerLastPathRows, 0)
			if shown != composerPickRowBase+len(composerLastPathRows) {
				t.Errorf("%d lines of the page are drawn for %q", shown, lead)
			}
		}
		echo := composerLockEcho(md.Lock{Kind: md.LockAfterHeight, Value: 499999999}, composerBound{height: 499999999, hasHeight: true})
		echo = append(echo, composerCopyHeightOneKey(keys))
		if _, shown, _ := composerPageLines(ctx, &descriptorTheme, sh2DisplaySize, echo, 0, -1); shown != len(echo) {
			t.Errorf("%d of %d lines next to a height are on its first page", shown, len(echo))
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
