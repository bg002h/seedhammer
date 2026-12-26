package gui

import (
	"bytes"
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

// TestComposerDecayingTemplateAsksForItsWait: the last path starts without a
// lock of its own, Done refuses and names the way, and that way opens on the wait.
func TestComposerDecayingTemplateAsksForItsWait(t *testing.T) {
	for script, name := range []string{"tr", "wsh"} {
		t.Run(name, func(t *testing.T) {
			w := newTemplateWalk(t, composerRecord("now:", "1798156800,981000"))
			w.start(script, templateRowDecaying)
			w.at("Path 3: 1 key + wait (type the blocks)")
			for range 2 {
				w.take(5) // three paths, Add, Change, Done
				w.at(onlyBlocksText(3, md.LockAfterHeight))
				w.take(0)
				w.at("Add a spend path")

				// Back takes the wait away again.
				w.lockKind(2, 0)
				w.at("Measured how?")
				w.take(0)
				w.at("How many blocks?")
				runes(&w.ctx.Router, "26424")
				w.at("26424")
				w.take(0)
				w.at("26424 blocks")
				w.back()
				w.leaveLock()
			}
			w.lastWait("26424")
			w.at("Path 3: 1 key + 26424 blocks")
			w.goesOn(5)
		})
	}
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

// decayingState is the decaying template with a wait of so many blocks on its last
// path.
func decayingState(blocks uint32) *composerState {
	st := &composerState{reg: &seedRegistry{}, onlyBlocks: true, lastPath: 3}
	for _, p := range composerPresets(md.ComposeWsh) {
		if p.name == "decaying-multisig" {
			st.list = p.list
		}
	}
	st.list.Paths[2].Lock = composerPresetOlder(blocks)
	return st
}

// TestComposerLastPathRuleAtItsBorder: the last path opens a day, 144 blocks,
// after the last of the others, or Done asks. No lock is a wait of 0 blocks.
func TestComposerLastPathRuleAtItsBorder(t *testing.T) {
	for _, tc := range []struct {
		name         string
		first, other *md.Lock
		border       uint32
	}{
		{"the template's waits", composerPresetOlder(13140), composerPresetOlder(26280), 26424},
		{"one block shorter", composerPresetOlder(13140), composerPresetOlder(26279), 26423},
		{"the first path waits longest", composerPresetOlder(30000), composerPresetOlder(26280), 30144},
		{"the longest wait that a last path can follow", nil, composerPresetOlder(65391), 65535},
		{"no lock on the others", nil, nil, 144},
	} {
		for _, d := range []struct {
			blocks uint32
			asks   bool
		}{{tc.border - 144, true}, {tc.border - 1, true}, {tc.border, false}, {tc.border + 1, false}} {
			st := decayingState(d.blocks)
			st.list.Paths[0].Lock, st.list.Paths[1].Lock = tc.first, tc.other
			if d.blocks == 0 {
				st.list.Paths[2].Lock = nil
			}
			if got := composerLastPathQuestion(st); (got != "") != d.asks || composerTemplateRefusal(st) != "" {
				t.Errorf("%s, %d blocks: %q, refused %q", tc.name, d.blocks, got, composerTemplateRefusal(st))
			}
			st.onlyBlocks = false
			if got := composerLastPathQuestion(st); got != "" {
				t.Errorf("%s, %d blocks: a list the person built is asked about: %q", tc.name, d.blocks, got)
			}
		}
	}
	st := decayingState(1)
	st.list.Paths, st.lastPath = st.list.Paths[2:], 1
	if got := composerLastPathQuestion(st); got != "" {
		t.Errorf("one path alone: %q", got)
	}
}

// TestComposerLastPathQuestionFits: the longest question leaves both answers on
// its first page.
func TestComposerLastPathQuestionFits(t *testing.T) {
	ctx := NewContext(newPlatform())
	for _, keys := range []*md.KeySet{nil, composerPresetKeys(1, 1), composerPresetKeys(8, 9)} {
		for _, l := range []*md.Lock{nil, composerPresetOlder(65535)} {
			lead := composerCopyLastPathEarly(8, md.SpendPath{Keys: keys, Lock: l})
			_, shown, _ := composerPickPageLayout(ctx, &descriptorTheme, sh2DisplaySize, lead, composerLastPathRows, 0)
			if shown != composerPickRowBase+len(composerLastPathRows) {
				t.Errorf("%d lines of the page are drawn for %q", shown, lead)
			}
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
