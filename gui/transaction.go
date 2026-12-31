package gui

import (
	"errors"
	"fmt"
	"image"
	"sort"
	"strings"

	qr "github.com/seedhammer/kortschak-qr"
	"seedhammer.com/backup"
	"seedhammer.com/engrave"
	"seedhammer.com/font/sh"
	"seedhammer.com/gui/assets"
	"seedhammer.com/gui/op"
	"seedhammer.com/gui/widget"
	"seedhammer.com/mt"
	"seedhammer.com/sysw"
	"seedhammer.com/txqr"
)

// engraveTransaction: engrave an already-signed Bitcoin transaction, delivered
// as mt1 strings and/or a tx: record — via the systemwide payload (the primary
// path) or scanned over NFC — as TEXT plates (the mt1 strings verbatim, as
// many per plate as fit) or QR plates (the RAW transaction bytes, so any
// ordinary scanner yields a broadcastable transaction with no constellation
// knowledge).
//
// NOTHING HERE SIGNS, BUILDS OR BROADCASTS. The device engraves what it was
// handed, and only after the set CONFIRMS: complete, reassembling to bytes
// that parse as one transaction whose wtxid matches the set's chunk_set_id
// (mt.Decode). An unconfirmed set is refused with the missing piece named —
// steel is the one output that cannot be recut cheaply.

// transactionFontMM is the face every transaction plate is cut at: the tested
// legibility floor ("if a glyph reads at 3.0mm it reads at every rung",
// gui/freetext_proof.go), chosen because the brief's stated priority is the
// MINIMUM number of plates and 3.0 is the smallest proven rung.
const transactionFontMM = 3.0

// txCandidate is one engraveable transaction and where it came from.
//
// AN UNCONFIRMED CANDIDATE IS NEVER ENGRAVED (operator ruling 2026-12-27: "if we
// engraved it, it should be valid modulo a time lock"). It stays a candidate so
// that the picker names it and the refusal says what is wrong with it.
type txCandidate struct {
	// tx is the zero value when !confirmed -- an unconfirmed set has no txid.
	tx mt.Tx
	// strs is the mt1 string set, in index order — nil when the transaction
	// arrived as a tx: record only, in which case TEXT plates are unavailable
	// (the device deliberately has no mt1 ENCODER: a Go encoder would be a
	// second implementation of a normative format, and Rust may never follow).
	strs []string
	src  syswSource
	// confirmed: this device parsed the transaction, derived its txid, and
	// found every input signed. It is what the review screen VOUCHES for, with
	// the reserve of plateReserve where the inputs do not show how many
	// signatures they need.
	//
	// IT IS NOT THE SAME QUESTION AS "can this be a QR" -- that is hasBytes().
	// Conflating them is what made the whole tx: path inert: a signed tx:
	// record was built without setting this field, whose zero value is false,
	// so the device showed a signed transaction the UNCONFIRMED SET screen and
	// then offered no plate kind at all.
	confirmed bool
	// csid identifies the set even when nothing else does. Zero for a tx:
	// record, which is not a set and has no chunk_set_id.
	csid uint32
	// problem says why nothing is engraved, and what to do. Set when !confirmed.
	problem string
}

// hasBytes reports whether there are transaction bytes to put into a QR.
//
// An unconfirmed SET has none: mt.Decode gave no transaction.
func (c txCandidate) hasBytes() bool { return len(c.tx.Raw) > 0 }

// transactionPlateKinds is what the operator may choose for this candidate.
//
// EXTRACTED SO IT CAN BE TESTED. It was three lines inside
// transactionReviewAndEngrave, and the case where it came back EMPTY -- which
// makes the program return with no screen at all -- was reachable by the most
// ordinary payload there is.
func transactionPlateKinds(c txCandidate) []string {
	var choices []string
	if len(c.strs) > 0 {
		choices = append(choices, "TEXT PLATES")
	}
	if c.hasBytes() {
		choices = append(choices, "QR PLATES")
	}
	return choices
}

// setProblem says why a set is not engraved: missing strings, two strings for one
// number, an unsigned transaction, or strings that make no transaction with the
// number they carry. BOTH DELIVERY PATHS use it.
func setProblem(set []string, err error) string {
	if missing, named, total := missingChunkIndices(set); missing > 5 {
		return fmt.Sprintf("%d of %d strings are missing. Load the whole set.", missing, total)
	} else if missing > 0 {
		return fmt.Sprintf("Missing: %s. Load the whole set.", namedChunks(named, total))
	}
	if dup, total := duplicateChunkIndices(set); len(dup) > 5 {
		return fmt.Sprintf("%d of %d strings are here twice and differ. Leave out the wrong ones.", len(dup), total)
	} else if len(dup) > 0 {
		return fmt.Sprintf("Two different copies of %s. Leave out the wrong %s.", namedChunks(dup, total),
			plural(len(dup), "one", "ones"))
	}
	if errors.Is(err, mt.ErrUnsignedInputs) {
		return "Not every input is fully signed, so this is not engraved. An input that spends a pay-to-anchor output needs no signature: pack it with `me sysw pack --parent`. " +
			"Otherwise export the finished transaction from your wallet and encode it again."
	}
	return "The strings do not make the transaction that their set number names. A string is wrong, " +
		"or they are of different signings, or an old `mt` made them. Check them with `mt verify`."
}

// missingChunkIndices counts the indices that no string of the set has and names them
// when they are five or fewer; total is the number of strings that the set declares.
// One string can declare 32,768: a list of all the missing ones would take most of the
// chip's memory.
func missingChunkIndices(set []string) (missing int, named []int, total int) {
	seen := map[int]bool{}
	for _, s := range set {
		h, err := mt.ParseHeader(s)
		if err != nil {
			continue
		}
		total = max(total, h.TotalChunks)
		seen[h.ChunkIndex] = true
	}
	// ParseHeader holds each index below its own string's count, so below total.
	if missing = total - len(seen); missing > 5 {
		return missing, nil, total
	}
	for i := range total {
		if !seen[i] {
			named = append(named, i)
		}
	}
	return missing, named, total
}

// legendCountUnknown is the RESERVE on the plate of a transaction with an input
// that does not show how many signatures it needs (mt.Tx.SignatureCountUnknown).
// It stands beside the ordinary facts and replaces nothing: a finished 1-of-2
// looks the same as a half-signed 2-of-2, so refusing would lose the first, and
// "signed" without a reserve would vouch for the second.
const legendCountUnknown = "MAY BE HALF-SIGNED - CHECK WITH mt inspect"

// plateReserve is legendCountUnknown where it applies, else "". It is read from
// the transaction, so every road that fills c.tx has it.
func (c txCandidate) plateReserve() string {
	if len(c.tx.SignatureCountUnknown) == 0 {
		return ""
	}
	return legendCountUnknown
}

// signatureCountLines name the inputs whose count of needed signatures the
// device cannot see, with the number each one holds. Inputs that hold the same
// number share a line.
func signatureCountLines(held []mt.SignaturesHeld) []string {
	var counts []int
	inputs := map[int][]int{}
	for _, h := range held {
		if _, ok := inputs[h.Held]; !ok {
			counts = append(counts, h.Held)
		}
		inputs[h.Held] = append(inputs[h.Held], h.Input)
	}
	lines := make([]string, 0, len(counts)+2)
	for _, n := range counts {
		idx := inputs[n]
		lines = append(lines, fmt.Sprintf("%s %s %d %s%s.", namedInputs(idx), plural(len(idx), "holds", "hold"),
			n, plural(n, "signature", "signatures"), plural(len(idx), "", " each")))
	}
	return append(lines, "This device cannot tell if", "more are needed.")
}

// sighashLines say what others can change where a signature has a hash type other
// than SIGHASH_ALL (BIP-143, BIP-341), in the sense of `me sysw pack`'s warnings.
// Another signature may fix that part, and this device verifies none. Each
// sentence is a line of its own, so that none is taller than a page.
func sighashLines(notAll []mt.HashTypeInputs) []string {
	var lines []string
	for _, s := range notAll {
		var name, open string
		switch s.HashType {
		case 0x02:
			name = "SIGHASH_NONE"
			open = "Others can change where the money goes, unless another signature in the transaction fixes the outputs."
		case 0x03:
			name = "SIGHASH_SINGLE"
			open = "That fixes only the output with the same number as the input. Others can change or add other outputs, " +
				"unless another signature in the transaction fixes them."
		case 0x81:
			name = "SIGHASH_ALL|ANYONECANPAY"
			open = "Others can add or change other inputs, unless another signature in the transaction fixes them."
		case 0x82:
			name = "SIGHASH_NONE|ANYONECANPAY"
			open = "Others can take the coin of that input and send it to themselves, " +
				"unless another signature on the same input fixes the outputs."
		case 0x83:
			name = "SIGHASH_SINGLE|ANYONECANPAY"
			open = "That fixes only the output with the same number as the input. Others can use the coin of that input " +
				"in another transaction, unless another signature on the same input fixes all outputs."
		default:
			name = fmt.Sprintf("the undefined hash type 0x%02x", s.HashType)
			open = "That is no hash type of Bitcoin: no node will pass it on, and this device cannot say what others can change."
		}
		lines = append(lines, fmt.Sprintf("WARNING: %s %s signed with %s, not with SIGHASH_ALL.",
			namedInputs(s.Inputs), plural(len(s.Inputs), "is", "are"), name), open)
	}
	if len(lines) > 0 {
		lines = append(lines, "If you did not choose that, sign the transaction again in your wallet with SIGHASH_ALL.", "")
	}
	return lines
}

// txNothingToEngrave is R11' as one function, so the two situations cannot
// drift into one sentence again.
//
// `incomplete` counts mt1 strings that belong to no offered set at all. It is a
// SUFFIX rather than a message of its own: the payload is still loaded and
// still holds things, so the operator needs the inventory either way.
func txNothingToEngrave(s *syswSession, incomplete int) string {
	if s == nil || !s.loaded {
		return "No payload is loaded.\n\nLoad one with Load Payload, or write one with " +
			"`me sysw pack --region`."
	}
	if !s.compared {
		// A payload nobody has authenticated is not a payload with nothing in
		// it, and the fix is different: compare the digest. Saying "holds no
		// transaction" here would be a claim about contents this session is
		// not allowed to read.
		return "This payload has not been checked, so nothing may be taken from it.\n\n" +
			"Compare its digest at Load Payload."
	}
	msg := "This payload holds no transaction.\n\nIt holds: " + txPayloadHolds(s) + "."
	if incomplete > 0 {
		msg += fmt.Sprintf("\n\n%d mt1 string(s) belong to no complete set. "+
			"Pack every string of the set with `me sysw pack`.", incomplete)
	}
	return msg
}

// txPayloadHolds is the payload's inventory, by class, counted.
//
// The operator cannot otherwise tell a payload with the WRONG contents from an
// empty one, and those have different fixes -- re-pack versus pack at all.
func txPayloadHolds(s *syswSession) string {
	seen := map[string]int{}
	for _, r := range s.records {
		seen[txClassName(r.class)]++
	}
	if len(seen) == 0 {
		return "nothing"
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%d %s", seen[k], k))
	}
	return strings.Join(parts, ", ")
}

// namedInputs is "input 1" / "inputs 1 and 3" / "inputs 0, 2 and 5", for an
// operator. Mirrors me-cli's `name_inputs`.
func namedInputs(idx []int) string {
	n := make([]string, 0, len(idx))
	for _, i := range idx {
		n = append(n, fmt.Sprintf("%d", i))
	}
	switch len(n) {
	case 0:
		return "No input"
	case 1:
		return "Input " + n[0]
	default:
		return "Inputs " + strings.Join(n[:len(n)-1], ", ") + " and " + n[len(n)-1]
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// txClassName names a record class for an operator.
//
// It lives HERE, in fork-native UI code, and not in package sysw: the Rust
// primary has no such function, and adding one to the port would be the port
// leading. These are words on a screen, not normative behaviour.
func txClassName(c sysw.Class) string {
	switch c {
	case sysw.ClassMnemonic:
		return "BIP-39 mnemonic"
	case sysw.ClassCodex32Secret:
		return "codex32 secret"
	case sysw.ClassPassphrase:
		return "passphrase"
	case sysw.ClassFreeText:
		return "free text"
	case sysw.ClassDescriptor:
		return "descriptor"
	case sysw.ClassMDMK:
		return "md1/mk1 card"
	case sysw.ClassAddress:
		return "address"
	case sysw.ClassMt:
		return "mt1 chunk"
	case sysw.ClassTx:
		return "raw transaction"
	case sysw.ClassParent:
		return "parent transaction"
	case sysw.ClassMr:
		return "mr1 string"
	}
	return "unrecognised record"
}

func engraveTransactionFlow(ctx *Context, th *Colors) {
	engraveTransactionFlowSeeded(ctx, th, "")
}

// engraveTransactionFlowSeeded is the program body; seed is a single mt1
// string that arrived via the start screen's scanner, fed into the gather so
// a scanned chunk is never dropped on the floor.
func engraveTransactionFlowSeeded(ctx *Context, th *Colors, seed string) {
	cands, incomplete := payloadTransactions(ctx)
	if seed != "" {
		// A scan starts a gather; the payload is still reachable next run.
		if c, ok := transactionGatherFlow(ctx, th, seed); ok {
			transactionReviewAndEngrave(ctx, th, c)
		}
		return
	}
	hasReader := ctx.nfcAvailable()
	if len(cands) == 0 {
		// R11' -- TWO DISTINCT MESSAGES. The carousel entry is UNCONDITIONAL,
		// so the most common way to reach it is with NO PAYLOAD AT ALL: a
		// fresh boot where the operator declined the offer, or a machine that
		// has never had a payload written. Telling that operator their payload
		// "holds no transaction" names a payload that does not exist; telling
		// the other one to load a payload sends them to re-do a step they did.
		// Both name the fix; only the second may speak about contents.
		if text := unreadRecord(ctx.sysw); text != "" {
			showError(ctx, th, "Engrave Transaction", text)
		}
		showError(ctx, th, "Engrave Transaction", txNothingToEngrave(ctx.sysw, incomplete))
		// THE MESSAGE IS SHOWN WHETHER OR NOT THERE IS A READER. The SH2 has
		// one soldered to every board, so gating it on !hasReader would show
		// it to nobody: the operator would be dropped into a scanner with no
		// statement of why. With a reader, the scanner follows the message.
		if hasReader {
			if c, ok := transactionGatherFlow(ctx, th, ""); ok {
				transactionReviewAndEngrave(ctx, th, c)
			}
		}
		return
	}
	// Pick a transaction. One is the common case; the payload MAY hold several.
	choices := make([]string, 0, len(cands)+1)
	for _, c := range cands {
		choices = append(choices, transactionChoiceRow(c, cands))
	}
	if hasReader {
		choices = append(choices, "Scan instead")
	}
	idx := 0
	if len(choices) > 1 {
		cs := &ChoiceScreen{Title: "Engrave Transaction", Lead: "Which transaction?", Choices: choices}
		i, ok := cs.Choose(ctx, th)
		if !ok {
			return
		}
		idx = i
	}
	if idx == len(cands) { // the trailing "Scan instead"
		if c, ok := transactionGatherFlow(ctx, th, ""); ok {
			transactionReviewAndEngrave(ctx, th, c)
		}
		return
	}
	transactionReviewAndEngrave(ctx, th, cands[idx])
}

// transactionChoiceRow is one row of the picker.
//
// IT PANICKED. Every row read `c.tx.TxidDisplay[:8]`, and an UNCONFIRMED
// candidate carries the ZERO-VALUE mt.Tx -- the set never reassembled, so
// there is no txid to slice:
//
//	panic: runtime error: slice bounds out of range [:8] with length 0
//
// The rows are built for ALL candidates before `len(choices) > 1` decides
// whether to show the screen, so a payload holding ONE incomplete mt1 set
// crashed the program with no picker ever displayed. An older `me` packed such
// payloads.
//
// So the row is derived from what the candidate ACTUALLY has, and the three
// shapes are labelled apart. A picker where a spendable transaction and one
// that can never be broadcast look alike is the R10 hazard in miniature.
//
// TWO SIGNINGS OF ONE PAYMENT are two sets with one txid, so their rows would
// read alike. Such a row names the number that mt prints as SIGNED COPY.
func transactionChoiceRow(c txCandidate, all []txCandidate) string {
	what := "raw bytes"
	if len(c.strs) > 0 {
		what = fmt.Sprintf("%d strings", len(c.strs))
	}
	if !c.hasBytes() {
		// No txid exists. The set id is the only identifier there is, and
		// saying "TX" over an empty string is how this crashed.
		return fmt.Sprintf("SET %05X | UNCONFIRMED | %s", c.csid, what)
	}
	label := "TX"
	if !c.confirmed {
		label = "UNSIGNED"
	}
	id := c.tx.TxidDisplay
	for _, o := range all {
		if c.confirmed && o.confirmed && o.tx.TxidDisplay == id && o.tx.WtxidDisplay != c.tx.WtxidDisplay {
			label, id = "SIGNED COPY", c.tx.WtxidDisplay
			break
		}
	}
	return fmt.Sprintf("%s %s | %d B | %s", label,
		strings.ToUpper(id[:8]), len(c.tx.Raw), what)
}

// payloadTransactions collects every CONFIRMED transaction the loaded payload
// carries: complete mt1 sets (grouped by chunk_set_id, confirmed by
// mt.Decode) and tx: records (already parse-confirmed at classification).
// A tx: record byte-identical to a decoded set is merged into it, so one
// transaction delivered both ways is offered once, with both plate kinds.
// incomplete counts mt1 strings belonging to no confirmed set.
func payloadTransactions(ctx *Context) (cands []txCandidate, incomplete int) {
	if ctx.sysw == nil {
		return nil, 0
	}
	mtRecs, ok := ctx.sysw.takeAll(sysw.ClassMt)
	if !ok {
		return nil, 0
	}
	// They prove the coin of a pay-to-anchor input (mt.Parents). Nothing is cut from them.
	parentRecs, _ := ctx.sysw.takeAll(sysw.ClassParent)
	parents := sysw.MTParents(parentRecs)
	sets := map[uint32][]string{}
	var order []uint32
	for _, r := range mtRecs {
		h, err := mt.ParseHeader(strings.TrimSpace(r))
		if err != nil {
			incomplete++
			continue
		}
		if _, seen := sets[h.ChunkSetID]; !seen {
			order = append(order, h.ChunkSetID)
		}
		sets[h.ChunkSetID] = append(sets[h.ChunkSetID], strings.TrimSpace(r))
	}
	for _, csid := range order {
		set := sets[csid]
		ordered := orderByIndex(set)
		tx, err := mt.DecodeWith(set, parents)
		if err != nil {
			incomplete += len(set)
			cands = append(cands, txCandidate{
				strs: ordered, src: srcPayload, csid: csid, problem: setProblem(set, err),
			})
			continue
		}
		cands = append(cands, txCandidate{
			tx: tx, strs: ordered, src: srcPayload, csid: csid,
			confirmed: true,
		})
	}
	txRecs, ok := ctx.sysw.takeAll(sysw.ClassTx)
	if ok {
	next:
		for _, r := range txRecs {
			body, err := sysw.DecodeBody(r)
			if err != nil {
				continue
			}
			tx, err := mt.ParseTx(body)
			if err != nil {
				continue
			}
			for _, c := range cands {
				// Guarded on confirmed: an UNCONFIRMED set has the zero-value
				// tx, whose TxidDisplay is "", and merging a real record into
				// it would hand the operator a candidate with no bytes.
				if c.confirmed && c.tx.TxidDisplay == tx.TxidDisplay {
					continue next // merged: the set candidate already carries the bytes
				}
			}
			parents.Settle(&tx)
			if !tx.EveryInputSigned {
				// The signature predicate, on the tx: class, ON THE DEVICE.
				// sysw.Classify requires only a structural parse, so this
				// record IS ClassTx and reaches here -- and when no input has a
				// scriptSig its txid is that of the signed version, because the
				// txid ignores the witnesses. Nothing else on this screen can
				// tell the two apart.
				cands = append(cands, txCandidate{
					tx: tx, src: srcPayload,
					problem: namedInputs(tx.UnsignedInputs) + " " + plural(len(tx.UnsignedInputs), "is", "are") +
						" not fully signed, so this is not engraved. An input that spends a pay-to-anchor output needs no signature: pack it with `me sysw pack --parent`. " +
						"Otherwise export the finished transaction from your wallet and pack it again.",
				})
				continue
			}
			cands = append(cands, txCandidate{tx: tx, src: srcPayload, confirmed: true})
		}
	}
	return cands, incomplete
}

// orderByIndex returns the set sorted by chunk index, duplicates dropped —
// the order the TEXT plates engrave in. The strings are already BCH-valid
// (mt.Decode accepted the set), so ParseHeader cannot fail here; a record it
// somehow refuses is skipped rather than engraved out of place.
func orderByIndex(set []string) []string {
	byIdx := map[int]string{}
	max := -1
	for _, s := range set {
		h, err := mt.ParseHeader(s)
		if err != nil {
			continue
		}
		byIdx[h.ChunkIndex] = s
		if h.ChunkIndex > max {
			max = h.ChunkIndex
		}
	}
	out := make([]string, 0, max+1)
	for i := 0; i <= max; i++ {
		if s, ok := byIdx[i]; ok {
			out = append(out, s)
		}
	}
	return out
}

// duplicateChunkIndices names every chunk index for which the set holds two
// strings that are NOT the same string -- the indices orderByIndex thins,
// keeping the last -- together with the set's DECLARED chunk count.
//
// mt.Decode refuses such a set: a damaged string that something repaired into a
// wrong one stands beside the good one. (Two signings of one payment have two
// set numbers and never meet here.) setProblem names the numbers.
//
// EQUALITY IS CASE-BLIND, deliberately. mt.Decode compares PAYLOAD BYTES and
// tolerates an exact duplicate ("a well-kept drawer, not an error"), and a
// codex32 string is consistent-case, so an all-uppercase copy of a chunk
// carries the identical payload. Reporting that would send the operator away
// to re-pack a payload that lost nothing.
//
// total is the DECLARED count, from the first parseable header -- the same
// field mt.Decode reads the count from, and pointedly NOT len(set) or
// len(orderByIndex(set)). The deduped length is the number the screen was
// already showing while the drop went unnamed, so using it here would put the
// defect inside its own warning.
//
// B-3 (fold review 2026-08-26): this comment used to claim the named number can
// never exceed the total, on the grounds that mt.ParseHeader refuses an
// out-of-range index. THAT CLAIM WAS FALSE and is deleted rather than softened.
// ParseHeader bounds ChunkIndex against THAT STRING'S OWN TotalChunks
// (mt/mt.go: `h.ChunkIndex >= h.TotalChunks`) and nothing bounds it against the
// first string's. Mixed declared counts inside one csid group are a case the
// rest of the code explicitly ANTICIPATES -- mt.Decode returns a count
// mismatch.
//
// The consequence is cosmetic and needs a spliced set: >=3 strings and >=2
// distinct declared counts, first-parsed smallest. It renders as "Two
// different copies of string 5 of 2" -- a number that cannot exist, weird enough that nobody
// would act on it. Left as-is deliberately; the FALSE COMMENT was the hazard,
// because a future reader would have believed the invariant and relied on it.
func duplicateChunkIndices(set []string) (idx []int, total int) {
	distinct := map[int][]string{}
	for _, s := range set {
		h, err := mt.ParseHeader(s)
		if err != nil {
			continue // not engraved in place either; orderByIndex skips it too
		}
		if total == 0 {
			total = h.TotalChunks
		}
		seen := false
		for _, have := range distinct[h.ChunkIndex] {
			if strings.EqualFold(have, s) {
				seen = true
				break
			}
		}
		if !seen {
			distinct[h.ChunkIndex] = append(distinct[h.ChunkIndex], s)
		}
	}
	for i, ss := range distinct {
		if len(ss) > 1 {
			idx = append(idx, i)
		}
	}
	sort.Ints(idx) // map order is random; a warning that reshuffles is not one
	return idx, total
}

// namedChunks is "string 4 of 6" / "strings 4 and 5 of 6" /
// "strings 1, 4 and 5 of 6", for an operator. Mirrors namedInputs.
//
// IT COUNTS FROM ONE, and the shape is the HOST's, not a new one. me-cli's
// describe_set_problem prints "MISSING string(s) 4 and 5 of 6" over the same
// grouping, under a comment that settles the question outright: "Chunk numbers
// are 1-BASED here and everywhere an operator reads them ... (SPEC_mt SS1.1:
// the wire index is 0-based and appears in no message). Printing the wire index
// would send someone counting the strings on their desk and finding the wrong
// one." The gather agrees ("String %d of %d." at h.ChunkIndex+1), and so does
// mt.Decode's own "missing chunk %d of %d".
//
// "string" AND NOT "plate", though the ruling said plate: a TEXT plate carries
// AS MANY STRINGS AS FIT (planTransactionTextPlates packs six onto one), so
// plate numbering is a different, coarser count and "plate 4 of 6" would send
// the operator to a plate that does not exist. The strings are engraved in
// index order, so string 4 is the fourth one reading down the set.
func namedChunks(idx []int, total int) string {
	n := make([]string, 0, len(idx))
	for _, i := range idx {
		n = append(n, fmt.Sprintf("%d", i+1))
	}
	switch len(n) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("string %s of %d", n[0], total)
	default:
		return fmt.Sprintf("strings %s and %s of %d",
			strings.Join(n[:len(n)-1], ", "), n[len(n)-1], total)
	}
}

// ─── NFC gather ──────────────────────────────────────────────────────────────

// txGather is the gather's STATE AND DECISION, lifted out of the frame loop.
//
// It is a type rather than a closure because the divergence G-P3.9 closed
// lived inside that closure and no test could reach it: every gather test in
// the tree drove screens, so the one line that decided a complete-but-broken
// set's fate was exercised by nothing.
type txGather struct {
	sets map[uint32][]string
	msg  string
}

func newTxGather() *txGather { return &txGather{sets: map[uint32][]string{}} }

// strings is how many distinct strings are held, across all sets.
func (g *txGather) strings() int {
	var n int
	for _, set := range g.sets {
		n += len(set)
	}
	return n
}

// offer accepts one scanned string. It returns a candidate when the set it
// belongs to becomes DECIDABLE -- confirmed, or complete and definitively not
// confirmable. Anything more scanning could still fix returns false with a
// message.
func (g *txGather) offer(s string) (txCandidate, bool) {
	s = strings.TrimSpace(s)
	{
		h, err := mt.ParseHeader(s)
		if err != nil {
			g.msg = unreadCardOr(err, "Not an mt1 string.")
			return txCandidate{}, false
		}
		for _, have := range g.sets[h.ChunkSetID] {
			if have == s {
				g.msg = "Already scanned that string."
				return txCandidate{}, false
			}
		}
		g.sets[h.ChunkSetID] = append(g.sets[h.ChunkSetID], s)
		set := g.sets[h.ChunkSetID]
		distinct := map[int]bool{}
		for _, x := range set {
			if hh, err := mt.ParseHeader(x); err == nil {
				distinct[hh.ChunkIndex] = true
			}
		}
		if len(distinct) < h.TotalChunks {
			g.msg = fmt.Sprintf("String %d of %d. %d to go.",
				h.ChunkIndex+1, h.TotalChunks, h.TotalChunks-len(distinct))
			return txCandidate{}, false
		}
		tx, err := mt.Decode(set)
		if err != nil {
			// G-P3.9. Complete and WRONG: more scanning cannot fix it. The candidate is
			// that of the payload path, and the screen says what is wrong.
			return txCandidate{
				strs: orderByIndex(set), src: srcNFC, csid: h.ChunkSetID, problem: setProblem(set, err),
			}, true
		}
		return txCandidate{tx: tx, strs: orderByIndex(set), src: srcNFC, csid: h.ChunkSetID,
			confirmed: true}, true
	}
}

// transactionGatherFlow accumulates scanned mt1 strings until one chunk set is
// decidable, then returns it. Sets are keyed by chunk_set_id, so chunks of
// several transactions may arrive interleaved.
func transactionGatherFlow(ctx *Context, th *Colors, seed string) (txCandidate, bool) {
	g := newTxGather()
	if seed != "" {
		if c, done := g.offer(seed); done {
			return c, true
		}
	}
	scans, stopScanner := startScanner(ctx, ctx.nfcReader())
	defer stopScanner()
	backBtn := &Clickable{Button: Button1}
	dims := ctx.Platform.DisplaySize()
	for !ctx.Done {
		if backBtn.Clicked(ctx) {
			return txCandidate{}, false
		}
		select {
		case scan := <-scans:
			if s, ok := scan.Object.(mtText); ok {
				if c, done := g.offer(string(s)); done {
					return c, true
				}
			} else if scan.Object != nil {
				g.msg = "Not an mt1 string."
			}
		default:
		}
		lines := []string{
			fmt.Sprintf("mt1 strings: %d", g.strings()),
			"Scan each string of the set.",
		}
		if g.msg != "" {
			lines = append(lines, g.msg)
		}
		lineWidth := bodyTextWidth(dims)
		y := leadingSize + 8
		body := make([]op.Op, 0, len(lines))
		for _, ln := range lines {
			lbl, sz := widget.Labelw(&ctx.B, ctx.Styles.body, lineWidth, th.Text, ln)
			body = append(body, lbl.Offset(image.Pt((dims.X-sz.X)/2, y)))
			y += sz.Y + 6
		}
		titleOp, _ := layoutTitle(ctx, dims.X, th.Text, "Engrave Transaction")
		nav, _ := layoutNavigation(&ctx.B, th, dims, []NavButton{
			{Clickable: backBtn, Style: StyleSecondary, Icon: assets.IconBack},
		}...)
		frameOps := append([]op.Op{nav, titleOp}, body...)
		frameOps = append(frameOps, op.Color(&ctx.B, th.Background))
		ctx.Frame(op.Layer(frameOps...))
	}
	return txCandidate{}, false
}

// ─── review + engrave ────────────────────────────────────────────────────────

// transactionReviewLines is what the operator confirms against `mt encode`'s
// or `me tx`'s own report: the FULL txid (the value the host printed), the
// size, and the source (§3.3.3 F3 — anything not typed names its source).
func transactionReviewLines(c txCandidate) []string {
	// THE BEARER WARNING IS ABOVE THE TXID (G-P3.20): it stands on page one,
	// beside the question, and not behind the number the operator came to check.
	lines := []string{
		"Engrave this transaction?",
		"",
		"BEARER: anyone holding the",
		"plates can broadcast it.",
		"",
	}
	reserve := c.plateReserve()
	if reserve != "" {
		// On page one, below the bearer warning and above the txid, for the
		// same reason. Without the first blank line it is whole there.
		lines = append(lines[:1], lines[2:]...)
		lines = append(lines, signatureCountLines(c.tx.SignatureCountUnknown)...)
		lines = append(lines, "")
	}
	lines = append(lines, sighashLines(c.tx.SighashNotAll)...)
	lines = append(lines, chunkString(c.tx.TxidDisplay, 16)...)
	lines = append(lines, "",
		"SIGNED COPY "+c.tx.SignedCopy(),
		"This number covers the signatures, which the txid may not. `mt inspect` prints it too: compare the two.",
		"",
		fmt.Sprintf("%d bytes, %d in, %d out", len(c.tx.Raw), c.tx.Inputs, c.tx.Outputs),
		"Source: "+syswSourceName(c.src))
	if reserve != "" {
		lines = append(lines, "", "The plate will also say:", reserve)
	}
	return lines
}

func transactionReviewAndEngrave(ctx *Context, th *Colors, c txCandidate) {
	if !c.confirmed {
		showError(ctx, th, "Not Engraved", c.problem)
		return
	}
	// Continue waits for the last page, whatever the lines are.
	if !confirmReviewScreen(ctx, th, "Transaction", transactionReviewLines(c)) {
		return
	}
	// QR encodes the RAW TRANSACTION, so it is offered exactly when there ARE
	// bytes -- withheld rather than offered and then failed (r9's lesson: a
	// gate that cannot pass is worse than one that is absent).
	choices := transactionPlateKinds(c)
	if len(choices) == 0 {
		// UNREACHABLE by construction: every candidate has strings or bytes.
		// Said out loud because returning silently here is exactly the bug
		// that made the tx: path inert, and a silent return looks like a
		// cancel to the operator.
		showError(ctx, th, "Engrave Transaction",
			"This transaction has neither mt1 strings to engrave as text nor "+
				"bytes to encode as QR. Re-pack the payload with `me sysw pack`.")
		return
	}
	for {
		cs := &ChoiceScreen{Title: "Engrave Transaction", Lead: "Choose plate kind", Choices: choices}
		i, ok := cs.Choose(ctx, th)
		if !ok {
			return
		}
		var plates []Plate
		var titles []string
		var note string
		var err error
		if choices[i] == "TEXT PLATES" {
			plates, titles, err = planTransactionTextPlates(ctx.Platform, c)
			if err == nil {
				note = fmt.Sprintf("%d plate(s), %d string(s)", len(plates), len(c.strs))
			}
		} else {
			plates, titles, note, err = planTransactionQRPlates(ctx.Platform, c)
		}
		if err != nil {
			showError(ctx, th, "Engrave Transaction", err.Error())
			continue
		}
		// The configuration is stated BEFORE the first cut — which plates, how
		// many, at what protection, AND HOW LONG. This comment used to claim
		// plate count and ECC were "the two numbers the operator budgeted
		// blanks and time by", while no time appeared anywhere: at ~21 minutes
		// a plate, a four-plate job is most of an afternoon, and the screen
		// that asks for the commitment is the only place to say so. Stopping
		// mid-set costs a blank (G-P3.13), so the estimate is not a nicety.
		lines := []string{note, transactionJobTime(plates, ctx.Platform.EngraverParams().TicksPerSecond), "", "Engrave?"}
		if !confirmReviewScreen(ctx, th, "Plates", lines) {
			continue
		}
		if engraveTransactionPlates(ctx, th, plates, titles) {
			// G-P3.17(b) — the per-JOB instruction, once, after the last plate.
			transactionPostCutFlow(ctx, th, c, choices[i] == "QR PLATES", len(plates))
			return
		}
	}
}

// transactionJobTime is how long the whole job takes, from the PLAN rather
// than from a rule of thumb: Plate.Duration is the tick count the engraver will
// actually spend, and TicksPerSecond is the same divisor the live remaining-time
// readout uses. Two clocks for one machine would disagree in front of the
// operator.
func transactionJobTime(plates []Plate, ticksPerSecond uint) string {
	tps := uint64(ticksPerSecond)
	if tps == 0 {
		// A zero-tick machine is a programming error, not an input. Say
		// nothing rather than divide by zero on a confirm screen.
		return "cut time unknown"
	}
	var ticks uint64
	for _, p := range plates {
		ticks += p.Duration
	}
	sec := (ticks + tps - 1) / tps
	switch {
	case sec < 60:
		return fmt.Sprintf("about %d s of cutting", sec)
	case sec < 3600:
		return fmt.Sprintf("about %d min of cutting", (sec+59)/60)
	default:
		return fmt.Sprintf("about %d h %d min of cutting", sec/3600, (sec%3600+59)/60)
	}
}

// transactionPostCutFlow is the PER-JOB instruction (§4.3a, G-P3.17b): shown
// ONCE, after the last plate, naming what to do with the set as a whole.
//
// IT IS THE ONLY PLACE THE DEVICE CAN SAY "TEST THE PLATE", and it has to,
// because it never tests one itself: the SH2 has no camera, so nothing on this
// machine can ever read a plate back. If the operator does not check the
// artifact now, nobody checks it until the day it is needed.
//
// It names ONE command per plate kind, and names it once -- the per-plate
// legends carry the scan-order fact, so repeating it here would be the
// job-level instruction the gate exists to unpick.
func transactionPostCutFlow(ctx *Context, th *Colors, c txCandidate, qr bool, plates int) {
	confirmReviewScreen(ctx, th, "Plates Cut", transactionPostCutLines(c, qr, plates))
}

// transactionPostCutLines is the screen's text, as LINES.
//
// PAGED, NOT A MODAL, and that is not a style choice. The first draft used
// showNotice, and ErrorScreen does not page: the body was cut off mid-sentence
// at "Order does not matter - it is inside", so the operator never reached the
// two lines that matter most -- what to check the txid against, and that this
// machine can never read a plate back. Three assertions on the wording passed
// while the words were unreachable, which is F-151's shape one step along:
// there, text was submitted and not drawn; here, drawn and not shown.
func transactionPostCutLines(c txCandidate, qr bool, plates int) []string {
	lines := []string{
		fmt.Sprintf("%d plate(s) cut.", plates),
		"",
		"TEST THEM NOW, before you",
		"file them.",
		"",
	}
	// ORDER. A chunk string carries its own number and a set is refused while
	// one is missing, so text strings go in together and in any order. The bytes
	// of a QR carry no number a phone shows: joined in another order they are
	// not the transaction, and `mt inspect` refuses them.
	if qr {
		lines = append(lines,
			"Scan every QR with a phone,",
			"join the hex in plate order,",
			"and run `mt inspect` on it.")
	} else {
		lines = append(lines,
			"Type every string into",
			"`mt verify`, then into",
			"`mt decode`.",
			"",
			"Order does not matter.")
	}
	lines = append(lines, "")
	lines = append(lines,
		"Check the txid it reports",
		"against TX "+strings.ToUpper(c.tx.TxidDisplay[:8])+",",
		"and SIGNED COPY "+c.tx.SignedCopy()+".")
	return append(lines, "",
		"This machine has no camera",
		"and can never read a plate",
		"back.")
}

// engraveTransactionPlates cuts the plan in order. A set-level Back warns the
// partial set is not a usable artifact — same posture as bundleEngrave, and
// like there a re-run mints byte-identical plates, so the honest advice is
// finish in one sitting or start over.
func engraveTransactionPlates(ctx *Context, th *Colors, plates []Plate, titles []string) bool {
	for i, p := range plates {
		cs := &ChoiceScreen{
			Title:   titles[i],
			Lead:    "Engrave this plate",
			Choices: []string{"ENGRAVE"},
		}
		engraved, started := false, false
		for !engraved {
			_, ok := cs.Choose(ctx, th)
			if !ok && !started {
				showError(ctx, th, "Transaction Incomplete",
					fmt.Sprintf("Stopped at plate %d of %d. A partial set does not carry the "+
						"whole transaction.\n\nPlate %d was not cut. A blank in the machine can "+
						"be used.\n\nA re-run cuts the same plates byte for byte, starting "+
						"at plate 1.", i+1, len(plates), i+1))
				return false
			}
			if !ok {
				// SAY "DISCARD IT" (§4.4, G-P3.13). The old text said a re-run
				// starts at plate 1 and left the operator to infer the rest --
				// and the inference most people make is the wrong one: keep
				// the half-cut blank and carry on later. A re-run mints
				// byte-identical plates FROM PLATE 1, so a kept partial plate
				// becomes a second, WRONG copy of a plate in the same drawer,
				// and the device has no camera to tell them apart afterwards.
				showError(ctx, th, "Transaction Incomplete",
					fmt.Sprintf("Stopped at plate %d of %d. A partial set does not carry the "+
						"whole transaction.\n\nDISCARD the plate in the machine. It is "+
						"half cut and nothing will finish it.\n\nA re-run cuts the same "+
						"plates byte for byte, starting at plate 1 - so keeping this one "+
						"leaves you two plates numbered %d/%d that are not the same.",
						i+1, len(plates), i+1, len(plates)))
				return false
			}
			scr := NewEngraveScreen(ctx, p)
			engraved = scr.Engrave(ctx, &engraveTheme)
			started = started || scr.started
		}
	}
	return true
}

// ─── plate planning ──────────────────────────────────────────────────────────

// transactionPlateTitle is plate row 0: which transaction, which plate. Plate
// numbering is for HUMANS (the drawer-of-plates problem); the chunk headers
// and QR Structured Append indices are what machines order by, and the two
// numberings are never presented as one.
func transactionPlateTitle(tx mt.Tx, n, m int) string {
	return fmt.Sprintf("TX %s %d/%d", strings.ToUpper(tx.TxidDisplay[:8]), n, m)
}

// planTransactionTextPlates packs the mt1 strings onto plates verbatim, in
// index order, AS MANY PER PLATE AS FIT — the brief's stated requirement, to
// minimise total plates. Greedy first-fit is optimal here because every chunk
// string has the same length (the final may be shorter): each paragraph costs
// the same rows, so no later reordering can save a plate.
//
// Fit is decided by the real thing: build the plate, plan the engraving,
// toPlate rejects overflow — the same one-source-of-truth rule the wrap code
// (backup/wrap.go) states for lines.
func planTransactionTextPlates(pl Platform, c txCandidate) ([]Plate, []string, error) {
	strs := c.strs
	params := pl.EngraverParams()
	// The strings claim nothing, but the plate outlives the review screen.
	reserve := c.plateReserve()
	// Two passes: first count the plates (titles carry n/m), then build.
	// build constructs the i-th plate holding strs[lo:hi] with title t.
	build := func(lo, hi int, title string) (Plate, error) {
		paras := make([]backup.Paragraph, 0, hi-lo+1)
		if reserve != "" {
			paras = append(paras, backup.Paragraph{Text: reserve})
		}
		for _, s := range strs[lo:hi] {
			paras = append(paras, backup.Paragraph{Text: s})
		}
		plate := backup.Text{
			Paragraphs: paras,
			Font:       sh.Font,
			FontSize:   transactionFontMM,
			Title:      title,
		}
		plan, err := backup.EngraveText(params, plate)
		if err != nil {
			return Plate{}, err
		}
		return toPlate(plan, params)
	}
	// Pass 1: how many strings fit each plate. The title used for counting has
	// the widest realistic shape so the count cannot loosen when m grows.
	var bounds [][2]int
	for lo := 0; lo < len(strs); {
		hi := lo + 1
		if _, err := build(lo, hi, "TX WWWWWWWW 16/16"); err != nil {
			return nil, nil, fmt.Errorf("an mt1 string does not fit one plate: %w", err)
		}
		for hi < len(strs) {
			if _, err := build(lo, hi+1, "TX WWWWWWWW 16/16"); err != nil {
				break
			}
			hi++
		}
		bounds = append(bounds, [2]int{lo, hi})
		lo = hi
	}
	// Pass 2: build with the real titles.
	plates := make([]Plate, 0, len(bounds))
	titles := make([]string, 0, len(bounds))
	for i, b := range bounds {
		title := transactionPlateTitle(c.tx, i+1, len(bounds))
		p, err := build(b[0], b[1], title)
		if err != nil {
			return nil, nil, err
		}
		plates = append(plates, p)
		titles = append(titles, title)
	}
	return plates, titles, nil
}

// transactionLegend is plate 1's human block, per the measured QR findings:
// the txid (what the operator compares against the host's report), what the
// QR carries, and the one operational fact a recoverer must be told — scan in
// PLATE ORDER. Each symbol carries its place in its Structured Append header,
// but a phone shows the bytes alone, and bytes joined in another order are not
// the transaction.
//
// eccName is the engraved/reported name of an error-correction level. ONE
// table: it appears on the plate legend, in the plan note and in R16's
// refusal, and three copies is three chances to disagree.
var eccName = map[qr.Level]string{qr.L: "L", qr.M: "M", qr.Q: "Q", qr.H: "H"}

// plateHasQR distinguishes the two plates a legend can land on. §4.3a: THE
// PER-PLATE INSTRUCTION IS A FUNCTION OF WHAT IS ON THAT PLATE. A legend-only
// plate carries no symbol at all, and it was telling the operator to "scan all
// qr, any order" -- an instruction about plates that are not this one, cut into
// the one plate that has nothing to scan.
func transactionLegend(c txCandidate, symbols int, ecc qr.Level, plateHasQR bool) string {
	signedness := "raw signed bitcoin tx"
	var lines []string
	reserve := c.plateReserve()
	if reserve != "" {
		lines = append(lines, reserve)
		signedness = "raw bitcoin tx"
	}
	lines = append(lines,
		"txid "+c.tx.TxidDisplay,
	)
	if c.confirmed {
		lines = append(lines, "SIGNED COPY "+c.tx.SignedCopy())
	}
	lines = append(lines,
		fmt.Sprintf("%s, %d bytes, %d qr, ecc %s", signedness, len(c.tx.Raw), symbols, eccName[ecc]),
	)
	// What to DO with it, said about the plate it is cut into.
	verb := "then broadcast"
	if reserve != "" {
		verb = "check it, then broadcast"
	}
	switch {
	case !plateHasQR:
		// The legend plate. The symbols are elsewhere, and saying so is the
		// whole content of this plate's instruction.
		lines = append(lines, fmt.Sprintf("the %d qr are on the other plates", symbols),
			"scan them in plate order, "+verb)
	case symbols > 1:
		lines = append(lines, "scan qr in plate order, "+verb)
	default:
		lines = append(lines, "scan this qr, "+verb)
	}
	return strings.Join(lines, "\n")
}

// planTransactionQRPlates chooses the QR configuration by the measured
// objective (QR findings, operator-ruled 2026-08-24):
//
//  1. fewest PLATES
//  2. fewest SYMBOLS   — Structured Append has no cross-symbol redundancy,
//     so every symbol is an independent fatal point
//  3. ECC floor M      — a CONSTRAINT, never traded; the only thing that
//     survives distributed damage
//  4. then highest ECC, then the largest module (0.9mm before 0.6mm)
//
// One symbol per plate. For P >= 2 plates the P-1-symbols-plus-legend-plate
// layout is tried BEFORE P symbols with the legend inline, because fewer
// symbols outranks everything but plate count. The 16-symbol cap is hard.
func planTransactionQRPlates(pl Platform, c txCandidate) ([]Plate, []string, string, error) {
	params := pl.EngraverParams()
	type layout struct {
		symbols     int
		legendAlone bool
	}
	for plateCount := 1; plateCount <= txqr.MaxSymbols+1; plateCount++ {
		layouts := []layout{}
		if plateCount >= 2 && plateCount-1 <= txqr.MaxSymbols {
			layouts = append(layouts, layout{symbols: plateCount - 1, legendAlone: true})
		}
		if plateCount <= txqr.MaxSymbols {
			layouts = append(layouts, layout{symbols: plateCount, legendAlone: false})
		}
		for _, lay := range layouts {
			for _, ecc := range []qr.Level{qr.H, qr.Q, qr.M} {
				for _, scale := range []int{3, 2} { // 0.9mm, then 0.6mm modules
					plates, titles, ok := buildQRPlates(params, c, lay.symbols, lay.legendAlone, ecc, scale)
					if ok {
						note := fmt.Sprintf("%d plate(s), %d QR, ECC %s, %s modules",
							plateCount, lay.symbols, eccName[ecc], moduleLabel(scale))
						return plates, titles, note, nil
					}
				}
			}
		}
	}
	// R16 / §4.1a. NAME THE MODULE SIZE AND THE CEILING AT IT. "too large"
	// with a byte count tells the operator nothing about how much too large,
	// and the answer is not a property of the transaction -- it is a property
	// of the SMALLEST MODULE this device will emit. Without the module size
	// the sentence cannot be acted on and cannot be checked.
	const floorScale = 2 // 0.6mm, the smallest module the search ever tries
	// P5 N-2 — the remedy must be one this candidate HAS. A tx:-record-only
	// candidate carries no mt1 strings, so "Use TEXT plates" is impossible for
	// it; the operator's route is to re-pack the transaction as an mt1 set.
	// P5 N-3 — the ceiling below is a MODULE-FIT bound. `buildQRPlates`
	// additionally requires the legend/title assembly to fit, so the true
	// acceptance threshold is at or below this number. Said plainly rather
	// than quoted as exact, because a refusal that overstates its own ceiling
	// sends the operator to shave bytes that will not be enough.
	remedy := "Use TEXT plates."
	if len(c.strs) == 0 {
		remedy = "This arrived as a tx: record, so there are no TEXT plates " +
			"to fall back to. Re-pack the transaction as an mt1 set."
	}
	return nil, nil, "", fmt.Errorf("%d bytes is too large for QR plates.\n\n"+
		"At %s modules - the smallest this machine cuts - %d Structured Append "+
		"symbols at ECC %s hold at most about %d bytes (module fit; the legend "+
		"and title take a little more).\n\n%s",
		len(c.tx.Raw), moduleLabel(floorScale), txqr.MaxSymbols, eccName[qr.M],
		qrCeilingBytes(params, qr.M, floorScale), remedy)
}

// moduleLabel is the engraved module pitch for a stroke multiplier. ONE table,
// used by the note and by the refusal, because two operators comparing a
// success note against a failure message must be reading the same units.
func moduleLabel(scale int) string {
	switch scale {
	case 3:
		return "0.9mm"
	case 2:
		return "0.6mm"
	}
	return fmt.Sprintf("%dx", scale)
}

// qrCeilingBytes is the largest transaction that COULD have fitted: 16
// Structured Append symbols at the given ECC and module, on this plate.
//
// MEASURED BY SEARCH, not written down. The answer depends on the plate
// geometry, the stroke width AND on which QR version txqr's encoder picks, so
// a constant here would be a number that goes stale the first time any of the
// three moves -- and it would go stale silently, in a refusal message nobody
// reads until the day it matters.
//
// Called only on the failure path, so its cost never lands on a working cut.
func qrCeilingBytes(params engrave.Params, ecc qr.Level, scale int) int {
	usable := params.F(85) - 2*params.I(3) - 2*params.I(2)
	fits := func(n int) bool {
		set, err := txqr.EncodeSet(make([]byte, n), txqr.MaxSymbols, ecc)
		if err != nil {
			return false
		}
		for _, c := range set {
			if c.Size*params.StrokeWidth*scale > usable {
				return false
			}
		}
		return true
	}
	// The search starts at MaxSymbols, not at 1, and that is not an
	// optimisation: EncodeSet REFUSES a payload it cannot split into k
	// non-empty parts, so `fits` is false at the bottom for a reason that has
	// nothing to do with the plate. Doubling up from 1 therefore never leaves
	// the ground and returns 0 -- measured, and it made the refusal state a
	// ceiling of zero bytes.
	lo := txqr.MaxSymbols
	if !fits(lo) {
		return 0
	}
	hi := lo * 2
	for hi < 1<<20 && fits(hi) {
		lo, hi = hi, hi*2
	}
	for lo+1 < hi {
		mid := (lo + hi) / 2
		if fits(mid) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}

// buildQRPlates attempts one configuration; ok=false means it does not fit.
//
// A cheap geometry gate runs before any spline is planned: a symbol whose
// module grid plus quiet border cannot fit the usable width at this scale can
// never pass toPlate, and toPlate plans a full engraving to find that out.
func buildQRPlates(params engrave.Params, c txCandidate, symbols int, legendAlone bool, ecc qr.Level, scale int) ([]Plate, []string, bool) {
	tx := c.tx
	set, err := txqr.EncodeSet(tx.Raw, symbols, ecc)
	if err != nil {
		return nil, nil, false
	}
	usable := params.F(85) - 2*params.I(3) - 2*params.I(2) // plate - margins - qr border
	for _, c := range set {
		if c.Size*params.StrokeWidth*scale > usable {
			return nil, nil, false
		}
	}
	plateCount := symbols
	if legendAlone {
		plateCount++
	}
	var plates []Plate
	var titles []string
	build := func(txt backup.Text, title string) bool {
		txt.Font = sh.Font
		txt.FontSize = transactionFontMM
		txt.Title = title
		plan, err := backup.EngraveText(params, txt)
		if err != nil {
			return false
		}
		p, err := toPlate(plan, params)
		if err != nil {
			return false
		}
		plates = append(plates, p)
		titles = append(titles, title)
		return true
	}
	plateNo := 1
	if legendAlone {
		if !build(backup.Text{Paragraphs: []backup.Paragraph{
			{Text: transactionLegend(c, symbols, ecc, false)},
		}}, transactionPlateTitle(tx, plateNo, plateCount)) {
			return nil, nil, false
		}
		plateNo++
	}
	for i, sym := range set {
		paras := []backup.Paragraph{}
		if i == 0 && !legendAlone {
			paras = append(paras, backup.Paragraph{
				Text: transactionLegend(c, symbols, ecc, true), QR: sym, QRScale: scale,
			})
		} else {
			paras = append(paras, backup.Paragraph{QR: sym, QRScale: scale})
		}
		if !build(backup.Text{Paragraphs: paras},
			transactionPlateTitle(tx, plateNo, plateCount)) {
			return nil, nil, false
		}
		plateNo++
	}
	return plates, titles, true
}
