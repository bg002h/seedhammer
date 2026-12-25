package gui

import (
	"errors"
	"fmt"

	"seedhammer.com/md"
)

// The wallet tie screen (SPEC §7c, D5).
//
// SHOWN UNCONDITIONALLY once the shape is complete, and RE-SHOWN after any
// shape edit. The template id is key-independent and origin-invariant but NOT
// shape-invariant: the wrapper, the path list, every lock operand and every
// hash digest enter it. The tie needs every key, so before the seating the
// command makes untied cards.
//
// THE ORIGINS COME FROM THE DECODED CHUNKS. ExpandWalletPolicyChunks resolves
// each slot's origin through the same precedence the consuming path uses
// (md/expand.go:115-135), so the "expects a key at" line the operator writes
// down is the origin slotMatchesCard will actually compare a card against.
// Reading it off composerState would print a promise instead of a fact.
//
// PAGED, because the body grows one line per slot and the grammar admits 32.

// composerTieChange says WHAT about this screen moved since the operator last
// read it. Three states, because the screen makes two separable promises and
// one bool cannot tell them apart.
type composerTieChange int

const (
	composerTieUnchanged composerTieChange = iota
	// composerTieIdMoved: the Template-ID (or its kind) differs, so a card tied
	// before names another wallet.
	composerTieIdMoved
	// composerTieOriginsMoved: the id is the same and the per-slot origins
	// this screen tells the operator to mint against are not. The card fails in
	// slotMatchesCard with errSeatNoSlot.
	composerTieOriginsMoved
)

// composerTieDelta compares what the operator was last shown with what they
// are being shown now.
//
// WHY NOT "DID THE CHUNKS CHANGE", and why not "did the id change" either.
//
// It compared chunk sets once, and journey I-5 measured the banner firing while
// the Template-ID printed two lines below it was byte-identical -- so the line's
// sentence, "this id changed", was false. Narrowing it to the id alone fixed
// that sentence and BROKE something else: review I-2 constructed a policy where
// seating slot @0 at an unusual account shifts the advertised origins of the
// still-unseated slots, under an id that cannot move (WalletDescriptorTemplateId
// is origin-invariant by construction, md/template_id.go:22-38). The operator
// had already written those origins down and minted a cosigner card from them.
// Narrowing removed a warning that was doing real work.
//
// So the banner was RIGHT TO FIRE and its text was wrong. Both facts the screen
// instructs the operator to copy are compared, and the caller says which one
// moved instead of asserting the id did.
//
// Unreadable input reports the ID as moved. Between a spurious warning and a
// missing one on a screen about to become steel, the spurious one is the
// survivable mistake.
// composerOriginMemory is the last origin each slot was seen ADVERTISING, and
// it is never pruned.
//
// It exists because the comparison has to survive a GAP. Review I-4's walk: a
// cosigner mints a card for "Slot @2 expects a key at m/48h/0h/2h/2h"; the
// operator then seats every slot, which empties the advertising set entirely;
// then releases @2, which now advertises a different origin. Comparing each
// reading against the one before it is silent at every step -- the middle
// reading has nothing in it to differ from -- while the card the cosigner is
// holding now matches no slot at all and is refused with errSeatNoSlot.
//
// Remembering per slot rather than per reading is what closes that. A slot that
// departs the set keeps its last advertised origin on the books, so when it
// comes back the comparison still has something to compare against.
type composerOriginMemory map[uint8]string

// remember records an advertising set. It only ever ADDS: a slot missing from
// `now` has been seated, and forgetting it there is precisely the gap above.
func (m composerOriginMemory) remember(now map[uint8]string) {
	for idx, origin := range now {
		m[idx] = origin
	}
}

func composerTieDelta(shown []string, seen composerOriginMemory, current []string) (composerTieChange, map[uint8]string) {
	nowOrigins, originsErr := composerAdvertisedOrigins(current)
	if len(shown) == 0 {
		return composerTieUnchanged, nowOrigins
	}
	wasID, wasKind, err := md.FormAwareIdChunks(shown)
	if err != nil {
		return composerTieIdMoved, nowOrigins
	}
	nowID, nowKind, err := md.FormAwareIdChunks(current)
	if err != nil {
		return composerTieIdMoved, nowOrigins
	}
	// The KIND is compared too (review M-3). A template id and a policy id are
	// both 16 bytes of hex and differ for the same wallet; md/template_id.go
	// exists to keep the two spaces apart, and comparing the bytes alone would
	// let a crossing read as no change at all.
	if wasID != nowID || wasKind != nowKind {
		return composerTieIdMoved, nowOrigins
	}
	// This leg returns OriginsMoved, NOT IdMoved. By the time it runs the ids
	// have been proved equal, so claiming the id changed would print that
	// sentence above a byte-identical Template-ID -- journey I-5's exact shape,
	// reintroduced by the error path of its own fix. Unreachable today
	// (ExpandWalletPolicy has no error returns), which is precisely why it is
	// worth getting right now rather than the day it becomes reachable.
	if originsErr != nil {
		return composerTieOriginsMoved, nil
	}
	// Against MEMORY, not against the previous reading. A slot still asking for
	// a card whose origin differs from the last one it asked with is a slot
	// somebody may already have minted the wrong card for. A slot absent from `seen`
	// has never advertised before and cannot have been minted against; a slot
	// absent from `nowOrigins` is seated, and the operator answering the
	// instruction is not the instruction changing under them.
	for idx, origin := range nowOrigins {
		if was, ok := seen[idx]; ok && was != origin {
			return composerTieOriginsMoved, nowOrigins
		}
	}
	return composerTieUnchanged, nowOrigins
}

// composerAdvertisedOrigins is the per-slot "expects a key at" facts -- the
// origins this screen is INSTRUCTING the operator to mint a card against.
//
// ONLY THE SLOTS STILL ADVERTISING ONE. A slot that is already seated is not an
// instruction, it is a report of what was seated, and including it made this
// comparison fire on a sole-slot policy the moment it was seated at a
// non-default account: "Cards minted for the old origins will not seat here"
// with no unseated slot left to mint for. That is the very class of false
// warning this predicate exists to remove, so it was worth a second pass to
// notice. Review I-2's case survives the restriction, because there it is @1
// and @2 -- both unseated -- that move.
//
// The split is FingerprintPresent, the SAME predicate composerTieLines uses to
// choose between "Slot @N: <fp> <path>" and "Slot @N expects a key at <path>".
// Sharing the predicate is the point: this compares exactly the rows the screen
// phrases as an instruction, so the comparison cannot drift away from the text
// it is guarding. (It is not XpubPresent. A declared origin carries a
// fingerprint and no xpub on a keyless template, so XpubPresent is false on
// every row and skipping by it skips nothing -- measured, by writing that
// version first and watching the sole-slot test still fire.)
func composerAdvertisedOrigins(chunks []string) (map[uint8]string, error) {
	_, keys, err := md.ExpandWalletPolicyChunks(chunks)
	if err != nil {
		return nil, err
	}
	out := make(map[uint8]string, len(keys))
	for _, k := range keys {
		if k.FingerprintPresent {
			continue // seated: a report of what was seated, not an instruction
		}
		out[k.Index] = k.OriginPath.String()
	}
	return out, nil
}

// composerTieLines builds the screen. `keyedChunks` is nil until a policy
// has been seated; when present the keyed id and the wallet's tie are added.
func composerTieLines(templateChunks, keyedChunks []string, change composerTieChange) ([]string, error) {
	tid, tkind, err := md.FormAwareIdChunks(templateChunks)
	if err != nil {
		return nil, err
	}
	_, keys, err := md.ExpandWalletPolicyChunks(templateChunks)
	if err != nil {
		return nil, err
	}

	var lines []string
	switch change {
	case composerTieIdMoved:
		lines = append(lines, composerCopyIdChanged(), "")
	case composerTieOriginsMoved:
		lines = append(lines, composerCopyOriginsChanged(), "")
	}
	// tkind renders its own label, so a template can never be labelled with a
	// policy's word.
	lines = append(lines, fmt.Sprintf("%s: %x", tkind, tid))
	tieLine, tieFlag := "Wallet tie: needs every key", "--untied"
	if len(keyedChunks) > 0 {
		kid, kkind, err := md.FormAwareIdChunks(keyedChunks)
		if err != nil {
			return nil, err
		}
		lines = append(lines, fmt.Sprintf("%s: %x", kkind, kid))
		tieLine = underivableWalletBody
		tie, err := md.WalletTie(keyedChunks)
		if err == nil {
			tieLine, tieFlag = fmt.Sprintf("Wallet tie: %x", tie), fmt.Sprintf("--tie %x", tie)
		} else if !errors.Is(err, md.ErrWalletTieNoAddress) {
			return nil, err
		}
	}
	lines = append(lines, tieLine)
	// This device refuses the card of an xpub in a test wallet.
	key := "<xpub>"
	if !isMainnet(walletNetwork(keyPaths(keys))) {
		key = "<tpub>"
	}
	lines = append(lines,
		"",
		"mk encode --xpub "+key+" --origin-fingerprint <fp>",
		"  --origin-path <path> "+tieFlag,
		"",
		composerCopyOwnWallet(),
		"",
	)
	// One line per slot. A slot that will stay UNSEATED names the origin a
	// card must declare; a seated one names the source's own declaration
	// instead (§7c).
	for _, k := range keys {
		if k.FingerprintPresent {
			lines = append(lines, fmt.Sprintf("Slot @%d: %x %s",
				k.Index, k.Fingerprint, k.OriginPath))
			continue
		}
		lines = append(lines, fmt.Sprintf("Slot @%d expects a key at %s",
			k.Index, k.OriginPath))
	}
	return lines, nil
}

// composerTieFlow shows the screen.
//
// TWO false RETURNS, TOLD APART (review N-1 / F-528). `forward` false means the
// operator stepped Back and the caller should return them to the shape;
// `shown` false means the screen was never drawn at all, because the lines
// could not be built and an error screen went up instead.
//
// The caller has to tell them apart, because it records what the operator was
// SHOWN -- the chunk set behind the id, and the origins each slot advertised.
// Recording after a render failure makes the device believe it displayed an id
// nobody saw, and a later §8s banner then speaks of a card made before for an
// id that was never on screen.
func composerTieFlow(ctx *Context, th *Colors, templateChunks, keyedChunks []string, change composerTieChange) (forward, shown bool) {
	lines, err := composerTieLines(templateChunks, keyedChunks, change)
	if err != nil {
		showError(ctx, th, "Template", "Couldn't read back the template this device just built.")
		return false, false
	}
	return composerReadScreen(ctx, th, "Template", lines), true
}
