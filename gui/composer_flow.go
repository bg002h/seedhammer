package gui

import (
	"crypto/sha256"
	"fmt"
	"slices"

	"seedhammer.com/codex32"
	"seedhammer.com/md"
)

// composerFlowExit is everything one composition must undo, in one deferred
// call: the seed scrub that has always run here, and H5 §4's composition-state
// hook.
//
// ONE DEFER, DELIBERATELY, and measured: a second `defer clearComposerStateHook()`
// costs 96 B of firmware flash against this shape's nothing, because TinyGo
// removes the empty stub's CALL but not the defer bookkeeping around it. Both
// numbers are in IMPLEMENTATION_PLAN_hashlock_H5_device_polish.md Task 5, and
// composer_state_hook_tinygo.go says why "nothing" is the claim and not "0 B".
func composerFlowExit(st *composerState) {
	st.reg.scrub()
	// H6 §2.2 item 3. IN this defer, not beside it: a second `defer` costs 96 B
	// of flash for the reason composerFlow's own comment records.
	composerScrubHashlockHeld(st)
	clearComposerStateHook()
}

// composerFlow is "Build a new policy" (SPEC_wallet_policy_composer.md §7),
// from the door to the plate, in §7's order.
//
// THIS FUNCTION IS THE JOIN, and its absence was the defect two R0 lenses
// found independently. Part B built fourteen production functions --
// composerKeySources, composerCardSources, composerSeatFlow, composerShortfall,
// composerMappingReview, composerConsentFlow, composerFormPick,
// composerMintCards, composerCensusLines and the rest -- and nothing called
// any of them, so an operator with four `key:` records in flash read the
// door's "Keys loaded: 4", chose Build, and was never offered a slot. §7e's
// self-check and §8q never executed on a shipped device; §7f's form choice,
// card minting and the census's card-chunk count were unreachable; and §7b's
// live line read `keys available: 0` whatever the payload held. Go does not
// error on an unused package-scope function, and every TestComposer* called
// these directly, so nothing was red. The lesson is recorded in memory as
// "plans list components and omit the call that joins them"; the gate against
// it is composerFlowWalk's flow-level test and the reachability test beside it.
//
// THE SCRUB IS INSTALLED HERE, at the top, before any seed can exist -- the
// same construction gui/multisig_build.go:290-291 uses, so every exit below (a
// Back, a refusal, a ctx.Done unwind, a panic) is covered without an
// implementer remembering to add one to a new return (C14).
func composerFlow(ctx *Context, th *Colors) {
	st := &composerState{reg: &seedRegistry{}, bound: composerBoundFrom(ctx.sysw)}
	// THE COMPOSITION-STATE SEAM IS INSTALLED HERE TOO (H5 §4, F-485), and it
	// leaves through the SAME defer the scrub does -- composerFlowExit -- rather
	// than through a second one. Two reasons, and the second is why it is
	// written this way: every exit below is covered without an implementer
	// remembering to add a clear to a new return, and on the machine the shape
	// costs nothing. A `defer clearComposerStateHook()` beside the scrub's own
	// defer measured +96 B of flash even though the tinygo stub is empty --
	// TinyGo elides the empty CALL and not the defer record around it. One
	// defer, as there has always been, costs no measurable flash.
	setComposerStateHook(st)
	defer composerFlowExit(st)

	// SOURCES ARE LOADED BEFORE THE SHAPE, so §7b's live line
	// ("slots: N / keys available: M") is right from the first frame. Loading
	// them at seating time would make the line that helps the operator SIZE the
	// policy read zero for the whole of the decision it exists to inform.
	st.sources = append(composerKeySources(ctx), composerCardSources(ctx)...)

	// §7b's step is "Wrapper -> preset or blank -> paths", walked by
	// composerStartStep, which is also the whole of the Back leg below.
	if !composerStartStep(ctx, th, st, false) {
		return
	}

	var shown []string // the chunk set the wallet tie screen last displayed (§8s)
	// seen outlives `shown` on purpose: it is the last origin each slot was ever
	// seen ADVERTISING, and it is never pruned. Comparing each reading only
	// against the one before it goes silent across a gap -- seat every slot and
	// the advertising set is empty, so the reading after that has nothing to
	// differ from, while a cosigner card minted before the gap can already be
	// stale (review I-4).
	seen := composerOriginMemory{}
	for !ctx.Done {
		if !composerShapeFlow(ctx, th, st) {
			// BACK AT THE PATH LIST GOES BACK ONE SCREEN, to "Start from?",
			// with the list intact -- §7b's "going back should lose nothing".
			// It used to return, dropping the wrapper, every path, every lock
			// and every digest; then it ran the wrapper picker ALONE, which
			// skipped "Start from?" in both directions (S4 walk W-6).
			if !composerStartStep(ctx, th, st, true) {
				return
			}
			continue
		}
		composerSizeAssignments(st)

		// SPEC §0b: the key-path choice, BEFORE the chunks exist, because the
		// kind is part of the Template-ID the wallet tie screen shows. Back returns
		// to the path list, as Back from the wallet tie screen does.
		if !composerUnspendableStep(ctx, th, st) {
			continue
		}
		template, err := composerTemplateChunksFor(st)
		if err != nil {
			composerShowRefusal(ctx, th, "Template", err)
			continue
		}
		// §8s's changed-id line is decided by comparing BOTH facts this screen
		// tells the operator to copy: the id, and the per-slot origins.
		//
		// It was an "edited" flag once, set on any Back out of the wallet tie screen,
		// the consent or §8l and never reset. That was replaced by comparing
		// CHUNK SETS, which is closer but still not the claim the line makes:
		// the sentence says "this id changed", which is a proposition about
		// the ID. A journey walk then measured the banner firing on a revisit
		// where the printed Template-ID was byte-identical two lines below it
		// (F-520), so the sentence was false. Narrowing it to the id ALONE
		// then broke the other direction: review I-2 constructed a seating
		// that shifts the unseated slots' advertised origins under an id that
		// cannot move, and the card minted from the old origins fails
		// slotMatchesCard. An earlier revision of this comment claimed that
		// one id means the cards seat; that claim was measured and is FALSE.
		// So the banner was right to fire and its text was wrong, and
		// composerTieDelta says which fact moved instead of asserting the id
		// did.
		//
		// A false statement here is worse than a missing one: this is the
		// screen whose whole job is to be copied onto steel, and an operator
		// who has already minted cosigner cards reads that their cards, and
		// other people's, are now useless. Crying wolf trains them to discount
		// the line on the day it is true.
		change, advertised := composerTieDelta(shown, seen, template)
		forward, drew := composerTieFlow(ctx, th, template, nil, change)
		// Recorded only when the screen was actually DRAWN, and then on both
		// legs, because the operator read it whichever button they left by. A
		// render failure put an error screen up instead, and recording there
		// would make the device believe it displayed an id nobody saw
		// (F-528).
		if drew {
			seen.remember(advertised)
			shown = template
		}
		if !forward {
			continue
		}

		if !composerSeatingStep(ctx, th, st) {
			continue
		}
		template, keyed, err := composerArtifactsFor(st)
		if err != nil {
			composerShowRefusal(ctx, th, "Template", err)
			continue
		}
		if len(keyed) > 0 {
			if forward, _ := composerTieFlow(ctx, th, template, keyed, composerTieUnchanged); !forward {
				continue
			}
		}
		consent := template
		if len(keyed) > 0 {
			consent = keyed
		}
		if !composerConsentFlow(ctx, th, st, consent) {
			continue
		}
		if composerEngraveStep(ctx, th, st, template, keyed) {
			return
		}
	}
}

// composerStartStep walks §7b's opening pair -- the wrapper, then "Start
// from?" -- and IS the Back leg out of the path list, entered at the preset
// screen with `fromPaths`.
//
// BACK IS THE INVERSE OF THE WAY IN (S4 walk W-6, the operator on the device):
// forward is script -> "Start from?" -> paths, so back is paths -> "Start
// from?" -> script, and a script picked on the way out walks forward through
// "Start from?" again. The leg used to call composerWrapperPick alone, which
// meant the preset screen was passed exactly once per composition: Back landed
// two screens away on the script choice, re-picking a script skipped the
// preset screen, and the six archetypes S0b shipped were unreachable for the
// life of a composition unless the operator discarded it.
//
// AND IT ROUTES THE EDIT THROUGH §8j (S4 walk W-7, found measuring W-6). The
// old leg assigned st.list.Wrapper DIRECTLY, so the one edit the path list
// guards with composerShapeGuard + composerApplyShapeEdit -- "Change the
// script" -- was unguarded one function away. §5 numbers slots by first
// appearance and tr extracts an internal key that wsh does not, so the same
// shape's slots PERMUTE across a wrapper change at an unchanged slot count
// (gui/composer_backleg_test.go measures it): composerSizeAssignments then
// kept st.assigned as it was and a key seated as "Path 1 key 1 of 2" became
// Path 2's sole spending key, on a screen that names no slot's path. A
// misassignment does not fail -- it derives another wallet's address and shows
// it to the operator as proof.
//
// THE CONFIRM IS ASKED AFTER THE CHOICE AND BEFORE IT IS ACCEPTED, which is
// §7d's wording, rather than on entry as the path list's row asks it: an
// operator on this leg is usually NAVIGATING, and re-picking the same script
// with the keep row moves no slot at all. A warning that fires when nothing
// is at stake is one the operator learns to tap through.
func composerStartStep(ctx *Context, th *Colors, st *composerState, fromPaths bool) bool {
	w := st.list.Wrapper
	for !ctx.Done {
		if !fromPaths {
			var ok bool
			if w, ok = composerWrapperPick(ctx, th, w); !ok {
				if composerLeaveGuard(ctx, th, st) {
					return false
				}
				continue
			}
		}
		fromPaths = false
		list, replace, ok := composerPresetPick(ctx, th, w, len(st.list.Paths) > 0)
		if !ok {
			// Back on the preset screen returns to the wrapper choice (W-1),
			// and Back THERE leaves the composer -- the opening-screen rule.
			continue
		}
		next := st.list
		next.Wrapper = w
		if replace {
			next = list
		} else if err := composerWrapperRefusal(st.list, w); err != nil {
			// Asked when the paths are KEPT, not when the script is picked: a
			// template of that script is still a legal choice (F-518). Back to
			// this screen, where Back again reaches the script.
			composerShowRefusal(ctx, th, "Spend paths", err)
			fromPaths = true
			continue
		}
		if replace && len(st.list.Paths) > 0 {
			// Asked for every replacement, seated or not: a wait, a date or a
			// hash is lost with its path. Back returns to this screen.
			if !composerConfirmScreen(ctx, th, "Start from?", composerConfirmBody(composerCopyReplacePaths())) {
				fromPaths = true
				continue
			}
		} else if composerShapeSignature(next) != composerShapeSignature(st.list) &&
			!composerShapeGuard(ctx, th, st) {
			// Declined: nothing is edited and the operator goes back to the
			// composition they kept, not around the loop to a screen whose
			// Back would drop it.
			return true
		}
		composerApplyShapeEdit(st, func() { st.list = next })
		if replace {
			st.lastPath = slices.IndexFunc(next.Paths, func(p md.SpendPath) bool { return composerHeightMissing(p) }) + 1
			st.onlyBlocks = st.lastPath > 0
		}
		return true
	}
	return false
}

// composerHoldsSomething reports whether leaving would lose anything the
// operator entered: a path, a hashlock phrase or preimage this composition
// holds, or a typed seed. A payload's keys stay in the payload, and a seating
// needs a path.
func composerHoldsSomething(st *composerState) bool {
	if len(st.list.Paths) > 0 || len(st.hashlockHeld) > 0 {
		return true
	}
	for _, s := range st.sources {
		if s.kind == composerSourceSeed {
			return true
		}
	}
	return false
}

// composerLeaveGuard asks before the last Back drops a composition (F-519).
// Every Back before it keeps everything, so this is the one place to ask; with
// nothing entered nothing is asked.
func composerLeaveGuard(ctx *Context, th *Colors, st *composerState) bool {
	return !composerHoldsSomething(st) ||
		composerConfirmScreen(ctx, th, "Leave", composerConfirmBody(composerCopyLeave()))
}

// composerSizeAssignments sizes st.assigned to the shape's slot count AT FLOW
// LEVEL, not at seating entry.
//
// Sizing it only inside composerSeatFlow left a composition that never entered
// seating -- C26's key-less template, §12 item 3 -- failing composerSelfCheck
// on slot count alone. An unseated slot is src == -1, never a zero value: zero
// would read as "seated from source 0".
func composerSizeAssignments(st *composerState) {
	n := composerSlotCount(st.list)
	if len(st.assigned) == n {
		return
	}
	st.assigned = make([]composerAssignment, n)
	for i := range st.assigned {
		st.assigned[i].src = -1
	}
}

// composerDeclaredOrigins projects the seating onto md.ComposeWith's input.
// An unseated slot declares nothing and the codec assigns §4f's lowest free
// account for it.
func composerDeclaredOrigins(st *composerState) []*md.SlotOrigin {
	out := make([]*md.SlotOrigin, len(st.assigned))
	for i, a := range st.assigned {
		if a.src < 0 {
			continue
		}
		out[i] = &md.SlotOrigin{Origin: a.origin, Fingerprint: a.fingerprint, FpPresent: a.fpPresent}
	}
	return out
}

// composerTemplateChunksFor emits the keyless template for the current shape
// and seating.
func composerTemplateChunksFor(st *composerState) ([]string, error) {
	c, err := composerCompose(st, composerDeclaredOrigins(st))
	if err != nil {
		return nil, err
	}
	return c.Chunks()
}

// composerArtifactsFor emits the template AND, when every slot is seated, the
// keyed policy.
//
// COMPOSED TWICE, NOT COPIED: md.Composed's own doc says a copy shares the
// underlying descriptor, so Bind on one keys them both -- and a "template"
// that had been keyed by its own policy is not a template.
func composerArtifactsFor(st *composerState) (template, keyed []string, err error) {
	declared := composerDeclaredOrigins(st)
	ct, err := composerCompose(st, declared)
	if err != nil {
		return nil, nil, err
	}
	if template, err = ct.Chunks(); err != nil {
		return nil, nil, err
	}
	if !composerSeatingComplete(st) {
		return template, nil, nil
	}
	pub := map[uint8][65]byte{}
	fps := map[uint8][4]byte{}
	for i, a := range st.assigned {
		cc, pk, _, derr := decodeXpubBytes(a.xpub)
		if derr != nil {
			return nil, nil, derr
		}
		var b [65]byte
		copy(b[0:32], cc[:])
		copy(b[32:65], pk[:])
		pub[uint8(i)] = b
		if a.fpPresent {
			fps[uint8(i)] = a.fingerprint
		}
	}
	ck, err := composerCompose(st, declared)
	if err != nil {
		return nil, nil, err
	}
	if err := ck.Bind(pub, fps); err != nil {
		return nil, nil, err
	}
	if keyed, err = ck.Chunks(); err != nil {
		return nil, nil, err
	}
	return template, keyed, nil
}

// composerSeatingStep is §7d: seat every slot, or take §8p's exit.
//
// Offered only when the payload holds keys or seeds, or the operator asks to
// type one -- §7d's own condition. With nothing to seat from, a key-less
// template is the C26 answer and the flow goes straight on.
func composerSeatingStep(ctx *Context, th *Colors, st *composerState) bool {
	if len(st.sources) == 0 {
		cs := &ChoiceScreen{
			Title:   "Keys",
			Lead:    "Seat keys into this template?",
			Choices: []string{"Engrave a key-less template", "Type a seed"},
		}
		sel, ok := cs.Choose(ctx, th)
		if !ok {
			return false
		}
		if sel == 0 {
			return true
		}
		src, ok := composerSeedSource(ctx, th, st)
		if !ok {
			return false
		}
		st.sources = append(st.sources, src)
	}
	// BACK AT THE MAPPING REVIEW LANDS ON THE LAST SEATED SLOT, not on the
	// shape (review r0 C-1). Returning false here used to reach composerFlow's
	// `continue`, which restarts at the path list -- conflating "back one
	// screen" with "start the composition again". Releasing the last seat and
	// looping puts the operator on exactly the slot they were last asked
	// about, which is the same back-step composerSeatFlow already does one
	// level down, and the released source is offered again.
	for !ctx.Done {
		if !composerSeatFlow(ctx, th, st) {
			return false
		}
		slot, refusal, err := composerCardOfOtherNetwork(st)
		if err != nil {
			composerShowRefusal(ctx, th, "Seat keys", err)
			return false
		}
		if refusal != "" {
			showError(ctx, th, "Seat keys", refusal)
			composerReleaseSeat(st, slot) // asked again, with the card back on the list
			continue
		}
		if !composerSeatingComplete(st) && !composerShortfall(ctx, th, st) {
			return false
		}
		if composerMappingReview(ctx, th, st) {
			return true
		}
		if !composerReleaseLastSeat(st) {
			// Nothing was seated, so there is no slot to land on and Back
			// leaves the step -- the opening-screen rule, one level up.
			return false
		}
	}
	return false
}

// composerEngraveStep is §7f: the form choice, then what it implies.
func composerEngraveStep(ctx *Context, th *Colors, st *composerState, template, keyed []string) bool {
	form, ok := composerFormPick(ctx, th, st)
	if !ok {
		return false
	}
	var cards []bundleCard
	switch form {
	case composerFormConcrete:
		// FORM A IS THE KEYED md1, and only that, this cycle. §7f also names
		// "plain-text plates" and "QR plates" of the concrete descriptor, and
		// md DELIBERATELY EMITS NO TEXT: "a rendering that cannot be re-parsed
		// is the defect this package's invariant exists to prevent"
		// (md/compose.go's header). Adding a descriptor renderer is normative
		// and lands in Rust first, so it is filed (F-457) rather than invented
		// here. composerDescriptorCeilingChars stays as §13 item 1's
		// measurement, which is what that number was asked for.
		cards = []bundleCard{{
			kind: cardMD1, label: "md1 policy", strings: keyed,
			summary: "the wallet policy, with its keys",
		}}
	default:
		cards = []bundleCard{{
			kind: cardMD1, label: "md1 template", strings: template,
			summary: "key-less wallet policy",
		}}
		var ties [][4]byte
		if len(keyed) > 0 {
			if ties, ok = newCardTies(ctx, th, keyed); !ok {
				return false
			}
		}
		minted, err := composerMintCards(st, template, ties, len(keyed) > 0 && len(ties) == 0)
		if err != nil {
			showError(ctx, th, "Key cards", "Couldn't mint a key card for a seated slot.")
			return false
		}
		// Slots without a key: the new cards name no wallet, unless the card that
		// was read did.
		if len(keyed) == 0 && slices.ContainsFunc(minted, untiedCard) && !untiedCardConfirm(ctx, th, untiedCardBody) {
			return false
		}
		cards = append(cards, minted...)
	}

	// FULL vs WATCH-ONLY, and only where a SEATED SLOT came from a seed
	// (fable review r0 M-2).
	//
	// It used to ask `st.reg.count() > 0`, which is the registry of every seed
	// ever TYPED in this flow -- including one the operator typed, declined
	// and replaced with a key record. composerSecretCards cuts only SEATED
	// seeds, so the question was asked, "Full (seed + keys)" was chosen, and
	// the census then reported one plate and no ms1: a question whose answer
	// changed nothing. §7f scopes it to "seed-derived slots", and
	// composerSeedDerivedSlots is that predicate over the same assignments
	// composerSecretCards walks, so the question and the plates cannot
	// disagree.
	if composerSeedDerivedSlots(st) {
		full, ok := composerEngraveModePick(ctx, th, st)
		if !ok {
			return false
		}
		if full {
			secrets, err := composerSecretCards(st)
			if err != nil {
				showError(ctx, th, "Secret plates", "Couldn't encode a seed as ms1.")
				return false
			}
			cards = append(secrets, cards...)
		}
	}

	// ─── H6 §5.3: THE DONE REVIEW IS TWO STEPS ──────────────────────────────
	//
	// (A) one composerPickScreen per held digest a current path carries, which
	// DECIDES; then (B) the census, which REPORTS. The order is forced: a
	// read-only screen cannot carry the decision (W-2 measured 205 taps that
	// moved nothing on exactly that shape), and a census that ran first would
	// have to describe choices nobody had made.
	plates := composerPreimagePlateStep(ctx, th, st)

	// The census carries the SUPPLY paths' title (gui/multisig.go,
	// gui/singlesig.go), not Multisig Build's: the build title is a registered
	// walk anchor (cmd/emu/needle_test.go) whose proof is that exactly one flow
	// draws it, and the composer is a supply-shaped flow, not a build.
	//
	// DRAWN THROUGH composerPageLines' BAND (H6 §5.3 step B), not
	// confirmReviewScreen's own wrap. confirmReviewScreen wraps at
	// `dims.X - 2*8 = 464` px and centres on the WHOLE panel while the
	// navigation column starts at 427, so every row wider than 374 px has its
	// right edge under a button -- the SHIPPED completeness line at 459 px
	// included. That is the W-3 class the composer's paged screens were rebuilt
	// to remove, and H6 adds five more rows to this screen; composerReadScreen
	// has confirmReviewScreen's exact contract (Button3 continues, Button1
	// backs, Button2 pages) inside the band that keeps ink off the buttons.
	if !composerReadScreen(ctx, th, "Plates To Cut",
		composerCensusLines(ctx.Platform.EngraverParams(), cards, plates)) {
		return false
	}

	// ─── §5.4: PREIMAGE PLATES FIRST ────────────────────────────────────────
	//
	// Ordering removes the window in which the md1 plates exist and the preimage
	// does not. The ms1 secret cards keep their place at the head of `cards`
	// above, so the whole run is secrets-then-preimages-then-policy.
	test, goOn := testNetworkGate(ctx, th, "Wallet Policy", cards)
	if !goOn {
		return false
	}
	accepted := composerAcceptedPreimagePlates(plates)
	cut := 0
	for _, p := range accepted {
		plate, err := composerHashlockPlateFor(ctx.Platform, p,
			composerHashlockLocator(p, template, keyed), composerTestNetwork(template))
		if err != nil {
			showError(ctx, th, "Preimage plate", composerCopyPreimagePlateRefusal())
			if cut > 0 {
				return composerAbortPreimageCut(ctx, th)
			}
			return composerAbortNoPreimage(ctx, th)
		}
		composerNotePlateCut("preimage")
		if !NewEngraveScreen(ctx, plate).Engrave(ctx, &engraveTheme) {
			// §8.4's TWO windows, and the ORDER is what creates the second.
			if cut > 0 {
				return composerAbortPreimageCut(ctx, th)
			}
			return composerAbortNoPreimage(ctx, th)
		}
		cut++
	}

	composerNotePlateCut("policy")
	// §10.3: PREIMAGE REQUIRED on the md1 AND the mk1 key cards, never a
	// cardMS1 -- bundlePlateMark's own exclusion, unchanged.
	done := bundleEngraveAfterGate(ctx, th, "Wallet Policy", cards,
		composerPreimageMarkTitle(st), "", test) == bundleEngraveDone
	if !done && cut > 0 {
		return composerAbortPreimageCut(ctx, th)
	}
	if done {
		composerRestoreDoc(ctx, th, keyed,
			append(composerCensusLines(ctx.Platform.EngraverParams(), cards, plates), composerPassphraseLines(st)...))
	}
	return done
}

// composerRestoreDoc shows the restore document at the end of a composer run
// (F-544).
//
// §13.5 named the gap: `restoreDoc` occurred ZERO times in gui/composer*.go, so
// an operator who BUILT a wallet here walked away with steel and no document,
// while the same operator coming through Multisig Build got one. That widens
// F-132's open half -- a backup that omits a required factor without saying so.
//
// The screen is not new. multisigRestoreDocFlow already renders Type,
// Descriptor, first receive/change and an appended inventory, and handles the
// display-only branch for a policy whose addresses it cannot project. This
// wires the composer into it.
//
// THE STATUS LINE IS verifyStatusNotFullyCheckedLine, REUSED AND NOT INVENTED.
// The composer has no verify step, so no pass line is constructible -- and
// multisig_build.go warns beside its own call that an empty status "would render
// as silence, and silence is what reads as a pass". "These plates were not fully
// checked" is exactly true here.
//
// UNSEATED RUNS GET A DOCUMENT TOO. `keyed` is nil unless every slot is seated
// (composerArtifactsFor), and without keys there is no descriptor and no
// address -- but there is still a pile of steel whose inventory is the one fact
// a reader in five years needs. Returning silently there would reproduce the
// silence this follow-up is about, one case narrower.
func composerRestoreDoc(ctx *Context, th *Colors, keyed []string, census []string) {
	head := append([]string{verifyStatusNotFullyCheckedLine},
		verifyStatusScopeLines(verifyStatusNotFullyCheckedLine)...)
	if len(keyed) == 0 {
		restoreDocScreen(ctx, th, append(append(head,
			"This backup is a key-less TEMPLATE plus its key cards.",
			"No descriptor or address can be shown from the template alone:",
			"restore needs the mk1 key cards listed below.",
		), census...))
		return
	}
	tpl, keys, err := md.ExpandWalletPolicyChunks(keyed)
	if err != nil {
		// The keyed card did not expand. Say so and still give the inventory,
		// rather than dropping the document.
		restoreDocScreen(ctx, th, append(append(head,
			"This device could not read the policy back from the plate it just",
			"cut. The plates below are what this run engraved.",
		), census...))
		return
	}
	multisigRestoreDocFlow(ctx, th, keyed, tpl, keys, verifyStatusNotFullyCheckedLine, census)
}

// composerSeedDerivedSlots reports whether any SEATED slot came from a seed.
//
// It walks st.assigned, not st.reg, and that is the distinction §7f turns on:
// the registry holds every seed the operator ever typed in this flow, and a
// seed typed and then not used seats nothing and is cut by nothing.
func composerSeedDerivedSlots(st *composerState) bool {
	for _, a := range st.assigned {
		if a.src < 0 || a.src >= len(st.sources) {
			continue
		}
		if st.sources[a.src].kind == composerSourceSeed {
			return true
		}
	}
	return false
}

// composerSeatedSeeds lists the seeds that made a key of this wallet, one entry
// per slot, with the label that Multisig Build gives its slots. A seed that was
// typed and then not seated is not in it. The words are those of st.reg, which
// wipes them: this list is only read.
func composerSeatedSeeds(st *composerState) *seedRegistry {
	seated := &seedRegistry{}
	for i, a := range st.assigned {
		if a.src < 0 || a.src >= len(st.sources) || st.sources[a.src].kind != composerSourceSeed {
			continue
		}
		if seed, ok := st.reg.at(st.sources[a.src].seedID); ok {
			seed.Label = fmt.Sprintf("your seed for @%d", i)
			seated.seeds = append(seated.seeds, seed)
		}
	}
	return seated
}

// composerPassphraseLines says on the restore document which seeds of this wallet
// need a BIP-39 passphrase. It speaks only for the seeds that were seated in this
// run: a key that was read, and a slot without a key, may come from a seed with a
// passphrase, and no card says so.
func composerPassphraseLines(st *composerState) []string {
	seated := composerSeatedSeeds(st)
	facts := seated.passphraseFacts()
	others := seated.count() < len(st.assigned)
	if len(facts) == 0 {
		return []string{composerCopyPassphraseNoSeed()}
	}
	var lines []string
	switch {
	case seated.usesPassphrase():
		lines = buildPassphraseInventoryLines(facts, false)
		lines[1] = composerCopyPassphraseWithout()
		if len(facts) == 1 {
			// The lines name the seeds only where there are several.
			lines = append(lines, composerCopyPassphraseBelongsTo(facts[0]))
		}
	case others:
		for _, f := range facts {
			lines = append(lines, composerCopyPassphraseNotNeeded(f))
		}
	default:
		lines = buildPassphraseInventoryLines(facts, false)
	}
	if others {
		lines = append(lines, composerCopyPassphraseOtherKeys())
	}
	return lines
}

// composerSecretCards is §7f's "a seed that filled several slots is cut
// ONCE": one ms1 plate per distinct SECRET among the seated seed-derived
// slots, whatever the slot count and whatever the registration count.
//
// The form is ms1, which is what the bundle machinery carries (cardMS1,
// gui/multisig_engrave.go:36) and what Multisig Build's own Full mode cuts.
// The words-plus-SeedQR plate is a backup.Seed, not a bundle card, and needs
// its own plate pass; it is filed with F-455 rather than offered by a picker
// with no builder behind it.
func composerSecretCards(st *composerState) ([]bundleCard, error) {
	// DEDUPED BY THE ENTROPY THE PLATE CARRIES, not by seedID and not by master
	// fingerprint (fable review r0 M-3; fold-r1 review M-5).
	//
	// A seedID is one REGISTRATION, and an operator filling two slots from the
	// same words answers "Type a seed" twice -- which is two registrations of
	// one secret. Measured: that planned TWO ms1 plates with byte-identical
	// strings, labelled "ms1 secret share 1" and "2", so the set carried two
	// bearer plates of one seed and the census counted two shares. §7f: "A
	// seed that filled several slots is cut ONCE."
	//
	// The fingerprint is the right key because it is what composerSeedAccountFor
	// already keys the §4f account rule on (gui/composer_sources.go:291-305),
	// for the same reason stated there: the id would mint the same key twice
	// whenever one master was registered twice. The two are now deduped on the
	// same identity, so a seed that gets ONE account ordinal sequence gets ONE
	// plate.
	//
	// The fingerprint was the first key chosen, because composerSeedAccountFor
	// keys the §4f account rule on it. It is the wrong key for a PLATE: the
	// ms1 is codex32 over the ENTROPY and carries no passphrase, so one seed
	// registered bare and again with a passphrase -- two fingerprints, two
	// wallets -- is the same fifty characters twice. Measured (fold-r1 M-5):
	// two byte-identical bearer plates, a census counting two shares, and
	// nothing on either plate saying which pairing needed the passphrase. The
	// dedup key is therefore sha256(entropy): a digest, never the secret, and
	// exactly the identity of what gets cut.
	seen := map[[32]byte]bool{}
	var out []bundleCard
	for _, a := range st.assigned {
		if a.src < 0 || a.src >= len(st.sources) {
			continue
		}
		src := st.sources[a.src]
		if src.kind != composerSourceSeed {
			continue
		}
		seed, ok := st.reg.at(src.seedID)
		if !ok {
			continue
		}
		entropy := seed.Mnemonic.Entropy()
		key := sha256.Sum256(entropy)
		if seen[key] {
			wipeBytes(entropy)
			continue
		}
		seen[key] = true
		ms1, err := codex32.EncodeMS1(entropy)
		wipeBytes(entropy)
		if err != nil {
			return nil, err
		}
		out = append(out, bundleCard{
			kind:    cardMS1,
			label:   fmt.Sprintf("ms1 secret share %d", len(out)+1),
			strings: []string{ms1},
			summary: "secret seed backup",
		})
	}
	return out, nil
}
