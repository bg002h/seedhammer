package gui

import (
	"slices"

	"seedhammer.com/md"
)

const exampleHashTitle = "Example Hash"

const exampleHashBody = "This wallet policy (md1) has a hash that is only an example, every byte a8. " +
	"Nobody has its preimage, so the path with that hash can never be spent. " +
	"The other paths are not touched."

// showExampleHashNotices warns, once for each md1 card of cards that has the
// vectors' example hash (composerIsExampleHash) under any kind. It stands before
// the first address and the first plate of every road that takes a card made
// elsewhere, and it refuses nothing: a wallet that exists may need its plate cut
// again. The composer never makes such a card (composerTemplateRefusal). A card
// that does not decode is the caller's to refuse.
func showExampleHashNotices(ctx *Context, th *Colors, cards []bundleCard) {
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
		locks, err := md.HashLocksChunks(c.strings)
		if err != nil || !slices.ContainsFunc(locks, composerIsExampleHash) {
			continue
		}
		body := exampleHashBody
		if policies > 1 { // say which
			if name, err := walletNameLine(c.strings); err == nil {
				body += "\n\n" + name
			}
		}
		showNotice(ctx, th, exampleHashTitle, body)
	}
}
