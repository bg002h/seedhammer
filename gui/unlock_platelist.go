package gui

import (
	"fmt"
	"image"
	"slices"

	"seedhammer.com/gui/assets"
	"seedhammer.com/gui/op"
	"seedhammer.com/gui/widget"
	"seedhammer.com/seal"
	"seedhammer.com/sysw"
)

// §10.3's plate list — paged, selectable, and Back IS Lock.
//
// Modelled on bundleReviewFlow, which already fits Back / Page / OK inside the
// three-slot nav budget (layoutNavigation indexes a fixed [3]int, so a fourth
// affordance panics). It differs in three deliberate ways: it is selectable
// rather than read-only, entries are labelled from §6.3's grouping rather than
// from anything the sealer asserted, and Back is the session exit.
//
// Wiping on the way out is unlockPayloadFlow's `defer p.Wipe()`, which covers
// both sections. (B1 held only public records and this comment said there was
// nothing to wipe; B2a-ii's list also carries the encrypted section's cards, so
// there is.)

// unlockEngraveHook is a test-only seam that observes which record OK selected,
// so a test can assert the SELECTED record's bytes reach the engrave path
// rather than merely that some screen appeared. nil in production. Mirrors
// bip85SeedHook, the sanctioned in-file seam.
var unlockEngraveHook func(label string, record []byte)

// plateLabel renders §10.2.2's label for one entry, from the CLASSIFIED type
// and the §6.3 card grouping — never from anything the sealer asserted, and
// never by re-deriving either in the UI.
//
//	one card of this HRP      mk1 1/2            plate within the card
//	several cards of this HRP mk1 2/3 | 1/2      card, then plate within it
//
// §10.2.2's own examples are single-sig, where there is exactly one card of
// each HRP, so the first form reproduces them exactly. The second exists
// because a 2-of-3 is mk1 x6 across THREE cards: a flat mk1 1/6..6/6 leaves the
// operator unable to tell which cosigner a plate belongs to, which is §6.4's
// incomplete-backup-believed-complete hazard wearing a label.
func plateLabel(r seal.AdmittedRecord, i int) string {
	var hrp string
	switch r.HRP {
	case 'd':
		hrp = "md1"
	case 'k':
		hrp = "mk1"
	default:
		// Unreachable FOR THE PUBLIC SECTION: §10.2.1's allow-list admits only
		// ClassMDMK there and pass 3 sets HRP for every one of them. REACHABLE
		// for the encrypted section once B2a-ii wires it (F-77), where ms1
		// records, bare mnemonics and every card of a failed grouping all keep
		// HRP 0 — label_encrypted.go discards a grouping failure precisely
		// because this branch renders it honestly. Named rather than
		// mislabelled — an entry that is somehow neither must look odd, not look
		// like an md1.
		return fmt.Sprintf("record %d", i+1)
	}
	if r.CardTotal > 1 {
		return fmt.Sprintf("%s %d/%d | %d/%d", hrp, r.CardIndex, r.CardTotal, r.PlateIndex, r.PlateTotal)
	}
	return fmt.Sprintf("%s %d/%d", hrp, r.PlateIndex, r.PlateTotal)
}

// unlockPlateListFlow lists every record that is safe to leave resident -- the
// public section, plus the encrypted section's md1/mk1 cards (§6.3) -- and
// engraves the selected one. Returning leaves the session (§10.2.2: Lock, Back,
// an error and ctx.Done are one exit, not four).
//
// An EMPTY list never reaches here; unlockPayloadFlow shows a terminal notice
// instead. See the comment at its call site for why.
func unlockPlateListFlow(ctx *Context, th *Colors, plates []unlockPlate) {
	// Keep formatted labels only for this page (and its lookahead row).
	// Eight is a capacity hint. The display still determines the page size.
	labels := make([]string, 0, 8)
	labelFor := func(i int) string {
		e := &plates[i]
		return unlockPlateLabel(e.rec, e.idx, e.sealed, e.cut)
	}

	backBtn := &Clickable{Button: Button1}
	pageBtn := &Clickable{Button: Button2}
	okBtn := &Clickable{Button: Button3, AltButton: Center}
	// One hit target per entry. The zero Button is None, so these respond to
	// touch only and never collide with the three nav slots.
	entries := make([]Clickable, len(plates))

	dims := ctx.Platform.DisplaySize()
	lineWidth := dims.X - 2*8
	contentTop := leadingSize + 8
	contentBottom := dims.Y - leadingSize
	start, sel := 0, 0
	// The list is one engrave run: a test-network warning comes once, before the
	// first plate chosen. The cards may be of several wallets, so only the plates
	// of the test cards are marked.
	asked := false
	var marked map[string]bool
	for !ctx.Done {
		if backBtn.Clicked(ctx) {
			return
		}
		for i := range entries {
			if entries[i].Clicked(ctx) {
				sel = i
			}
		}
		if okBtn.Clicked(ctx) && sel < len(plates) {
			if err := unlockUnread(plates, sel); err != nil {
				showError(ctx, th, unlockTitle, err.Error())
				continue
			}
			if text := unlockWalletRefusal(plates, sel); text != "" {
				showError(ctx, th, unlockTitle, text)
				continue
			}
			if !asked {
				var goOn bool
				if marked, goOn = testNetworkListGate(ctx, th, unlockTitle, unlockCardStrings(plates)); !goOn {
					continue
				}
				asked = true
			}
			mark := ""
			if marked[sysw.MDMKString(unlockCardStrings(plates)[sel])] {
				mark = testNetworkTitle
			}
			if unlockEngraveFlow(ctx, th, plates[sel].rec, labelFor(sel), mark) {
				// Marked on COMPLETION only. Marking a cancelled plate would
				// tell the operator a plate is in the tin when it is not.
				plates[sel].cut = true
			}
			clear(labels)
			labels = labels[:0]
			// start is untouched, so the operator lands back on the page they
			// engraved from. Dropping them to page 1 after every plate is how
			// a fifteen-record bundle gets one plate cut twice and another not
			// at all.
			continue
		}

		shown := 0
		y := contentTop
		body := make([]op.Op, 0, 8)
		for i := start; i < len(plates); i++ {
			col := th.Text
			if i == sel {
				col = th.Background
			}
			if len(labels) == i-start {
				labels = append(labels, labelFor(i))
			}
			lbl, sz := widget.Labelw(&ctx.B, ctx.Styles.body, lineWidth, col, labels[i-start])
			if i > start && y+sz.Y > contentBottom {
				break
			}
			pos := image.Pt((dims.X-sz.X)/2, y)
			hit := image.Rectangle{
				Min: pos.Sub(image.Pt(buttonPadX, buttonPadY)),
				Max: pos.Add(sz).Add(image.Pt(buttonPadX, buttonPadY)),
			}
			entry := lbl.Offset(pos)
			if i == sel {
				entry = op.Layer(entry,
					op.Compose(
						op.Color(&ctx.B, th.Text),
						op.RoundedRect2(&ctx.B, hit, cornerRadius),
					),
				)
			}
			body = append(body, op.Layer(entry, op.Input(&ctx.B, &entries[i]).Clip(hit)))
			y += sz.Y + 6
			shown++
			if y > contentBottom {
				break
			}
		}
		if pageBtn.Clicked(ctx) {
			clear(labels)
			labels = labels[:0]
			if start+shown < len(plates) {
				start += shown
			} else {
				start = 0
			}
			// The selection follows the page. Leaving it behind would let OK
			// engrave a record the operator cannot see.
			sel = start
			continue
		}

		titleOp, _ := layoutTitle(ctx, dims.X, th.Text, unlockTitle)
		nav, _ := layoutNavigation(&ctx.B, th, dims, []NavButton{
			// IconDiscard, not IconBack (§10.3, F-80's B2 item). Back here is
			// the SESSION exit: it discards a decrypted payload, and getting
			// back costs twelve words and a ~31 s KDF. There is no lock glyph
			// in gui/assets, and IconDiscard already carries exactly this
			// meaning -- gui/gui.go uses it for discarding a seed and
			// gui/freetext_flow.go for clearing entered text.
			{Clickable: backBtn, Style: StyleSecondary, Icon: assets.IconDiscard},
			{Clickable: pageBtn, Style: StyleSecondary, Icon: assets.IconRight},
			{Clickable: okBtn, Style: StylePrimary, Icon: assets.IconHammer},
		}...)
		frameOps := append([]op.Op{nav, titleOp}, body...)
		frameOps = append(frameOps, op.Color(&ctx.B, th.Background))
		ctx.Frame(op.Layer(frameOps...))
	}
}

// unlockUnread says why the card holding plate i is not read, or nil. The whole
// list is asked: a fault of the content shows only in the complete set.
func unlockUnread(plates []unlockPlate, i int) error {
	return sysw.MDMKUnread(unlockCardStrings(plates))[i]
}

// unlockWalletRefusal is cardsWalletRefusal for the card that plate i is of.
func unlockWalletRefusal(plates []unlockPlate, i int) string {
	strs := unlockCardStrings(plates)
	for _, c := range completeCards(strs...) {
		if slices.Contains(c.strings, sysw.MDMKString(strs[i])) {
			return cardsWalletRefusal([]bundleCard{c})
		}
	}
	return ""
}

// unlockCardStrings are the list's md1 and mk1 strings, each at its plate's
// index; any other record is "".
func unlockCardStrings(plates []unlockPlate) []string {
	records := make([]string, len(plates))
	for j := range plates {
		// Only cards are copied into strings: a secret record stays in the
		// bytes that Payload.Wipe can zero.
		if plates[j].rec.Class == seal.ClassMDMK {
			records[j] = string(plates[j].rec.Record)
		}
	}
	return records
}

// unlockEngraveFlow engraves one public record: validateMdmk -> a variant
// ChoiceScreen -> NewEngraveScreen.
//
// It does NOT reuse mdmkFlow, and that is deliberate. mdmkFlow prepends an
// "Inspect key" / "Inspect descriptor" entry that calls mk1GatherFlow or
// md1GatherFlow, and neither can complete a chunked record from THIS list.
//
// CORRECTED 2026-08-29 (F-76 fold, review r1 N2). Until F-76 both gather flows
// primed a FRESH gatherer with only the single string handed to them and then
// opened the NFC reader for the rest, so a chunked record — the ordinary case —
// stranded the operator waiting for tags a payload-derived card does not have.
// That half is no longer true: syswPrimeCard now offers the gatherer every
// md1/mk1 record first, before the reader is opened.
//
// THE CONCLUSION IS UNCHANGED, and for a sharper reason than the one it
// replaces. syswPrimeCard primes from ctx.sysw — the SYSTEMWIDE payload, read
// from Platform.SyswReader — while the records on this list come from a
// DECRYPTED SEALED payload, read from Platform.PayloadReader. Two sources, and
// loading one does not populate the other. So a card on THIS list has its other
// chunks on this list, where the gatherer still cannot reach them, and Inspect
// here would still have nothing to gather from unless the operator happened to
// have loaded a systemwide payload carrying the same card.
//
// AND NO OPERATOR ROUTE REACHES INSPECT ON A PAYLOAD RECORD AT ALL, from either
// payload. "Inspect key" / "Inspect descriptor" exist only in mdmkFlow, whose
// one non-test caller is engraveObjectFlow, whose one non-test caller is fed by
// a SCAN. This screen is the record list a payload record could plausibly be
// inspected from, and it offers engraving only. What F-76 delivered is the
// reachable half — an operator who taps ONE chunk of a card the systemwide
// payload also carries gets the rest from the payload instead of tapping them —
// so the Inspect ENTRY POINT for payload records remains unbuilt, and this
// comment is the record of that. It stays filed under F-76.
//
// It reports whether a plate was engraved to COMPLETION, which is what the
// list's "(cut)" mark is keyed on.
//
// mark is the plate's title: "" but for a test-network card.
func unlockEngraveFlow(ctx *Context, th *Colors, rec seal.AdmittedRecord, label, mark string) bool {
	// AdmittedRecord.Record is []byte deliberately, so that B2 can zero it.
	//
	// The conversion below is ADMISSIBLE for an md1/mk1 record from EITHER
	// section: §6.3 makes them public data wherever they travelled -- an xpub
	// and a wallet policy leak privacy but do not spend coins -- and B2a
	// deliberately routes the encrypted section's cards through this same call
	// (Task 7). It remains ACTIVELY WRONG for anything seal.IsSecret admits,
	// where it would make an unwipeable copy that Payload.Wipe cannot reach,
	// which is exactly why §10.2.2's secret session never calls this function.
	//
	// It is written at the call site, with this comment, rather than behind a
	// String() helper on AdmittedRecord: a helper is an invitation to call it
	// on a secret.
	str := string(rec.Record)
	if unlockEngraveHook != nil {
		unlockEngraveHook(label, rec.Record)
	}
	variants, plates, err := validateMdmk(ctx.Platform, str, mark, "")
	if err != nil || len(plates) == 0 {
		showError(ctx, th, unlockTitle, "This record does not fit any plate size.")
		return false
	}
	cs := &ChoiceScreen{Title: label, Lead: "Choose engraving", Choices: variants}
	for {
		choice, ok := cs.Choose(ctx, th)
		if !ok {
			return false
		}
		if NewEngraveScreen(ctx, plates[choice]).Engrave(ctx, &engraveTheme) {
			return true
		}
	}
}
