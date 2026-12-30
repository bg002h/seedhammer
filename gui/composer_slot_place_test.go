package gui

import (
	"fmt"
	"testing"

	"seedhammer.com/md"
)

// The key mapping names the place of each key in the policy, also of the key path
// and of a slot without a key.
func TestComposerMappingNamesThePlaceOfEachKey(t *testing.T) {
	list := md.PathList{Wrapper: md.ComposeTr, Paths: []md.SpendPath{
		{Keys: &md.KeySet{K: 1, N: 1}},
		{Keys: &md.KeySet{K: 2, N: 3}, Lock: &md.Lock{Kind: md.LockOlderBlocks, Value: 144}},
	}}
	st := &composerState{list: list, reg: &seedRegistry{}, assigned: make([]composerAssignment, 4)}
	for i := range st.assigned {
		st.assigned[i].src = -1
	}
	lines := composerMappingLines(st)
	for i, place := range []string{"key path", "Path 2 key 1 of 3", "Path 2 key 2 of 3", "Path 2 key 3 of 3"} {
		if want := fmt.Sprintf("@%d, %s: unseated", i, place); lines[i] != want {
			t.Errorf("line %d: %q, want %q", i, lines[i], want)
		}
	}
}

// The row of a seed carries its fingerprint, so two seeds are told apart.
func TestComposerSeedRowNamesItsFingerprint(t *testing.T) {
	row := composerSourceRow(composerSource{kind: composerSourceSeed, label: "seed 1", fingerprint: [4]byte{0x73, 0xc5, 0xda, 0x0a}})
	if row != "seed 1  73c5da0a  (any slots)" {
		t.Errorf("%q", row)
	}
}

// The list of keys opens on the seed that was just typed.
func TestComposerSeatsTheSeedJustTyped(t *testing.T) {
	st := &composerState{reg: &seedRegistry{}, list: md.PathList{Wrapper: md.ComposeWsh, Paths: []md.SpendPath{
		{Keys: &md.KeySet{K: 1, N: 2}},
	}}}
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	frame, quit := runUI(ctx, func() { composerSeatFlow(ctx, &descriptorTheme, st) })
	defer quit()
	for i, words := range []string{fixtureMasterA, fixtureMasterB} {
		if got, ok := pumpUntil(frame, "Slot @0", 48); !ok {
			t.Fatalf("no list of keys; got %q", got)
		}
		if i > 0 {
			click(&ctx.Router, Down) // past seed 1
		}
		click(&ctx.Router, Button3) // "Type a seed"
		if got, ok := pumpUntil(frame, "Choose number of words", 48); !ok {
			t.Fatalf("no word-count picker; got %q", got)
		}
		click(&ctx.Router, Button3) // 12 words
		frame()
		typeWords(&ctx.Router, frame, words)
		if got, ok := pumpUntil(frame, ppQuestion, 48); !ok {
			t.Fatalf("no passphrase question; got %q", got)
		}
		click(&ctx.Router, Button3) // Skip
	}
	if got, ok := pumpUntil(frame, "seed 2  b8688df1  (any slots)", 48); !ok || !uiContains(got, "seed 1  73c5da0a  (any slots)") {
		t.Fatalf("the list does not name both seeds; got %q", got)
	}
	click(&ctx.Router, Button3) // straight on
	if got, ok := pumpUntil(frame, "Slot @1", 48); !ok {
		t.Fatalf("@0 was not seated; got %q", got)
	}
	if got := st.assigned[0].src; got != 1 {
		t.Errorf("@0 holds source %d, want 1: the seed just typed", got)
	}
}
