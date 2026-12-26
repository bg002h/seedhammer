package gui

import (
	"testing"

	"seedhammer.com/md"
)

// TestComposerWrapperRefusal: which scripts a composition cannot take, asked of
// the codec. A list that is unfinished in a way no script would cure is no
// reason to refuse one, and the script in force is never refused.
func TestComposerWrapperRefusal(t *testing.T) {
	keys := func(k, n uint8) md.SpendPath {
		return md.SpendPath{Keys: &md.KeySet{K: k, N: n, Sorted: true}}
	}
	hash := md.SpendPath{Hash: composerTestLock([32]byte{1})}
	unset := func(p md.SpendPath, kind md.LockKind) md.SpendPath {
		p.Lock = &md.Lock{Kind: kind}
		return p
	}
	for _, tc := range []struct {
		name  string
		from  md.ComposeWrapper
		paths []md.SpendPath
		to    md.ComposeWrapper
		body  string // "" for accepted
	}{
		{"empty list to sh", md.ComposeWsh, nil, md.ComposeSh, ""},
		{"2-of-3 to sh", md.ComposeWsh, []md.SpendPath{keys(2, 3)}, md.ComposeSh, ""},
		{"two paths to tr", md.ComposeWsh, []md.SpendPath{keys(2, 3), keys(1, 1)}, md.ComposeTr, ""},
		{"two paths to sh", md.ComposeWsh, []md.SpendPath{keys(2, 3), keys(1, 1)}, md.ComposeSh, composerCopyRefuseLegacyShape()},
		{"two paths to sh-wsh", md.ComposeWsh, []md.SpendPath{keys(2, 3), keys(1, 1)}, md.ComposeShWsh, composerCopyRefuseLegacyShape()},
		{"key-less path to tr", md.ComposeWsh, []md.SpendPath{keys(1, 1), hash}, md.ComposeTr, composerCopyRefuseKeylessTr()},
		{"only a key-less path to tr", md.ComposeWsh, []md.SpendPath{hash}, md.ComposeTr, composerCopyRefuseKeylessTr()},
		{"a lock without its blocks to sh", md.ComposeWsh, []md.SpendPath{keys(2, 3), unset(keys(1, 3), md.LockOlderBlocks)}, md.ComposeSh, composerCopyRefuseLegacyShape()},
		{"a lock without its time to sh-wsh", md.ComposeWsh, []md.SpendPath{keys(2, 3), unset(keys(1, 3), md.LockAfterTime)}, md.ComposeShWsh, composerCopyRefuseLegacyShape()},
		{"one path with a lock without its height to sh", md.ComposeWsh, []md.SpendPath{unset(keys(1, 1), md.LockAfterHeight)}, md.ComposeSh, composerCopyRefuseLegacyShape()},
		{"a lock without its units, key-less path to tr", md.ComposeWsh, []md.SpendPath{unset(keys(1, 1), md.LockOlderUnits), hash}, md.ComposeTr, composerCopyRefuseKeylessTr()},
		{"a lock without its blocks to tr", md.ComposeWsh, []md.SpendPath{keys(2, 3), unset(keys(1, 3), md.LockOlderBlocks)}, md.ComposeTr, ""},
		{"two paths, sh in force", md.ComposeSh, []md.SpendPath{keys(2, 3), keys(1, 1)}, md.ComposeSh, ""},
	} {
		list := md.PathList{Wrapper: tc.from, Paths: tc.paths}
		got := ""
		if err := composerWrapperRefusal(list, tc.to); err != nil {
			got, _ = composerRefusalBody(err)
			if got == "" {
				got = err.Error()
			}
		}
		if got != tc.body {
			t.Errorf("%s: refused with %q, want %q", tc.name, got, tc.body)
		}
		if list.Wrapper != tc.from {
			t.Errorf("%s: the question changed the list", tc.name)
		}
		for _, p := range tc.paths {
			if p.Lock != nil && p.Lock.Value != 0 {
				t.Errorf("%s: the question set a lock", tc.name)
			}
		}
	}
}

// TestComposerImpossibleScriptIsRefusedAtThePick (F-518): a script the paths
// cannot take was accepted by "Which script?" and refused only at Done. It is
// refused where it is picked, and nothing seated is touched.
//
// MUTATION: drop the composerWrapperRefusal call on the path list's row.
func TestComposerImpossibleScriptIsRefusedAtThePick(t *testing.T) {
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	st := &composerState{reg: &seedRegistry{}, list: md.PathList{Wrapper: md.ComposeWsh, Paths: []md.SpendPath{
		{Keys: &md.KeySet{K: 2, N: 3, Sorted: true}},
		{Keys: &md.KeySet{K: 2, N: 3, Sorted: true}},
	}}}
	frame, quit := runUI(ctx, func() { composerShapeFlow(ctx, &descriptorTheme, st) })
	defer quit()
	pumpUntil(frame, "Spend paths", 16)
	click(&ctx.Router, Down, Down, Down, Button3) // Change the script
	pumpUntil(frame, "Which script?", 16)
	click(&ctx.Router, Down, Down, Button3) // Legacy (sh)
	got, ok := pumpUntil(frame, "Legacy wrappers hold", 16)
	if !ok {
		t.Fatalf("Legacy (sh) was not refused at the pick.\nLast frame: %q", got)
	}
	if st.list.Wrapper != md.ComposeWsh {
		t.Errorf("the refused script was stored: %v", st.list.Wrapper)
	}
	click(&ctx.Router, Button3)
	if got, ok = pumpUntil(frame, "Which script?", 16); !ok {
		t.Fatalf("the refusal does not return to the picker.\nLast frame: %q", got)
	}
	click(&ctx.Router, Up, Up, Up, Button3) // Taproot, which takes two paths
	if got, ok = pumpUntil(frame, "Path 1: 2-of-3", 16); !ok || st.list.Wrapper != md.ComposeTr {
		t.Errorf("control: Taproot was not accepted (%v).\nLast frame: %q", st.list.Wrapper, got)
	}
}

// TestComposerKeepRowRefusesAnImpossibleScript is the same rule on the way out:
// a script picked there is judged when the holder keeps the paths, because a
// template of that script is still a legal choice.
func TestComposerKeepRowRefusesAnImpossibleScript(t *testing.T) {
	w := newComposerWalk(t)
	w.template(2) // simple-timelocked-inheritance, two paths
	w.at("Path 2: 1 key")
	w.back()
	w.at("Start from?")
	w.back()
	w.at("Which script?")
	w.take(2) // Segwit -> Legacy (sh)
	w.at("Start from?")
	w.take(0) // Keep my paths
	w.at("Legacy wrappers hold")
	w.take(0)
	w.at("Start from?")
	w.take(1) // plain-multisig, below the kept row
	w.replace()
	w.at("Path 1: 2-of-3")
}
