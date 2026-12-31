// Package mt decodes mt1 (signed-transaction) constellation strings: the
// 11-symbol chunk header, chunk-set reassembly, and the structural
// transaction parse + txid binding that CONFIRMS a set.
//
// PORT, NOT PRIMARY. The wire format is mnemonic-transaction/crates/mt-codec
// (spec: mnemonic-engrave/design/SPEC_mt_v0_1.md); the confirmation semantics
// converge on mnemonic-engrave/crates/me-cli/src/sysw/mt.rs and tx.rs, which
// may never be led by this port. Provenance pin: mt-codec 0.1.0 /
// me-cli sysw::mt as of the exp/tx-brief-driven branch. Checked 2026-11-25
// against mt-codec 0.2.0's decode changes (mnemonic-transaction 78f03c9): a
// chunk-count disagreement is refused (errCountMismatch) and a non-ASCII
// character fails the codex32 charset table, so the decode side needs no
// change; nothing else in 0.2.0 was audited (bug hunt 2026-11-25 SH#5).
//
// mt1 is PUBLIC in the sysw sense — the record exists to be engraved in
// cleartext — but the DECODED set is a BEARER instrument: anyone holding the
// complete transaction can broadcast it. This package handles no secrets and
// derives no keys.
//
// WHY CONFIRMATION NEEDS A TRANSACTION PARSER. Unlike md1/mk1, whose real
// decoders (md.Reassemble, mk.Decode) are semantic arbiters, ANY complete set
// of BCH-valid mt1 strings "reassembles" — the payload is opaque bytes. The
// semantic check mt has is the one the format builds in: the bytes must parse
// as one serialized Bitcoin transaction, and the set's 20-bit chunk_set_id
// must equal the top 20 bits of the display wtxid (SPEC_mt_v0_1 §10.13 c),
// which is taken over every byte, the signatures included.
// Without it, 32 bytes of seed entropy wrap into a "confirmed" public record
// — the §5.3.2 smuggling channel, reopened for a new HRP.
package mt

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"

	"seedhammer.com/codex32"
)

// Header field widths, in bits — mt-codec consts.rs. Every field is a whole
// number of 5-bit symbols; there is no chunked flag because mt1 is ALWAYS
// chunked (a 1-chunk set is count=1, not a different form).
const (
	mtVersion  = 1
	headerSyms = 11
	wSetID     = 20
	wCount     = 15
	wIndex     = 15
	maxChunks  = 1 << wCount
)

// Decode/reassembly error sentinels.
var (
	errEmptyInput     = errors.New("mt: empty input")
	errNotMT1         = errors.New("mt: not a BCH-valid mt1 string")
	errMixedSets      = errors.New("mt: chunk_set_id mismatch within the set")
	errCountMismatch  = errors.New("mt: chunk count disagrees between chunks")
	errAmbiguousChunk = errors.New("mt: two different payloads for one chunk index")
	errUnevenChunks   = errors.New("mt: non-final chunks differ in length")
	errWtxidBinding   = errors.New("mt: chunk_set_id does not match the transaction's wtxid")
	// ErrUnsignedInputs is EXPORTED because the caller must be able to tell
	// this failure from the others: it is the only one where the bytes are a
	// real transaction with the right wtxid, so it earns its own refusal.
	ErrUnsignedInputs  = errors.New("mt: an input is not fully signed")
	errNotATransaction = errors.New("mt: reassembled bytes are not one serialized transaction")
)

// VersionError refuses an mt1 string of a version this release does not read.
type VersionError struct{ Got int }

func (e *VersionError) Error() string {
	return fmt.Sprintf("mt1 version %d is not one this release reads (it reads 1)", e.Got)
}

// checkVersion reads the version symbol, the first after "mt1".
func checkVersion(syms []byte) error {
	if len(syms) > 0 {
		if v := int(syms[0] & 0x1f); v != mtVersion {
			return &VersionError{Got: v}
		}
	}
	return nil
}

// Header is the parsed 11-symbol header of one mt1 string.
type Header struct {
	Version     int
	ChunkSetID  uint32 // top 20 bits of the display wtxid
	TotalChunks int    // stored on the wire as count-1
	ChunkIndex  int    // 0-based
}

// ParseHeader extracts the header from one BCH-valid mt1 string.
func ParseHeader(s string) (Header, error) {
	syms, err := codex32.MTDataSymbols(s)
	if err != nil {
		return Header{}, errNotMT1
	}
	return parseHeaderSyms(syms)
}

func parseHeaderSyms(syms []byte) (Header, error) {
	if err := checkVersion(syms); err != nil {
		return Header{}, err
	}
	if len(syms) < headerSyms {
		return Header{}, errNotMT1 // version 1, but no whole header
	}
	var bits uint64
	for _, s := range syms[:headerSyms] {
		bits = bits<<5 | uint64(s&0x1f)
	}
	h := Header{
		Version:     int(bits >> (wSetID + wCount + wIndex)),
		ChunkSetID:  uint32(bits >> (wCount + wIndex) & (1<<wSetID - 1)),
		TotalChunks: int(bits>>wIndex&(1<<wCount-1)) + 1, // count-1 on the wire
		ChunkIndex:  int(bits & (1<<wIndex - 1)),
	}
	if h.ChunkIndex >= h.TotalChunks || h.TotalChunks > maxChunks {
		return Header{}, fmt.Errorf("mt: header index %d out of range for count %d",
			h.ChunkIndex, h.TotalChunks)
	}
	return h, nil
}

// payloadBytes repacks the post-header symbols into bytes, TRUNCATING to
// floor(5n/8) — deliberately NOT mk's strict-padding fiveBitToBytes, because
// the primary (mt-codec pipeline.rs decode_chunk, plan=None) truncates rather
// than rejecting non-zero padding, and this port is bound to the primary's
// answers. The encoder always pads with zeros; the difference is only
// reachable by a forged string, whose set then still has to pass the wtxid
// binding.
func payloadBytes(syms []byte) []byte {
	var acc uint32
	var nbits uint
	out := make([]byte, 0, len(syms)*5/8)
	for _, v := range syms {
		acc = acc<<5 | uint32(v&0x1f)
		nbits += 5
		if nbits >= 8 {
			nbits -= 8
			out = append(out, byte(acc>>nbits))
		}
	}
	return out
}

// Tx is a structurally parsed transaction: what the review screen shows and
// what the QR path engraves.
type Tx struct {
	Raw         []byte
	TxidDisplay string // byte-reversed lowercase hex, the form a user reads
	// WtxidDisplay is the hash of every byte, the signatures included (BIP-141),
	// in the same form. It is the txid when no input has a witness. Its first
	// eight digits are the SIGNED COPY number that mt prints.
	WtxidDisplay string
	Inputs       int
	Outputs      int
	SegWit       bool
	// EveryInputSigned: every input carries a signature, that is an item of its
	// witness or scriptSig has the shape of one and stands where one can stand
	// (stackItems.holdsWitnessSignature, readScriptSig), and the script it spends,
	// where the input holds it, has all the signatures it asks for (scriptHolds).
	// False means the transaction cannot be broadcast, or that an input needs no
	// signature and anyone can take its coin. True is not a proof that it can: no
	// signature is verified, and see SignatureCountUnknown.
	//
	// (G-P3.2) This is the ONLY thing separating a signature-stripped
	// transaction from the honest one it came from: stripping the witness is
	// exactly the operation the txid is defined to ignore, so both have the
	// same txid. A set made from the stripped bytes carries their own
	// ChunkSetID and passes every other check here. The
	// parser previously called skipBytes for the scriptSig and DISCARDED the
	// length, so the device had no signal at all.
	//
	// Rust is primary: crates/me-cli/src/sysw/tx.rs's `every_input_signed`.
	EveryInputSigned bool
	// UnsignedInputs are the INDICES of the inputs that are not fully signed.
	// Empty exactly when EveryInputSigned is true.
	//
	// Carried rather than recomputed by the caller because the review screen
	// has to say WHICH input: "an input is unsigned" tells an operator holding
	// a 3-input transaction nothing they can act on.
	//
	// CONVERGENCE PORT, not a Go-led change: `unsigned_inputs` landed in
	// crates/me-cli/src/sysw/tx.rs first, with its vectors (G-P3.3).
	UnsignedInputs []int
	// SignatureCountUnknown are the inputs that hold signatures and do not say
	// how many are needed: a bare multisig's scriptSig is an empty item and the
	// signatures, and the script is in the coin. `0 <signature>` is a finished
	// 1-of-2 and a half-signed 2-of-2. None of them is in UnsignedInputs. Mirrors
	// sysw::tx's `signature_count_unknown`.
	SignatureCountUnknown []SignaturesHeld
	// SighashNotAll are the hash types other than SIGHASH_ALL that stand on a
	// signature, in rising order. Taproot's default (64 bytes) is ALL. Such a
	// signature does not fix the whole payment. Mirrors sysw::tx's
	// `sighash_not_all`.
	SighashNotAll []HashTypeInputs
	// EmptyInputs are the inputs with nothing in them, and the coin that each names.
	// All are in UnsignedInputs until Parents.settle proves the coin an anchor.
	EmptyInputs []EmptyInput
	// AnchorOutputs are the outputs with the script payToAnchor.
	AnchorOutputs []uint32
}

// EmptyInput is an input without scriptSig and witness, and the coin that it names.
type EmptyInput struct {
	Input       int
	TxidDisplay string
	Vout        uint32
}

// payToAnchor is the script of a pay-to-anchor output, OP_1 <4e73>, whose spend is
// empty (Bitcoin Core CScript::IsPayToAnchor).
var payToAnchor = []byte{0x51, 0x02, 0x4e, 0x73}

// Parents are transactions that made a coin which another one spends, by txid.
//
// The txid is the hash of a transaction without its witnesses, so these bytes prove
// the script of the coin that an input names. That is the only way to tell the empty
// spend of a pay-to-anchor output from an input that nobody signed. Mirrors
// sysw::tx's `Parents`.
type Parents map[string]Tx

// Add reads the body of a `parent:` record. Whether it is signed is not asked. One
// with witnesses is refused: the record goes without them, and its bytes are the same
// for every signing.
func (p Parents) Add(raw []byte) error {
	tx, err := ParseTx(raw)
	if err != nil || tx.SegWit {
		return errNotATransaction
	}
	p[tx.TxidDisplay] = tx
	return nil
}

// Settle takes the inputs that spend a proven anchor out of the unsigned ones. Of two
// inputs that name one output only the first is: no node takes such a transaction.
func (p Parents) Settle(tx *Tx) {
	for n, in := range tx.EmptyInputs {
		again := slices.ContainsFunc(tx.EmptyInputs[:n], func(e EmptyInput) bool {
			return e.TxidDisplay == in.TxidDisplay && e.Vout == in.Vout
		})
		if again || !slices.Contains(p[in.TxidDisplay].AnchorOutputs, in.Vout) {
			continue
		}
		tx.UnsignedInputs = slices.DeleteFunc(tx.UnsignedInputs, func(i int) bool { return i == in.Input })
	}
	tx.EveryInputSigned = len(tx.UnsignedInputs) == 0
}

// SignaturesHeld is an input and the number of signatures it holds.
type SignaturesHeld struct {
	Input, Held int
}

// HashTypeInputs is a hash type and the inputs with a signature of that type.
type HashTypeInputs struct {
	HashType byte
	Inputs   []int
}

// ChunkSetID returns the top 20 bits of the display wtxid — the value every
// chunk of this transaction's mt1 set must carry.
func (t Tx) ChunkSetID() uint32 {
	// The first five hex characters, as mt-codec's
	// content_id_from_wtxid_display reads them.
	var v uint32
	for i := 0; i < 5; i++ {
		c := t.WtxidDisplay[i]
		var d uint32
		switch {
		case c >= '0' && c <= '9':
			d = uint32(c - '0')
		default:
			d = uint32(c-'a') + 10
		}
		v = v<<4 | d
	}
	return v
}

// Decode reassembles a COMPLETE set of BCH-valid mt1 strings (any order,
// byte-identical duplicates tolerated) and confirms it: the bytes must parse
// as one serialized Bitcoin transaction whose display wtxid's top 20 bits
// equal the set's chunk_set_id. Anything less is an error — this is the
// decode-confirmation `[mt-decode]` names, and the engrave path refuses an
// unconfirmed set.
//
// STRICTER THAN THE PRIMARY IN TWO NAMED PLACES, both reachable only by
// forged strings and both failing toward "unconfirmed": non-final chunks must
// share one length (the primary trims order-dependently), and every chunk
// must declare the same TotalChunks (the primary reads count from the first
// readable chunk only).
func Decode(in []string) (Tx, error) { return DecodeWith(in, nil) }

// DecodeWith is Decode, where parents prove the pay-to-anchor coins that the empty
// inputs name.
func DecodeWith(in []string, parents Parents) (Tx, error) {
	if len(in) == 0 {
		return Tx{}, errEmptyInput
	}
	type chunk struct {
		h       Header
		payload []byte
	}
	var first *Header
	slots := make(map[int][]byte)
	// Every checksum, then every string's version, before any header field.
	all := make([][]byte, 0, len(in))
	for _, s := range in {
		syms, err := codex32.MTDataSymbols(s)
		if err != nil {
			return Tx{}, errNotMT1
		}
		all = append(all, syms)
	}
	for _, syms := range all {
		if err := checkVersion(syms); err != nil {
			return Tx{}, err
		}
	}
	for _, syms := range all {
		h, err := parseHeaderSyms(syms)
		if err != nil {
			return Tx{}, err
		}
		if first == nil {
			hh := h
			first = &hh
		} else {
			if h.ChunkSetID != first.ChunkSetID {
				return Tx{}, errMixedSets
			}
			if h.TotalChunks != first.TotalChunks {
				return Tx{}, errCountMismatch
			}
		}
		p := payloadBytes(syms[headerSyms:])
		if prev, ok := slots[h.ChunkIndex]; ok {
			if !bytes.Equal(prev, p) {
				return Tx{}, errAmbiguousChunk
			}
			continue // an identical duplicate is a well-kept drawer, not an error
		}
		slots[h.ChunkIndex] = p
	}
	count := first.TotalChunks
	var raw []byte
	for i := 0; i < count; i++ {
		p, ok := slots[i]
		if !ok {
			return Tx{}, fmt.Errorf("mt: missing chunk %d of %d", i+1, count)
		}
		if i < count-1 {
			if l, ok := slots[0]; ok && len(p) != len(l) {
				return Tx{}, errUnevenChunks
			}
		}
		raw = append(raw, p...)
	}
	tx, err := ParseTx(raw)
	if err != nil {
		return Tx{}, err
	}
	if tx.ChunkSetID() != first.ChunkSetID {
		return Tx{}, errWtxidBinding
	}
	// (G-P3.2) A set carrying an UNSIGNED transaction does not confirm. The
	// binding above cannot see it: a set made from the stripped bytes carries
	// the number of those bytes. The caller engraves nothing (ruling
	// 2026-12-27), as with any other set that fails to confirm.
	parents.Settle(&tx)
	if !tx.EveryInputSigned {
		return Tx{}, ErrUnsignedInputs
	}
	return tx, nil
}

// isNestedSegwitPush reports the scriptSig of a nested segwit input: one push of
// a version 0 witness program (BIP-141, "P2SH witness program"). It names the
// script and signs nothing; the signature is in the witness. Rust is primary:
// crates/me-cli/src/sysw/tx.rs's `is_nested_segwit_push`.
func isNestedSegwitPush(scriptSig []byte) bool {
	switch len(scriptSig) {
	case 23:
		return scriptSig[0] == 0x16 && scriptSig[1] == 0x00 && scriptSig[2] == 0x14
	case 35:
		return scriptSig[0] == 0x22 && scriptSig[1] == 0x00 && scriptSig[2] == 0x20
	}
	return false
}

// isSignature reports the shape of a DER signature and its hash type byte: 9 to
// 73 bytes, 0x30, then the length of what follows, less the hash type byte.
// Mirrors sysw::tx's `is_signature`.
func isSignature(item []byte) bool {
	return 9 <= len(item) && len(item) <= 73 && item[0] == 0x30 && int(item[1]) == len(item)-3
}

// derHashType is the hash type of a DER signature. It asks for the two numbers of
// the signature as well (BIP-66): a preimage of 32 bytes may begin like a
// signature, and a warning about it would be false. Mirrors sysw::tx's
// `der_not_all`.
func derHashType(item []byte) (byte, bool) {
	if !isSignature(item) {
		return 0, false
	}
	r := int(item[3])
	if len(item) < r+7 {
		return 0, false
	}
	s := int(item[5+r])
	return item[len(item)-1], item[2] == 2 && item[4+r] == 2 && len(item) == r+s+7
}

// taprootHashType is the hash type of a taproot signature; 64 bytes are ALL.
func taprootHashType(item []byte) (byte, bool) {
	if len(item) == 65 {
		return item[64], isTaprootSignature(item)
	}
	return 1, len(item) == 64
}

// isPublicKey reports the shape of a public key: 33 bytes from 02 or 03, or 65
// bytes from 04. Mirrors sysw::tx's `is_public_key`.
func isPublicKey(item []byte) bool {
	switch len(item) {
	case 33:
		return item[0] == 2 || item[0] == 3
	case 65:
		return item[0] == 4
	}
	return false
}

// isTaprootSignature reports the shape of a taproot signature: 64 bytes, or 65
// with one of BIP-341's hash types at the end. Mirrors sysw::tx's
// `is_taproot_signature`.
func isTaprootSignature(item []byte) bool {
	switch len(item) {
	case 64:
		return true
	case 65:
		t := item[64]
		return 1 <= t && t <= 3 || 0x81 <= t && t <= 0x83
	}
	return false
}

// readsAsKeyScript reports whether an item reads from its first byte to its last
// as a script that checks a signature: a public key (21 02 or 21 03) or the hash
// of one (a9 14, 20 bytes, 88), and after it OP_CHECKSIG, OP_CHECKMULTISIG or
// their VERIFY forms. It pushes only what the scripts of wallets push: numbers of
// up to 5 bytes, keys, and digests of 20 or 32 bytes between a hash opcode and
// OP_EQUAL(VERIFY). One random taproot signature in about 380 billion reads so.
// Mirrors sysw::tx's `reads_as_key_script`.
func readsAsKeyScript(item []byte) bool {
	key, checked, hashOp := false, false, byte(0)
	for rest := item; len(rest) > 0; {
		op := rest[0]
		rest = rest[1:]
		push := 0
		switch {
		case 1 <= op && op <= 5:
			push = int(op)
		case (op == 20 || op == 32) && hashOp != 0 && len(rest) > int(op) && (rest[op] == 0x87 || rest[op] == 0x88):
			push = int(op)
			if hashOp == 0xa9 && op == 20 && rest[op] == 0x88 {
				key = true
			}
		case op == 33 && len(rest) > 0 && (rest[0] == 2 || rest[0] == 3):
			push = 33
			key = true
		case 1 <= op && op <= 0x4e || op >= 0xba:
			return false
		}
		if push > len(rest) {
			return false
		}
		if key && 0xac <= op && op <= 0xaf {
			checked = true
		}
		hashOp = 0
		if 0xa6 <= op && op <= 0xaa {
			hashOp = op
		}
		rest = rest[push:]
	}
	return checked
}

// isControlBlock reports whether the last of count witness items is the control
// block of a taproot script path (BIP-341): 33 bytes and 32 for each step. A leaf
// version other than c0 is read only where the item cannot be a public key or a
// version 0 script, as mt reads it. Mirrors sysw::tx's `is_control_block`.
func isControlBlock(item []byte, count int) bool {
	if count < 2 || len(item) == 0 || (len(item)-1)%32 != 0 {
		return false
	}
	leaf, hashes := item[0]&0xfe, (len(item)-1)/32
	switch {
	case hashes > 129:
		return false
	case leaf == 0xc0 && hashes > 0:
		return true
	case leaf >= 0xba:
	case leaf == 0x66, leaf == 0x7e, leaf == 0x80, leaf == 0x84, leaf == 0x96, leaf == 0x98:
	default:
		return false
	}
	return count > 2 && (hashes > 0 || item[0] == 0xc1)
}

// stackItems is what an input puts on the stack, read item by item.
type stackItems struct {
	// items are all of them, up to maxItems: an input with more is never finished.
	items [][]byte
	last  []byte
	// before is the two items before the last one.
	before [2][]byte
	count  int
	// filled is the number of items with a byte in them.
	filled int
	// signatures is the number of items with the shape of a signature.
	signatures int
	// taprootSignatures is the number of items with the shape of a taproot one.
	taprootSignatures int
	firstEmpty        bool
	// derNotAll and taprootNotAll are the places and the hash types of the
	// signatures of either shape whose hash type is not ALL.
	derNotAll, taprootNotAll []placedHashType
}

type placedHashType struct {
	place    int
	hashType byte
}

// maxItems is a full stack, a script, a control block and an annex.
const maxItems = maxStack + 3

func (s *stackItems) push(item []byte) {
	if s.count == 0 {
		s.firstEmpty = len(item) == 0
	}
	if s.count < maxItems {
		s.items = append(s.items, item)
	}
	if h, ok := derHashType(item); ok && h != 1 {
		s.derNotAll = append(s.derNotAll, placedHashType{s.count, h})
	}
	if h, ok := taprootHashType(item); ok && h != 1 {
		s.taprootNotAll = append(s.taprootNotAll, placedHashType{s.count, h})
	}
	s.count++
	if len(item) > 0 {
		s.filled++
	}
	if isSignature(item) {
		s.signatures++
	}
	if isTaprootSignature(item) {
		s.taprootSignatures++
	}
	s.before = [2][]byte{s.last, s.before[0]}
	s.last = item
}

// holdsWitnessSignature reports whether the witness of an input holds a signature
// where one can stand: the rule of `mt encode`. An annex (BIP-341) is passed over.
// Without a scriptSig a witness can be taproot's, and then one item is the
// signature, or the last two are the leaf script and the control block and a
// signature is before them. In a version 0 witness the last item is the script or
// the public key, and a signature is before it; that item alone is what Bitcoin
// Core writes for an input it cannot sign ("complete": false). Mirrors sysw::tx's
// `Items::holds_witness_signature`.
func (s *stackItems) holdsWitnessSignature(noScriptSig bool) bool {
	count, last, prev := s.count, s.last, s.before[0]
	var annex []byte
	if s.count > 1 && len(s.last) > 0 && s.last[0] == 0x50 {
		count, last, prev, annex = s.count-1, s.before[0], s.before[1], s.last
	}
	if noScriptSig && count == 1 {
		return isTaprootSignature(last) && !readsAsKeyScript(last)
	}
	// The items at the end are no signature, whatever they look like.
	if noScriptSig && isControlBlock(last, count) {
		n := s.taprootSignatures
		for _, item := range [...][]byte{last, prev, annex} {
			if isTaprootSignature(item) {
				n--
			}
		}
		return n > 0
	}
	n := s.signatures
	for _, item := range [...][]byte{last, annex} {
		if isSignature(item) {
			n--
		}
	}
	return n > 0
}

// witnessNotAll are the hash types other than ALL in a witness, on the items where
// holdsWitnessSignature looks for a signature. Mirrors sysw::tx's
// `Items::witness_not_all`.
func (s *stackItems) witnessNotAll(noScriptSig bool) []placedHashType {
	count, last := s.count, s.last
	if s.count > 1 && len(s.last) > 0 && s.last[0] == 0x50 {
		count, last = s.count-1, s.before[0]
	}
	found, end := s.derNotAll, count-1
	switch {
	case noScriptSig && count == 1:
		found, end = s.taprootNotAll, 1
		if readsAsKeyScript(last) {
			end = 0
		}
	case noScriptSig && isControlBlock(last, count):
		found, end = s.taprootNotAll, count-2
	}
	return slices.DeleteFunc(found, func(h placedHashType) bool { return h.place >= end })
}

// witnessHolds reports whether the script a witness spends has every signature it
// asks for, wherever holdsWitnessSignature finds one. A public key alone is
// P2WPKH's. A leaf of another version than c0 has rules this device does not know,
// so it is not called finished.
func (s *stackItems) witnessHolds(noScriptSig bool) bool {
	if s.count > maxItems {
		return false
	}
	items := s.items
	if n := len(items); n > 1 && len(items[n-1]) > 0 && items[n-1][0] == 0x50 {
		items = items[:n-1]
	}
	n := len(items)
	switch {
	case n == 0:
		return false
	case noScriptSig && n == 1: // taproot's key path
		return true
	case noScriptSig && isControlBlock(items[n-1], n):
		return items[n-1][0]&0xfe == 0xc0 && len(items[n-1]) >= 33 && scriptHolds(items[n-2], items[:n-2], tapscript)
	case n == 2 && isPublicKey(items[1]):
		return true
	}
	return scriptHolds(items[n-1], items[:n-1], witnessV0)
}

// bareMultisig reports a scriptSig of an empty item, then signatures and perhaps
// more empty items, and nothing else: a bare multisig's. Its script is in the
// coin. Mirrors sysw::tx's `Items::is_bare_multisig`.
func (s *stackItems) bareMultisig() bool {
	return s.firstEmpty && s.signatures > 0 && s.signatures == s.filled
}

// pushedNumbers is what OP_1 to OP_16 push, and at the end OP_1NEGATE.
var pushedNumbers = [...]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 0x81}

// scriptSigItems reads the items of a scriptSig, up to the first opcode that is no
// push, and whether that is all of it.
func scriptSigItems(scriptSig []byte) (stackItems, bool) {
	var items stackItems
	for rest := scriptSig; len(rest) > 0; {
		op := rest[0]
		rest = rest[1:]
		n := uint64(op)
		switch {
		case op <= 0x4b:
		case op == 0x4c && len(rest) >= 1:
			n, rest = uint64(rest[0]), rest[1:]
		case op == 0x4d && len(rest) >= 2:
			n, rest = uint64(binary.LittleEndian.Uint16(rest)), rest[2:]
		case op == 0x4e && len(rest) >= 4:
			n, rest = uint64(binary.LittleEndian.Uint32(rest)), rest[4:]
		case op == 0x4f:
			items.push(pushedNumbers[16:])
			continue
		case 0x51 <= op && op <= 0x60:
			items.push(pushedNumbers[op-0x51 : op-0x50])
			continue
		default:
			return items, false
		}
		if n > uint64(len(rest)) {
			return items, false
		}
		items.push(rest[:n])
		rest = rest[n:]
	}
	return items, true
}

// readScriptSig is what a scriptSig says of its input: whether it is signed, and
// for a bare multisig the signatures it holds, where nothing says how many are
// needed. A second empty item is the place of a signature that is not there. (A
// bare script of another kind, which no wallet makes, may read that item as a
// branch; only the coin could tell.) A last item that is a script which checks a
// signature is P2SH's, and is run. Every other scriptSig is signed when it holds a
// signature: its script is in the coin.
func readScriptSig(items stackItems, onlyPushes bool) (signed bool, countUnknown int) {
	switch {
	case items.signatures == 0:
		return false, 0
	case !onlyPushes:
		return true, 0
	case items.bareMultisig():
		if items.count-items.filled > 1 {
			return false, 0
		}
		return true, items.signatures
	case isSignature(items.last), isPublicKey(items.last), !checksSignature(items.last):
		return true, 0
	}
	return items.count <= maxItems && scriptHolds(items.last, items.items[:items.count-1], legacy), 0
}

// ParseTx structurally parses one serialized Bitcoin transaction and computes
// its txid over the witness-stripped form and its wtxid over every byte
// (BIP-141). Structural ONLY: no
// script validation and no signature VALIDITY check -- that needs prevout
// scripts and amounts an offline device cannot have. It does report whether
// every input carries a signature at all (EveryInputSigned), which is
// structural and is the only signal separating a stripped transaction from the
// honest one it came from. The whole buffer must be
// consumed. Mirrors me-cli's sysw::tx::parse.
func ParseTx(raw []byte) (Tx, error) {
	p := &parser{buf: raw}
	version, err := p.take(4)
	if err != nil {
		return Tx{}, errNotATransaction
	}
	segwit := false
	mark := p.pos
	b, err := p.u8()
	if err != nil {
		return Tx{}, errNotATransaction
	}
	if b == 0x00 {
		flag, err := p.u8()
		if err != nil || flag != 0x01 {
			return Tx{}, errNotATransaction
		}
		segwit = true
	} else {
		p.pos = mark
	}
	anyWitness := false
	coreStart := p.pos
	nIn, err := p.count()
	// An input has 41 bytes or more: without this bound a false count of 16,000 takes
	// 350 kB for the tables below.
	if err != nil || nIn == 0 || nIn > (len(raw)-p.pos)/41 {
		return Tx{}, errNotATransaction
	}
	// Per input, not per transaction: a mixed transaction keeps its legacy
	// scriptSigs when the witnesses are stripped, so a whole-transaction test
	// would pass while the segwit inputs were left unsigned.
	signed := make([]bool, nIn)
	countUnknown := make([]int, nIn)
	noScriptSig := make([]bool, nIn)
	outpoints := make([][]byte, nIn)
	witnessItems := make([]int, nIn)
	var anchors []uint32
	var notAll []HashTypeInputs
	note := func(input int, found []placedHashType) {
		for _, h := range found {
			at, ok := slices.BinarySearchFunc(notAll, h.hashType, func(e HashTypeInputs, t byte) int { return int(e.HashType) - int(t) })
			if !ok {
				notAll = slices.Insert(notAll, at, HashTypeInputs{HashType: h.hashType})
			}
			if in := notAll[at].Inputs; len(in) == 0 || in[len(in)-1] != input {
				notAll[at].Inputs = append(in, input)
			}
		}
	}
	for i := 0; i < nIn; i++ {
		if outpoints[i], err = p.take(36); err != nil {
			return Tx{}, errNotATransaction
		}
		n, err := p.bytesLen() // scriptSig
		if err != nil {
			return Tx{}, errNotATransaction
		}
		scriptSig := p.buf[p.pos-n : p.pos]
		// The scriptSig of a nested segwit input names a script and signs nothing.
		if !isNestedSegwitPush(scriptSig) {
			held, onlyPushes := scriptSigItems(scriptSig)
			signed[i], countUnknown[i] = readScriptSig(held, onlyPushes)
			note(i, held.derNotAll)
		}
		noScriptSig[i] = n == 0
		if _, err := p.take(4); err != nil { // sequence
			return Tx{}, errNotATransaction
		}
	}
	nOut, err := p.count()
	if err != nil || nOut == 0 {
		return Tx{}, errNotATransaction
	}
	for i := 0; i < nOut; i++ {
		if _, err := p.take(8); err != nil { // value
			return Tx{}, errNotATransaction
		}
		n, err := p.bytesLen() // scriptPubKey
		if err != nil {
			return Tx{}, errNotATransaction
		}
		if bytes.Equal(p.buf[p.pos-n:p.pos], payToAnchor) {
			anchors = append(anchors, uint32(i))
		}
	}
	coreEnd := p.pos
	if segwit {
		for i := 0; i < nIn; i++ {
			items, err := p.count()
			if err != nil {
				return Tx{}, errNotATransaction
			}
			var stack stackItems
			for j := 0; j < items; j++ {
				n, err := p.bytesLen()
				if err != nil {
					return Tx{}, errNotATransaction
				}
				stack.push(p.buf[p.pos-n : p.pos])
			}
			note(i, stack.witnessNotAll(noScriptSig[i]))
			witnessItems[i] = items
			if items > 0 {
				anyWitness = true
				countUnknown[i] = 0
				if stack.holdsWitnessSignature(noScriptSig[i]) && stack.witnessHolds(noScriptSig[i]) {
					signed[i] = true
				}
			}
		}
		// P5 M-6, ported from the primary (me-cli sysw/tx.rs
		// TxError::EmptyWitnessOnSegwitMarker). The marker CLAIMS witness data.
		// With every stack empty the bytes are neither a valid segwit
		// transaction -- Bitcoin Core: "Superfluous witness record" -- nor a
		// legacy one, since its re-parse hits the 0x00 input count. Accepting
		// them let a QR plate be cut, under a legend reading "raw signed
		// bitcoin tx ... then broadcast", for bytes no node will accept.
		if !anyWitness {
			return Tx{}, errNotATransaction
		}
	}
	locktime, err := p.take(4)
	if err != nil {
		return Tx{}, errNotATransaction
	}
	if p.pos != len(raw) {
		return Tx{}, errNotATransaction
	}

	// PER INPUT, and the list is the answer: EveryInputSigned is defined from
	// it below, so the verdict and the indices the screens print cannot drift.
	// Mirrors sysw::tx::parse's `unsigned`.
	var unsigned []int
	var unknown []SignaturesHeld
	var empty []EmptyInput
	for i, ok := range signed {
		if noScriptSig[i] && witnessItems[i] == 0 {
			txid, vout := outpoints[i][:32], outpoints[i][32:]
			empty = append(empty, EmptyInput{
				Input: i, TxidDisplay: displayOrder(txid), Vout: binary.LittleEndian.Uint32(vout),
			})
		}
		if !ok {
			unsigned = append(unsigned, i)
		}
		if held := countUnknown[i]; held > 0 {
			unknown = append(unknown, SignaturesHeld{Input: i, Held: held})
		}
	}

	h := sha256.New()
	h.Write(version)
	h.Write(raw[coreStart:coreEnd])
	h.Write(locktime)
	all := sha256.Sum256(raw)
	return Tx{
		Raw:              raw,
		TxidDisplay:      displayHash(h.Sum(nil)),
		WtxidDisplay:     displayHash(all[:]),
		Inputs:           nIn,
		Outputs:          nOut,
		SegWit:           segwit,
		EveryInputSigned: len(unsigned) == 0,
		UnsignedInputs:   unsigned,

		SignatureCountUnknown: unknown,
		SighashNotAll:         notAll,
		EmptyInputs:           empty,
		AnchorOutputs:         anchors,
	}, nil
}

// displayHash hashes a SHA-256 digest once more and writes the result as a user
// reads a transaction id: byte-reversed lowercase hex.
func displayHash(digest []byte) string {
	d := sha256.Sum256(digest)
	return displayOrder(d[:])
}

// displayOrder writes a hash as a user reads it: byte-reversed lowercase hex.
func displayOrder(hash []byte) string {
	d := slices.Clone(hash)
	slices.Reverse(d)
	return hex.EncodeToString(d)
}

type parser struct {
	buf []byte
	pos int
}

func (p *parser) take(n int) ([]byte, error) {
	if n > len(p.buf)-p.pos {
		return nil, errNotATransaction
	}
	s := p.buf[p.pos : p.pos+n]
	p.pos += n
	return s, nil
}

func (p *parser) u8() (byte, error) {
	b, err := p.take(1)
	if err != nil {
		return 0, err
	}
	return b[0], nil
}

// varint reads a Bitcoin compactSize, CANONICAL form required — Bitcoin
// Core's ReadCompactSize rejects non-canonical encodings, so accepting one
// here would admit bytes no node would.
func (p *parser) varint() (uint64, error) {
	first, err := p.u8()
	if err != nil {
		return 0, err
	}
	switch first {
	case 0xFD:
		b, err := p.take(2)
		if err != nil {
			return 0, err
		}
		v := uint64(b[0]) | uint64(b[1])<<8
		if v < 0xFD {
			return 0, errNotATransaction
		}
		return v, nil
	case 0xFE:
		b, err := p.take(4)
		if err != nil {
			return 0, err
		}
		v := uint64(b[0]) | uint64(b[1])<<8 | uint64(b[2])<<16 | uint64(b[3])<<24
		if v <= 0xFFFF {
			return 0, errNotATransaction
		}
		return v, nil
	case 0xFF:
		b, err := p.take(8)
		if err != nil {
			return 0, err
		}
		var v uint64
		for i := 7; i >= 0; i-- {
			v = v<<8 | uint64(b[i])
		}
		if v <= 0xFFFFFFFF {
			return 0, errNotATransaction
		}
		return v, nil
	default:
		return uint64(first), nil
	}
}

// count is a loop-driving varint, bounded by what the buffer could hold at
// >= 1 byte per element so a hostile count cannot spin the parser.
func (p *parser) count() (int, error) {
	v, err := p.varint()
	if err != nil {
		return 0, err
	}
	if v > uint64(len(p.buf)-p.pos) {
		return 0, errNotATransaction
	}
	return int(v), nil
}

// bytesLen skips a length-prefixed byte string and returns its length.
func (p *parser) bytesLen() (int, error) {
	n, err := p.varint()
	if err != nil {
		return 0, err
	}
	if n > uint64(len(p.buf)-p.pos) {
		return 0, errNotATransaction
	}
	p.pos += int(n)
	return int(n), nil
}
