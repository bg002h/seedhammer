package gui

import (
	"fmt"

	"seedhammer.com/md"
)

// The six named archetypes of SPEC_wallet_policy_composer.md §4d, as
// md.PathList shapes the operator can start from instead of a blank list.
//
// NOTHING NORMATIVE IS DECIDED HERE (CLAUDE.md's Rust-primary rule). Every
// shape below is transcribed from the primary's own exported vector, produced
// by `md compose --preset <name>` on descriptor-mnemonic main at 1dc8d409
// (F-453 / plan S0b), and gui/composer_presets_test.go compares the chunks
// md.Compose builds from each entry against the vendored
// md/testdata/vectors/keyed_compose_preset_<archetype>.phrase.txt. If they
// ever differ, the VECTOR wins and this table changes.
//
// THE PARAMETERS ARE THE VECTORS' PARAMETERS, VERBATIM, but for one: the block
// height of decaying-multisig is typed by the person (see its entry). That is
// S0b's ruling rather than a test corpus's accident: the smallest legal shape of
// each archetype is the honest starter on a device whose only editor is a
// scroll wheel, and a wider tier is one edit away while a shape the operator
// did not intend is not. The invocation each entry reproduces is named on it.
//
// THE TWO WRAPPERS SHARE ONE TABLE, because the origins are already
// wrapper-derived: md.DefaultOrigin(w, account) is m/48'/0'/<account>'/<script
// type>' and ComposeWrapper.ScriptType() supplies 2 for wsh and 3 for tr,
// which is exactly the difference between the five wsh templates'
// 48'/0'/<i>'/2' and the tr template's 48'/0'/<i>'/3'. So an archetype is
// built once, at the wrapper it is asked for, and no origin is hardcoded.

// composerPreset is one offered archetype: the label the operator picks and
// the path list it seeds the shape flow with.
type composerPreset struct {
	name string
	list md.PathList
}

// composerPresetKeys is k-of-n over fresh slots, sorted -- the form every
// preset uses. §5's lowering decides whether a position emits sortedmulti or
// a bare multi; asking for sorted here and being LOWERED to multi is not the
// unsorted choice §8b warns about, which is why every entry below sets it.
func composerPresetKeys(k, n uint8) *md.KeySet { return &md.KeySet{K: k, N: n, Sorted: true} }

func composerPresetOlder(blocks uint32) *md.Lock {
	return &md.Lock{Kind: md.LockOlderBlocks, Value: blocks}
}

func composerPresetAfter(height uint32) *md.Lock {
	return &md.Lock{Kind: md.LockAfterHeight, Value: height}
}

// composerPresetDigest is the digest keyed_compose_preset_hashlock_gated
// carries. It is READ OFF THE VECTOR, never typed from memory: a hashlock
// whose preimage nobody holds is a path that can never be spent, so the one
// value here that an operator cannot check by eye is the one pinned hardest.
func composerPresetDigest() *md.HashLock {
	var d [32]byte
	for i := range d {
		d[i] = 0xa8
	}
	// sha256: the preset's fixture has always meant that, and §6's producer
	// rule keeps the sha256 form byte-identical to what shipped.
	h, ok := md.NewHashLock(md.KindSha256, d[:])
	if !ok {
		panic("gui: composerPresetDigest: 32 bytes is sha256's width")
	}
	return h
}

// composerIsExampleHash reports whether h is the vectors' example, every byte
// 0xa8, under any kind. Nobody has a preimage of it, so a path that carries it
// can never be spent, whether the template brought it or a person typed it.
func composerIsExampleHash(h *md.HashLock) bool {
	if h == nil {
		return false
	}
	for _, b := range h.Digest() {
		if b != 0xa8 {
			return false
		}
	}
	return true
}

// composerHeightMissing reports a path whose block height the person still has
// to type. The codec refuses height 0, so it can never be composed as it is.
func composerHeightMissing(p md.SpendPath) bool {
	return p.Lock != nil && p.Lock.Kind == md.LockAfterHeight && p.Lock.Value == 0
}

// composerBlocksPerDay is a day at 600 seconds a block, the figure every wait
// on this device is shown with.
const composerBlocksPerDay = 144

// composerOpens is how many seconds after the payload was packed a path with
// lock l opens for a coin that arrives at that moment, at 600 seconds a block.
// It is false for a date or height that the payload gives nothing to count
// from.
func composerOpens(l *md.Lock, b composerBound) (uint64, bool) {
	if l == nil {
		return 0, true
	}
	v := l.Value
	switch l.Kind {
	case md.LockOlderBlocks:
		return uint64(v) * 600, true
	case md.LockOlderUnits:
		return uint64(v) * 512, true
	case md.LockAfterTime:
		return uint64(v - min(v, b.seconds)), b.hasBound
	case md.LockAfterHeight:
		return uint64(v-min(v, b.height)) * 600, b.hasHeight
	}
	return 0, false
}

// composerAsksHeightOf reports whether idx is the path that must open after all
// the others. A height on any other path is the person's own and is held to
// nothing: "after the other paths" would be untrue of it.
func composerAsksHeightOf(st *composerState, idx int) bool {
	return st.asksHeight && idx == composerLastPath(st)
}

// composerNotCounted is why path idx may not carry l, or "". In a wallet that
// came from decaying-multisig every path carries only a lock that the payload
// lets the device count: a wait always, a date beside a time, a block height
// beside a height. So the order of the paths is always known.
func composerNotCounted(st *composerState, idx int, l *md.Lock) string {
	if _, ok := composerOpens(l, st.bound); ok || !st.asksHeight {
		return ""
	}
	return composerCopyNotCounted(idx+1, composerAsksHeightOf(st, idx), l.Kind)
}

// composerEarliestHeight is the rule for the height that decaying-multisig
// asks for: the first block height path idx may carry, or false when nothing
// bounds it. The path must open at least a day after every other path opens for
// a coin that arrives at the payload's height. Without that height it takes none
// (composerNotCounted). The block can be past composerHeightCeiling; then there
// is none to name.
func composerEarliestHeight(st *composerState, idx int) (uint64, bool) {
	if !composerAsksHeightOf(st, idx) || !st.bound.hasHeight {
		return 0, false
	}
	var latest uint64 // seconds from the payload until the last of the others opens
	for i, p := range st.list.Paths {
		if i != idx {
			opens, _ := composerOpens(p.Lock, st.bound) // a height comes with a time
			latest = max(latest, opens)
		}
	}
	return uint64(st.bound.height) + (latest+599)/600 + composerBlocksPerDay, len(st.list.Paths) > 1
}

// composerLastPath is the index of the path whose lock the template left to the
// person, or of the list's last path once that one was removed.
func composerLastPath(st *composerState) int {
	if st.lastPath > 0 {
		return st.lastPath - 1
	}
	return len(st.list.Paths) - 1
}

// composerLastPathQuestion is what Done asks when the person gave the last path
// no lock, a wait or a date, or "" when there is nothing to ask: the path opens
// at least a day after every other one, as composerEarliestHeight wants of a
// height. A height is held to that rule and never asked about here. Done has
// refused every lock that cannot be counted before (composerTemplateRefusal).
func composerLastPathQuestion(st *composerState) string {
	last := composerLastPath(st)
	if !st.asksHeight || last < 0 {
		return ""
	}
	p := st.list.Paths[last]
	if p.Lock != nil && p.Lock.Kind == md.LockAfterHeight {
		return ""
	}
	opens, _ := composerOpens(p.Lock, st.bound)
	for i, other := range st.list.Paths {
		if after, _ := composerOpens(other.Lock, st.bound); i != last && opens < after+composerBlocksPerDay*600 {
			return composerCopyLastPathEarly(last+1, p)
		}
	}
	return ""
}

// composerHeightConfirmation is what a yes to the height l of path idx was
// given to: that height, and who spends from it on. The yes is void once the
// path has other keys. The other paths' locks are no part of it, because
// composerEarliestHeight compares them.
func composerHeightConfirmation(st *composerState, idx int, l md.Lock) string {
	keys := st.list.Paths[idx].Keys
	if keys == nil {
		return fmt.Sprintf("%d without a key", l.Value)
	}
	return fmt.Sprintf("%d for %d of %d", l.Value, keys.K, keys.N)
}

// composerTemplateRefusal says why the list still cannot be cut because of what
// a template left to the person, or "". Done asks it, and so does
// composerCompose, which every address and every plate comes from.
func composerTemplateRefusal(st *composerState) string {
	for i, p := range st.list.Paths {
		if body := composerNotCounted(st, i, p.Lock); body != "" {
			return body
		}
		earliest, bounded := composerEarliestHeight(st, i)
		bounded = bounded && p.Lock != nil && p.Lock.Kind == md.LockAfterHeight
		switch {
		case bounded && earliest > composerHeightCeiling:
			return composerCopyRefuseNoHeightLateEnough(i + 1)
		case composerHeightMissing(p):
			return composerCopyRefuseNoHeight(i + 1)
		case composerIsExampleHash(p.Hash):
			return composerCopyRefuseExampleHash(i + 1)
		case bounded && uint64(p.Lock.Value) < earliest:
			return composerCopyRefuseHeightOrder(i+1, p.Lock.Value, earliest)
		}
	}
	return ""
}

// composerPresets returns the archetypes offered under w (§4d).
//
// All six under wsh and tr. Under sh and sh(wsh), plain k-of-n ALONE, because
// §4e admits nothing else there -- offering a shape the wrapper refuses turns
// a menu into a refusal the operator meets only after choosing.
func composerPresets(w md.ComposeWrapper) []composerPreset {
	// plain-multisig, `md compose --preset plain-multisig,2of3`:
	//   wsh(sortedmulti(2,@0,@1,@2))
	plain := composerPreset{"plain-multisig", md.PathList{Wrapper: w, Paths: []md.SpendPath{
		{Keys: composerPresetKeys(2, 3)},
	}}}
	if w == md.ComposeSh || w == md.ComposeShWsh {
		return []composerPreset{plain}
	}
	return []composerPreset{
		plain,
		// simple-timelocked-inheritance,
		// `--preset simple-timelocked-inheritance,older=26280`:
		//   wsh(or_i(pkh(@0),and_v(v:pkh(@1),older(26280))))
		{"simple-timelocked-inheritance", md.PathList{Wrapper: w, Paths: []md.SpendPath{
			{Keys: composerPresetKeys(1, 1)},
			{Keys: composerPresetKeys(1, 1), Lock: composerPresetOlder(26280)},
		}}},
		// kofn-recovery, `--preset kofn-recovery,2of3,older=26280`:
		//   tr(NUMS,{multi_a(2,@0,@1,@2),and_v(v:pk(@3),older(26280))})
		{"kofn-recovery", md.PathList{Wrapper: w, Paths: []md.SpendPath{
			{Keys: composerPresetKeys(2, 3)},
			{Keys: composerPresetKeys(1, 1), Lock: composerPresetOlder(26280)},
		}}},
		// tiered-recovery, `--preset tiered-recovery,2of2,1of2,older=26280`:
		//   wsh(or_d(multi(2,@0,@1),and_v(v:multi(1,@2,@3),older(26280))))
		{"tiered-recovery", md.PathList{Wrapper: w, Paths: []md.SpendPath{
			{Keys: composerPresetKeys(2, 2)},
			{Keys: composerPresetKeys(1, 2), Lock: composerPresetOlder(26280)},
		}}},
		// hashlock-gated,
		// `--preset hashlock-gated,older=26280,sha256=a8..a8`:
		//   wsh(or_i(and_v(v:pkh(@0),sha256(a8..)),and_v(v:pkh(@1),older(26280))))
		{"hashlock-gated", md.PathList{Wrapper: w, Paths: []md.SpendPath{
			{Keys: composerPresetKeys(1, 1), Hash: composerPresetDigest()},
			{Keys: composerPresetKeys(1, 1), Lock: composerPresetOlder(26280)},
		}}},
		// decaying-multisig, `--preset decaying-multisig,2of2,1of1,
		// older1=13140,older2=26280,after=1000000`:
		//   wsh(or_i(and_v(v:multi(2,@0,@1),older(13140)),
		//        or_i(and_v(v:pkh(@2),older(26280)),
		//             and_v(v:pkh(@3),after(1000000)))))
		// older1 locks the FIRST (primary) tier: the primary tier does not
		// spend immediately, which is the whole of "decaying".
		//
		// THE HEIGHT IS NOT THE VECTOR'S. A fixed block comes closer every day,
		// and from the day it lies before the waits, the last key alone opens
		// first. It starts at 0, which means "to be typed" (composerHeightMissing).
		{"decaying-multisig", md.PathList{Wrapper: w, Paths: []md.SpendPath{
			{Keys: composerPresetKeys(2, 2), Lock: composerPresetOlder(13140)},
			{Keys: composerPresetKeys(1, 1), Lock: composerPresetOlder(26280)},
			{Keys: composerPresetKeys(1, 1), Lock: composerPresetAfter(0)},
		}}},
	}
}

// composerPresetPick offers the archetypes legal under w. §7b's step is
// "Wrapper -> preset or blank -> paths", so this sits between
// composerWrapperPick and composerShapeFlow.
//
// S4 walk W-1 (2026-09-02, on the device): the blank route used to be the
// Back key alone. An operator who wanted their own shape saw six presets and
// no way forward, and the one key that worked was the one they expected to go
// backwards. So the blank route is now a ROW, and the first one: the default
// selection commits to nothing. Back here now means back, to the wrapper
// choice, and the caller does that.
//
// THE BLANK ROW STARTS EMPTY, EVERY TIME (F-524). This screen is reached a
// second time, by Back out of the path list, and there the blank row used to
// mean "leave my paths alone" -- so after a template it opened that template's
// paths under the name "Build my own paths". The two meanings are two rows
// now. `have` says there are paths to keep; the keep row is then offered and
// is the one the screen opens on, so an operator who came here by pressing
// Back and goes forward again still loses nothing (W-6).
//
// `replace` is false for the keep row alone.
const (
	composerPresetBlankRow = "Build my own paths"
	composerPresetKeepRow  = "Keep my paths"
)

func composerPresetPick(ctx *Context, th *Colors, w md.ComposeWrapper, have bool) (list md.PathList, replace, ok bool) {
	presets := composerPresets(w)
	choices := make([]string, 0, len(presets)+2)
	choices = append(choices, composerPresetBlankRow)
	initial := 0
	if have {
		initial = len(choices)
		choices = append(choices, composerPresetKeepRow)
	}
	first := len(choices)
	for _, p := range presets {
		choices = append(choices, p.name)
	}
	cs := &ChoiceScreen{Title: "New policy", Lead: "Start from?", Choices: choices, Initial: initial}
	sel, ok := cs.Choose(ctx, th)
	switch {
	case !ok:
		return md.PathList{Wrapper: w}, false, false
	case sel >= first:
		return presets[sel-first].list, true, true
	default:
		// The blank list, which the keep row's caller does not read.
		return md.PathList{Wrapper: w}, choices[sel] == composerPresetBlankRow, true
	}
}
