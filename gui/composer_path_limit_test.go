package gui

import (
	"seedhammer.com/md"
	"testing"
)

func TestComposerPathLimit(t *testing.T) {
	for _, w := range []md.ComposeWrapper{md.ComposeSh, md.ComposeShWsh, md.ComposeWsh, md.ComposeTr} {
		for _, n := range []int{0, 1, md.ComposeMaxPaths} {
			want := n == 0 || n == 1 && (w == md.ComposeWsh || w == md.ComposeTr)
			if composerCanAddPath(md.PathList{Wrapper: w, Paths: make([]md.SpendPath, n)}) != want {
				t.Errorf("wrapper %v with %d paths: want add=%t", w, n, want)
			}
		}
	}
}
