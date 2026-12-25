package gui

import (
	"testing"
	"testing/synctest"
	"time"
)

// TestComposerLeavingAsksFirst (F-519): Back out of a composition that holds
// something lost its paths and hashlock phrases with no question. The last Back
// asks, Back on the question stays with everything intact, and a held button
// leaves. TestComposerBackAtTheWrapperPickerLeavesTheComposer keeps the other
// half: with nothing entered nothing is asked.
//
// MUTATION: drop composerLeaveGuard from composerStartStep.
func TestComposerLeavingAsksFirst(t *testing.T) {
	assertModalBodyFits(t, "the F-519 question", confirmWarningBody, composerConfirmBody(composerCopyLeave()))
	synctest.Test(t, func(t *testing.T) {
		w := newComposerWalk(t)
		w.template(1)
		w.at("Path 1: 2-of-3")
		leave := func() {
			w.back()
			w.at("Start from?")
			w.back()
			w.at("Which script?")
			w.back()
			w.at("YOUR POLICY WILL BE LOST")
		}
		leave()

		// Back on the question: still here, still composed.
		w.back()
		w.at("Which script?")
		w.take(0)
		w.at("Start from?")
		w.take(0)
		w.at("Path 1: 2-of-3")

		leave()
		press(&w.ctx.Router, Button3)
		w.frame()
		time.Sleep(confirmDelay)
		for i := 0; i < 12 && !*w.done; i++ {
			w.frame()
		}
		if !*w.done {
			t.Error("a held button on the question did not leave the composer")
		}
	})
}

// TestComposerHoldsSomething: each thing leaving would lose earns the question
// by itself.
func TestComposerHoldsSomething(t *testing.T) {
	empty := func() *composerState { return &composerState{reg: &seedRegistry{}} }
	if composerHoldsSomething(empty()) {
		t.Error("an empty composition asks before it is left")
	}
	paths := empty()
	paths.list.Paths = composerTwoPathList().Paths
	held := empty()
	composerHoldHashlockMaterial(held, composerTestLock([32]byte{1}), hashlockMaterial{})
	seed := empty()
	seed.sources = []composerSource{{kind: composerSourceSeed}}
	for name, st := range map[string]*composerState{"paths": paths, "hashlock phrase": held, "typed seed": seed} {
		if !composerHoldsSomething(st) {
			t.Errorf("a composition holding only a %s is left without a question", name)
		}
	}
	record := empty()
	record.sources = []composerSource{{kind: composerSourceKey}}
	if composerHoldsSomething(record) {
		t.Error("a payload record is still in the payload after leaving, and is no reason to ask")
	}
}

func TestComposerBackKeepsPathsOnReplacement(t *testing.T) {
	assertModalBodyFits(t, "the F-524 question", confirmWarningBody, composerConfirmBody(composerCopyReplacePaths()))
	synctest.Test(t, func(t *testing.T) {
		w := newComposerWalk(t)
		w.template(1)
		w.at("Path 1: 2-of-3")
		w.back()
		w.at("Start from?")
		click(&w.ctx.Router, Up, Button3)
		w.at("YOUR PATHS WILL BE REPLACED")
		w.back()
		w.at("Start from?")
		w.take(0)
		w.at("Path 1: 2-of-3")
	})
}
