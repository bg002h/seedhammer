package gui

import (
	"errors"
	"strings"

	"seedhammer.com/backup"
	"seedhammer.com/codex32"
	"seedhammer.com/engrave"
	"seedhammer.com/font/constant"
)

// THE REFUGIUM BUILD ENGRAVES NO QR OF AN ms1 STRING. The string already
// carries its own error correction and restore function (the codex32
// checksum), so a QR of it would only repeat that. An ms1 SEED card gets a
// Standard SeedQR of its seed's BIP-39 words instead (ruling of 2026-12-23),
// with no passphrase in it; a share, or a card whose seed is not a plain 12 or
// 24 word English seed, is cut as text only. The producers are the codex32 engrave flow, the sealed-unlock
// codex32 plate and a bundle or composer ms1 card. Engrave Text is not one of
// them: it offers its QR for any text, as the default build does.

// isMS1String is the ONE predicate every ms1 producer's gate uses: after the
// display separators (whitespace, '-', ',') are stripped, the string begins
// with the HRP `ms` and its separator `1`, in either case.
//
// No minimum length and no character-set check, so it is STRICTER than
// hashlock.IsMS1Shaped (48 characters, bech32 only): anything that so much as
// starts like an ms1 string is kept off a QR. A card's strings are verbatim
// codec strings, so for them this is exactly "the HRP is ms".
func isMS1String(s string) bool {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case ' ', '\t', '\n', '\r', '\v', '\f', '-', ',':
			continue
		}
		b.WriteRune(r)
		if b.Len() >= 3 {
			break
		}
	}
	return strings.EqualFold(b.String(), "ms1")
}

// noMS1QR reports whether the string s must not be engraved as a QR in this
// build.
func noMS1QR(s string) bool {
	return refugiumProfile && isMS1String(s)
}

// engraveSeedStringPlate is the seed-string plate the codex32 producers cut:
// TEXT + QR in the default build, text only for an ms1 string under the
// profile (backup.EngraveSeedStringTextOnly, with its own goldens). The
// profile's SeedQR plate is unlockCodex32SeedQRPlan's.
func engraveSeedStringPlate(params engrave.Params, s backup.SeedString) (engrave.Engraving, error) {
	if noMS1QR(s.Seed) {
		return backup.EngraveSeedStringTextOnly(params, s)
	}
	return backup.EngraveSeedString(params, s)
}

// Test seams, nil/real in production. seedStringPlanHook sees each ms1 seed
// plate's engraving before it is planned onto a plate; seedQRPlate is the
// SeedQR layout, so a test can make it refuse.
var (
	seedStringPlanHook func(engrave.Engraving)
	seedQRPlate        = backup.EngraveSeedStringSeedQR
)

const seedQRMismatchText = "The QR would not give back this seed, so nothing was engraved."

// Why an ms1 card has no SeedQR, as its choice screen says it.
const (
	ms1NoQRShare     = "Text only: a codex32 share has no seed words."
	ms1NoQRNotSeed   = "Text only: this is not a BIP-39 seed."
	ms1NoQRLanguage  = "Text only: the seed's words are not English."
	ms1NoQRWordCount = "Text only: a SeedQR holds 12 or 24 words."
	ms1NoQRNotPlain  = "Text only: this string is not the plain encoding of its words."
	ms1QRHolds       = "The QR holds the seed's words, no passphrase."
	ms1QRHoldsSet    = "The QR holds the words, no passphrase. If this is a raw BIP-32 seed, take TEXT ONLY."
)

// ms1QRLead says what the SeedQR of s holds. The id of a card is `entr`, which
// names its payload. The id of a recovered secret is its set's, so nothing in
// the string tells the m-format payload from a raw BIP-32 seed of 17 or 33
// bytes beginning 0x00 (18 or 34 beginning 0x02 0x00), a length BIP-93 allowed
// before its revision of 2026-08. The holder is told.
func ms1QRLead(s codex32.String) string {
	if f, err := codex32.ParsePrefix(s.String()); err == nil && f.Threshold == 0 {
		return ms1QRHolds
	}
	return ms1QRHoldsSet
}

// ms1SeedQRReason says why the plate of s gets no SeedQR, or "" when it does:
// a whole secret whose payload is an English seed of 16 or 32 bytes (12 or 24
// words), plainly encoded. A whole secret is an unshared `entr` string (the id
// compare ignores case), or one recovered from a k-of-n set (share index S,
// threshold 2 to 9), whose id is the set's and says nothing about the payload.
// A share has no seed words. A string carries its wordlist language itself; the
// device takes typed words from the English list only, so no seed it holds came
// from another one.
//
// The decode here allocates its own entropy copy; it is zeroed before this
// returns.
func ms1SeedQRReason(s codex32.String) string {
	f, err := codex32.ParsePrefix(s.String())
	if err != nil {
		return ms1NoQRNotSeed
	}
	if !f.ThresholdKnown || !f.Unshared {
		return ms1NoQRShare
	}
	if f.Threshold == 0 && (!f.IdentifierKnown || !strings.EqualFold(f.Identifier, "entr")) {
		return "Text only: this unshared string lacks the entr seed identifier."
	}
	_, language, entropy, err := codex32.DecodeMS1(s)
	defer clear(entropy)
	if unlockEligibleEntropyHook != nil {
		unlockEligibleEntropyHook(entropy)
	}
	switch {
	case err != nil:
		return ms1NoQRNotSeed
	case language != 0:
		return ms1NoQRLanguage
	case len(entropy) != 16 && len(entropy) != 32:
		return ms1NoQRWordCount
	case !backup.MS1EncodesEnglishSeed(s.String(), entropy):
		return ms1NoQRNotPlain
	}
	return ""
}

// ms1PlateChoice is the Refugium build's question before an ms1 string plate:
// TEXT + QR (the default) or TEXT ONLY, or TEXT ONLY alone with the reason.
// ok is false on Back.
func ms1PlateChoice(ctx *Context, th *Colors, s codex32.String) (withQR, ok bool) {
	cs := &ChoiceScreen{Title: "ms1 plate", Lead: ms1QRLead(s), Choices: []string{"TEXT + QR", "TEXT ONLY"}}
	why := ms1SeedQRReason(s)
	if why != "" {
		cs.Lead, cs.Choices = why, []string{"TEXT ONLY"}
	}
	idx, ok := cs.Choose(ctx, th)
	return ok && why == "" && idx == 0, ok
}

// errMS1NotAlone: the seed-string plate holds one string and has no footer row.
var errMS1NotAlone = errors.New("an ms1 string is cut alone, on a plate without a footer")

// validateMS1String is validateMdmkStringsMode for an ms1 string. Every variant
// is a seed-string plate of package backup, as on the codex32 screen and for a
// sealed ms1 record: TEXT + QR and TEXT ONLY, and no QR ONLY. In the Refugium
// build TEXT + QR is the SeedQR plate, offered when ms1SeedQRReason is empty.
func validateMS1String(pl Platform, strs []string, title, footer string, textOnly bool) ([]string, []Plate, error) {
	if len(strs) != 1 || footer != "" {
		return nil, nil, errMS1NotAlone
	}
	params := pl.EngraverParams()
	seed := backup.SeedString{Title: title, Seed: strs[0], Font: constant.Font}
	var labels []string
	var plates []Plate
	var lastErr error
	add := func(label string, plan engrave.Engraving, err error) {
		var p Plate
		if err == nil {
			p, err = toPlate(plan, params)
		}
		if err != nil {
			lastErr = err
			return
		}
		plateTextSeq++
		p.id = plateTextSeq
		labels, plates = append(labels, label), append(plates, p)
	}
	switch {
	case textOnly:
	case refugiumProfile:
		c, err := codex32.New(strs[0])
		if err != nil || ms1SeedQRReason(c) != "" {
			break
		}
		plan, err := unlockCodex32SeedQRPlan(params, c, title)
		if err != nil {
			return nil, nil, err
		}
		if seedStringPlanHook != nil {
			seedStringPlanHook(plan)
		}
		add("TEXT + QR", plan, nil)
	default:
		plan, err := engraveSeedStringPlate(params, seed)
		add("TEXT + QR", plan, err)
	}
	plan, err := backup.EngraveSeedStringTextOnly(params, seed)
	add("TEXT ONLY", plan, err)
	if len(plates) == 0 {
		return nil, nil, lastErr
	}
	notifyPlateText(pl, plates, strs)
	return labels, plates, nil
}
