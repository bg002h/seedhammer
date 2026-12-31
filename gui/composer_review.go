package gui

import (
	"fmt"
	"sort"
	"strings"

	"seedhammer.com/md"
)

// The mapping review (SPEC §7d), the last screen before consent and the only
// one that shows slot, fingerprint and origin together.
//
// THE ORIGINS ARE PRINTED VERBATIM, with the note that the device cannot
// confirm the key was derived there. A key: record's origin proves the
// xpub's DEPTH and its LAST COMPONENT against the declared path and nothing
// else; the account and every interior component are declarations neither
// this device nor mk can verify (F-217). Printing them without that sentence
// would imply a check that was never run.

// composerOriginKey renders an origin for comparison. Structural, not
// textual: bip32.Path.String renders `m/48h/...` while an mk1 card carries
// `m/48'/...`, and a string comparison would match neither
// (gui/key_card_seating.go:130-137 states the same lesson).
func composerOriginKey(o []md.PathComponent) string {
	var b strings.Builder
	for _, c := range o {
		fmt.Fprintf(&b, "%d", c.Value)
		if c.Hardened {
			b.WriteByte('h')
		}
		b.WriteByte('/')
	}
	return b.String()
}

// composerInvariantViolation is §4f's pairwise-distinguishability invariant:
// no two slots may declare the same origin unless BOTH declare a fingerprint
// and those fingerprints DIFFER.
//
// The asymmetric case -- one fingerprint present, one absent -- is the
// dangerous one and is why the rule is not simply "two fingerprints".
// slotMatchesCard skips the fingerprint test when the template declares none
// (gui/key_card_seating.go:151-159), so one card fills BOTH slots and the
// operator is shown a mis-seated key as reviewed.
func composerInvariantViolation(st *composerState) bool {
	type seat struct {
		fp        [4]byte
		fpPresent bool
	}
	byOrigin := map[string][]seat{}
	for _, a := range st.assigned {
		if a.src < 0 {
			// AN UNSEATED SLOT IS NOT A COLLISION. Its origin is nil here, so
			// every unseated slot hashed to "" and two of them looked like two
			// keys at one origin with no fingerprints -- refusing §7f's
			// partially seated form and C26's key-less template with §8v, a
			// body about keys that are not there. The origins those slots will
			// DECLARE are §4f's lowest-free accounts, assigned by the codec
			// when the template is emitted, and the real invariant is checked
			// on the decoded md1 by composerSelfCheck.
			continue
		}
		k := composerOriginKey(a.origin)
		byOrigin[k] = append(byOrigin[k], seat{a.fingerprint, a.fpPresent})
	}
	for _, seats := range byOrigin {
		if len(seats) < 2 {
			continue
		}
		for i := 0; i < len(seats); i++ {
			for j := i + 1; j < len(seats); j++ {
				if !seats[i].fpPresent || !seats[j].fpPresent {
					return true
				}
				if seats[i].fp == seats[j].fp {
					return true
				}
			}
		}
	}
	return false
}

// composerDuplicateXpub is §7d's same-xpub refusal (BIP-388 line 193's
// pairwise-distinct rule). md refuses it only at ENCODE, so catching it here
// is the difference between a review that names both slots and a codec error
// the operator cannot act on.
//
// IT COMPARES KEY MATERIAL, NOT THE XPUB STRING (fable review r0 I-2). One
// key has many serialisations: depth and parent fingerprint are header fields
// an exporter chooses, and a card made from a key of unknown parent gives back
// one with a ZERO parent fingerprint. So an operator who copies an xpub
// off host output into a `key:` record, or onto an mk1 card, hands the device
// the same key spelled differently -- and the string comparison this replaced
// saw two keys. Measured: a "2-of-3" built that way was spent on Core v31.1
// by ONE signer signing twice (the witness carried sig1 == sig2), while the
// mapping review labelled it with §8g's same-seed-two-accounts warning, which
// is the PERMITTED case. The wire binds the 65-byte chain-code||point
// (composerArtifactsFor), so the bytes are what the policy actually repeats.
//
// THE ORIGIN IS DELIBERATELY NOT PART OF THE COMPARISON. The operator ruling
// is that the same SEED at two different accounts is allowed -- those are two
// different keys -- and the same key at two slots is UNSUPPORTED however its
// origins are declared. The declared origin is a claim this device cannot
// verify (§8's "cannot confirm a key was derived at the origin it declares");
// the material is not.
func composerDuplicateXpub(st *composerState) (uint8, uint8, bool) {
	keys := make([]md.ExpandedKey, len(st.assigned))
	for i, a := range st.assigned {
		keys[i] = md.ExpandedKey{Index: uint8(i), UseSite: fixedUseSite}
		if a.xpub != "" {
			// An xpub that will not decode is refused downstream, by the
			// decoder, with the decoder's own reason. Skipping it here keeps
			// this predicate answering only its own question.
			keys[i].Xpub, keys[i].XpubPresent = composerKeyMaterial(a.xpub)
		}
	}
	return sameKeySlots(keys)
}

// fixedUseSite is the <0;1>/* that every wallet made on this device has below each
// key.
var fixedUseSite = md.UseSite{HasMultipath: true, Multipath: []md.UseSiteAlt{{Value: 0}, {Value: 1}}}

// composerKeyMaterial is the 65-byte chain-code||compressed-point an xpub
// carries -- the same bytes composerArtifactsFor binds into the md1 wire, so
// two spellings of one key reduce to one value here exactly as they do there.
func composerKeyMaterial(xpub string) ([65]byte, bool) {
	var b [65]byte
	cc, pk, _, err := decodeXpubBytes(xpub)
	if err != nil {
		return b, false
	}
	copy(b[0:32], cc[:])
	copy(b[32:65], pk[:])
	return b, true
}

// composerSharedSeed is one C29 finding: the slots INSIDE one path that share
// a fingerprint, with that path's threshold.
type composerSharedSeed struct {
	slots []uint8
	k, n  int
}

// composerSharedSeedInPath finds C29's case: one seed (one fingerprint) at
// two or more slots INSIDE ONE path. Across paths is C5's NORMAL case and
// gets an informational line instead (§7g).
func composerSharedSeedInPath(st *composerState) []composerSharedSeed {
	order := composerSlotOrder(st.list)
	byPath := map[int]map[[4]byte][]uint8{}
	for i, a := range st.assigned {
		if a.src < 0 || i >= len(order) || !a.fpPresent {
			continue
		}
		p := order[i].path
		if byPath[p] == nil {
			byPath[p] = map[[4]byte][]uint8{}
		}
		byPath[p][a.fingerprint] = append(byPath[p][a.fingerprint], uint8(i))
	}
	var out []composerSharedSeed
	for i, p := range st.list.Paths {
		if p.Keys == nil {
			continue
		}
		// BY FIRST SLOT, not by map iteration order (review r0 N-2). Two
		// distinct seeds each duplicated inside one path produce two §8g
		// bodies, and ranging a map put them on the mapping review in a
		// different order every run -- which a screenshot walk cannot pin and
		// an operator comparing two runs cannot trust. The slots WITHIN a
		// group are already appended in ascending index.
		groups := make([][]uint8, 0, len(byPath[i+1]))
		for _, slots := range byPath[i+1] {
			if len(slots) >= 2 {
				groups = append(groups, slots)
			}
		}
		sort.Slice(groups, func(a, b int) bool { return groups[a][0] < groups[b][0] })
		for _, slots := range groups {
			out = append(out, composerSharedSeed{slots: slots, k: int(p.Keys.K), n: int(p.Keys.N)})
		}
	}
	return out
}

// composerLianaRefusesSeating is THE rule behind every "Liana will refuse it"
// this device prints about a seating (F-671): one seed at two or more slots
// inside one path, which Liana v15.0 refuses as "derived from the same origin
// as another key present in the same spending path". It is
// composerSharedSeedInPath, the finder that puts §8g on the mapping review,
// asked only whether it found anything -- so the screens that must not claim
// Liana imports this wallet (the consent's key-path body, the key-path
// choice's Liana row) cannot disagree with the screen that says it will not.
func composerLianaRefusesSeating(st *composerState) bool {
	return len(composerSharedSeedInPath(st)) > 0
}

// composerSharedSeedBody picks between §8g's two bodies: the FIRST when the
// shared slots REACH the threshold (one person can satisfy the path alone),
// the second otherwise (they hold some of what it needs).
func composerSharedSeedBody(c composerSharedSeed) string {
	if len(c.slots) >= c.k {
		return composerCopySameSeedThreshold(c.slots, c.k, c.n)
	}
	return composerCopySameSeedBelow(c.slots, c.k)
}

// composerPersonInTwoPaths is C5's normal case: one fingerprint seated in two
// DIFFERENT paths. It earns §8k's informational line, never a warning.
func composerPersonInTwoPaths(st *composerState) bool {
	order := composerSlotOrder(st.list)
	paths := map[[4]byte]map[int]bool{}
	for i, a := range st.assigned {
		if a.src < 0 || i >= len(order) || !a.fpPresent {
			continue
		}
		if paths[a.fingerprint] == nil {
			paths[a.fingerprint] = map[int]bool{}
		}
		paths[a.fingerprint][order[i].path] = true
		if len(paths[a.fingerprint]) > 1 {
			return true
		}
	}
	return false
}

// composerOriginMismatch reports a declared origin that is not the one a slot
// of script w asks for, and the origin it asks for (F-521). The ACCOUNT is the
// holder's own choice and is taken over; so is the coin type, whose rule
// belongs to the network checks and not to the script.
func composerOriginMismatch(w md.ComposeWrapper, origin []md.PathComponent) (want []md.PathComponent, off bool) {
	want = md.DefaultOrigin(w, 0)
	for _, i := range []int{1, 2} {
		if i < len(origin) && origin[i].Hardened {
			want[i] = origin[i]
		}
	}
	return want, composerOriginKey(origin) != composerOriginKey(want)
}

// composerOriginWarning is the warning for slot i's seated key, or "".
func composerOriginWarning(st *composerState, i int) string {
	a := st.assigned[i]
	if a.src < 0 {
		return ""
	}
	want, off := composerOriginMismatch(st.list.Wrapper, a.origin)
	if !off {
		return ""
	}
	if st.list.Wrapper == md.ComposeSh {
		return fmt.Sprintf("LEGACY PATH\nSlot @%d says %s. This differs from the device default %s. Keep the declared path for recovery.", i, composerDisplayOrigin(a.origin), composerDisplayOrigin(want))
	}
	return composerCopyNotExpectedPath(uint8(i), composerDisplayOrigin(a.origin), composerDisplayOrigin(want))
}

// composerSlotPlace says where a slot stands in the policy, in the words of the
// seating prompt.
func composerSlotPlace(list md.PathList, slot uint8) string {
	path, keyIdx, keyCount, keyPath := composerSlotPosition(list, slot)
	if keyPath {
		return "key path"
	}
	return fmt.Sprintf("Path %d key %d of %d", path, keyIdx, keyCount)
}

// composerMappingLines is the review body: slot, its place in the policy, fingerprint, origin VERBATIM,
// then what the device did NOT check.
func composerMappingLines(st *composerState) []string {
	var lines []string
	for i, a := range st.assigned {
		if a.src < 0 {
			lines = append(lines, fmt.Sprintf("@%d, %s: unseated", i, composerSlotPlace(st.list, uint8(i))))
			continue
		}
		fp := "no fingerprint"
		if a.fpPresent {
			fp = fmt.Sprintf("%x", a.fingerprint)
		}
		lines = append(lines, fmt.Sprintf("@%d, %s: %s %s", i, composerSlotPlace(st.list, uint8(i)), fp, composerDisplayOrigin(a.origin)))
	}
	// F-217, said plainly. The xpub's DEPTH and its LAST component are checked
	// against the declared path; the account and every interior component are
	// declarations neither this device nor mk can verify. Printing the origin
	// without this sentence would imply a check that was never run.
	lines = append(lines, "", "This device cannot confirm a key was derived at the origin it declares.")
	if body := composerNoFingerprintBody(st); body != "" {
		lines = append(lines, "", body)
	}
	for i := range st.assigned {
		if body := composerOriginWarning(st, i); body != "" {
			lines = append(lines, "", body)
		}
	}
	for _, c := range composerSharedSeedInPath(st) {
		lines = append(lines, "", composerSharedSeedBody(c))
	}
	if composerPersonInTwoPaths(st) {
		lines = append(lines, "", composerCopyPersonInTwoPaths())
	}
	return lines
}

// composerNoFingerprintBody names the seated slots whose card states no master
// fingerprint (00000000 means not known), or is "" when there is none.
func composerNoFingerprintBody(st *composerState) string {
	var slots []string
	for i, a := range st.assigned {
		if a.src >= 0 && (!a.fpPresent || a.fingerprint == [4]byte{}) {
			slots = append(slots, fmt.Sprintf("@%d", i))
		}
	}
	if len(slots) == 0 {
		return ""
	}
	names := strings.Join(slots, ", ")
	return "No fingerprint for " + names + ". A signing device finds its own key by it: " +
		"with the full policy md1 alone no device could sign for " + names + "."
}

// composerOriginText renders an origin the way a card writes it, with `'` for
// hardening -- the spelling mk.Card.Path carries (gui/key_card_seating.go
// :130-137 names the two notations and why they are compared structurally).
func composerOriginText(o []md.PathComponent) string {
	var b strings.Builder
	b.WriteByte('m')
	for _, c := range o {
		fmt.Fprintf(&b, "/%d", c.Value)
		if c.Hardened {
			b.WriteByte('\'')
		}
	}
	return b.String()
}

// composerMappingReview refuses first, then shows. Back KEEPS assignments
// (§7d): of everything Back can discard on this path, a seating the operator
// has just worked through is among the most expensive.
func composerMappingReview(ctx *Context, th *Colors, st *composerState) bool {
	if composerInvariantViolation(st) {
		showError(ctx, th, "Key mapping", composerCopySameOriginFewFingerprints())
		return false
	}
	if a, b, dup := composerDuplicateXpub(st); dup {
		showError(ctx, th, "Key mapping", composerCopySameXpub(a, b))
		return false
	}
	return composerReadScreen(ctx, th, "Key mapping", composerMappingLines(st))
}

// Match the wallet tie screen without changing the path serialized on key cards.
func composerDisplayOrigin(path []md.PathComponent) string {
	return strings.ReplaceAll(composerOriginText(path), "'", "h")
}
