package gui

import (
	"errors"
	"fmt"
	"testing"

	"seedhammer.com/md"
)

// A wallet of 32 usual keys does not fit on one wallet card. The refusal says so in
// the device's own words, and the wallet with one key less, the step it names, is made.
func TestComposerRefusesAWalletCardThatIsTooLong(t *testing.T) {
	state := func(last uint8) *composerState {
		st := &composerState{reg: &seedRegistry{}, list: md.PathList{Wrapper: md.ComposeWsh}}
		for _, n := range []uint8{9, 9, 9, last} {
			st.list.Paths = append(st.list.Paths, md.SpendPath{Keys: &md.KeySet{K: 1, N: n, Sorted: true}})
		}
		composerSizeAssignments(st)
		for i := range st.assigned {
			ctx := NewContext(newPlatform())
			ctx.sysw = composerSessionWith([]string{composerKeyRecordAt(t, originsUser, fmt.Sprintf("m/48'/0'/%d'/2'", i))}, nil)
			st.sources = append(st.sources, composerKeySources(ctx)...)
			if err := composerSeatSource(st, i, i); err != nil {
				t.Fatal(err)
			}
		}
		return st
	}
	_, _, err := composerArtifactsFor(state(5))
	if !errors.Is(err, md.ErrCardTooLong) {
		t.Fatalf("32 keys: %v", err)
	}
	if body, ok := composerRefusalBody(err); !ok || body != composerCopyRefuseCardTooLong() {
		t.Errorf("the screen says %q", body)
	}
	_, keyed, err := composerArtifactsFor(state(4))
	if err != nil {
		t.Fatalf("31 keys: %v", err)
	}
	if _, keys, err := md.ExpandWalletPolicyChunks(keyed); err != nil || len(keys) != 31 {
		t.Errorf("31 keys read back: %d, %v", len(keys), err)
	}
}
