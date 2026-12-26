package gui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"seedhammer.com/mk"

	"seedhammer.com/address"
	"seedhammer.com/md"
	"seedhammer.com/nonstandard"
	"seedhammer.com/sysw"
)

// ─── The Wallet Policy program (plan D5) ─────────────────────────────────────
//
// Engrave a wallet policy that came from OUTSIDE this device, with PROOF of
// which wallet it is.
//
// The transport is not new — this reuses bundleGatherFlowResume and
// bundleEngrave verbatim, so a card enters through the same offer(), the same
// deduplication and the same validation it would in Engrave Bundle. What is new
// is the consent surface between them.
//
// WHY A CONSENT SCREEN WAS THE MISSING PIECE. Engrave Bundle's review reads
// "N cards verified" plus a per-card label: it says the chunks reassembled, and
// nothing about which wallet is about to be committed to steel. Plan D2 makes
// proof concrete — derived addresses plus a named wallet id — and says the
// derivation belongs ON the consent path rather than beside it. So the
// addresses are lines on the consent screen, not a side trip: an operator who
// taps straight through still passes them.

// walletPolicyFlow is the walletPolicy program front door.
func walletPolicyFlow(ctx *Context, th *Colors) {
	const title = "Wallet Policy"
	// THE DOOR IS A SCREEN IN EVERY STATE SINCE THE COMPOSER (§7a, C6).
	// Before it, a payload holding neither a card nor a descriptor fell
	// straight through to the NFC gather below with no screen at all, so an
	// operator with an empty machine met a wait instead of a choice. Each
	// choice names the route it takes, which is F-437's ruling applied to the
	// door rather than to one offer inside it.
	// THE DOOR IS A LOOP, so Back out of Build lands on the door rather than
	// on the carousel: Build is one level down from the door, and every other
	// Back on this device steps back one level.
	var route composerRoute
	for {
		var ok bool
		route, ok = composerDoorFlow(ctx, th)
		if !ok {
			return
		}
		// H6 §5.2's route is a LOOP MEMBER for composerRouteBuild's own reason:
		// it is one level down from the door, so a Back out of it lands on the
		// door rather than on the carousel.
		if route == composerRouteHashlockPlates {
			composerHashlockPlatesFlow(ctx, th)
			continue
		}
		if route != composerRouteBuild {
			break
		}
		composerFlow(ctx, th)
	}
	if route == composerRouteFromPayload {
		// The payload's cards are offered ONCE, before gathering, through the SAME
		// offer() a scanned card enters by -- bundleFlow does it this way and for
		// the reason stated there: a separate insertion path would be a second way
		// for a card to join the set, and only one of them would have the checks.
		//
		// EVERY md1/mk1 RECORD, not the first (F-76): a card is a chunk SET, and one
		// record of it completes nothing.
		if bodies, ok := syswOfferCards(ctx, th, sysw.ClassMDMK, "Cards from where?"); ok {
			ctx.syswBundleSeeds = bodies
		} else if body, ok := syswOfferAlt(ctx, th, sysw.ClassDescriptor, "Input",
			"Wallet policy from where?", syswAltScan); ok {
			// S2's SECOND offer at the SAME door, and it is a second offer rather
			// than a widened first one for the reason newInputFlow states at its own
			// pair (gui.go:2761-2767): syswOffer takes ONE class. So this screen is
			// reached only when the payload holds a Descriptor record AND either
			// holds no md1 card or the operator declined it.
			//
			// A `Descriptor` record IS an outside wallet policy -- which is this
			// program's whole subject -- so it belongs here and not behind a new
			// menu. What it is NOT is a card: it carries no chunks, nothing to
			// gather, deduplicate or reassemble, and no cosigner plates to cut
			// alongside. So it routes to the descriptor screen and this call
			// RETURNS; the md1-card path below is untouched.
			//
			// `SCAN CARDS`, not `ENTER IT` (F-437). This screen shipped offering to
			// let the operator "enter" a wallet policy, and DECLINING it falls
			// through to the md1 card gather below -- an NFC wait, on a device with
			// no keyboard and no camera. The choice now names the route it actually
			// takes.
			//
			// WHAT CLASSIFICATION ACTUALLY PROVED, and it is not what an earlier
			// version of this comment claimed. It proved something about
			// `strings.TrimSpace(body)`, because that is the string
			// classifyConstellation hands the arm -- while `take` returns `r.body`
			// unmodified (gui/sysw_session.go:123). The shipped corpus row
			// `whitespace/leading-space-bip380` is the standing counterexample: it
			// is `host_admits: true` and single-line, so the seam suite REQUIRES it
			// to classify, and its raw bytes do not re-parse. So the trim is applied
			// here too, and the two sides are now the same string by construction
			// rather than by assertion.
			//
			// The half that was always true is the one that matters: the record is
			// §4.7-ADMITTED. DescriptorScreen encodes on the way to a plate, and
			// admission is what keeps a §4.2 zero-Script descriptor -- the titled
			// zero-key BlueWallet shape -- out of Descriptor.encode's panicking
			// default arm. Parsing proves only that a descriptor exists; admission
			// proves it is one of §4.7's seven forms with every conjunct holding.
			//
			// The error return stays. It is no longer guarding an impossibility, and
			// even when it was, a silent nil dereference would have been a worse
			// answer than leaving the program.
			desc, err := nonstandard.OutputDescriptor([]byte(strings.TrimSpace(body)))
			if err != nil {
				showError(ctx, th, title, "Couldn't read the wallet policy from the payload.")
				return
			}
			descriptorFlow(ctx, th, desc)
			return
		}
	}
	var gathered []bundleCard
	for {
		// Resume with what was already scanned: Back from consent returns to the
		// gather WITH THE CARDS STILL ON IT (the "going back should lose nothing"
		// directive). Back at the gather itself leaves the program.
		cards, ok := bundleGatherFlowResume(ctx, th, title, gathered)
		if !ok {
			return
		}
		gathered = cards
		// device-csid-warning Contract 3: notice modal at gather set completion.
		showBundleCSIDMismatchNotices(ctx, th, title, cards)
		md1, ok := walletPolicyMd1(cards)
		if !ok {
			showError(ctx, th, title, "Supply exactly one wallet policy (md1) card.")
			continue
		}
		keyCards, ids, err := walletPolicyKeyCards(cards)
		if err != nil {
			showError(ctx, th, title, "Couldn't read one of the key cards.")
			continue
		}
		lines, err := walletPolicyConsentLines(md1, keyCards, ids...)
		if err != nil {
			showError(ctx, th, title, err.Error())
			continue
		}
		if !loadedCardsGate(ctx, th, cards) {
			continue // Back → re-gather, cards intact.
		}
		if !walletPolicyConsentScreen(ctx, th, title, lines) {
			continue // Back → re-gather, cards intact.
		}
		chosen, ok := bundleChooseCards(ctx, th, title, cards)
		if !ok {
			continue
		}
		bundleEngrave(ctx, th, title, chosen, "", "")
		return
	}
}

// walletPolicyConsentScreen shows the proof. Its lines stay clear of the buttons,
// and it goes on only once the last page, with the addresses, was shown.
func walletPolicyConsentScreen(ctx *Context, th *Colors, title string, lines []string) bool {
	return composerReadScreen(ctx, th, title, lines)
}

// walletPolicyMd1 picks the ONE wallet-policy md1 out of the gathered set.
//
// Deliberately NOT extractSuppliedMd1, and the difference is mk1. That function
// refuses any key card, because Engrave Multisig's supply is "one policy, and
// the seed supplies the rest". Here key cards are legitimate cargo: an operator
// engraving someone else's wallet policy may hold its key plates too, and
// bundleEngrave cuts every card in the set. A secret card is still refused —
// ms1 is refused upstream at classify, and this is the defensive second line.
func walletPolicyMd1(cards []bundleCard) ([]string, bool) {
	var md1 []string
	count := 0
	for _, c := range cards {
		switch c.kind {
		case cardMD1:
			count++
			md1 = c.strings
		case cardMS1:
			return nil, false
		}
	}
	if count != 1 {
		return nil, false // 0 (nothing to prove) or ≥2 (which one is the wallet?).
	}
	return md1, true
}

// walletPolicyConsentLines is the proof (plan D2), in the order an operator
// checks it: which wallet, what shape, what the key cards name, where it pays.
// ids are the set ids of keyCards.
func walletPolicyConsentLines(md1 []string, keyCards []mk.Card, ids ...string) ([]string, error) {
	read := readKeyCards(keyCards, ids)
	var tieLines []string
	tpl, keys, err := md.ExpandWalletPolicyChunks(md1)
	if err != nil {
		return nil, errors.New(unreadCardOr(err, "Couldn't decode the supplied wallet policy."))
	}

	// D3's first half: a KEYLESS template plus gathered mk1 key cards is a
	// wallet this device can prove, once each card is seated at the slot whose
	// declared origin it matches. Skipping the gather is still valid and still
	// reaches consent — without address proof — which is D3's second half and
	// shipped first.
	//
	// Only when the template carries no keys of its own. A full-policy card
	// already has them, and seating over the top would let a stray key card
	// silently replace one the policy declared.
	if len(keyCards) > 0 && templateIsKeyless(keys) {
		seated, err := seatKeyCards(md1, keyCards)
		if errors.Is(err, errSeatSlotUnfilled) {
			if line := noCommonWalletLine(read); line != "" {
				return nil, errors.New(line + "\n\n" + seatRefusalMessage(err).Error())
			}
		}
		if err != nil {
			return nil, seatRefusalMessage(err)
		}
		tieLines, err = seatedCardsLines(md1, seated, read)
		if err != nil {
			return nil, seatRefusalMessage(err)
		}
		keys = seated
		markTestKeys(keys, keyCards)
	} else {
		own := ownKeyCards(keys, keyCards)
		if err := keyCardsNetworkError(keys, keyCards, own); err != nil {
			return nil, seatRefusalMessage(err)
		}
		markTestKeys(keys, own)
		others, notes, err := policyCards(md1, keys, read)
		if err != nil {
			return nil, seatRefusalMessage(err)
		}
		tieLines = notes
		for _, c := range others {
			tieLines = append(tieLines, namesAnotherWalletLine(c.id))
		}
	}

	// THE ID, NAMED. The kind comes from the codec rather than from a guess
	// here, so this cannot label a template id as a policy id: they are both 16
	// hex bytes, they differ for the same wallet, and an operator comparing the
	// wrong one against a coordinator reads the mismatch as a corrupted backup.
	id, kind, err := md.FormAwareIdChunks(md1)
	if err != nil {
		return nil, errors.New("Couldn't compute this policy's wallet id.")
	}
	lines := []string{fmt.Sprintf("%s: %x", kind, id)}

	if kind == md.WalletIdTemplate {
		// A keyless template is engravable on purpose (D4) — but only if the
		// shipped off-device toolkit can reconstruct it, or the plate is an
		// unrecoverable backup. Same guard the template-engrave opt-in runs, so
		// the two paths refuse the same shapes.
		//
		// NO LONGER STALE (F-215, closed 2026-08-21). When this program was
		// written the guard still refused `tr(sortedmulti_a)` on a premise that
		// had already died with the S0 pin lift, and this comment said so while
		// calling it anyway — a new program quietly admitting more than the
		// shipped one being the worse of the two errors. The guard has since
		// been narrowed on measurement, for both paths at once, so calling it
		// now refuses only what is genuinely unrecoverable: `sortedmulti` under
		// a combinator, which our own encoder rejects outright, leaving this as
		// defence against a card from some other producer.
		if err := md.TemplateEngraveShapeGuardChunks(md1); err != nil {
			return nil, errors.New("This template can't be restored with the shipped tools.")
		}
	}

	// F-218: REFUSE a policy that seats one key twice, before consent.
	//
	// It reads as k-of-n and one holder can satisfy two of the seats. The build
	// flow has refused this since it shipped — but only where the DEVICE
	// assembled the policy; a card that arrived already built, which is every
	// card this program sees, never reached that check.
	//
	// Refused rather than warned about, matching the build flow and the host.
	// A warning on a consent screen is a thing to tap past.
	if text := duplicateSeatText(tpl, keys); text != "" {
		return nil, errors.New(text)
	}

	// SPEC §7a.3's ENGRAVE HALF: a keyed taproot policy whose key-path kind
	// this firmware cannot name is refused before consent, not engraved
	// without its proof. Scoped to KEYED cards: a key-less template (D3/D4)
	// engraves without an address on purpose, and this is not that.
	if len(keys) > 0 && md1KeyPathUnknown(tpl) {
		return nil, errors.New("This firmware cannot derive this policy's taproot key path, so it cannot prove the addresses.")
	}
	// The whole admission of a scanned wallet (sh-consent-restore-descriptor-not-admitted).
	if text := md1WalletRefusal(tpl, keys); text != "" {
		return nil, errors.New(text)
	}
	lines = append(lines, md1Summary(tpl)...)
	// Above the addresses: what is paid to them can go without a signature.
	if warning := md.NoKeyWarning(md1); warning != nil {
		lines = append(append(lines, ""), warning...)
	}
	lines = append(lines, coinTypeLines(keys)...)
	_, derivable := policyAddressAt(md1, tpl, keys)
	if !derivable && slices.Equal(tieLines, []string{untiedCardsLine}) {
		// No word on the first addresses where the screen shows none.
		return append(lines, noAddressLines(md1, keys)...), nil
	}
	if len(tieLines) > 0 {
		lines = append(append(lines, ""), tieLines...)
	}
	return append(lines, walletPolicyAddressLines(md1, tpl, keys)...), nil
}

// addrProofPerChain is how many addresses per chain the consent screen shows.
//
// Plan D6: receive AND change, FEWER of each — change is where a policy
// mismatch silently loses funds, so proving both chains derive beats proving one
// chain five times.
const addrProofPerChain = 2

// noAddressLines says, in one place, WHY a screen that would have shown
// addresses is showing none.
//
// ONE PRODUCER FOR EVERY SUCH SCREEN. The composer's consent surface used to
// carry its own version of this, and that copy had frozen at a single branch:
// it said "Keyless template - no addresses." for every refusal, including a
// policy carrying a full set of xpubs. An operator told their keyed card was a
// keyless template concludes the card was stripped -- a false diagnosis, on a
// consent screen, about the card in their hand.
//
// THE REUSE WARNING IS A PREFIX, NOT AN ARM -- review I-2. It was a fourth
// alternative, placed after the two keyless ones, and so it never fired for a
// KEYLESS repeated-seat template: `wsh(sortedmulti(1,@0,@0,@1))` with the xpub
// TLV dropped passes md.TemplateEngraveShapeGuardChunks, reaches the Engrave
// Wallet Policy consent one confirm from steel, and read "Template has no keys
// - no addresses." with nothing about the reuse. The operator sees "1-of-3",
// counts two slots, and cuts.
//
// Reuse is a fact about the CARD; keylessness is a fact about what can be
// derived from it. They are independent, so the sentence that names the reuse
// leads and the sentence that explains the absence follows.
//
// THEN THREE CASES FOR THE ABSENCE, in the order they become true. The
// duplicate one is reached only when keys are present -- with none, the honest
// reason for having no address is that there is nothing to derive from, not the
// refusal.
func noAddressLines(md1 []string, keys []md.ExpandedKey) []string {
	// F-531: the refusal keeps the F-514 sentence. The warning lived on the
	// branch that HAS addresses, so declining to derive would otherwise have
	// dropped the operator on a screen that says nothing about the one thing
	// wrong with their wallet -- which is the exact silence F-514 was filed to
	// end, reintroduced by its own remedy.
	var lines []string
	dup := false
	if slot, kind, err := md.DuplicateKeySlotChunks(md1); err == nil && kind != md.DuplicateNone {
		lines = append(lines, "", composerCopyDuplicateKeys(slot, kind))
		dup = true
	}
	switch {
	case len(keys) == 0:
		return append(lines, "", "Keyless template - no addresses.", "Verify off-device.")
	case !allSlotsHaveXpub(keys):
		return append(lines, "", "Template has no keys - no addresses.", "Verify off-device.")
	case dup:
		return append(lines, "", composerCopyNoAddressesDuplicateKeys(), "Verify off-device.")
	}
	// Keys are present and it still cannot derive: an unsupported shape
	// (F-214). Say which of the two it is — "no addresses" for a policy that
	// HAS keys means something different, and an operator who reads it as
	// "keyless" would conclude the card was stripped.
	return append(lines, "", "This device can't derive", "addresses for this policy.")
}

// walletPolicyAddressLines derives the consent screen's address proof, or says
// plainly why there is none.
//
// IT NEVER RETURNS EMPTY. An absent address block is indistinguishable from a
// screen that simply has no addresses on it, and "I did not see any addresses"
// is exactly the observation that should stop an operator. So every path here
// produces a line, including the two that produce no address.
func walletPolicyAddressLines(md1 []string, tpl md.Template, keys []md.ExpandedKey) []string {
	at, ok := policyAddressAt(md1, tpl, keys)
	if !ok {
		return noAddressLines(md1, keys)
	}
	// NO DUPLICATE-KEY WARNING HERE, AND THAT IS NOT AN OVERSIGHT (review I-1).
	// F-514 put one on this branch, qualifying the addresses below it. F-531
	// made the branch unreachable for a duplicate: policyAddressAt refuses
	// every non-DuplicateNone kind, so `ok` here implies DuplicateNone and the
	// block could not fire. It was deleted rather than left, because a test
	// asserting coverage of code that cannot run is worse than no test --
	// mutating it away left 1312/1312 green.
	//
	// IF A DUPLICATE EVER DERIVES AGAIN this block has to come back, and it
	// will have no coverage. noAddressLines is where the sentence lives now.
	//
	// F-533 WAS THE OBVIOUS WAY THAT COULD HAVE HAPPENED and it did not. It was
	// filed proposing to move the refusal onto a separate BIP-388 predicate
	// while the warning stayed on md.DuplicateKeySlot, which would have split
	// the two and made this branch reachable for a warned policy. It was
	// implemented the other way: ONE predicate, widened, with a third kind for
	// BIP 388's rule, so `ok` here still implies DuplicateNone.
	proof, err := addressProofLines(at)
	if err != nil {
		return []string{"", "Address derivation failed.", "Do not engrave this card."}
	}
	return append([]string{""}, proof...)
}

// noChangeChainLine is what the consent screens print in place of the change
// addresses for a policy with no change chain.
const noChangeChainValue = "none (no change chain)"
const noChangeChainLine = "Change: " + noChangeChainValue

// addressProofLines is the consent screens' address proof: addrProofPerChain
// receive addresses, then as many change addresses, as "<Chain> <i>:" / address
// pairs. ONE place for both consents (Wallet Policy and composer).
//
// A POLICY WITH NO CHANGE CHAIN IS NOT A FAILURE (bug hunt 2026-11-25 SH#6,
// review r1 I-1). When no key has a multipath step, the change chain does not
// exist -- the Rust primary refuses chain 1 for it -- and policyAddressAt
// returns address.ErrNoChangeChain. That card is valid and its receive chain is
// derivable, so the proof keeps the receive lines and says there is no change
// chain; treating the refusal as a derivation failure told the operator "Do not
// engrave this card" about a card Rust accepts. Any OTHER error, on either
// chain, is still a failure, reported with the chain and index that failed.
func addressProofLines(at func(uint32, bool) (string, error)) ([]string, error) {
	var lines []string
	for _, chain := range []struct {
		label  string
		change bool
	}{{"Receive", false}, {"Change", true}} {
		for i := 0; i < addrProofPerChain; i++ {
			a, err := at(uint32(i), chain.change)
			if chain.change && i == 0 && errors.Is(err, address.ErrNoChangeChain) {
				lines = append(lines, noChangeChainLine)
				break
			}
			if err != nil {
				return nil, fmt.Errorf("md: address derivation failed for %s %d: %w", chain.label, i, err)
			}
			lines = append(lines, fmt.Sprintf("%s %d:", chain.label, i), a)
		}
	}
	return lines, nil
}

// policyAddressAt resolves a decoded policy to an address deriver, over BOTH
// routes — the flat *bip380.Descriptor one and the complex one.
//
// gatheredDescriptorFlow makes this choice too, but as control flow rather than
// a value, because it also decides which SCREEN to show. Here only the deriver
// is wanted. The routing order is identical in both, which is what keeps the
// consent screen's addresses and the inspect screen's addresses the same
// addresses.
func policyAddressAt(md1 []string, tpl md.Template, keys []md.ExpandedKey) (func(uint32, bool) (string, error), bool) {
	if desc, status := expandedToDescriptor(tpl, keys); status == expandOK {
		return func(i uint32, change bool) (string, error) {
			if change {
				return address.Change(desc, i)
			}
			return address.Receive(desc, i)
		}, true
	}
	return complexAddressSource(md1, keys)
}

// templateIsKeyless reports whether NO slot carries an xpub.
//
// All-or-nothing on purpose. A partially-keyed card is not a template waiting
// for cards; it is a shape this device already refuses to derive from, and
// seating into the gaps would produce a wallet that is half what was engraved
// and half what happened to be scanned.
func templateIsKeyless(keys []md.ExpandedKey) bool {
	for _, k := range keys {
		if k.XpubPresent {
			return false
		}
	}
	return len(keys) > 0
}

// walletPolicyKeyCards decodes the mk1 key cards out of the gathered set, each
// with the set id its strings carry.
func walletPolicyKeyCards(cards []bundleCard) (out []mk.Card, ids []string, err error) {
	for _, c := range cards {
		if c.kind != cardMK1 {
			continue
		}
		card, err := mk.Decode(c.strings)
		if err != nil {
			return nil, nil, err
		}
		h, err := mk.ParseHeader(c.strings[0])
		if err != nil {
			return nil, nil, err
		}
		out = append(out, card)
		ids = append(ids, fmt.Sprintf("%05x", h.ChunkSetID))
	}
	return out, ids, nil
}

// seatRefusalMessage turns a typed seating refusal into the sentence an
// operator can act on.
//
// ONE SENTENCE PER CASE, because "your key cards were refused" is the worst
// version of a correct refusal: it is accurate, actionable by nobody, and
// indistinguishable from a broken device. Each of these names what the device
// saw and what the operator can do about it.
func seatRefusalMessage(err error) error {
	var network errSeatCardNetwork
	if errors.As(err, &network) {
		return errors.New(cardNetworkRefusal(network.who, network.mainnet))
	}
	switch {
	case errors.Is(err, errSeatOtherWallet):
		return errors.New(
			"These key cards are not of one wallet. A card of another wallet may be " +
				"among them. Check them. To go on without address proof, start again with " +
				"the policy card alone, and compare the first two addresses on your " +
				"computer before you trust it.")
	case errors.Is(err, errSeatTieUnknown):
		return errors.New(uncomparedTieText)
	case errors.Is(err, errSeatNoSlot):
		return errors.New(
			"A key card's derivation path matches no slot in this policy. " +
				"Check it belongs to this wallet.")
	case errors.Is(err, errSeatSlotUnfilled):
		return errors.New(
			"Some slots have no key card yet. Gather one card per slot. To go on " +
				"without address proof, start again with the policy card alone, and " +
				"compare the first two addresses on your computer.")
	case errors.Is(err, errSeatSlotContested):
		// The undecidable case, and the one where guessing would be invisible.
		// It happens when the template declares no fingerprints and two slots
		// share a derivation path — a stripped template cannot tell them apart.
		return errors.New(
			"Two different key cards claim the same slot, and this template " +
				"can't tell them apart. It declares no fingerprints.")
	}
	return errors.New("Couldn't match the key cards to this policy.")
}

// md1KeyPathUnknown reports a taproot root whose internal-key kind md could not
// name (md.rootKeyPath returns KeyPathNone for one). No decoder yields such a
// kind today -- versions {4, 8} admit three -- so this is the refusal for the
// day a fourth kind exists (SPEC §7a.3), pinned by a constructed Template.
func md1KeyPathUnknown(tpl md.Template) bool {
	return tpl.Root == md.ScriptTr && tpl.KeyPath == md.KeyPathNone
}
