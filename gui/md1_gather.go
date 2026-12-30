package gui

import (
	"encoding/hex"
	"errors"
	"fmt"
	"image"

	"seedhammer.com/gui/assets"
	"seedhammer.com/gui/op"
	"seedhammer.com/gui/widget"
	"seedhammer.com/md"
	"seedhammer.com/sysw"

	"strings"
)

// md1Gatherer accumulates md1 chunk strings toward a complete set. A near-clone
// of mk1Gatherer (gui/mk1_inspect.go:48-83): the only difference is the parser
// (md.ParseChunkHeader vs mk.ParseHeader) and the single/chunked discriminator
// (md.ParseChunkHeader returns Chunked=false for a single md1, which the
// !h.Chunked guard treats as foreign once primed). Pure (no GUI/NFC) so it is
// unit-tested directly.
type md1Gatherer struct {
	set    map[int]string
	total  int
	setID  uint32
	primed bool
	// refusedVersion: the wire version the last gatherUnsupportedVersion
	// chunk declared, for the operator message.
	refusedVersion uint8
	// unread: the sentence for that chunk.
	unread string
}

func (g *md1Gatherer) unreadText() string { return g.unread }

func (g *md1Gatherer) offer(s string) gatherStatus {
	h, err := md.ParseChunkHeader(s)
	if err != nil {
		if v, ok := md1VersionRefusal(err); ok {
			g.refusedVersion = v
			g.unread = md1VersionMessage(v)
			return gatherUnsupportedVersion
		}
		return gatherIgnored
	}
	if !g.primed {
		// A single (non-chunked) md1 cannot prime a chunk set — there is nothing
		// to gather. Treat it as not-an-md1-chunk so the gather flow ignores it.
		if !h.Chunked {
			return gatherIgnored
		}
		g.set = map[int]string{}
		g.total = h.TotalChunks
		g.setID = h.ChunkSetID
		g.primed = true
	} else if !h.Chunked || h.ChunkSetID != g.setID || h.TotalChunks != g.total {
		return gatherForeign
	}
	if _, ok := g.set[h.ChunkIndex]; ok {
		return gatherDup
	}
	g.set[h.ChunkIndex] = s
	return gatherAdded
}

func (g *md1Gatherer) complete() bool { return g.primed && len(g.set) == g.total }

// isPrimed is chunkSink's half of F-76's payload priming: syswPrimeCard refuses
// to feed an unprimed gatherer, because an unprimed one adopts whatever chunk
// set it is offered first.
func (g *md1Gatherer) isPrimed() bool { return g.primed }

// collected returns the gathered chunk strings in ascending ChunkIndex order
// (0..total-1), deterministically — NEVER Go's randomized map-iteration order.
// The deterministic comparator (bundle.Verify) compares md1 positionally against
// the index-ordered derived side (md.split emits index order), so a random
// readback order would FALSE-FAIL a correct backup. collected() is only ever
// called after complete() (md1_gather.go:76,140; bundle.go:234), which requires
// every index 0..total-1 present, so each lookup is populated (no "" gaps).
func (g *md1Gatherer) collected() []string {
	out := make([]string, 0, len(g.set))
	for i := 0; i < g.total; i++ {
		out = append(out, g.set[i])
	}
	return out
}

// md1GatherFlow collects a complete md1 chunk set — from the LOADED PAYLOAD
// first, then via NFC — starting from the first scanned chunk, then reassembles
// + expands + displays it. It owns its own scanner goroutine (a near-clone of
// mk1GatherFlow, gui/mk1_inspect.go; the completion action differs). On
// completion it hands off to gatheredDescriptorFlow. Returns true if a complete
// set was processed, false on Back.
//
// F-76: the payload is tried BEFORE the reader because a payload-derived card
// has no tags to tap. When the payload carries the rest of the set the flow
// never draws a scan screen at all; when it does not, the reader path is
// exactly what it was.
func md1GatherFlow(ctx *Context, th *Colors, first string) bool {
	g := &md1Gatherer{}
	// first came from a chunked md1 mdmkText; it primes the set -- unless its
	// version is one this firmware does not read, when there is no set to
	// gather and "Captured 0 of 0" would be a screen about nothing.
	if g.offer(first) == gatherUnsupportedVersion {
		showError(ctx, th, "md1 descriptor", g.unread)
		return false
	}
	msg := syswPrimeCard(ctx, g)
	if g.complete() {
		gatheredDescriptorFlow(ctx, th, g.collected())
		return true
	}
	// No reader in this build (Refugium plan F7 §4.2): the payload was the
	// only source, and it did not finish the set. Say so once and return.
	if !ctx.scanOffered() {
		if msg != "" {
			showError(ctx, th, "Inspect descriptor", msg)
		}
		showError(ctx, th, "Inspect descriptor", chunkGatherRefusal(len(g.set), g.total))
		return false
	}
	// One loop, one shape, one backoff -- see startScanner (F-126). A nil
	// reader is handled there and yields a channel that never delivers.
	scans, stopScanner := startScanner(ctx, ctx.nfcReader())
	defer stopScanner()
	backBtn := &Clickable{Button: Button1}
	dims := ctx.Platform.DisplaySize()
	for !ctx.Done {
		if backBtn.Clicked(ctx) {
			return false
		}
		select {
		case scan := <-scans:
			if s, ok := scan.Object.(mdmkText); ok {
				switch g.offer(string(s)) {
				case gatherAdded:
					msg = ""
					if g.complete() {
						gatheredDescriptorFlow(ctx, th, g.collected())
						return true
					}
				case gatherForeign:
					msg = "Different descriptor - rescan the right chunks."
				case gatherDup:
					msg = "Already captured that chunk."
				case gatherIgnored:
					msg = "Not an md1 descriptor chunk."
				case gatherUnsupportedVersion:
					msg = g.unread
				}
			}
		default:
		}
		lines := []string{fmt.Sprintf("Captured %d of %d.", len(g.set), g.total), "Scan the next chunk."}
		if msg != "" {
			lines = append(lines, msg)
		}
		lineWidth := bodyTextWidth(dims)
		y := leadingSize + 8
		body := make([]op.Op, 0, len(lines))
		for _, ln := range lines {
			lbl, sz := widget.Labelw(&ctx.B, ctx.Styles.body, lineWidth, th.Text, ln)
			body = append(body, lbl.Offset(image.Pt((dims.X-sz.X)/2, y)))
			y += sz.Y + 6
		}
		titleOp, _ := layoutTitle(ctx, dims.X, th.Text, "Inspect descriptor")
		nav, _ := layoutNavigation(&ctx.B, th, dims, []NavButton{
			{Clickable: backBtn, Style: StyleSecondary, Icon: assets.IconBack},
		}...)
		frameOps := append([]op.Op{nav, titleOp}, body...)
		frameOps = append(frameOps, op.Color(&ctx.B, th.Background))
		ctx.Frame(op.Layer(frameOps...))
	}
	return false
}

// gatheredDescriptorFlow is the gather-completion handler (D6). ALL work that
// could allocate — reassemble, integrity-check, expand, build the
// *bip380.Descriptor — happens HERE, before entering the alloc-gated
// DescriptorScreen. It never runs per-frame.
//
// Routing:
//   - csid mismatch (errors.Is ErrChunkSetIDMismatch, R0-C1) → a distinct
//     "chunks don't match" error.
//   - any other decode/reassemble error → a generic decode error.
//   - expandOK → the full descriptor display + address-verify (descriptorFlow).
//   - expandTemplateOnly (D3, no xpubs) → read-only template display.
//   - expandUnsupported (D2/D5, non-bip380 shape) → a clear "complex policy —
//     display only" notice, then the read-only template display.
func gatheredDescriptorFlow(ctx *Context, th *Colors, collected []string) {
	tpl, keys, err := md.ExpandWalletPolicyChunks(collected)
	if err != nil {
		switch {
		case errors.Is(err, md.ErrChunkSetIDMismatch):
			showError(ctx, th, "Inspect descriptor", "Chunks don't match - mixed or tampered set.")
		default:
			showError(ctx, th, "Inspect descriptor", unreadCardOr(err, "Can't decode this descriptor set."))
		}
		return
	}
	if !loadedCardsGate(ctx, th, []bundleCard{{kind: cardMD1, strings: collected}}) {
		return
	}
	// THE REUSE IS ANNOUNCED BEFORE THE ROUTING, not inside one arm of it
	// (review I-2). It is a fact about the CARD; which arm renders the card is
	// a fact about this device. Putting it in the expandUnsupported arm alone
	// left the KEYLESS repeated-seat template -- expandTemplateOnly -- going
	// straight to md1DisplayFlow with no modal, no header and no sentence, for
	// the very shape F-531 refuses.
	//
	// AND IT REPLACES "Complex policy - display only" for these cards, which
	// was the wrong sentence twice over: a sorted multisig is the simplest
	// shape this device renders, and the operator would read a device
	// limitation where there is a fact about their wallet.
	if body, ok := duplicateRefusalBody(collected, keys); ok {
		showError(ctx, th, "Inspect descriptor", body)
		md1DisplayFlow(ctx, th, tpl)
		return
	}
	desc, status := expandedToDescriptor(tpl, keys)
	switch status {
	case expandOK:
		// The built descriptor takes the whole admission, like a scanned one
		// (sh-scan-door-other-conjuncts-audit). Refused: say why and show the
		// card only, as for a reused key above.
		if r := sysw.AdmitDescriptor(desc); r != sysw.Admitted {
			if text := descriptorRefusalText(r, desc); text != "" {
				showError(ctx, th, "Wallet refused", text)
			}
			md1DisplayFlow(ctx, th, tpl)
			return
		}
		descriptorFlow(ctx, th, desc)
	case expandTemplateOnly:
		md1DisplayFlow(ctx, th, tpl)
	default: // expandUnsupported
		// STAGE 4: "display only" is no longer true for every complex policy.
		// A taproot script tree and a wsh miniscript policy now derive real
		// addresses (complexAddressSource), so ask before asserting — the error
		// screen below is reserved for the shapes that genuinely cannot.
		//
		// The order matters: no "display only" flashes past first. Telling an
		// operator a capability is missing and then offering it is worse than
		// either, because the sentence they remember is the refusal.
		//
		// Two slots with one key get no addresses here either, in the words of
		// Engrave Wallet Policy; the simple shapes are asked by AdmitDescriptor.
		if text := duplicateSeatText(tpl, keys); text != "" {
			showError(ctx, th, "Wallet refused", text)
			md1DisplayFlow(ctx, th, tpl)
			return
		}
		if at, ok := complexAddressSource(collected, keys); ok {
			md1PolicyFlow(ctx, th, tpl, policyIDHeader(collected), at)
			return
		}
		showError(ctx, th, "Inspect descriptor", "Complex policy - display only.")
		md1DisplayFlow(ctx, th, tpl)
	}
}

// duplicateRefusalBody is the modal text for a card that reuses a key slot, or
// !ok when it does not.
//
// TWO SENTENCES WHEN THERE ARE KEYS, ONE WHEN THERE ARE NOT. The refusal
// sentence explains a MISSING address, and a keyless template was never going
// to have one -- saying the device declines to derive would name a cause that
// is not the operative one. The warning is owed either way.
func duplicateRefusalBody(collected []string, keys []md.ExpandedKey) (string, bool) {
	slot, kind, err := md.DuplicateKeySlotChunks(collected)
	if err != nil || kind == md.DuplicateNone {
		return "", false
	}
	body := composerCopyDuplicateKeys(slot, kind)
	if len(keys) > 0 && allSlotsHaveXpub(keys) {
		body += " " + composerCopyNoAddressesDuplicateKeys()
	}
	return body, true
}

// policyIDHeader labels the wallet id this screen is showing, or returns nothing
// if it cannot be computed.
//
// NAMING WHICH ID IT IS, is the whole point (plan D2 + D4). Two ids exist for
// one policy: the descriptor TEMPLATE id is key-stable, and the POLICY id is
// key-dependent. An operator comparing an unlabelled 32-hex string against a
// coordinator has no way to tell which one they are looking at, and a mismatch
// between the two reads as a corrupted backup rather than as two different
// questions. This screen has real xpubs by construction (complexAddressSource
// refuses without them), so the key-dependent one is the one that answers "is
// this MY wallet".
func policyIDHeader(collected []string) []string {
	var out []string
	// NO DUPLICATE-KEY WARNING HERE EITHER (review I-1). This header is built
	// only inside `if at, ok := complexAddressSource(...); ok`, and that gate
	// now refuses every duplicate, so the F-514 block here could not fire. The
	// card is stopped by the modal above, before this screen is reached at all.
	if id, err := md.WalletPolicyIdChunks(collected); err == nil {
		out = append(out, "Policy id: "+hex.EncodeToString(id[:]))
	}
	return out
}

// wrapWords breaks a sentence on spaces so no word is split, falling back to a
// hard cut for a single word longer than the width.
//
// It exists because the screens that page long text do it differently: the
// consent screens word-wrap, md1PolicyFlow hard-chunks at 20 bytes for ids and
// addresses. A sentence handed to the second one comes out in fragments.
func wrapWords(s string, width int) []string {
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		for len(word) > width {
			if line != "" {
				out = append(out, line)
				line = ""
			}
			out = append(out, word[:width])
			word = word[width:]
		}
		switch {
		case line == "":
			line = word
		case len(line)+1+len(word) <= width:
			line += " " + word
		default:
			out = append(out, line)
			line = word
		}
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}
