package gui

import (
	"slices"
	"strings"

	"seedhammer.com/md"
)

const exampleHashTitle = "Example Hash"

const exampleHashBody = "This wallet policy (md1) has a hash that is only an example, every byte a8. " +
	"Nobody has its preimage, so the path with that hash can never be spent. " +
	"The other paths are not touched."

const noKeyTitle = "Check This Card"

// loadedCardsGate warns, once for each md1 card of cards, of a path that needs
// no signature (md.NoKeyWarning) and of the vectors' example hash
// (composerIsExampleHash) under any kind. It stands before the first address and
// the first plate of every road that takes a card made elsewhere, and it refuses
// nothing: a wallet that exists may need its plate cut again. It is false on
// Back. The composer names a path without a key in its own words and never makes
// a card with the example hash. A card that does not decode is the caller's to
// refuse.
func loadedCardsGate(ctx *Context, th *Colors, cards []bundleCard) bool {
	policies := 0
	for _, c := range cards {
		if c.kind == cardMD1 {
			policies++
		}
	}
	for _, c := range cards {
		if c.kind != cardMD1 {
			continue
		}
		var which []string
		if policies > 1 {
			if name, err := walletNameLine(c.strings); err == nil {
				which = []string{"", name}
			}
		}
		if w := md.NoKeyWarning(c.strings); w != nil && !composerReadScreen(ctx, th, noKeyTitle, append(w, which...)) {
			return false
		}
		locks, err := md.HashLocksChunks(c.strings)
		if err != nil || !slices.ContainsFunc(locks, composerIsExampleHash) {
			continue
		}
		showNotice(ctx, th, exampleHashTitle, strings.Join(append([]string{exampleHashBody}, which...), "\n"))
	}
	return true
}
