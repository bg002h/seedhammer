package backup

import (
	"image"
	"strings"

	qr "github.com/seedhammer/kortschak-qr"
	"seedhammer.com/engrave"
	"seedhammer.com/font/vector"
	"seedhammer.com/passphrase"
)

// SpaceMark is the codepoint of the visible-space glyph. A space is invisible
// on metal -- one space and two look identical, and leading or trailing spaces
// cannot be seen at all -- while "hunter2 " is a different wallet from
// "hunter2". Every space is therefore engraved as this mark (spec 3.3).
//
// It lives at a control codepoint, NOT at 0x20: TitleString and EngraveText
// paragraphs already engrave literal spaces, so remapping 0x20 would silently
// change existing plate types.
const SpaceMark = '\x1f'

type Passphrase struct {
	// Passphrase is engraved VERBATIM. Never uppercase it.
	Passphrase string
	// SeedFP and CombinedFP are canonical 8-hex-digit fingerprints, or empty.
	SeedFP     string
	CombinedFP string
	// PolicyID is the canonical 8-hex-digit wallet-policy-id / WDT-id stub
	// (S6b spec 2.4), pre-formatted by the caller, or empty. backup takes no
	// dependency on md: the caller passes hex, exactly as it already does for
	// the fingerprints. Rendered only on the DERIVED footer (R-H); the
	// standalone/typed path has no descriptor and never sets this.
	PolicyID string
	// Derived records the PROVENANCE of SeedFP/CombinedFP: true when this
	// device derived them itself, false (the zero value) when the operator
	// typed them. This is what SELECTS the footer text (S6b R-D, spec
	// 2.3d) -- NEVER PolicyID's presence. Keying on PolicyID instead would
	// let a future path that preloads fingerprints without a descriptor
	// print "DERIVED" over values it never checked, and would let a policy
	// id reaching this struct without Derived set silently annex itself
	// onto the typed footer -- the "never co-occur" case R-H's band-budget
	// arithmetic depends on (50 against a 42-character band, with no
	// refusal in band()).
	Derived bool
	// QR includes a machine-readable copy of the passphrase. Opt-in (spec D8).
	QR   bool
	Font *vector.Face
}

// Layout constants, pinned per spec 4.1 and 4.2. The em is fixed per layout
// mode and does NOT scale with passphrase length: a 20-character passphrase
// occupies 2 rows at the same em as a 100-character one.
const (
	// passphraseFontSize gives a lowercase x-height of ~9 stroke widths,
	// comparable to what uppercase gets at today's 4.1mm.
	passphraseFontSize = 6.0
	// passphraseRowLen is one 10-character group per row: position implies
	// index, and there are no intra-row gaps to confuse with the space mark.
	passphraseRowLen = 10

	// With a QR the text reflows smaller: text and QR cannot both be full
	// size within the ~65mm of usable height.
	passphraseFontSizeQR = 4.5
	passphraseRowLenQR   = 20
	// passphraseQRScale matches the other plate types.
	passphraseQRScale = 3
	// passphraseQREnvelope is the reserved module count. The QR size is
	// VARIABLE -- 33 or 37 modules at ECC-L within the 100-character cap, and
	// smaller for short passphrases -- so the layout reserves the worst case
	// and centres the actual code inside it rather than assuming a size.
	passphraseQREnvelope = 37
	// passphraseQRGap separates the text block from the QR, in millimetres.
	passphraseQRGap = 2
)

// passphraseGlyphs maps the passphrase to the glyph sequence that gets
// engraved: every space becomes SpaceMark, everything else is verbatim.
func passphraseGlyphs(s string) string {
	if !strings.ContainsRune(s, ' ') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == ' ' {
			r = SpaceMark
		}
		b.WriteRune(r)
	}
	return b.String()
}

// passphraseQRCode encodes the passphrase EXACTLY as entered: the same bytes,
// the same case, real 0x20 spaces and never SpaceMark. The mark is a rendering
// device for the text block only; a scanner that saw it would hand a wallet
// different bytes, silently opening a different wallet (spec 4.2).
//
// ECC-L is pinned, not M: the engraved text is the authoritative copy and the
// QR is convenience, so four fewer modules is the better trade.
func passphraseQRCode(plate Passphrase) (*qr.Code, error) {
	return qr.Encode(plate.Passphrase, qr.L)
}

func EngravePassphrase(params engrave.Params, plate Passphrase) (engrave.Engraving, error) {
	// Only the derived footer renders a policy ID. Typed metadata never
	// acquires derived status just because an ID was supplied.
	valid := func(s string) bool {
		_, err := passphrase.ValidateFingerprint(s)
		return len(s) == passphrase.FingerprintLen && err == nil
	}
	if (plate.SeedFP != "" && !valid(plate.SeedFP)) || (plate.CombinedFP != "" && !valid(plate.CombinedFP)) || (plate.Derived && !valid(plate.PolicyID)) {
		return nil, passphrase.ErrBadFingerprint
	}
	var qrc *engrave.ConstantQRCmd
	if plate.QR {
		code, err := passphraseQRCode(plate)
		if err != nil {
			return nil, err
		}
		// ConstantQR, never engrave.QR: the latter engraves in a
		// content-dependent pattern and would leak the secret through timing
		// (spec 3.5.2).
		qrc, err = engrave.ConstantQR(code)
		if err != nil {
			return nil, err
		}
	}
	return engravePassphrase(params, plate, qrc), nil
}

// passphraseLayout is the geometry of one passphrase plate, in machine units.
// It is computed once and shared by the engraver and by the layout tests, so a
// test asserting "the QR is here" cannot drift from where it is engraved.
type passphraseLayout struct {
	// rowLen is the number of characters per row and em the row height.
	rowLen int
	em     int
	// rows is ceil(len(glyphs)/rowLen).
	rows int
	// textX, textY is the top-left of the text block, blockW x blockH its size.
	textX, textY   int
	blockW, blockH int
	// qrDim is the QR's module count, or 0 when no QR is engraved. qrX, qrY
	// and qrSize describe the code itself; envX, envY and envSize describe the
	// fixed 37-module envelope it is centred in.
	qrDim               int
	qrX, qrY, qrSize    int
	envX, envY, envSize int

	// glyphs is the mark-substituted passphrase, one row per rowLen glyphs.
	glyphs string
	// The metadata bands. smallEm is their line height; topY and bottomY are
	// the top edge of each band's first line. Fingerprint lines are omitted
	// entirely when blank -- an empty label is worse than no label.
	smallEm       int
	topY, bottomY int
	topLines      []string
	bottomLines   []string
}

// passphraseAdvance is the per-character advance of the (fixed-width)
// engraving face at em.
func passphraseAdvance(font *vector.Face, em int) int {
	adv, _, ok := font.Decode('W')
	if !ok {
		panic("W not in font")
	}
	return adv * em / font.Metrics().Height
}

// passphraseLegend labels the visible-space mark. Without it the mark is a
// private convention documented nowhere the reader will be: someone inheriting
// a plate has no way to know whether to type a space, a hyphen or nothing, and
// each guess silently opens a different wallet. It is engraved with the real
// mark glyph so the reader matches shapes, not descriptions.
const passphraseLegend = string(SpaceMark) + " = SPACE"

// passphraseFooter is engraved whenever either fingerprint is present AND was
// TYPED by the operator (Passphrase.Derived is false, the zero value). Both
// are then user-typed claims (spec D1); nothing on this device has checked
// them. Unchanged by S6b (R-H: "standalone path ... unchanged") -- the
// standalone/preloaded split is structural, not a rewording of this string.
const passphraseFooter = "FINGERPRINTS TYPED, NOT VERIFIED"

// passphraseFooterDerivedPrefix and passphraseFooterDerivedSuffix build the
// PRELOADED path's footer (S6b R-H, WITH A MEASURED CORRECTION -- see
// below): "POLICY <8 hex, grouped>  DERIVED", 25 characters. The policy id
// rides IN this line because R-H rejected every alternative that would need
// a third band line: a free band slot cannot be relied on (present
// unpredictably, keyed to whether the passphrase has a space), and every
// other option was worse.
//
// CORRECTION TO R-H'S LITERAL STRING (S6b P3 implementation finding).
// R-H specified "POLICY 1A2B 3C4D  DERIVED, NOT TYPED" (36 chars, 72mm) as
// fitting "the 42-character band" per SPIKE_s6b_q2_results.md §3b. That
// figure measures a DIFFERENT, LOOSER bound than the one this file already
// enforces: §3b's "42 characters" is the point text run off the 85mm
// PLATE'S edges entirely (537600 device units); this file's own
// PRE-EXISTING TestPassphraseBandBudget pins a tighter, independently-
// derived cap from "spec 4.3: no metadata line may exceed 64mm" (409600
// units), sized to clear the 10mm corner screw-hole bands by 0.5mm on each
// side -- a 2-D geometric constraint, not merely "does it fall off the
// plate". SPIKE §3b's own table lists the EXISTING 32-char
// "FINGERPRINTS TYPED, NOT VERIFIED" line at exactly 409600 units -- i.e.
// already AT the 64mm ceiling with zero spare -- but the spike's narrative
// framed 42 characters as the budget without cross-checking that number
// against this file's own test. R-H's 36-character string measures 460800
// units: 51200 units (8mm) OVER the 64mm cap, into the screw-hole zone,
// confirmed by actually running TestPassphraseBandBudget against it (RED).
//
// This 25-character form keeps R-H's chosen prefix format (POLICY + the
// grouped hex, the same double-space separator SPIKE's own table uses
// elsewhere) and drops only ", NOT TYPED": "DERIVED" is already a positive,
// true claim on this path, and the acceptance screen preceding it already
// states the source in those words (S6b spec 2.2: "this session's own
// derivation"). It is NOT an operator-approved wording the way R-M's arm
// was -- flagged in the P3 report for confirmation at the phase gate,
// exactly as a spec defect found in implementation is supposed to be.
const (
	passphraseFooterDerivedPrefix = "POLICY "
	passphraseFooterDerivedSuffix = "  DERIVED"
)

// PassphraseFooterFor selects S6b's footer TEXT. It reads plate.Derived, a
// recorded PROVENANCE -- NEVER plate.PolicyID's presence (spec 2.3d, R-D):
// see the field doc on Passphrase.Derived for why that distinction is
// normative rather than stylistic.
//
// EXPORTED (whole-diff review GATE 2.3e fold, 2026-08-18) so a test outside
// this package can drive the PLATE'S OWN footer wording from the same
// `derived` flag it drives gui.ppConfirmBody's confirm-screen wording from,
// and assert the two agree -- gui already imports backup, so the coupling
// test that closes GATE 2.3e (spec 2.3a: "the confirm screen's provenance
// clause agrees with the footer's on both paths") can only live in gui,
// and it needs the REAL function on this side, not a re-typed copy of its
// two string forms that could drift from it unnoticed. No behaviour change:
// same body, same one production call site below.
func PassphraseFooterFor(plate Passphrase) string {
	if !plate.Derived {
		return passphraseFooter
	}
	return passphraseFooterDerivedPrefix + passphrase.GroupFingerprint(plate.PolicyID) + passphraseFooterDerivedSuffix
}

// passphraseLayoutFor lays out plate, reserving room for a qrDim-module QR.
// qrDim of 0 means no QR.
func passphraseLayoutFor(params engrave.Params, plate Passphrase, qrDim int) passphraseLayout {
	plateDims := image.Point{X: params.F(85), Y: params.F(85)}
	font := plate.Font
	l := passphraseLayout{
		rowLen:  passphraseRowLen,
		em:      params.F(passphraseFontSize),
		qrDim:   qrDim,
		glyphs:  passphraseGlyphs(plate.Passphrase),
		smallEm: params.F(plateSmallFontSize),
		topY:    params.F(outerMargin),
	}
	// The bands are the 10mm margins, matching existing practice: the master
	// fingerprint and title already sit in exactly those bands. At most two
	// lines fit -- a band offers innerMargin 10 - outerMargin 3 = 7mm, and
	// three 3mm lines need 9mm and run off the plate edge (spec 4.3).
	l.bottomY = params.F(85 - innerMargin)
	if plate.SeedFP != "" {
		l.topLines = append(l.topLines, "SEED FP: "+passphrase.GroupFingerprint(plate.SeedFP))
	}
	if plate.CombinedFP != "" {
		l.topLines = append(l.topLines, "EXPECTED COMB FP: "+passphrase.GroupFingerprint(plate.CombinedFP))
	}
	if strings.ContainsRune(plate.Passphrase, ' ') {
		l.bottomLines = append(l.bottomLines, passphraseLegend)
	}
	if plate.SeedFP != "" || plate.CombinedFP != "" {
		l.bottomLines = append(l.bottomLines, PassphraseFooterFor(plate))
	}
	gap := 0
	if qrDim > 0 {
		l.rowLen = passphraseRowLenQR
		l.em = params.F(passphraseFontSizeQR)
		l.envSize = passphraseQREnvelope * params.StrokeWidth * passphraseQRScale
		l.qrSize = qrDim * params.StrokeWidth * passphraseQRScale
		gap = params.I(passphraseQRGap)
	}
	l.rows = (len(l.glyphs) + l.rowLen - 1) / l.rowLen
	// blockW is the width of a FULL row, not of the longest row: every row is
	// left-aligned on the same edge, so a short final row must not shift the
	// block.
	l.blockW = l.rowLen * passphraseAdvance(font, l.em)
	l.blockH = l.rows * l.em

	// Centre text block, gap and QR envelope as one group. innerMargin is
	// symmetric, so centring on the plate is centring in the usable area.
	total := l.blockH + gap + l.envSize
	l.textX = (plateDims.X - l.blockW) / 2
	l.textY = (plateDims.Y - total) / 2
	if qrDim > 0 {
		l.envX = (plateDims.X - l.envSize) / 2
		l.envY = l.textY + l.blockH + gap
		l.qrX = l.envX + (l.envSize-l.qrSize)/2
		l.qrY = l.envY + (l.envSize-l.qrSize)/2
	}
	return l
}

func engravePassphrase(params engrave.Params, plate Passphrase, qrc *engrave.ConstantQRCmd) engrave.Engraving {
	qrDim := 0
	if qrc != nil {
		qrDim = qrc.Size
	}
	l := passphraseLayoutFor(params, plate, qrDim)
	// NewPassphraseStringer, never NewConstantStringer: the shared alphabet is
	// 36 characters and panics on lowercase (spec 3.5.1).
	constant := engrave.NewPassphraseStringer(plate.Font, params, l.em)
	plateX := params.F(85)
	// band engraves centred metadata lines downwards from y.
	band := func(t engrave.Transform, y int, lines []string) {
		for i, line := range lines {
			s := engrave.String(plate.Font, l.smallEm, line)
			w, _ := s.Measure()
			t.Offset((plateX-w)/2, y+i*l.smallEm)
			s.Engrave(t.Yield)
		}
	}
	return func(yield func(engrave.Command) bool) {
		t := engrave.NewTransform(yield)
		band(t, l.topY, l.topLines)

		off := t.Offset(l.textX, l.textY)
		stringColumn(off, constant, plate.Font, l.em, l.glyphs, l.rowLen, 0, l.rows)

		if qrc != nil {
			qrCmd := qrc.Engrave(params.StepperConfig, params.StrokeWidth, passphraseQRScale)
			t.Offset(l.qrX, l.qrY)
			qrCmd(t.Yield)
		}

		band(t, l.bottomY, l.bottomLines)
	}
}
