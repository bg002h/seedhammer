package gui

import (
	"fmt"
	"image"
	"strings"

	"seedhammer.com/backup"
	"seedhammer.com/codex32"
	"seedhammer.com/engrave"
	"seedhammer.com/font/sh"
	"seedhammer.com/gui/assets"
	"seedhammer.com/gui/op"
	"seedhammer.com/gui/widget"
	"seedhammer.com/sysw"
)

// bundleFlow is the engraveBundle program: gather a bundle of PUBLIC md1/mk1
// cards over NFC (Phase 1), review/confirm them (Phase 2), then engrave all
// cards' plates verbatim with cross-card guidance + a set-level abort (Phase 3,
// Task 4). The device analogue of host `me bundle`.
//
// SECURITY SPINE: md1/mk1 are PUBLIC → NFC-gathered. An ms1 (codex32 secret) is
// REFUSED in this channel (hand-typed only); a single mk1 is refused (malformed,
// no integrity). No secret is ever gathered, displayed, or engraved.
func bundleFlow(ctx *Context, th *Colors) {
	// THE KIT DOOR (SPEC_systemwide_payloads.md 14e). With a loaded payload that
	// offers a kit the gather flow below is never reached: an eligible kit opens
	// the kit list at once (no "Cards from where?"), a refused one shows "Kit
	// Refused" and returns to the carousel. A payload with no mr1 candidate, or
	// none loaded, falls through to the gather flow exactly as before.
	if kit := kitCards(ctx.sysw); kit.offers {
		if !kit.eligible {
			kitRefusedScreen(ctx, th, kit)
			return
		}
		kitListFlow(ctx, th)
		return
	}
	// The payload's cards are offered ONCE, before gathering, and then the
	// operator continues scanning as usual — the bundle is a SET, and the offer
	// adds to it rather than closing it.
	//
	// EVERY md1/mk1 RECORD, not the first (F-76). This said "a payload card" and
	// seeded exactly one record, so a payload holding all six chunks of one good
	// card reached the screen below as `md1 descriptors: 0` — measured. The
	// records still arrive through the same offer() a scanned card does.
	if bodies, ok := syswOfferCards(ctx, th, sysw.ClassMDMK, "Cards from where?"); ok {
		ctx.syswBundleSeeds = bodies
	}
	var gathered []bundleCard
	for {
		// Resumes with what was already scanned. Back at the review returns to
		// the gather WITH THE CARDS STILL ON IT; Back at the gather itself is
		// the first step and still leaves the program.
		cards, ok := bundleGatherFlowResume(ctx, th, "Engrave Bundle", gathered)
		if !ok {
			return // Back / empty bundle.
		}
		// The gather cannot drop one card, so a refused wallet ends the program.
		if text := cardsWalletRefusal(cards); text != "" {
			showError(ctx, th, "Engrave Bundle", text)
			return
		}
		// device-csid-warning Contract 3: notice modal at gather set completion.
		showBundleCSIDMismatchNotices(ctx, th, "Engrave Bundle", cards)
		chosen, ok := bundleChooseCards(ctx, th, "Engrave Bundle", cards)
		if !ok {
			// SUPERSEDED 2026-08-19. This used to read: "The gather flow starts a
			// fresh accumulator; the operator re-scans (mirrors single-card flows,
			// which also don't persist a half-built set across Back)." That was a
			// deliberate choice, justified by consistency with single-card flows
			// -- and it is what the "going back should lose nothing" directive
			// overrides. A Back meant to REVISIT the set discarded it.
			gathered = cards
			continue
		}
		cards = chosen
		bundleEngrave(ctx, th, "Engrave Bundle", cards, "", "")
		return
	}
}

// ─── Phase 1: gather ─────────────────────────────────────────────────────────

// bundleGatherScreen holds the gather UI state: the accumulator and the last
// per-scan feedback message. Its rendering + status-mapping are factored out
// (pure) so they are unit-tested without an NFC reader.
type bundleGatherScreen struct {
	g   *bundleGatherer
	msg string
	// hasReader is FeatureNFC for this machine. Every operator instruction on
	// this screen that names scanning is conditioned on it — see tally().
	hasReader bool
	// hasPayload is whether a loaded payload holds md1/mk1 records, so a card on
	// this screen COULD have come from it. It exists for the same reason
	// hasReader does: an instruction that names a route the operator does not
	// have is worse than no instruction. See bundlePendingMessage.
	hasPayload bool
}

// feedback maps a per-offer status to the operator message (R0-C1/C2). The ms1
// and single-mk1 refusals are explicit, never silent.
func (s *bundleGatherScreen) feedback(status bundleOfferStatus) string {
	switch status {
	case bundleRefusedMs1:
		return "Type the ms1 share on-device, never over NFC."
	case bundleRefusedSingleMK1:
		if !s.hasReader {
			return "Incomplete key card: the payload is missing some of its chunks."
		}
		return "Incomplete key card: scan all its chunks."
	case bundleCardComplete:
		return "Card added."
	case bundleAddedSingleMD1:
		return "Descriptor added."
	case bundleSameID:
		return "Different chunk, same set ID. Not added."
	case bundleDuplicate:
		return "Already captured that input."
	case bundleDropped:
		return "Not an md1/mk1 card."
	case bundleUnsupportedMD1Version:
		return md1VersionMessage(s.g.refusedMD1Version)
	case bundleUnread:
		return s.g.unread
	case bundleChunkProgress:
		// The tally counts whole cards only, so without this a chunk taken
		// changes nothing on the screen (F-583). The words are those of the
		// Inspect screens.
		if s.g.total == 0 {
			return ""
		}
		msg := fmt.Sprintf("Captured %d of %d.", s.g.have, s.g.total)
		if s.hasReader {
			msg += " Scan the next chunk."
		}
		return msg
	default:
		return ""
	}
}

// tally returns the running on-screen tally of verified cards by type.
//
// THE CLOSING LINE IS READER-AWARE (S1 fold, I2). It read "Scan a card, or
// Done." unconditionally, which is the prompt text spec P0 item 6 rules here;
// only the TITLE is S2's D-4 work.
//
// Keyed on FeatureNFC rather than on which flow is calling, because the property
// is about the MACHINE: on a reader-equipped unit scanning really is available
// and saying so is correct.
//
// CORRECTED 2026-08-15 (operator). This comment used to justify itself with
// "phase-1 hardware has no reader", and that was false: the SH2's ST25R3916 is
// soldered to every board (platform_sh2.go), so Features() reports FeatureNFC
// unconditionally and the reader-less wording reaches no machine an operator
// holds. What phase 1 actually changes is SCOPE — the payload and the keyboard
// are the primary data entries, and NFC is a later pass.
//
// The predicate is left keyed on FeatureNFC deliberately: it is TRUE of the
// hardware, it is the honest question to ask about a machine, and an operator
// who removes NFC does it with a knife — at which point a platform that learns
// to report the change gets the right wording for free. Scanning stays
// AVAILABLE and simply stops being the headline; the payload review that spec
// P0 item 6 requires is the primary surface, and it lands on both arms.
func (s *bundleGatherScreen) tally() []string {
	var nMD, nMK int
	for _, c := range s.g.cards {
		switch c.kind {
		case cardMD1:
			nMD++
		case cardMK1:
			nMK++
		}
	}
	closing := "Scan a card, or Done."
	if !s.hasReader {
		closing = "Done when you have reviewed these."
	}
	return []string{
		fmt.Sprintf("md1 descriptors: %d", nMD),
		fmt.Sprintf("mk1 keys: %d", nMK),
		closing,
	}
}

// bundleGatherFlow accumulates distinct verified cards via NFC, returning them
// on "Done adding cards" (Button3), or (nil,false) on Back or on the context
// being done. Those two are the ONLY (nil,false) returns in the function.
//
// PRESSING DONE ON AN EMPTY BUNDLE IS NOT ONE OF THEM, and this comment said it
// was until S6a step 8. bundleDoneEmpty shows an error screen and LOOPS back to
// the gatherer, so the operator carries on scanning rather than being dropped out
// of the program; bundleDonePending with nothing complete behind it does the same.
// The distinction is load-bearing rather than cosmetic -- an exit classification
// taking the old wording at face value would have argued a row on an exit that
// does not exist.
//
// It owns its own scanner goroutine (clone of mk1GatherFlow's shell). With
// testPlatform.NFCReader()==nil the goroutine doesn't run; the gatherer +
// review flow are driven directly in tests.
//
// `title` IS THE CALLER'S, and that is D-4's fix (SPEC §2.2). This gatherer has
// five call sites and only one of them is bundleFlow, so the hard-coded
// "Engrave Bundle" was a screen naming a different program to four of them —
// most visibly mid-way through authoring a wallet policy, where the operator has
// no reason to think they are engraving anything yet.
//
// A PARAMETER RATHER THAN A RENAME. "Engrave Bundle" is CORRECT for bundleFlow;
// renaming the shared default would have fixed one screen by breaking four. It
// is threaded to the two "Done" refusals as well, because one of them is
// reachable from Build (see bundleDonePending below) and a refusal titled for
// the wrong program is D-4 one screen deeper, where the operator is already
// stuck.
// bundleGatherFlow gathers from scratch. Every existing caller keeps this
// signature and this behaviour.
func bundleGatherFlow(ctx *Context, th *Colors, title string) ([]bundleCard, bool) {
	return bundleGatherFlowResume(ctx, th, title, nil)
}

// bundleGatherFlowResume gathers with `prev` already on the pile.
//
// Added 2026-08-19 for the operator directive "going back should lose nothing".
//
// Re-offering is how the systemwide-payload seeds already enter the gatherer, so
// resumed cards travel the SAME admission path as scanned ones rather than
// bypassing it: a card that would be refused on a fresh scan is still refused
// here.
func bundleGatherFlowResume(ctx *Context, th *Colors, title string, prev []bundleCard) ([]bundleCard, bool) {
	scr := &bundleGatherScreen{
		g:          &bundleGatherer{},
		hasReader:  ctx.nfcAvailable(),
		hasPayload: ctx.sysw != nil && ctx.sysw.has(sysw.ClassMDMK),
	}
	// A payload card enters through the SAME offer() every scanned card does,
	// so it is deduplicated, chunk-assembled and validated identically. A
	// separate insertion path would be a second way for a card to become part
	// of a bundle, and only one of them would have the checks.
	//
	// Fed in the order the caller supplies, and this loop reorders nothing. That
	// alone does NOT give record order downstream: a chunked card completes on
	// its LAST chunk, so `g.cards` is completion order and an interleaved
	// payload diverges. The Build path buys the guarantee upstream instead, by
	// grouping each card's chunks contiguously before setting syswBundleSeeds
	// (groupRecordsByCard, gui/multisig_build_payload.go). @N order is
	// identity-bearing (md/encode_multisig.go's ordering contract), so which
	// side of this seam owns the guarantee is worth being exact about.
	for _, c := range prev {
		for _, str := range c.strings {
			scr.g.offer(mdmkText(str))
		}
	}
	payloadNotice := ""
	for _, seed := range ctx.syswBundleSeeds {
		if seed == "" {
			continue
		}
		// A payload string this release does not read is named, not dropped;
		// the first one names the refusal (R16).
		if st := scr.g.offer(mdmkText(seed)); payloadNotice == "" && (st == bundleUnread || st == bundleUnsupportedMD1Version) {
			payloadNotice = scr.feedback(st)
			scr.msg = payloadNotice
		}
	}
	ctx.syswBundleSeeds = nil
	// One loop, one shape, one backoff -- see startScanner (F-126). A nil
	// reader is handled there and yields a channel that never delivers.
	scans, stopScanner := startScanner(ctx, ctx.nfcReader())
	defer stopScanner()
	backBtn := &Clickable{Button: Button1}
	doneBtn := &Clickable{Button: Button3, AltButton: Center}
	dims := ctx.Platform.DisplaySize()
	for !ctx.Done {
		if backBtn.Clicked(ctx) {
			return nil, false
		}
		if doneBtn.Clicked(ctx) {
			switch bundleDoneDecision(scr.g) {
			case bundleDoneEmpty:
				// Reader-aware for tally()'s reason: on a machine with no reader
				// "scan a card's chunks first" is a dead end dressed as advice.
				msg := "No complete cards yet. Scan a card's chunks first."
				if !scr.hasReader {
					msg = "No complete cards. Pack them on the host with `me sysw pack` " +
						"and load the payload again."
				}
				showError(ctx, th, title, msg)
			case bundleDonePending:
				// A card is mid-chunk-set: warn it's incomplete and drop it so the
				// operator never engraves a partial. Then proceed with the complete
				// cards (if any), or fall back to the gather screen if none.
				//
				// REACHABLE FROM BUILD (fold, I2): a payload holding enough complete
				// cards PLUS a half chunk set classifies as auto-fill/select, so the
				// pre-gather refusal does not fire and this message is what the
				// operator reads. It said "scan all its chunks".
				scr.g.dropPending()
				// The message may be the dropped card's chunk count (F-583).
				scr.msg = payloadNotice
				showError(ctx, th, title, bundlePendingMessage(scr.hasReader, scr.hasPayload))
				if len(scr.g.cards) > 0 {
					return scr.g.cards, true
				}
			case bundleDoneProceed:
				return scr.g.cards, true
			}
		}
		select {
		case scan := <-scans:
			if scan.Object != nil {
				scr.msg = scr.feedback(scr.g.scan(scan.Object))
			}
		default:
		}
		lines := scr.tally()
		if scr.msg != "" {
			lines = append(lines, scr.msg)
		}
		lineWidth := dims.X - 2*8
		y := leadingSize + 8
		body := make([]op.Op, 0, len(lines))
		for _, ln := range lines {
			lbl, sz := widget.Labelw(&ctx.B, ctx.Styles.body, lineWidth, th.Text, ln)
			body = append(body, lbl.Offset(image.Pt((dims.X-sz.X)/2, y)))
			y += sz.Y + 6
		}
		titleOp, _ := layoutTitle(ctx, dims.X, th.Text, title)
		nav, _ := layoutNavigation(&ctx.B, th, dims, []NavButton{
			{Clickable: backBtn, Style: StyleSecondary, Icon: assets.IconBack},
			{Clickable: doneBtn, Style: StylePrimary, Icon: assets.IconCheckmark},
		}...)
		frameOps := append([]op.Op{nav, titleOp}, body...)
		frameOps = append(frameOps, op.Color(&ctx.B, th.Background))
		ctx.Frame(op.Layer(frameOps...))
	}
	return nil, false
}

// bundlePendingMessage is the "Dropped an incomplete card" advice, and it names
// ONLY routes that exist on this machine for this card.
//
// F-76's second widening, measured in the S2 journey walk: at the zero screen
// this said *"Dropped an incomplete card. Scan all its chunks to include it."*
// on a reader-equipped machine and *"…the payload does not carry all of its
// chunks. Rewrite it on the host…"* on a reader-less one — and BOTH BLAMED A
// PAYLOAD THAT CARRIED EVERY CHUNK, because the door had handed the gatherer
// one record of six. The advice was therefore unfollowable in both directions:
// re-packing yields a byte-identical container, and there were no tags to scan.
//
// Fixing the door removes the false case, and this makes the remaining one
// TRUE. A payload genuinely short a chunk is a real, reachable input — someone
// packs five strings of a six-string card, and `me sysw pack` warns but does not
// refuse — so the message is kept and made correct rather than deleted:
//
//   - a reader AND a payload: the card could have come from either, so name
//     both routes and let the operator pick the one they have.
//   - a reader only: the card came from a tag; scanning the rest is right.
//   - a payload only (phase-1 hardware): the payload is the only source, so it
//     IS short a chunk and re-packing is the only fix. This arm is now correct
//     rather than merely plausible.
//   - neither: nothing on this machine can complete the card, and saying so
//     beats prescribing an action that does not exist.
func bundlePendingMessage(hasReader, hasPayload bool) string {
	const dropped = "Dropped an incomplete card"
	switch {
	case hasReader && hasPayload:
		return dropped + ": some of its chunks are missing. Scan them, or " +
			"re-pack the payload on the host with `me sysw pack`."
	case hasReader:
		return dropped + ". Scan all its chunks to include it."
	case hasPayload:
		return dropped + ": the payload does not carry all of its chunks. " +
			"Rewrite it on the host with `me sysw pack` to include it."
	default:
		return dropped + ": some of its chunks are missing, and this device has " +
			"no card reader to scan them with."
	}
}

// bundleDoneOutcome is the result of pressing "Done adding cards".
type bundleDoneOutcome int

const (
	bundleDoneEmpty   bundleDoneOutcome = iota // 0 complete cards — nothing to engrave
	bundleDonePending                          // a card is mid-chunk-set — warn + drop
	bundleDoneProceed                          // >=1 complete card, nothing pending
)

// bundleDoneDecision classifies the "Done" gate (Option A). A pending
// (half-scanned) card takes precedence so the operator is always warned before
// a partial card is stranded (risk #2), even when complete cards exist.
func bundleDoneDecision(g *bundleGatherer) bundleDoneOutcome {
	if g.pending() {
		return bundleDonePending
	}
	if len(g.cards) == 0 {
		return bundleDoneEmpty
	}
	return bundleDoneProceed
}

// ─── Phase 2: review / confirm ───────────────────────────────────────────────

// bundleReviewFlow shows the accumulated bundle (count + per-card type +
// verified summary) and lets the operator Confirm (Button3 → true) or Back
// (Button1 → false, resume adding). Read-only; every listed card is already
// integrity-verified (I-1). The cards that foreign marks (foreignKeyCards; nil
// for none) are not counted and are listed apart.
func bundleReviewFlow(ctx *Context, th *Colors, cards []bundleCard, foreign []bool) bool {
	var lines, others []string
	verified := 0
	for i, c := range cards {
		var summary []string
		if c.summary != "" {
			summary = chunkString(c.summary, 24)
		}
		if foreign != nil && foreign[i] {
			others = append(others, fmt.Sprintf("%d. %s%s", i+1, c.label, csidMarker(c)))
			others = append(others, summary...)
			continue
		}
		verified++
		lines = append(lines, fmt.Sprintf("%d. %s OK%s", i+1, c.label, csidMarker(c)))
		lines = append(lines, summary...)
	}
	lines = append([]string{fmt.Sprintf("%d cards verified:", verified)}, lines...)
	if len(others) > 0 {
		lines = append(lines, "NOT of this wallet policy:")
		lines = append(lines, others...)
	}

	backBtn := &Clickable{Button: Button1}
	contBtn := &Clickable{Button: Button3, AltButton: Center}
	pageBtn := &Clickable{Button: Button2}
	dims := ctx.Platform.DisplaySize()
	lineWidth := dims.X - 2*8
	contentTop := leadingSize + 8
	contentBottom := dims.Y - leadingSize
	start := 0
	for !ctx.Done {
		if backBtn.Clicked(ctx) {
			return false
		}
		if contBtn.Clicked(ctx) {
			return true
		}
		shown := 0
		y := contentTop
		body := make([]op.Op, 0, len(lines))
		for i := start; i < len(lines); i++ {
			lbl, sz := widget.Labelw(&ctx.B, ctx.Styles.body, lineWidth, th.Text, lines[i])
			if i > start && y+sz.Y > contentBottom {
				break
			}
			body = append(body, lbl.Offset(image.Pt((dims.X-sz.X)/2, y)))
			y += sz.Y + 6
			shown++
			if y > contentBottom {
				break
			}
		}
		if pageBtn.Clicked(ctx) {
			if start+shown < len(lines) {
				start += shown
			} else {
				start = 0
			}
			continue
		}
		titleOp, _ := layoutTitle(ctx, dims.X, th.Text, "Bundle")
		nav, _ := layoutNavigation(&ctx.B, th, dims, []NavButton{
			{Clickable: backBtn, Style: StyleSecondary, Icon: assets.IconBack},
			{Clickable: pageBtn, Style: StyleSecondary, Icon: assets.IconRight},
			{Clickable: contBtn, Style: StylePrimary, Icon: assets.IconCheckmark},
		}...)
		frameOps := append([]op.Op{nav, titleOp}, body...)
		frameOps = append(frameOps, op.Color(&ctx.B, th.Background))
		ctx.Frame(op.Layer(frameOps...))
	}
	return false
}

// ─── Phase 3: guided verbatim engrave ────────────────────────────────────────

// bundlePlate is one plate in the cross-card engrave plan: the verbatim card
// strings to engrave, plus the "Card X of Y | Plate P of Q" guidance context.
type bundlePlate struct {
	cardIdx    int            // 1-based card position
	cardTotal  int            // total cards in the bundle
	plateIdx   int            // 1-based plate position within this card
	plateTotal int            // total plates for this card
	strs       []string       // the VERBATIM gathered chunk strings (I-4), in index order
	label      string         // the card label, for the abort warning
	kind       bundleCardKind // the card's kind (S6b spec 1.3), for bundlePlateMark
}

// bundlePlateFitMark is the marking every prospective plate is TRIAL-FIT
// against, whether or not the run marks: backup.MaxTitleLen of the font's widest
// glyph, as a title AND as a footer.
//
// THE PLATE COUNT MAY NOT DEPEND ON THE MARKING. bundlePlatePlan is read by the
// pre-engrave census (buildPlateCensusLines), by the restore document
// (buildPlateInventoryLines) and by bundleEngrave itself, and only the last of
// those knows what S6b's marking resolved to -- singleSigPlateMark is computed
// after the census screen has already told the operator a number. Packing
// against the worst case makes the answer the same for all three readers and
// costs an unmarked plate one row of the twenty.
const bundlePlateFitMark = "WWWWWWWWWWWWWWWWWW"

// bundlePlatePlan flattens the verified cards into a per-plate engrave plan, in
// card-then-plate order, PACKING AS MANY STRINGS ONTO EACH PLATE AS FIT (F-423:
// "1 plate per string is something to be addressed, it's wasteful").
//
// Every plate carries its gathered strings UNMODIFIED (I-4) -- md1 + mk1 alike,
// no re-encode -- as SEPARATE PARAGRAPHS, which is the plate's own mechanism for
// visually distinct units: EngraveText lays each paragraph out independently and
// spaces them by 1mm, so no string is ever reflowed into another and a reader
// still recovers per string. A standalone md1 card still yields exactly 1 plate.
//
// IT PACKS WITHIN A CARD AND NEVER ACROSS ONE. Every other field on bundlePlate
// is card-scoped -- cardIdx/cardTotal drive the "Card X of Y" guidance, label
// drives the abort warning, kind drives bundlePlateMark -- so a plate holding two
// cards' strings has no true value for any of them. It would also be the one way
// a cardMS1 string could land on a plate that bundlePlateMark marks.
//
// It takes params because the answer is a question about geometry, and the same
// params every reader has: pl.EngraverParams() at all three call sites.
func bundlePlatePlan(params engrave.Params, cards []bundleCard) []bundlePlate {
	var plan []bundlePlate
	for ci, c := range cards {
		groups := bundleCardPlates(params, c.strings)
		for pi, g := range groups {
			plan = append(plan, bundlePlate{
				cardIdx:    ci + 1,
				cardTotal:  len(cards),
				plateIdx:   pi + 1,
				plateTotal: len(groups),
				strs:       g,
				label:      c.label,
				kind:       c.kind,
			})
		}
	}
	return plan
}

// bundleCardPlates greedily packs one card's strings onto plates, in index
// order, and returns the per-plate groups.
//
// GREEDY FIRST-FIT IS THE RIGHT ALGORITHM HERE for planTransactionTextPlates'
// reason (gui/transaction.go, the sibling that already packs mt1 strings this
// way): a card's chunk strings are all the same length bar the last, so every
// paragraph costs the same rows and no reordering can save a plate.
//
// A PLATE ALWAYS HOLDS AT LEAST ONE STRING, even one that does not pass the
// trial fit. That is not a fallback, it is the no-regression rule: before this
// change every string got its own plate and bundleEngrave decided at the picker
// whether it laid out, aborting the set through bundleAbortWarning if it did
// not. A planner that refused here would turn that into a different failure, on
// a path the operator has already committed blanks to.
func bundleCardPlates(params engrave.Params, strs []string) [][]string {
	var out [][]string
	for lo := 0; lo < len(strs); {
		hi := lo + 1
		for hi < len(strs) && bundlePlateTextFits(params, strs[lo:hi+1]) {
			hi++
		}
		out = append(out, strs[lo:hi:hi])
		lo = hi
	}
	return out
}

// bundlePlateTextFits reports whether strs lay out as one plate's paragraphs.
//
// ONE CHECK, SINCE F-435. It is toPlate over backup.EngraveText -- the real
// fit-or-error the engrave path itself applies (validateMdmkStrings), so a plan
// that says "fits" cannot fail at build.
//
// It used to carry a second one, against the footer row, because EngraveText
// gave the body no budget: a body laid over a non-empty Footer is still inside
// the safety margin, so toPlate returned a fit over ink cut on top of the
// marking. EngraveText now budgets the body against that row itself and refuses
// the plate (ErrTooLarge), so the check the packer had to remember is a
// property of the layout -- and every other caller gets it too. The measurement
// that made it necessary is kept as the refusal's non-vacuity, in
// backup.TestABodyThatWouldCoverTheFooterIsRefused.
//
// THE VARIANT IS TEXT ONLY, and that is forced rather than chosen. EngraveText
// advances offy by a paragraph's TEXT lines only, while a QR occupies twelve
// rows from two rows below its paragraph's top -- so on a multi-paragraph plate
// every QR is drawn over the paragraphs after it (measured: with three 85-char
// chunks, paragraph 0's code spans y 67840..311040 and paragraphs 1 and 2 start
// at 122880 and 202240). The QR-ONLY variant is worse still: EngraveText centers
// a text-less paragraph's code on the PLATE, so N of them land on the same
// spot. Both render inside the plate, so toPlate calls them a fit -- which is
// why, since F-434, backup.EngraveText refuses the arrangement itself
// (backup.ErrMultiParagraphQR). See validateMdmkStrings, which offers a packed
// plate TEXT ONLY for the same reason.
func bundlePlateTextFits(params engrave.Params, strs []string) bool {
	plate := backup.Text{
		Paragraphs: bundlePlateParagraphs(strs),
		Font:       sh.Font,
		Title:      bundlePlateFitMark,
		Footer:     bundlePlateFitMark,
	}
	plan, err := backup.EngraveText(params, plate)
	if err != nil {
		return false
	}
	_, err = toPlate(plan, params)
	return err == nil
}

// bundlePlateParagraphs renders strs as one plate's text paragraphs, verbatim
// (I-4), in the ONE place the planner's trial fit and the engraver's real plate
// both read -- so a plate cannot be counted against one layout and cut as
// another.
func bundlePlateParagraphs(strs []string) []backup.Paragraph {
	paras := make([]backup.Paragraph, len(strs))
	for i, s := range strs {
		paras[i] = backup.Paragraph{Text: s}
	}
	return paras
}

// bundlePlateMark decides the title/footer bundleEngrave applies to ONE plate
// in its plan (S6b spec 1.2/1.3): every kind but cardMS1 gets the caller's
// marking verbatim; a cardMS1 plate is NEVER marked. A secret ms1 share must
// not carry a wallet's fingerprint -- it would tie a secret to a specific
// wallet on an artifact whose whole design posture (singleSigEngraveCards'
// own comment) is that it never leaves owner-held steel, and ms1 is
// passphrase-INDEPENDENT besides, so a combined fingerprint would not even
// describe what that plate encodes.
func bundlePlateMark(kind bundleCardKind, title, footer string) (string, string) {
	if kind == cardMS1 {
		return "", ""
	}
	return title, footer
}

// bundleEngrave is the Phase-3 guided verbatim engrave. It is a SIBLING of
// multiPlateEngrave (R0-M2: Go has no default params; deriveXpubFlow's own call
// to it, gui/derive_xpub.go:390, stays BYTE-UNCHANGED), reusing the same per-plate
// validateMdmk + ChoiceScreen + NewEngraveScreen machinery. It loops the plan,
// titling each plate "Card X of Y | Plate P of Q"; a set-level Back records no
// completed state and warns the partial bundle is unusable (I-5). At the end it
// shows the ms1 reminder (mirror host bundle.rs:296-306).
//
// `title` NAMES THE PROGRAM THE OPERATOR CHOSE (F-182). The end-of-engrave ms1
// reminder used to be hard-coded "Engrave Bundle", and that modal is shown at the
// end of a Build-policy engrave too -- measured: pre-F-423 the walk cut 9 plates (4 packed since) and
// reaches it -- so an operator who picked "Build policy" off the menu was told,
// by a screen with no other context, that they were somewhere else. It is a
// PARAMETER and not a rename because bundleEngrave is shared by the bundle flow,
// single-sig, the supplied-md1 path and Build alike; the same judgement S2 made
// for bundleGatherFlow's title, applied to the screen at the other end.
//
// IT REPORTS WHETHER THE SET WAS FINISHED, from this fold. It returned void and
// both abort paths were bare `return`s, so no caller could distinguish a
// completed run from an aborted one -- and both multisig callers walked straight
// on. An operator who ran out of blanks at card 4 of 6 read "Bundle Incomplete
// ... This set is not a usable backup yet", and two screens later was asked
// "Verify the engraved plates?" over a verify that structurally cannot succeed
// (the md1 is emitted LAST and was never cut, so it dies at
// extractReadbackMd1AndMk1s reading as "your plates are unreadable"). Then the
// restore document printed, headed "This backup is N plates" (9 pre-F-423, 4 packed ... If any of them
// is missing, this backup is incomplete." -- the artifact this diff itself says
// is read years later, alone, presented as the last word of a run the device had
// just said produced no usable backup.
//
// markTitle and markFooter are S6b spec 1.2/1.3's plate marking, applied to
// every plate but a cardMS1's (bundlePlateMark). Only engraveSingleSigFlow (gui/singlesig.go)
// passes non-empty values, computed there from R-A's predicate; every other
// caller passes "", "" -- Go has no default parameters, and a variadic tail is
// PROHIBITED (spec 1.3): it would leave order and arity unchecked on the value
// deciding whether a plate says PASSWORD REQUIRED.
func bundleEngrave(ctx *Context, th *Colors, title string, cards []bundleCard, markTitle, markFooter string) bundleEngraveResult {
	test, goOn := testNetworkGate(ctx, th, title, cards)
	if !goOn {
		return bundleEngraveAborted // nothing is cut yet, so no abort warning
	}
	return bundleEngraveAfterGate(ctx, th, title, cards, markTitle, markFooter, test)
}

func bundleEngraveAfterGate(ctx *Context, th *Colors, title string, cards []bundleCard, markTitle, markFooter string, test []bool) bundleEngraveResult {
	plan := bundlePlatePlan(ctx.Platform.EngraverParams(), cards)
	for _, p := range plan {
		plateTitle, plateFooter := markTitle, markFooter
		if test[p.cardIdx-1] {
			plateTitle, plateFooter = testNetworkMark(plateTitle, plateFooter)
		}
		plateTitle, plateFooter = bundlePlateMark(p.kind, plateTitle, plateFooter)
		labels, plates, err := validateMdmkStrings(ctx.Platform, p.strs, plateTitle, plateFooter)
		if err != nil || len(plates) == 0 {
			// A verified card whose string can't fit a plate is unexpected; abort
			// the whole set rather than engrave a partial bundle.
			bundleAbortWarning(ctx, th, cards, p)
			return bundleEngraveAborted
		}
		cs := &ChoiceScreen{
			Title:   fmt.Sprintf("Card %d of %d | Plate %d of %d", p.cardIdx, p.cardTotal, p.plateIdx, p.plateTotal), // F-78: "·" is a zero-pixel glyph in this font
			Lead:    "Choose engraving",
			Choices: labels,
		}
		if p.kind == cardMS1 && len(p.strs) == 1 && noMS1QR(p.strs[0]) {
			// Say what the card's QR holds, or why it has none.
			if c, err := codex32.New(p.strs[0]); err == nil {
				why := ms1SeedQRReason(c)
				if why == "" {
					why = ms1QRHolds
				}
				cs.Lead = "Choose engraving. " + why
			}
		}
		engraved := false
		for !engraved {
			idx, ok := cs.Choose(ctx, th)
			if !ok {
				// Set-level abort: a partial bundle can't be used.
				bundleAbortWarning(ctx, th, cards, p)
				return bundleEngraveAborted
			}
			if NewEngraveScreen(ctx, plates[idx]).Engrave(ctx, &engraveTheme) {
				engraved = true
			}
			// Engrave returned without completing (Back) → re-show this plate's
			// variant picker.
		}
	}
	// Whole bundle engraved → remind the operator about the SECRET ms1 share(s)
	// ONLY when none were engraved here (R0-I2): the T5 gather path never produces
	// a cardMS1, so it still shows the reminder; the T6a-2 full single-sig engrave
	// DOES engrave the ms1, so the reminder is suppressed. The decision is derived
	// from the cards slice — no signature/param change (T5's call site is
	// byte-unchanged).
	if bundleShowMs1Reminder(cards) {
		showError(ctx, th, title, bundleMs1ReminderText())
	}
	return bundleEngraveDone
}

// bundleEngraveResult is whether the whole plate set was cut.
//
// A BOOL WOULD DO AND A NAMED TYPE IS WHAT THE CALL SITES NEED: every caller of
// this function is deciding whether to go on to a surface that VOUCHES for the
// set -- a verify offer, a restore document -- so the two states are worth
// having names at the `if`.
type bundleEngraveResult int

const (
	// bundleEngraveDone: every plate in the plan was engraved.
	bundleEngraveDone bundleEngraveResult = iota
	// bundleEngraveAborted: the operator backed out, or a plate would not
	// validate. Either way the set on the bench is partial and nothing may
	// describe it as a backup.
	bundleEngraveAborted
)

// bundleShowMs1Reminder reports whether the end-of-engrave ms1 hand-engrave
// reminder should be shown: true unless an ms1 share was itself engraved in this
// run (any card of kind cardMS1). R0-I2: the gate is purely cards-derived so
// bundleEngrave keeps its T5 signature.
func bundleShowMs1Reminder(cards []bundleCard) bool {
	for _, c := range cards {
		if c.kind == cardMS1 {
			return false
		}
	}
	return true
}

// bundleAbortWarning informs the operator that aborting mid-bundle leaves a
// partial, unusable backup; it records NO completed state (I-5). Dismiss-only.
func bundleAbortWarning(ctx *Context, th *Colors, cards []bundleCard, p bundlePlate) {
	showError(ctx, th, "Bundle Incomplete",
		bundleAbortWarningText(p, bundleSetCarriesASecret(cards)))
}

// bundleSetCarriesASecret reports whether this engrave set puts a SEED on steel:
// true when any card is an ms1.
//
// It is bundleShowMs1Reminder's exact complement, stated in terms of it rather
// than as a second hand-written scan, and derived from the cards for the same
// R0-I2 reason -- the decision comes off the slice, so no other flow's call site
// changes shape to carry it. The two are one question: an ms1 in the set means
// the device cut the seed plate, which is simultaneously why no hand-engrave
// reminder is owed and why an abort must not say "discard".
func bundleSetCarriesASecret(cards []bundleCard) bool {
	return !bundleShowMs1Reminder(cards)
}

// bundleAbortWarningText is what an interrupted operator reads. It replaces
//
//	"A partial bundle can't be used - discard the engraved plate(s) and start
//	 the bundle over."
//
// which was wrong in two directions at once.
//
// (1) "DISCARD" IS AN INSTRUCTION TO BIN A SECRET. Correct for a public plate;
// for one carrying a seed it tells the operator to put their key in the rubbish,
// and nothing in the sentence distinguished them. Full mode cuts the ms1 seed
// plate FIRST, so at almost any abort in a full build the plate already on the
// bench is exactly the one that must not be discarded. This is not a new S5
// requirement -- it corrects text that is WRONG TODAY on a device that engraves
// seeds. The word is DESTROY and the method is named, because "destroy" on its
// own is a word an operator satisfies by putting the plate somewhere else. It is
// said ONLY for a set that carries a seed: a warning that cries DESTROY over an
// md1 chunk is a warning that gets ignored on the run where it matters.
//
// (2) "START THE BUNDLE OVER" THROWS AWAY WORK THAT IS STILL GOOD. The tail cuts
// several plates (9 pre-F-423; 4 packed) over hours, nothing records which were cut, and a power loss
// loses that state -- but the encoders are DETERMINISTIC (no rand in md/, mk/ or
// codex32/, and mk's chunk_set_id derives from the bytecode rather than from
// randomness), so re-running the same inputs mints byte-identical plates.
// TestReRunMintsByteIdenticalPlates pins the property; this is where the
// operator is told it exists.
//
// (3) AND THE PROMISE HAD TO STOP BEING MORE THAN THE DEVICE CAN KEEP (I-11).
// This text used to end "so you only cut the ones you are missing", which
// describes a RESUME that does not exist: bundleEngrave always walks the plan
// from index 0, every call site passes the full card slice with no start index,
// the per-plate picker's only rows are validateMdmk's three engraving styles
// with no skip anywhere in the tree, EngraveScreen.Engrave returns true only
// after an actual cut, and Back aborts the whole set. An operator taking the
// sentence at face value midway through the run has exactly three options, all bad: cut
// a SECOND seed plate (which buildEngraveTail refuses to produce on purpose --
// "the second would be a duplicate secret on steel" -- and which contradicts the
// census the same run printed), re-run the identical job onto an
// already-engraved plate (named on no screen), or press Back, which re-shows
// this same modal. There is no fourth, and no per-plate state is persisted:
// releaseResumeState is mid-cut resume of a SINGLE plate.
//
// So the byte-identity fact is kept, because it is TRUE and it is what makes a
// re-run safe, and the false half is replaced by what the device actually does
// -- the same honest thing its sibling multiPlateEngrave has always said
// (gui/derive_xpub.go): finish the set in one sitting, or start over. On a
// seed-bearing set the re-run WILL re-cut the seed plate, which is said out loud
// because it is the plate the operator has been told to destroy rather than bin.
//
// AND THIS IS WHERE IT HAS TO BE SAID. The restore document carries the set
// inventory, and all THREE callers that carry a post-engrave tail now gate it on
// this function's own caller returning bundleEngraveDone: engraveSingleSigFlow
// (gui/singlesig.go), supplyMultisigPolicyFlow (gui/multisig.go) and
// buildMultisigPolicyFlow (gui/multisig_build.go). So an operator whose engrave
// died really does not reach it, and this modal really is the only screen they
// get. bundleFlow, at the top of this file, is the fourth bundleEngrave call site
// and needs no gate: it returns on the very next line, so nothing downstream of
// it vouches for the set.
//
// THIS SENTENCE SAID "both" UNTIL S6a STEP 8, AND IT WAS FALSE ON THE DAY IT WAS
// WRITTEN. S5's I-12 fold gated the two multisig callers and generalised from the
// two it was looking at; engraveSingleSigFlow already existed, ungated, with a
// tail of its own, so a single-sig abort still fell through to the verify offer
// and the restore document. S6a step 5 gated it. Counting the callers is not
// pedantry here: this comment is the justification a reviewer inherits rather
// than re-derives, which is how the gap survived a whole cycle. (Until I-12 it
// was an ASSERTION rather than a fact for the multisig pair too: the abort did
// not propagate, and the restore document printed after every abort.)
//
// Its length is gated by the F-185 class check (gui/modal_fits_test.go): the body
// scrolls, nothing on the frame says so, and this machine has no button that
// scrolls it.
func bundleAbortWarningText(p bundlePlate, secret bool) string {
	msg := fmt.Sprintf("Stopped at card %d of %d (%s). This set is not a usable backup yet.\n"+
		"There is no way to resume: a re-run gives the same answers and cuts the "+
		"same plates, byte for byte, but it starts again at plate 1. Finish a set "+
		"in one sitting, or start over with fresh blanks.\n",
		p.cardIdx, p.cardTotal, p.label)
	if secret {
		return msg + "A re-run RE-CUTS the seed plate. Any plate with your seed on it " +
			"that you are not keeping must be DESTROYED, not binned: cut it up or " +
			"grind the words off."
	}
	return msg + "No plate in this set carries a seed."
}

// bundleMs1ReminderText is the end-of-bundle reminder that the SECRET ms1
// share(s) must be hand-engraved separately (mirror host bundle.rs:296-306).
func bundleMs1ReminderText() string {
	return "Bundle engraved. Also hand-engrave your ms1 share(s) - they are never sent over NFC."
}

// ─── The kit door (SPEC_systemwide_payloads.md section 14d/14e) ──────────────

// kitVerdict is what the loaded payload says about a kit, recomputed on every
// entry from the session's records and the packer: nothing is cached.
type kitVerdict struct {
	// offers: the payload holds at least one mr1 candidate.
	offers   bool
	eligible bool
	refusal  sysw.MrRefusal
	// records are the payload's records in payload order, as the section 14g
	// sentences count them.
	records []string
	// cards are the eligible kit's cards in list order.
	cards []bundleCard
	// begins and ends are each card's list-entry text.
	meta []sysw.KitCard
}

// kitCards is the ONE function that reads the session's ClassMr and ClassMDMK
// records for the kit door (oracle: gui/sysw_admit_oracle_test.go). The verdict
// itself is sysw.EvaluateKit over every record, public section first; the
// cards' strings are taken from the records by class, so a record of any other
// class can never reach a plate.
func kitCards(s *syswSession) kitVerdict {
	var v kitVerdict
	if s == nil || !s.loaded || !s.compared {
		return v
	}
	v.records = make([]string, len(s.records))
	for i, r := range s.records {
		v.records[i] = r.body
	}
	kit := sysw.EvaluateKit(v.records)
	v.offers = kit.Offers
	v.eligible = kit.Eligible
	v.refusal = kit.Refusal
	if !kit.Eligible {
		return v
	}
	for _, c := range kit.Cards {
		bc := bundleCard{label: c.Kind + " card"}
		switch c.Kind {
		case "md1":
			bc.kind = cardMD1
		case "mk1":
			bc.kind = cardMK1
		default:
			bc.kind = cardMR1
		}
		for _, i := range c.Strings {
			switch s.records[i].class {
			case sysw.ClassMr, sysw.ClassMDMK:
				bc.strings = append(bc.strings, strings.TrimSpace(s.records[i].body))
			}
		}
		v.cards = append(v.cards, bc)
		v.meta = append(v.meta, c)
	}
	return v
}

// kitCardPlates and kitPlateLayout are the two test seams of the kit run
// (plan S2 section 7): the packer, and the plate layout. Production values are
// bundleCardPlates (section 14e: the fork's existing first-fit packer, never
// across cards) and the TEXT ONLY layout (Q10).
var (
	kitCardPlates  = bundleCardPlates
	kitPlateLayout = kitTextOnlyLayout
)

// kitPlatePlan is bundlePlatePlan over the kit's cards through the packer seam.
func kitPlatePlan(params engrave.Params, cards []bundleCard) []bundlePlate {
	var plan []bundlePlate
	for ci, c := range cards {
		groups := kitCardPlates(params, c.strings)
		for pi, g := range groups {
			plan = append(plan, bundlePlate{
				cardIdx: ci + 1, cardTotal: len(cards),
				plateIdx: pi + 1, plateTotal: len(groups),
				strs: g, label: c.label, kind: c.kind,
			})
		}
	}
	return plan
}

// kitCount is "1 card" / "6 cards".
func kitCount(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// kitLead is the payload menu's lead for an eligible kit.
func kitLead(ctx *Context, v kitVerdict) string {
	plan := kitPlatePlan(ctx.Platform.EngraverParams(), v.cards)
	return fmt.Sprintf("Engrave kit now (%s, %s)?",
		kitCount(len(v.cards), "card", "cards"), kitCount(len(plan), "plate", "plates"))
}

// kitEntryLabel is one list entry.
func kitEntryLabel(v kitVerdict, k int, cut bool) string {
	c := v.meta[k]
	s := fmt.Sprintf("Card %d of %d: %s, begins %s, ends %s", k+1, len(v.cards), c.Kind, c.Begins, c.Ends)
	if cut {
		s += " (cut)"
	}
	return s
}

// kitCardCut reports whether every plate of card k has been cut.
func kitCardCut(s *syswSession, plan []bundlePlate, k int) bool {
	any := false
	for _, p := range plan {
		if p.cardIdx != k+1 {
			continue
		}
		any = true
		if !s.kitCut[[2]int{k, p.plateIdx - 1}] {
			return false
		}
	}
	return any
}

// kitListFlow is the "Engrave Kit" list and the run it starts. It is
// recomputed from the session on entry; the highlight opens on card 1, and
// after a run stopped by Back on the card it stopped in.
func kitListFlow(ctx *Context, th *Colors) {
	sel := 0
	for !ctx.Done {
		v := kitCards(ctx.sysw)
		if !v.eligible {
			return
		}
		if text := cardsWalletRefusal(v.cards); text != "" {
			showError(ctx, th, "Engrave Kit", text)
			return
		}
		plan := kitPlatePlan(ctx.Platform.EngraverParams(), v.cards)
		start, ok := kitPickCard(ctx, th, v, plan, sel)
		if !ok {
			return
		}
		stopped, finished := kitRun(ctx, th, v, plan, start)
		if finished {
			sel = 0
		} else {
			sel = stopped
		}
	}
}

// kitPickCard is the paged, selectable list (the unlock plate list's pattern:
// Back, Page, OK). It returns the highlighted card on OK.
func kitPickCard(ctx *Context, th *Colors, v kitVerdict, plan []bundlePlate, sel int) (int, bool) {
	header := fmt.Sprintf("%s, %s. Start at:", kitCount(len(v.cards), "card", "cards"), kitCount(len(plan), "plate", "plates"))
	backBtn := &Clickable{Button: Button1}
	pageBtn := &Clickable{Button: Button2}
	okBtn := &Clickable{Button: Button3, AltButton: Center}
	entries := make([]Clickable, len(v.cards))
	dims := ctx.Platform.DisplaySize()
	lineWidth := dims.X - 2*8
	contentTop := leadingSize + 8
	contentBottom := dims.Y - leadingSize
	first := 0 // the first entry on the page
	for !ctx.Done {
		if backBtn.Clicked(ctx) {
			return 0, false
		}
		for i := range entries {
			if entries[i].Clicked(ctx) {
				sel = i
			}
		}
		if okBtn.Clicked(ctx) {
			return sel, true
		}
		if sel < first {
			first = sel
		}
		shown := 0
		y := contentTop
		var body []op.Op
		if first == 0 {
			lbl, sz := widget.Labelw(&ctx.B, ctx.Styles.body, lineWidth, th.Text, header)
			body = append(body, lbl.Offset(image.Pt((dims.X-sz.X)/2, y)))
			y += sz.Y + 6
		}
		for i := first; i < len(v.cards); i++ {
			col := th.Text
			if i == sel {
				col = th.Background
			}
			label := kitEntryLabel(v, i, kitCardCut(ctx.sysw, plan, i))
			lbl, sz := widget.Labelw(&ctx.B, ctx.Styles.body, lineWidth, col, label)
			if i > first && y+sz.Y > contentBottom {
				break
			}
			pos := image.Pt((dims.X-sz.X)/2, y)
			hit := image.Rectangle{
				Min: pos.Sub(image.Pt(buttonPadX, buttonPadY)),
				Max: pos.Add(sz).Add(image.Pt(buttonPadX, buttonPadY)),
			}
			entry := lbl.Offset(pos)
			if i == sel {
				entry = op.Layer(entry, op.Compose(op.Color(&ctx.B, th.Text), op.RoundedRect2(&ctx.B, hit, cornerRadius)))
			}
			body = append(body, op.Layer(entry, op.Input(&ctx.B, &entries[i]).Clip(hit)))
			y += sz.Y + 6
			shown++
			if y > contentBottom {
				break
			}
		}
		if pageBtn.Clicked(ctx) {
			if first+shown < len(v.cards) {
				first += shown
			} else {
				first = 0
			}
			sel = first
			continue
		}
		titleOp, _ := layoutTitle(ctx, dims.X, th.Text, "Engrave Kit")
		nav, _ := layoutNavigation(&ctx.B, th, dims, []NavButton{
			{Clickable: backBtn, Style: StyleSecondary, Icon: assets.IconBack},
			{Clickable: pageBtn, Style: StyleSecondary, Icon: assets.IconRight},
			{Clickable: okBtn, Style: StylePrimary, Icon: assets.IconHammer},
		}...)
		frameOps := append([]op.Op{nav, titleOp}, body...)
		frameOps = append(frameOps, op.Color(&ctx.B, th.Background))
		ctx.Frame(op.Layer(frameOps...))
	}
	return 0, false
}

// kitRun cuts the cards from start to the last, in list order. It returns the
// card it stopped in (0-based) and whether the run reached the end of the kit.
func kitRun(ctx *Context, th *Colors, v kitVerdict, plan []bundlePlate, start int) (stopped int, finished bool) {
	test, goOn := testNetworkGate(ctx, th, "Engrave Kit", v.cards)
	if !goOn {
		return start, false
	}
	for _, p := range plan {
		k := p.cardIdx - 1
		if k < start {
			continue
		}
		testnet := ""
		if test[k] {
			testnet = " TESTNET" // 18 characters at "CARD 99/99 TESTNET", backup.MaxTitleLen
		}
		// Marks (STOP-3, RULED (a)): title "CARD k/N", footer "PLATE p/q", through
		// bundlePlateMark's slots. The packer already trial-fits every plate
		// against the widest 18 characters in both rows, so the marks change no
		// plate count.
		title, footer := bundlePlateMark(p.kind,
			fmt.Sprintf("CARD %d/%d%s", p.cardIdx, p.cardTotal, testnet), fmt.Sprintf("PLATE %d/%d", p.plateIdx, p.plateTotal))
		labels, plates, err := kitPlateLayout(ctx.Platform, p.strs, title, footer)
		if err != nil || len(plates) == 0 {
			showError(ctx, th, "Engrave Kit", fmt.Sprintf(
				"Card %d of %d, plate %d of %d does not fit on a plate, so this kit cannot be engraved on this machine.",
				p.cardIdx, p.cardTotal, p.plateIdx, p.plateTotal))
			return k, false
		}
		cs := &ChoiceScreen{
			Title:   fmt.Sprintf("Card %d of %d | Plate %d of %d", p.cardIdx, p.cardTotal, p.plateIdx, p.plateTotal),
			Lead:    "Choose engraving",
			Choices: labels,
		}
		for engraved := false; !engraved; {
			idx, ok := cs.Choose(ctx, th)
			if !ok {
				if p.plateIdx > 1 {
					showError(ctx, th, "Engrave Kit", fmt.Sprintf(
						"Stopped before plate %d of %d of card %d of %d. To finish this card, choose card %d in the list again: it starts again at its plate 1.",
						p.plateIdx, p.plateTotal, p.cardIdx, p.cardTotal, p.cardIdx))
				}
				return k, false
			}
			if NewEngraveScreen(ctx, plates[idx]).Engrave(ctx, &engraveTheme) {
				engraved = true
			}
			// Engrave returned without completing: the same choice screen again.
		}
		if ctx.sysw != nil {
			if ctx.sysw.kitCut == nil {
				ctx.sysw.kitCut = map[[2]int]bool{}
			}
			ctx.sysw.kitCut[[2]int{k, p.plateIdx - 1}] = true
		}
	}
	// No ms1 reminder: a kit's seeds come through the Sealed Payload.
	n := len(v.cards)
	if start+1 == n {
		showNotice(ctx, th, "Engrave Kit", fmt.Sprintf("Card %d of this kit is cut.", n))
	} else {
		showNotice(ctx, th, "Engrave Kit", fmt.Sprintf("Cards %d to %d of this kit are cut.", start+1, n))
	}
	return n - 1, true
}
