package gui

import (
	"seedhammer.com/hashlock"
	"seedhammer.com/sysw"
)

// syswSession is the systemwide payload the machine currently holds.
//
// SPEC_systemwide_payloads §3.2.1, transcribed. ONE entry, not a list: loading
// a second replaces the first outright. A list would raise "which payload did
// this record come from" at every consumption, and that question has exactly one
// safe answer when there is only ever one.
//
// LIFETIME IS THE PROCESS. Cleared when the firmware restarts and at no other
// time — there is no timer and no idle wipe (decision 2). No flow clears it on
// exit, because a flow that did would silently reintroduce the per-program KDF
// that "once per session" exists to avoid.
//
// This is the NON-WIPING class by the operator's explicit ruling and by EPD §2.2
// item 12 before it. Nothing here claims the records are scrubbed.
type syswSession struct {
	loaded bool

	// identity is sysw.Identity over the region bytes — NOT the EPD §6.6
	// digest, which does not exist when pub_len == 0 and would therefore give
	// every secrets-only payload one shared identity.
	identity [32]byte

	// compared is set per [compared] (§12.2): the operator compared the
	// displayed digest, OR the payload opened. NOT "the operator compared the
	// digest" alone — that is one of two routes, and glossing it as the whole
	// rule is how a second definition gets written.
	compared bool

	sealed bool

	// weak names the [cliff] result for brevity only. [cliff] is a WORD COUNT,
	// so weak == false does not mean strong.
	weak bool

	// digestShown records whether this payload HAD a digest to show —
	// `[digest-shown]` (§12.4), which is exactly `pub_len > 0`.
	//
	// It is here for the UNLOAD confirmation and nothing else. Reloading has to
	// re-earn `[compared]` (§12.2), and what that costs depends on which of the
	// two routes is still open: a plaintext payload costs one digest comparison,
	// a sealed one a passphrase entry and its KDF, and a SEALED payload with no
	// digest costs the passphrase and NOTHING ELSE will do, because the AEAD
	// open is then the only route there is. The screen cannot say that without
	// knowing which case it is in, and the record list cannot answer it.
	digestShown bool

	// records are classified ONCE, at load. Re-sniffing at the point of use
	// would let one byte string be admitted as one class and consumed as
	// another.
	records []syswRecord

	// kitCut is the kit door's " (cut)" record (SPEC_systemwide_payloads.md
	// 14e): the (card, plate) pairs, 0-based, whose plate was cut since THIS
	// payload was loaded. It lives in the session, so LOAD AGAIN (a fresh
	// session) and UNLOAD (no session) clear it, and nothing is written to
	// flash.
	kitCut map[[2]int]bool
}

type syswRecord struct {
	publicSection bool // public bytes remain clear even in a sealed container
	class         sysw.Class
	body          string

	// unconfirmed is `[mdmk-decode]` (§12.6) for a ClassMDMK record — the
	// payload does not contain the complete card set this record belongs to,
	// or that set does not reassemble and decode — and `[mt-decode]` for a
	// ClassMt record (complete, parses as a transaction, wtxid binds). Always
	// false for every other class.
	//
	// Set ONCE, at load, for the same reason `class` is: classification is
	// at-load (§3.2.1), and a confirmation re-decided at the point of use would
	// let one byte string be admitted under one answer and consumed under
	// another. It is also not free -- it runs the real decoders.
	unconfirmed bool
}

// load replaces whatever was held. Returns the flags the consuming screen must
// show (§3.3.3).
// `compared` is decided by the LOAD FLOW, which is the only place that can see
// both of [compared]'s routes (§12.2): the operator confirming the displayed
// digest, and a successful AEAD open. Passing it in keeps that decision in one
// place instead of letting each caller invent half the rule.
func (s *syswSession) load(p *sysw.Payload, identity [32]byte, sealed, cliffAbove, compared, digestShown bool) {
	*s = syswSession{loaded: true, identity: identity, sealed: sealed, weak: !cliffAbove,
		compared: compared, digestShown: digestShown}

	// `[mdmk-decode]` (§12.6) is a WHOLE-PAYLOAD question -- a card set is
	// confirmed by the presence of its other chunks -- so it is computed once
	// over every record rather than per record.
	//
	// Public THEN Secret, matching the append order below, because the indices
	// come back into the list that was passed in. Passing the secret records too
	// costs nothing and changes no answer: ClassMDMK is not a secret class, so
	// every md1/mk1 is in Public in both container variants. It is passed anyway
	// so that the indices need no adjustment -- an offset applied here is the
	// kind of arithmetic that marks the wrong card.
	all := make([]string, 0, len(p.Public)+len(p.Secret))
	all = append(all, p.Public...)
	all = append(all, p.Secret...)

	unconfirmed := make(map[int]bool)
	for _, i := range sysw.MDMKUnconfirmed(all) {
		unconfirmed[i] = true
	}
	// `[mt-decode]`: the same whole-payload question for mt1 chunk sets. An
	// unconfirmed mt record counts as SECRET for flags exactly as an
	// unconfirmed md1/mk1 does — reassembly-plus-parse is mt's only semantic
	// arbiter, so an unconfirmable record may hold anything.
	for _, i := range sysw.MTUnconfirmed(all) {
		unconfirmed[i] = true
	}
	for i, r := range all {
		s.records = append(s.records, syswRecord{
			publicSection: i < len(p.Public),
			class:         sysw.Classify(r),
			body:          r,
			unconfirmed:   unconfirmed[i],
		})
	}
}

// take returns the first record of the wanted class, or false.
//
// It refuses while compared is false: a record may not be handed to a program
// until the payload it came from has been authenticated by one of [compared]'s
// two routes.
func (s *syswSession) take(want sysw.Class) (string, bool) {
	if !s.loaded || !s.compared {
		return "", false
	}
	for _, r := range s.records {
		if r.class == want {
			return r.body, true
		}
	}
	return "", false
}

// takeAll returns EVERY record of the wanted class, in payload record order.
//
// It exists because a cosigner SET is not the shape `take` serves. `take` is
// first-match, which is right for a seed or a passphrase — there is one, and a
// program consumes it once. A multisig policy consumes a set, and S1's whole
// deliverable is that the payload supplies it.
//
// ORDER IS PART OF THE CONTRACT, not a convenience: record order fixes @N
// assignment in the assembled policy, and @N order is identity-bearing
// (md/encode_multisig.go's ordering contract — two callers supplying the same
// keys in different orders mint different, both valid, policies). So this
// returns the records in the order the payload holds them.
//
// What it does NOT promise, because it cannot from here: that the CARDS those
// records assemble into come out in the same order. A chunked card completes on
// its LAST chunk, so an interleaved payload completes its cards in a different
// order than it lists them. Closing that gap is groupRecordsByCard's job
// (gui/multisig_build_payload.go), and the Build path calls it on this output
// before anything consumes it. Stating the guarantee here without naming where
// it is actually obtained is how the claim outlived its mechanism the first
// time.
//
// It inherits `take`'s guard verbatim: a record may not be handed to a program
// until the payload it came from has been authenticated by one of [compared]'s
// two routes (§12.2). Authentication is stakes, not spelling — with
// fingerprints omitted by default, a swapped cosigner card is invisible on the
// review screen that exists to catch it — so this stays a refusal.
//
// `ok=false` means REFUSED (unloaded or unauthenticated). A compared payload
// holding no records of the class returns `(nil, true)`: "none present" and
// "not allowed to look" are different answers, and the Build path names a
// different route for each.
func (s *syswSession) takeAll(want sysw.Class) ([]string, bool) {
	if !s.loaded || !s.compared {
		return nil, false
	}
	var out []string
	for _, r := range s.records {
		if r.class == want {
			out = append(out, r.body)
		}
	}
	return out, true
}

// has reports whether a class is present, WITHOUT the compared gate, so a menu
// can offer "from payload" before the operator has compared anything.
func (s *syswSession) has(want sysw.Class) bool {
	if !s.loaded {
		return false
	}
	for _, r := range s.records {
		if r.class == want {
			return true
		}
	}
	return false
}

// cardSet is THE payload→gatherer seam: every md1/mk1 record the loaded payload
// holds, with each card's chunks made contiguous.
//
// It exists because a CARD is not the shape `take` serves. `take` is
// first-match, which is right for a seed or a passphrase — there is one, and a
// program consumes it once. A card is a chunk SET: single-sig's md1 alone is 3
// records and the BlueWallet 2-of-3 is 6, so handing a gatherer the first record
// hands it a fraction of a card, which completes nothing and counts zero (F-76).
//
// ONE function, four call sites — the Build path's cosigner source and the
// three card doors — because "which records make up the payload's cards" must
// have exactly one answer. groupRecordsByCard is what makes payload record
// order survive an interleaved payload; see it for the measurement.
//
// `want` IS ALWAYS sysw.ClassMDMK, and it is a parameter rather than a constant
// on purpose: §13 D7 requires every consumption site to HARD-CODE the one class
// it admits, so that TestEverySyswConsumptionSiteNamesAnAdmittedClass can
// reconcile each door against §3.3.2. A helper that chose the class for its
// callers would take four sites out of that oracle's reach — which is the
// defect the oracle exists to catch, not an exemption to claim. The chunk
// grouping below is md1/mk1-specific and no other class is a card.
func (s *syswSession) cardSet(want sysw.Class) ([]string, bool) {
	records, ok := s.takeAll(want)
	if !ok {
		return nil, false
	}
	return groupRecordsByCard(records), true
}

// The two alternatives to FROM PAYLOAD, and the whole of F-437.
//
// A choice must name what it DOES. `ENTER IT` is honest for a seed, a
// passphrase or free text, where declining opens the keyboard. It was a
// FALSEHOOD at the four offers whose decline arm is a card gather — the three
// md1-card doors and S2's Descriptor offer, which falls through to the same
// gather — because this device has no keyboard for a card. The operator was
// offered a route that does not exist and, with no camera and a payload in
// hand, one that cannot be made to exist.
const (
	syswAltEnter = "ENTER IT"
	syswAltScan  = "SCAN CARDS"
)

// syswChoose draws the source picker and reports whether FROM PAYLOAD won.
//
// PAYLOAD FIRST: every caller checks `has(want)` before drawing, so the loaded
// record is the expected answer and ChoiceScreen opens on index 0. Back still
// declines, as everywhere else.
//
// THE SCAN DECLINE ARM IS NOT OFFERED WHERE NO SCAN IS (Refugium plan F7 §4.2).
// Then the payload is the only route, a picker of one row is not a choice
// (§13 D9's rule), and FROM PAYLOAD is taken without drawing it; Back on the
// gather that follows still leaves.
func syswChoose(ctx *Context, th *Colors, title, lead, alt string) bool {
	if alt == syswAltScan && !ctx.scanOffered() {
		return true
	}
	cs := &ChoiceScreen{Title: title, Lead: lead, Choices: []string{"FROM PAYLOAD", alt}}
	choice, ok := cs.Choose(ctx, th)
	return ok && choice == 0
}

// syswOffer asks whether to take a record of `want` from the loaded payload.
//
// Returns ok=false when there is nothing to offer OR the operator declines, so
// every caller is `if body, ok := syswOffer(...); ok { … }` and otherwise falls
// through to its existing input path. That shape keeps the payload strictly
// ADDITIVE: a machine with no payload behaves exactly as it did before.
//
// The four programs that do not share seedEntryFlow each call this — measured,
// they share no helper at all, which is why the seam covers 4 of 8 programs and
// the other four are wired individually (plan stage 5d).
func syswOffer(ctx *Context, th *Colors, want sysw.Class, lead string) (string, bool) {
	return syswOfferTitled(ctx, th, want, "Input", lead)
}

// syswOfferTitled is syswOffer under a caller-chosen title, so a per-seed
// passphrase prompt can say which seed it is for (SPEC 4.1).
func syswOfferTitled(ctx *Context, th *Colors, want sysw.Class, title, lead string) (string, bool) {
	return syswOfferAlt(ctx, th, want, title, lead, syswAltEnter)
}

// syswOfferAlt is syswOfferTitled naming its own decline route, for the doors
// whose decline arm is a card gather rather than a keyboard (F-437).
func syswOfferAlt(ctx *Context, th *Colors, want sysw.Class, title, lead, alt string) (string, bool) {
	if ctx.sysw == nil || !ctx.sysw.has(want) {
		return "", false
	}
	if !syswChoose(ctx, th, title, lead, alt) {
		return "", false
	}
	return ctx.sysw.take(want)
}

// syswWarnMS1Shaped is H6 §9's warning at the OK of a TEXT-ENTRY screen, shared
// by the two programs that cut a typed string (Engrave Text and BIP-39
// Password).
//
// IT LIVES HERE BECAUSE NEITHER PROGRAM OWNS IT. Both call it, the body is one
// string by decision (§9: "two near-identical bodies is how one of them goes
// stale"), and a copy in either flow file would be the second answer to a
// question with one answer.
//
// EARLIER THAN THE CONFIRM SUMMARY, on the entry screen itself: both confirm
// summaries are already paged (ftConfirmFlow, ppConfirmFlow), and a warning
// that arrives after the operator has walked four more fields arrives after
// they have stopped asking whether they are in the right program.
//
// ONCE PER COMPOSITION, RE-ARMED BY AN EDIT, and `accepted` is how: it holds the
// exact text the operator was warned about, so paging back to this screen and
// pressing OK again is silent while changing one character warns again.
//
// THE PREDICATE IS hashlock.IsMS1Shaped, the host's looks_like_ms1 ported byte
// for byte -- NO CHECKSUM. That is H2 §2 rule 3's own argument: a GROUPED plate
// is what `ms hashlock`'s card prints and therefore what an operator retypes,
// and codex32.IsPreimage would answer false for it.
//
// It returns false when the operator declined, which the caller treats as "stay
// on this screen". It is NEVER a refusal: continuing cuts the string as typed.
func syswWarnMS1Shaped(ctx *Context, th *Colors, title, text string, accepted *string) bool {
	if !hashlock.IsMS1Shaped(text) || *accepted == text {
		return true
	}
	if !composerConfirmScreen(ctx, th, title, composerConfirmBody(composerCopyHashlockLooksLikeMS1())) {
		return false
	}
	*accepted = text
	return true
}

// syswNoticeHashlockPhrase is H6 §8.8's notice, drawn at progPassword when the
// loaded payload holds a hashlock phrase and no BIP-39 passphrase.
//
// THE ASYMMETRY IT REMOVES: §9 gives the passphrase program a warning for an
// operator who TYPES an ms1 string at it -- the rarer mistake, with no funds
// consequence -- while the operator whose payload literally CONTAINS a hashlock
// phrase got nothing at all. Silence is today's behaviour, so the test is
// whether the wrong outcome is worse than saying nothing; here saying nothing is
// what routes the operator around the guard, so it is worse.
//
// AND NOT WHEN A `pass:` RECORD IS ALSO PRESENT: then syswOfferAlt DOES draw,
// the operator is offered the passphrase the program is for, and a notice
// beside it would be answering a question nobody asked.
func syswNoticeHashlockPhrase(ctx *Context, th *Colors) {
	if ctx.sysw == nil || !ctx.sysw.has(sysw.ClassPhrase) || ctx.sysw.has(sysw.ClassPassphrase) {
		return
	}
	showError(ctx, th, "BIP-39 Password", composerCopyHashlockPhraseNotPassphrase())
}

// syswOfferCards is syswOffer for a CARD SET: it hands back every md1/mk1
// record the payload holds, not the first one.
//
// F-76. The three card doors used syswOffer and seeded the gatherer with the
// single record it returned, so a payload holding all six chunks of one good
// md1 card reached the gather screen as `md1 descriptors: 0` — measured at the
// Wallet Policy and Engrave Bundle doors, and `mk1 keys: 0` for a two-chunk mk1
// key card. Seeding the same chunks past the door counted 1 every time, which
// is what proved the cards were fine and the door was the constraint.
//
// The records still enter through bundleGatherer.offer() exactly as a scanned
// card does — this changes HOW MANY records reach the gather, never how they
// are admitted — so dedup, chunk assembly and the BCH integrity gate are
// unchanged. Build Policy has fed its gather this way since S1.
//
// `want` is passed in rather than hard-coded here for the reason cardSet
// states: every consumption site names its own admitted class, where §3.3.2 can
// be checked against it.
func syswOfferCards(ctx *Context, th *Colors, want sysw.Class, lead string) ([]string, bool) {
	if ctx.sysw == nil || !ctx.sysw.has(want) {
		return nil, false
	}
	if !syswChoose(ctx, th, "Input", lead, syswAltScan) {
		return nil, false
	}
	return ctx.sysw.cardSet(want)
}

// chunkSink is what the two single-card gatherers (md1Gatherer, mk1Gatherer)
// have in common: an offer() that VALIDATES on the way in — BCH checksum, chunk
// header, chunk-set-id match, duplicate index — and a way to say whether a set
// has been identified yet.
type chunkSink interface {
	offer(string) gatherStatus
	isPrimed() bool
	// unreadText is the sentence for the last chunk this release does not read.
	unreadText() string
}

// syswPrimeCard completes an ALREADY-IDENTIFIED chunk set from the loaded
// payload, so Inspect works on a payload-sourced card.
//
// F-76's original scope. mk1GatherFlow and md1GatherFlow primed a fresh
// gatherer with the ONE string handed to them and then opened
// ctx.Platform.NFCReader() for the rest. A payload-derived card has no tags:
// every chunk is already in p.Public and the gatherer had no way to reach them,
// so Inspect on a chunked record — the ordinary case — stranded the operator on
// a scan-waiting screen whose only exit was Back.
//
// THROUGH offer(), NEVER AROUND IT. offer() is where a chunk is checked, so a
// second insertion path would be a second way for a chunk to join a card and
// only one of them would validate. A corrupted chunk in a payload is answered
// gatherIgnored here exactly as it is on a scan, and the card simply does not
// complete.
//
// PRIMED-ONLY, and that is a safety property rather than an optimisation: an
// unprimed gatherer ADOPTS the first set it is offered, so feeding it the
// payload could silently substitute a payload card for the card the operator
// asked about. Once `first` has primed the set, every record fed here can only
// ADD to that set — offer() answers gatherForeign to any other chunk-set-id.
func syswPrimeCard(ctx *Context, g chunkSink) (unread string) {
	if ctx.sysw == nil || !g.isPrimed() {
		return
	}
	pool, ok := ctx.sysw.cardSet(sysw.ClassMDMK)
	if !ok {
		return
	}
	for _, r := range pool {
		// The first unread string names the refusal (R16).
		if g.offer(r) == gatherUnsupportedVersion && unread == "" {
			unread = g.unreadText()
		}
	}
	return unread
}
