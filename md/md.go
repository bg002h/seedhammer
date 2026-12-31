package md

import (
	"errors"
	"fmt"
	"math/bits"

	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	"seedhammer.com/codex32"
)

// ─── Error sentinels (port of md-codec error.rs variants used by the
// single-string decode path). Only ErrChunkedUnsupported is exported (the GUI
// matches it); all others are internal and surfaced to the GUI as a generic
// "can't decode" outcome. ───────────────────────────────────────────────────

// ErrChunkedUnsupported is returned by Decode when the string carries the
// chunk flag (bit 4 of the second 5-bit data symbol set). Reassembly
// of multi-part md1 descriptors is out of scope for T2c (ledger #10).
var ErrChunkedUnsupported = errors.New("md: chunked md1 not supported")

// ErrUnsupportedWireVersion matches (via errors.Is) every refusal of a
// well-formed md1 of a version this build does not read. The concrete error
// is a *WireVersionError naming the version, so a caller can say WHICH version
// rather than "not an md1" (SPEC §6a).
var ErrUnsupportedWireVersion = errors.New("md: unsupported wire version")

// WireVersionError is the concrete unsupported-version refusal. Got is the
// version the string DECLARES -- an observation, not a claim that the card is
// intact or that any tool ever wrote it (F-643: a BCH mis-correction beyond
// capacity can land on any header value).
type WireVersionError struct{ Got uint8 }

func (e *WireVersionError) Error() string {
	return fmt.Sprintf("md1 version %d is not one this release reads (it reads %d)",
		e.Got, mdVersion)
}

// Is makes errors.Is(err, ErrUnsupportedWireVersion) true.
func (e *WireVersionError) Is(target error) bool { return target == ErrUnsupportedWireVersion }

// VersionDisagreesError: the content joined from a chunk set says another
// version than its strings do.
type VersionDisagreesError struct{ Strings, Content uint8 }

func (e *VersionDisagreesError) Error() string {
	return fmt.Sprintf("md1: the strings say version %d and their content says version %d",
		e.Strings, e.Content)
}

// UnknownFieldError: the card carries a TLV field this build does not read.
// The device has no way to show such a card in part, so it refuses it.
type UnknownFieldError struct{ Tag uint8 }

func (e *UnknownFieldError) Error() string {
	return fmt.Sprintf("md1 field 0x%02x is not one this release reads", e.Tag)
}

var (
	errTagOutOfRange    = errors.New("md: tag out of range")
	errKGreaterThanN    = errors.New("md: threshold k greater than n")
	errDepthExceeded    = errors.New("md: decode recursion depth exceeded")
	errOperatorContext  = errors.New("md: operator context violation")
	errTLVOrdering      = errors.New("md: TLV ordering violation")
	errTLVLength        = errors.New("md: TLV length exceeds remaining")
	errEmptyTLV         = errors.New("md: empty TLV entry")
	errPlaceholderRange = errors.New("md: placeholder index out of range")
	errOverrideOrder    = errors.New("md: override order violation")
	// errMalformedPayloadPadding: a non-zero bit in the <=7-bit tail the TLV
	// loop accepts as padding (port of md-codec tlv.rs reject_non_zero_pad,
	// F-A8, md-codec 0.41.0).
	errMalformedPayloadPadding = errors.New("md: malformed payload padding (trailing pad bits not all zero)")
)

// ─── Tag (port of tag.rs). 6-bit primary codes 0x00..=0x23; 0x24..=0x3E
// reserved; 0x3F extension prefix (consumes a 4-bit subcode and rejects). ─────

type tag uint8

const (
	tagWpkh         tag = 0x00
	tagTr           tag = 0x01
	tagWsh          tag = 0x02
	tagSh           tag = 0x03
	tagPkh          tag = 0x04
	tagTapTree      tag = 0x05
	tagMulti        tag = 0x06
	tagSortedMulti  tag = 0x07
	tagMultiA       tag = 0x08
	tagSortedMultiA tag = 0x09
	tagPkK          tag = 0x0A
	tagPkH          tag = 0x0B
	tagCheck        tag = 0x0C
	tagVerify       tag = 0x0D
	tagSwap         tag = 0x0E
	tagAlt          tag = 0x0F
	tagDupIf        tag = 0x10
	tagNonZero      tag = 0x11
	tagZeroNotEqual tag = 0x12
	tagAndV         tag = 0x13
	tagAndB         tag = 0x14
	tagAndOr        tag = 0x15
	tagOrB          tag = 0x16
	tagOrC          tag = 0x17
	tagOrD          tag = 0x18
	tagOrI          tag = 0x19
	tagThresh       tag = 0x1A
	tagAfter        tag = 0x1B
	tagOlder        tag = 0x1C
	tagSha256       tag = 0x1D
	tagHash160      tag = 0x1E
	tagHash256      tag = 0x1F
	tagRipemd160    tag = 0x20
	tagRawPkH       tag = 0x21
	tagFalse        tag = 0x22
	tagTrue         tag = 0x23
)

const extensionPrefix6Bit = 0x3F

// readTag decodes a tag from r, consuming 6 bits (or 10 for the extension
// prefix). Port of tag.rs:156-202.
func readTag(r *bitReader) (tag, error) {
	primary, err := r.read(6)
	if err != nil {
		return 0, err
	}
	if primary == extensionPrefix6Bit {
		// Consume the 4-bit subcode and reject — v0.30 allocates none.
		if _, err := r.read(4); err != nil {
			return 0, err
		}
		return 0, errTagOutOfRange
	}
	if primary <= uint64(tagTrue) {
		return tag(primary), nil
	}
	return 0, errTagOutOfRange
}

// ─── Body variants (port of tree.rs:18-73). Go interface with one struct per
// Rust Body variant; node = {tag, body}. ─────────────────────────────────────

type body interface{ isBody() }

type childrenBody struct{ children []node } // Class-1 fixed-arity (Sh/Wsh/wrappers/and/or/andor/TapTree)
type variableBody struct {                  // Thresh only
	k        uint8
	children []node
}
type multiKeysBody struct { // Multi / SortedMulti / MultiA / SortedMultiA
	k       uint8
	indices []uint8
}
type trBody struct { // Tr
	// ik is the internal key's kind (port of md-codec tree.rs InternalKey).
	// keyIndex is meaningful ONLY when ik == InternalKeySlot. The zero value
	// is InternalKeySlot, which is what the pre-refactor `isNums: false`
	// zero value meant, so a literal that omits ik is unchanged in meaning.
	ik       InternalKeyKind
	keyIndex uint8
	tree     *node
}

// isNums reports the WIRE bit is_nums: true for every internal key that is
// not a placeholder slot (NUMS or Liana-unspendable). It is the bit, not the
// kind -- a caller that needs to tell the two unspendable kinds apart must
// switch on ik, never on this.
func (b trBody) isNums() bool { return b.ik != InternalKeySlot }

// InternalKeyKind is a taproot internal key's three states -- the port of
// md-codec's `tree::InternalKey` (md-codec 0.47.0, SPEC_liana_unspendable
// _internal_key §3f). Exported because EmitTapLeavesChunks and
// TapLeavesChunks return it: a two-state bool cannot say "Liana-unspendable",
// and reading kind 1 as NUMS derives a DIFFERENT WALLET's addresses (§7a).
type InternalKeyKind uint8

const (
	// InternalKeySlot -- a real, spendable key at a placeholder slot.
	InternalKeySlot InternalKeyKind = iota
	// InternalKeyNUMS -- the BIP-341 NUMS H point, raw x-only. Wire kind 0.
	InternalKeyNUMS
	// InternalKeyLianaUnspendable -- Liana's unspendable xpub, derived from the
	// tap tree's leaf keys (SPEC §2). Wire kind 1.
	InternalKeyLianaUnspendable
)

type keyArgBody struct{ index uint8 }
type hash256Body [32]byte
type hash160Body [20]byte
type timelockBody uint32
type emptyBody struct{}

func (childrenBody) isBody()  {}
func (variableBody) isBody()  {}
func (multiKeysBody) isBody() {}
func (trBody) isBody()        {}
func (keyArgBody) isBody()    {}
func (hash256Body) isBody()   {}
func (hash160Body) isBody()   {}
func (timelockBody) isBody()  {}
func (emptyBody) isBody()     {}

type node struct {
	tag  tag
	body body
}

// ─── Varint (port of varint.rs:44-56). LP4-ext. ──────────────────────────────

func readVarint(r *bitReader) (uint32, error) {
	l, err := r.read(4)
	if err != nil {
		return 0, err
	}
	if l < 15 {
		v, err := r.read(int(l))
		if err != nil {
			return 0, err
		}
		return uint32(v), nil
	}
	lHigh, err := r.read(4)
	if err != nil {
		return 0, err
	}
	payloadLow, err := r.read(14)
	if err != nil {
		return 0, err
	}
	payloadHigh, err := r.read(int(lHigh))
	if err != nil {
		return 0, err
	}
	return (uint32(payloadHigh) << 14) | uint32(payloadLow), nil
}

// ─── Origin paths (port of origin_path.rs). ──────────────────────────────────

const maxPathComponents = 15

type pathComponent struct {
	hardened bool
	value    uint32
}

func readPathComponent(r *bitReader) (pathComponent, error) {
	h, err := r.readBool()
	if err != nil {
		return pathComponent{}, err
	}
	v, err := readVarint(r)
	if err != nil {
		return pathComponent{}, err
	}
	return pathComponent{hardened: h, value: v}, nil
}

type originPath struct{ components []pathComponent }

// readOriginPath: 4-bit depth followed by that-many components.
func readOriginPath(r *bitReader) (originPath, error) {
	depth, err := r.read(4)
	if err != nil {
		return originPath{}, err
	}
	comps := make([]pathComponent, 0, depth)
	for i := uint64(0); i < depth; i++ {
		c, err := readPathComponent(r)
		if err != nil {
			return originPath{}, err
		}
		comps = append(comps, c)
	}
	return originPath{components: comps}, nil
}

type pathDecl struct {
	n         uint8
	shared    *originPath  // set iff !divergent
	divergent []originPath // set iff divergent
}

// readPathDecl: n = read(5)+1, then either one shared path or n divergent paths.
func readPathDecl(r *bitReader, divergent bool) (pathDecl, error) {
	raw, err := r.read(5)
	if err != nil {
		return pathDecl{}, err
	}
	n := uint8(raw) + 1
	if divergent {
		paths := make([]originPath, 0, n)
		for i := uint8(0); i < n; i++ {
			p, err := readOriginPath(r)
			if err != nil {
				return pathDecl{}, err
			}
			paths = append(paths, p)
		}
		return pathDecl{n: n, divergent: paths}, nil
	}
	p, err := readOriginPath(r)
	if err != nil {
		return pathDecl{}, err
	}
	return pathDecl{n: n, shared: &p}, nil
}

// ─── Use-site path (port of use_site_path.rs:98-116). ────────────────────────

const minAltCount = 2

type alternative struct {
	hardened bool
	value    uint32
}

func readAlternative(r *bitReader) (alternative, error) {
	h, err := r.readBool()
	if err != nil {
		return alternative{}, err
	}
	v, err := readVarint(r)
	if err != nil {
		return alternative{}, err
	}
	return alternative{hardened: h, value: v}, nil
}

// useSitePath models the Rust `multipath: Option<Vec<Alternative>>`: the
// hasMultipath flag distinguishes None (bare `*`) from Some([]) — a bare
// []alternative cannot. validateMultipathConsistency + useSiteString need
// the distinction (R0-M2).
type useSitePath struct {
	hasMultipath     bool
	multipath        []alternative
	wildcardHardened bool
}

// readUseSitePath: has_mp(1), [alt_count-2(3) + alts], wildcard(1).
func readUseSitePath(r *bitReader) (useSitePath, error) {
	hasMP, err := r.readBool()
	if err != nil {
		return useSitePath{}, err
	}
	var alts []alternative
	if hasMP {
		raw, err := r.read(3)
		if err != nil {
			return useSitePath{}, err
		}
		altCount := int(raw) + minAltCount
		alts = make([]alternative, 0, altCount)
		for i := 0; i < altCount; i++ {
			a, err := readAlternative(r)
			if err != nil {
				return useSitePath{}, err
			}
			alts = append(alts, a)
		}
	}
	wild, err := r.readBool()
	if err != nil {
		return useSitePath{}, err
	}
	return useSitePath{hasMultipath: hasMP, multipath: alts, wildcardHardened: wild}, nil
}

// ─── Header (port of header.rs:26-56). Version:5, chunk flag:1, divergent:1. ─

const (
	// mdVersion is header.rs Header::VERSION, the one md1 version read and
	// written. It is the first 5 bits of every md1 string.
	mdVersion = 1
)

// checkVersion refuses a version this build does not read.
func checkVersion(v uint8) error {
	if v != mdVersion {
		return &WireVersionError{Got: v}
	}
	return nil
}

type header struct {
	version        uint8
	divergentPaths bool
}

// readHeader reads version(5), chunk flag(1), divergent paths(1).
func readHeader(r *bitReader) (header, error) {
	v, err := r.read(5)
	if err != nil {
		return header{}, err
	}
	if err := checkVersion(uint8(v)); err != nil {
		return header{}, err
	}
	chunked, err := r.readBool()
	if err != nil {
		return header{}, err
	}
	if chunked {
		return header{}, ErrChunkedUnsupported
	}
	divergent, err := r.readBool()
	if err != nil {
		return header{}, err
	}
	return header{version: uint8(v), divergentPaths: divergent}, nil
}

// ─── Tree (port of tree.rs:196-328). ─────────────────────────────────────────

const maxDecodeDepth = 128

// readNode reads one node.
func readNode(r *bitReader, kiw uint8) (node, error) {
	return readNodeDepth(r, kiw, 0)
}

// readNodeDepth reads one node and its subtree, the root at depth. It walks
// with an explicit stack, not recursion (review r3 I-P1): a hostile card at
// maxDecodeDepth needed about 32 KB of recursive frames, twice the device's
// 16 KB goroutine stack, and the decoder runs on every md1 load. The bits are
// read in the order the recursive port of tree.rs read_node read them (a
// node's own fields, then its children left to right), and a node at depth >=
// maxDecodeDepth is refused before its tag is read, so the tree, the error and
// the reader's position are the recursive version's (held to it by
// TestIterativeDecodeMatchesRecursive).
func readNodeDepth(r *bitReader, kiw uint8, depth uint8) (node, error) {
	var stack []decodeFrame
	d := depth
	for {
		if d >= maxDecodeDepth {
			return node{}, errDepthExceeded
		}
		n, f, err := readNodeHead(r, kiw)
		if err != nil {
			return node{}, err
		}
		if f.need > 0 {
			f.depth = d
			f.children = make([]node, 0, f.need)
			stack = append(stack, f)
			d++
			continue
		}
		// n is complete: hand it to its parent, and close every parent it
		// completes.
		for {
			if len(stack) == 0 {
				return n, nil
			}
			top := &stack[len(stack)-1]
			top.children = append(top.children, n)
			if len(top.children) < top.need {
				d = top.depth + 1
				break
			}
			n = top.node()
			stack = stack[:len(stack)-1]
		}
	}
}

// decodeFrame is a node whose own fields are read and whose children are
// being read: need children in all, read so far in children.
type decodeFrame struct {
	tag      tag
	depth    uint8
	need     int
	k        uint8  // tagThresh
	tr       trBody // tagTr: every field but tree
	children []node
}

// node builds the frame's node once its children are read, with the body the
// recursive reader built for the tag.
func (f *decodeFrame) node() node {
	switch f.tag {
	case tagThresh:
		return node{tag: f.tag, body: variableBody{k: f.k, children: f.children}}
	case tagTr:
		b := f.tr
		b.tree = &f.children[0]
		return node{tag: f.tag, body: b}
	}
	return node{tag: f.tag, body: childrenBody{children: f.children}}
}

// readNodeHead reads one node's tag and own fields. A node with children
// comes back as a frame (need > 0) for readNodeDepth to fill; any other node
// comes back whole.
func readNodeHead(r *bitReader, kiw uint8) (node, decodeFrame, error) {
	t, err := readTag(r)
	if err != nil {
		return node{}, decodeFrame{}, err
	}
	var b body
	switch t {
	case tagPkK, tagPkH, tagWpkh, tagPkh:
		idx, err := r.read(int(kiw))
		if err != nil {
			return node{}, decodeFrame{}, err
		}
		b = keyArgBody{index: uint8(idx)}
	case tagSh, tagWsh, tagCheck, tagVerify, tagSwap, tagAlt, tagDupIf, tagNonZero, tagZeroNotEqual:
		return node{}, decodeFrame{tag: t, need: 1}, nil
	case tagAndV, tagAndB, tagOrB, tagOrC, tagOrD, tagOrI, tagTapTree:
		return node{}, decodeFrame{tag: t, need: 2}, nil
	case tagAndOr:
		return node{}, decodeFrame{tag: t, need: 3}, nil
	case tagMulti, tagSortedMulti, tagMultiA, tagSortedMultiA:
		kRaw, err := r.read(5)
		if err != nil {
			return node{}, decodeFrame{}, err
		}
		countRaw, err := r.read(5)
		if err != nil {
			return node{}, decodeFrame{}, err
		}
		k := uint8(kRaw) + 1
		count := int(countRaw) + 1
		if int(k) > count {
			return node{}, decodeFrame{}, errKGreaterThanN
		}
		indices := make([]uint8, 0, count)
		for i := 0; i < count; i++ {
			idx, err := r.read(int(kiw))
			if err != nil {
				return node{}, decodeFrame{}, err
			}
			indices = append(indices, uint8(idx))
		}
		b = multiKeysBody{k: k, indices: indices}
	case tagThresh:
		kRaw, err := r.read(5)
		if err != nil {
			return node{}, decodeFrame{}, err
		}
		countRaw, err := r.read(5)
		if err != nil {
			return node{}, decodeFrame{}, err
		}
		k := uint8(kRaw) + 1
		count := int(countRaw) + 1
		if int(k) > count {
			return node{}, decodeFrame{}, errKGreaterThanN
		}
		return node{}, decodeFrame{tag: t, need: count, k: k}, nil
	case tagTr:
		// is_nums(1) | [kind(1) iff is_nums] | [key_index(kiw) iff
		// !is_nums] | has_tree(1) | [tree] -- tree.rs read_node's Tr arm.
		isNums, err := r.readBool()
		if err != nil {
			return node{}, decodeFrame{}, err
		}
		ik := InternalKeySlot
		if isNums {
			ik = InternalKeyNUMS
			kind, err := r.readBool()
			if err != nil {
				return node{}, decodeFrame{}, err
			}
			if kind { // SPEC §3d: kind bit 1 = Liana unspendable, 0 = NUMS.
				ik = InternalKeyLianaUnspendable
			}
		}
		var keyIndex uint8
		if !isNums {
			idx, err := r.read(int(kiw))
			if err != nil {
				return node{}, decodeFrame{}, err
			}
			keyIndex = uint8(idx)
		}
		hasTree, err := r.readBool()
		if err != nil {
			return node{}, decodeFrame{}, err
		}
		if hasTree {
			return node{}, decodeFrame{tag: t, need: 1, tr: trBody{ik: ik, keyIndex: keyIndex}}, nil
		}
		b = trBody{ik: ik, keyIndex: keyIndex}
	case tagAfter, tagOlder:
		v, err := r.read(32)
		if err != nil {
			return node{}, decodeFrame{}, err
		}
		b = timelockBody(uint32(v))
	case tagSha256, tagHash256:
		var h hash256Body
		for i := range h {
			v, err := r.read(8)
			if err != nil {
				return node{}, decodeFrame{}, err
			}
			h[i] = uint8(v)
		}
		b = h
	case tagHash160, tagRipemd160, tagRawPkH:
		var h hash160Body
		for i := range h {
			v, err := r.read(8)
			if err != nil {
				return node{}, decodeFrame{}, err
			}
			h[i] = uint8(v)
		}
		b = h
	case tagFalse, tagTrue:
		b = emptyBody{}
	default:
		return node{}, decodeFrame{}, errTagOutOfRange
	}
	return node{tag: t, body: b}, decodeFrame{}, nil
}

// ─── TLV (port of tlv.rs:210-447). ───────────────────────────────────────────

const (
	tlvUseSitePathOverrides uint8 = 0x00
	tlvFingerprints         uint8 = 0x01
	tlvOriginPathOverrides  uint8 = 0x03
	tlvPubkeys              uint8 = 0x06
)

// isKnownTLV reports whether this release reads field t.
func isKnownTLV(t uint8) bool {
	switch t {
	case tlvUseSitePathOverrides, tlvFingerprints, tlvOriginPathOverrides, tlvPubkeys:
		return true
	}
	return false
}

// AccountKey is one account key as a keyed card holds it.
type AccountKey struct {
	// ParentFingerprint is the xpub's own parent fingerprint; zero is not known.
	ParentFingerprint [4]byte
	// Key is the 32-byte chain code, then the 33-byte compressed public key.
	Key [65]byte
}

type idxUseSite struct {
	idx  uint8
	path useSitePath
}
type idxFP struct {
	idx uint8
	fp  [4]byte
}
type idxPub struct {
	idx      uint8
	parentFP [4]byte
	xpub     [65]byte
}
type idxOrigin struct {
	idx  uint8
	path originPath
}
type tlvUnknown struct {
	tag     uint8
	payload []byte
	bitLen  int
}

type tlvSection struct {
	useSiteOverrides []idxUseSite // nil = absent (Option None); non-nil non-empty when present
	useSitePresent   bool
	fingerprints     []idxFP
	fpPresent        bool
	pubkeys          []idxPub
	pubPresent       bool
	originOverrides  []idxOrigin
	originPresent    bool
	unknown          []tlvUnknown
}

// readTLV consumes all remaining bits, parsing TLV entries with ascending-tag
// ordering and ≤7-bit trailing-padding rollback tolerance. With an error it
// returns the fields read before the fault (tlv.rs read_fields).
func readTLV(r *bitReader, kiw uint8, n uint8) (tlvSection, error) {
	var section tlvSection
	haveLastTag := false
	var lastTag uint8
	for {
		entryStart := r.pos()
		if r.remaining() < 5 {
			// Not enough bits for even a tag — the codex32 byte padding. The
			// reference encoder always zero-pads, so a set bit is malformed.
			if err := rejectNonZeroPad(r); err != nil {
				return section, err
			}
			break
		}
		ok, err := readTLVEntry(r, kiw, n, &section, &haveLastTag, &lastTag)
		if ok {
			continue
		}
		// Decide: rollback-as-padding or propagate error.
		r.restore(entryStart)
		if r.remaining() <= 7 {
			if err := rejectNonZeroPad(r); err != nil {
				return section, err
			}
			break
		}
		return section, err
	}
	return section, nil
}

// rejectNonZeroPad verifies the remaining (<=7) trailing bits are all zero,
// without moving the cursor (port of md-codec tlv.rs reject_non_zero_pad, F-A8,
// md-codec 0.41.0). Called at both points where readTLV accepts the tail as
// padding (bug hunt 2026-11-25 SH#3).
func rejectNonZeroPad(r *bitReader) error {
	bits := r.remaining()
	if bits == 0 {
		return nil
	}
	saved := r.pos()
	pad, err := r.read(bits)
	r.restore(saved)
	if err != nil {
		return err
	}
	if pad != 0 {
		return errMalformedPayloadPadding
	}
	return nil
}

// readTLVEntry parses one TLV entry. Returns (true, nil) on success;
// (false, err) on any failure (the caller decides rollback vs propagate).
func readTLVEntry(r *bitReader, kiw uint8, n uint8, section *tlvSection, haveLastTag *bool, lastTag *uint8) (bool, error) {
	tagRaw, err := r.read(5)
	if err != nil {
		return false, err
	}
	t := uint8(tagRaw)
	if *haveLastTag && t <= *lastTag {
		return false, errTLVOrdering
	}
	bitLenRaw, err := readVarint(r)
	if err != nil {
		return false, err
	}
	bitLen := int(bitLenRaw)
	if bitLen > r.remaining() {
		return false, errTLVLength
	}
	// An unknown field of no bits is still an unknown field (tlv.rs): only a
	// known one may not be empty.
	if bitLen == 0 && isKnownTLV(t) {
		return false, errEmptyTLV
	}
	switch t {
	case tlvUseSitePathOverrides:
		entry, err := readUseSiteOverrides(r, bitLen, kiw, n, t)
		if err != nil {
			return false, err
		}
		section.useSiteOverrides = entry
		section.useSitePresent = true
	case tlvFingerprints:
		entry, err := readFingerprints(r, bitLen, kiw, n, t)
		if err != nil {
			return false, err
		}
		section.fingerprints = entry
		section.fpPresent = true
	case tlvPubkeys:
		entry, err := readPubkeys(r, bitLen, kiw, n, t)
		if err != nil {
			return false, err
		}
		section.pubkeys = entry
		section.pubPresent = true
	case tlvOriginPathOverrides:
		entry, err := readOriginPathOverrides(r, bitLen, kiw, n, t)
		if err != nil {
			return false, err
		}
		section.originOverrides = entry
		section.originPresent = true
	default:
		// Unknown — buffer and skip per D6 forward-compat.
		payload, err := readUnknownPayload(r, bitLen)
		if err != nil {
			return false, err
		}
		section.unknown = append(section.unknown, tlvUnknown{tag: t, payload: payload, bitLen: bitLen})
	}
	*haveLastTag = true
	*lastTag = t
	return true, nil
}

func readUnknownPayload(r *bitReader, bitLen int) ([]byte, error) {
	out := make([]byte, 0, (bitLen+7)/8)
	remaining := bitLen
	var cur byte
	var curBits int
	for remaining > 0 {
		chunk := remaining
		if chunk > 8 {
			chunk = 8
		}
		v, err := r.read(chunk)
		if err != nil {
			return nil, err
		}
		// Pack MSB-first into output bytes (mirrors BitWriter).
		for i := chunk - 1; i >= 0; i-- {
			bit := byte((v >> uint(i)) & 1)
			cur = (cur << 1) | bit
			curBits++
			if curBits == 8 {
				out = append(out, cur)
				cur = 0
				curBits = 0
			}
		}
		remaining -= chunk
	}
	if curBits > 0 {
		out = append(out, cur<<uint(8-curBits))
	}
	return out, nil
}

// readSparseTLVIdx reads one key_index_width-bit idx, range-checks it against n,
// and (if last is set) verifies it is strictly greater than the previous idx.
func readSparseTLVIdx(r *bitReader, kiw uint8, n uint8, haveLast bool, last uint8) (uint8, error) {
	raw, err := r.read(int(kiw))
	if err != nil {
		return 0, err
	}
	idx := uint8(raw)
	if idx >= n {
		return 0, errPlaceholderRange
	}
	if haveLast && idx <= last {
		return 0, errOverrideOrder
	}
	return idx, nil
}

func readUseSiteOverrides(r *bitReader, bitLen int, kiw uint8, n uint8, t uint8) ([]idxUseSite, error) {
	start := r.pos()
	savedLimit := r.limit()
	r.setLimit(start + bitLen)
	var entries []idxUseSite
	haveLast := false
	var last uint8
	loopErr := func() error {
		for r.pos()-start < bitLen {
			idx, err := readSparseTLVIdx(r, kiw, n, haveLast, last)
			if err != nil {
				return err
			}
			p, err := readUseSitePath(r)
			if err != nil {
				return err
			}
			haveLast = true
			last = idx
			entries = append(entries, idxUseSite{idx: idx, path: p})
		}
		return nil
	}()
	r.setLimit(savedLimit)
	if loopErr != nil {
		return nil, loopErr
	}
	if len(entries) == 0 {
		return nil, errEmptyTLV
	}
	return entries, nil
}

func readFingerprints(r *bitReader, bitLen int, kiw uint8, n uint8, t uint8) ([]idxFP, error) {
	start := r.pos()
	savedLimit := r.limit()
	r.setLimit(start + bitLen)
	var entries []idxFP
	haveLast := false
	var last uint8
	loopErr := func() error {
		for r.pos()-start < bitLen {
			idx, err := readSparseTLVIdx(r, kiw, n, haveLast, last)
			if err != nil {
				return err
			}
			var fp [4]byte
			for i := range fp {
				v, err := r.read(8)
				if err != nil {
					return err
				}
				fp[i] = uint8(v)
			}
			haveLast = true
			last = idx
			entries = append(entries, idxFP{idx: idx, fp: fp})
		}
		return nil
	}()
	r.setLimit(savedLimit)
	if loopErr != nil {
		return nil, loopErr
	}
	if len(entries) == 0 {
		return nil, errEmptyTLV
	}
	return entries, nil
}

func readPubkeys(r *bitReader, bitLen int, kiw uint8, n uint8, t uint8) ([]idxPub, error) {
	start := r.pos()
	savedLimit := r.limit()
	r.setLimit(start + bitLen)
	var entries []idxPub
	haveLast := false
	var last uint8
	loopErr := func() error {
		for r.pos()-start < bitLen {
			idx, err := readSparseTLVIdx(r, kiw, n, haveLast, last)
			if err != nil {
				return err
			}
			var parentFP [4]byte
			for i := range parentFP {
				v, err := r.read(8)
				if err != nil {
					return err
				}
				parentFP[i] = uint8(v)
			}
			var xpub [65]byte
			for i := range xpub {
				v, err := r.read(8)
				if err != nil {
					return err
				}
				xpub[i] = uint8(v)
			}
			haveLast = true
			last = idx
			entries = append(entries, idxPub{idx: idx, parentFP: parentFP, xpub: xpub})
		}
		return nil
	}()
	r.setLimit(savedLimit)
	if loopErr != nil {
		return nil, loopErr
	}
	if len(entries) == 0 {
		return nil, errEmptyTLV
	}
	return entries, nil
}

func readOriginPathOverrides(r *bitReader, bitLen int, kiw uint8, n uint8, t uint8) ([]idxOrigin, error) {
	start := r.pos()
	savedLimit := r.limit()
	r.setLimit(start + bitLen)
	var entries []idxOrigin
	haveLast := false
	var last uint8
	loopErr := func() error {
		for r.pos()-start < bitLen {
			idx, err := readSparseTLVIdx(r, kiw, n, haveLast, last)
			if err != nil {
				return err
			}
			p, err := readOriginPath(r)
			if err != nil {
				return err
			}
			haveLast = true
			last = idx
			entries = append(entries, idxOrigin{idx: idx, path: p})
		}
		return nil
	}()
	r.setLimit(savedLimit)
	if loopErr != nil {
		return nil, loopErr
	}
	if len(entries) == 0 {
		return nil, errEmptyTLV
	}
	return entries, nil
}

// ─── Descriptor + decodePayload (port of decode.rs:15-54). ────────────────────

type descriptor struct {
	n        uint8
	pathDecl pathDecl
	useSite  useSitePath
	tree     node
	tlv      tlvSection
}

// decodePayload decodes a Descriptor from the canonical payload bit stream
// (Header → PathDecl → UseSitePath → kiw → readNode → root-tag allow-list →
// TLV). The 5 post-decode validators are applied by decodePayloadValidated.
func decodePayload(b []byte, totalBits int) (*descriptor, error) {
	r := newBitReader(b, totalBits)

	h, err := readHeader(r)
	if err != nil {
		return nil, err
	}
	pd, err := readPathDecl(r, h.divergentPaths)
	if err != nil {
		return nil, err
	}
	us, err := readUseSitePath(r)
	if err != nil {
		return nil, err
	}
	// kiw = ⌈log₂(n)⌉ = 32 - leadingZeros(n-1).
	kiw := uint8(32 - bits.LeadingZeros32(uint32(pd.n)-1))
	tree, err := readNode(r, kiw)
	if err != nil {
		return nil, err
	}
	switch tree.tag {
	case tagSh, tagWsh, tagWpkh, tagPkh, tagTr:
	default:
		return nil, errOperatorContext
	}
	tlv, err := readTLV(r, kiw, pd.n)
	if err != nil {
		// An unknown field is named before a fault in the bits after it.
		if len(tlv.unknown) > 0 {
			return nil, &UnknownFieldError{Tag: tlv.unknown[0].tag}
		}
		return nil, err
	}
	return &descriptor{
		n:        pd.n,
		pathDecl: pd,
		useSite:  us,
		tree:     tree,
		tlv:      tlv,
	}, nil
}

// symbolsToBytes repacks 5-bit symbols into MSB-first byte-padded bytes (port
// of codex32.rs symbols_to_bytes).
func symbolsToBytes(syms []byte) []byte {
	out := make([]byte, 0, (len(syms)*5+7)/8)
	var cur byte
	var curBits int
	for _, s := range syms {
		for i := 4; i >= 0; i-- {
			bit := (s >> uint(i)) & 1
			cur = (cur << 1) | bit
			curBits++
			if curBits == 8 {
				out = append(out, cur)
				cur = 0
				curBits = 0
			}
		}
	}
	if curBits > 0 {
		out = append(out, cur<<uint(8-curBits))
	}
	return out
}

// ─── Validators (port of validate.rs:17-226) ────────────────────────────────

var (
	errMissingExplicitOrigin    = errors.New("md: missing explicit origin")
	errPlaceholderNotReferenced = errors.New("md: placeholder not referenced")
	errPlaceholderOrder         = errors.New("md: placeholder first-occurrence out of order")
	errMultipathAltMismatch     = errors.New("md: multipath alt-count mismatch")
	errForbiddenTapLeaf         = errors.New("md: forbidden tap-tree leaf")
	errTapTreeOutsideTr         = errors.New("md: tap-tree branch outside a tr script tree")
	errNUMSConflict             = errors.New("md: NUMS sentinel conflict")
	errInvalidXpubBytes         = errors.New("md: invalid xpub bytes")
)

// validatePlaceholderUsage enforces (1) every @i for 0≤i<n appears at least
// once, and (2) first occurrences (pre-order) are in canonical ascending order
// (port of validate.rs:17-110).
func validatePlaceholderUsage(root node, n uint8) error {
	seen := make([]bool, n)
	var firstOccurrences []uint8
	if err := walkForPlaceholders(root, seen, &firstOccurrences); err != nil {
		return err
	}
	for _, wasSeen := range seen {
		if !wasSeen {
			return errPlaceholderNotReferenced
		}
	}
	for pos, idx := range firstOccurrences {
		if int(idx) != pos {
			return errPlaceholderOrder
		}
	}
	return nil
}

func walkForPlaceholders(root node, seen []bool, firstOccurrences *[]uint8) error {
	// An explicit stack in the recursion's order (a node, then its children
	// left to right), so first occurrences and the first error are the same
	// (review r3 I-P1: the recursion grew with the card's depth).
	work := []node{root}
	for len(work) > 0 {
		n := work[len(work)-1]
		work = work[:len(work)-1]
		children, err := placeholdersOf(n, seen, firstOccurrences)
		if err != nil {
			return err
		}
		for i := len(children) - 1; i >= 0; i-- {
			work = append(work, children[i])
		}
	}
	return nil
}

// placeholdersOf records the placeholders n itself references and returns the
// children walkForPlaceholders visits next.
func placeholdersOf(n node, seen []bool, firstOccurrences *[]uint8) ([]node, error) {
	switch b := n.body.(type) {
	case keyArgBody:
		if int(b.index) >= len(seen) {
			return nil, errPlaceholderRange
		}
		if !seen[b.index] {
			seen[b.index] = true
			*firstOccurrences = append(*firstOccurrences, b.index)
		}
	case childrenBody:
		return b.children, nil
	case variableBody:
		return b.children, nil
	case multiKeysBody:
		for _, index := range b.indices {
			if int(index) >= len(seen) {
				return nil, errPlaceholderRange
			}
			if !seen[index] {
				seen[index] = true
				*firstOccurrences = append(*firstOccurrences, index)
			}
		}
	case trBody:
		if !b.isNums() {
			if int(b.keyIndex) >= len(seen) {
				return nil, errNUMSConflict
			}
			if !seen[b.keyIndex] {
				seen[b.keyIndex] = true
				*firstOccurrences = append(*firstOccurrences, b.keyIndex)
			}
		}
		if b.tree != nil {
			return []node{*b.tree}, nil
		}
	case hash256Body, hash160Body, timelockBody, emptyBody:
	}
	return nil, nil
}

// validateMultipathConsistency: all multipath groups (shared default + per-@N
// overrides) MUST carry the same alt-count (port of validate.rs:117-138).
func validateMultipathConsistency(shared useSitePath, overrides []idxUseSite) error {
	haveSeen := false
	var seenAltCount int
	check := func(p useSitePath) error {
		if p.hasMultipath {
			if !haveSeen {
				haveSeen = true
				seenAltCount = len(p.multipath)
			} else if seenAltCount != len(p.multipath) {
				return errMultipathAltMismatch
			}
		}
		return nil
	}
	if err := check(shared); err != nil {
		return err
	}
	for _, o := range overrides {
		if err := check(o.path); err != nil {
			return err
		}
	}
	return nil
}

// validateTapScriptTree: all leaves in a tap-script-tree must be permitted-leaf
// tags per §6.3.1 (port of validate.rs:141-169).
func validateTapScriptTree(root node) error {
	// An explicit stack, leaves left to right as the recursion visited them
	// (review r3 I-P1).
	work := []node{root}
	for len(work) > 0 {
		n := work[len(work)-1]
		work = work[:len(work)-1]
		if n.tag == tagTapTree {
			if b, ok := n.body.(childrenBody); ok {
				for i := len(b.children) - 1; i >= 0; i-- {
					work = append(work, b.children[i])
				}
			}
			continue
		}
		if isForbiddenLeafTag(n.tag) {
			return errForbiddenTapLeaf
		}
	}
	return nil
}

// validateTapTreePlacement: a TapTree branch belongs only to the script tree of
// a tr(); under sh, wsh or a miniscript operator it is not a descriptor (port
// of md-codec validate.rs validate_tap_tree_placement). An explicit stack, as
// in validateTapScriptTree.
func validateTapTreePlacement(root node) error {
	type item struct {
		n             node
		branchAllowed bool
	}
	work := []item{{root, false}}
	for len(work) > 0 {
		it := work[len(work)-1]
		work = work[:len(work)-1]
		if it.n.tag == tagTapTree {
			if !it.branchAllowed {
				return errTapTreeOutsideTr
			}
			if b, ok := it.n.body.(childrenBody); ok {
				for _, c := range b.children {
					work = append(work, item{c, true})
				}
			}
			continue
		}
		switch b := it.n.body.(type) {
		case trBody:
			if b.tree != nil {
				work = append(work, item{*b.tree, true})
			}
		case childrenBody:
			for _, c := range b.children {
				work = append(work, item{c, false})
			}
		case variableBody:
			for _, c := range b.children {
				work = append(work, item{c, false})
			}
		}
	}
	return nil
}

func isForbiddenLeafTag(t tag) bool {
	switch t {
	case tagWpkh, tagTr, tagWsh, tagSh, tagPkh, tagMulti, tagSortedMulti:
		return true
	}
	return false
}

// validateExplicitOriginRequired: when canonicalOrigin(tree) is None, every @N
// must have an explicit (non-empty) origin path on the wire — via an
// OriginPathOverrides entry or via path_decl (port of validate.rs:182-207).
func validateExplicitOriginRequired(d *descriptor) error {
	if _, ok := canonicalOrigin(d.tree); ok {
		return nil
	}
	for idx := uint8(0); idx < d.n; idx++ {
		// Override path takes precedence — if present and non-empty, OK.
		if d.tlv.originPresent {
			overridden := false
			for _, o := range d.tlv.originOverrides {
				if o.idx == idx && len(o.path.components) != 0 {
					overridden = true
					break
				}
			}
			if overridden {
				continue
			}
		}
		// Otherwise consult the path_decl for this idx.
		declEmpty := true
		if d.pathDecl.divergent != nil {
			if int(idx) < len(d.pathDecl.divergent) {
				declEmpty = len(d.pathDecl.divergent[idx].components) == 0
			}
		} else if d.pathDecl.shared != nil {
			declEmpty = len(d.pathDecl.shared.components) == 0
		}
		if declEmpty {
			return errMissingExplicitOrigin
		}
	}
	return nil
}

// validateXpubBytes checks that every Pubkeys TLV entry's 33-byte compressed
// pubkey field (bytes 32..65 of the 65-byte payload) parses as a valid
// secp256k1 point (D4; faithful port of validate.rs:216-226). When the Pubkeys
// TLV is absent (template-only mode) this is a no-op. The 32-byte chain-code
// prefix (bytes 0..32) is intentionally unvalidated — any 32 bytes are a
// structurally valid BIP-32 chain code (validate.rs:209-212).
func validateXpubBytes(d *descriptor) error {
	if !d.tlv.pubPresent {
		return nil
	}
	for _, p := range d.tlv.pubkeys {
		if _, err := secp256k1.ParsePubKey(p.xpub[32:65]); err != nil {
			return errInvalidXpubBytes
		}
	}
	return nil
}

// ─── Canonical-origin table (port of canonical_origin.rs:38-79) ──────────────

func mkOrigin(comps ...pathComponent) originPath { return originPath{components: comps} }

func isWshInnerMulti(t tag) bool { return t == tagMulti || t == tagSortedMulti }

// isShWpkh reports the shape sh(wpkh(@N)), BIP-49 P2SH-P2WPKH: sh with one
// child, a wpkh with one key. False for a bare wpkh, for any
// sh(wsh(...))/sh(multi), and for any non-sh root.
func isShWpkh(tree node) bool {
	b, ok := tree.body.(childrenBody)
	if tree.tag != tagSh || !ok || len(b.children) != 1 || b.children[0].tag != tagWpkh {
		return false
	}
	_, ok = b.children[0].body.(keyArgBody)
	return ok
}

// canonicalOrigin returns the canonical path-from-master for the top-level
// wrapper `tree`, or (zero, false) for shapes that require explicit overrides.
// Used by validateExplicitOriginRequired AND, per the R0-I1 precedence, as the
// final fallback in resolveOriginPath (expand.go) to substitute a renderable
// key's OriginPath when an elided shared path-decl would otherwise display the
// wrong depth/childnum.
func canonicalOrigin(tree node) (originPath, bool) {
	switch tree.tag {
	case tagPkh:
		if _, ok := tree.body.(keyArgBody); ok {
			return mkOrigin(pathComponent{true, 44}, pathComponent{true, 0}, pathComponent{true, 0}), true
		}
	case tagWpkh:
		if _, ok := tree.body.(keyArgBody); ok {
			return mkOrigin(pathComponent{true, 84}, pathComponent{true, 0}, pathComponent{true, 0}), true
		}
	case tagTr:
		if b, ok := tree.body.(trBody); ok {
			if b.tree == nil {
				return mkOrigin(pathComponent{true, 86}, pathComponent{true, 0}, pathComponent{true, 0}), true
			}
			return originPath{}, false // tr(@N, TapTree) → forced explicit
		}
	case tagWsh:
		if b, ok := tree.body.(childrenBody); ok && len(b.children) == 1 && isWshInnerMulti(b.children[0].tag) {
			return mkOrigin(pathComponent{true, 48}, pathComponent{true, 0}, pathComponent{true, 0}, pathComponent{true, 2}), true
		}
	case tagSh:
		if b, ok := tree.body.(childrenBody); ok && len(b.children) == 1 {
			inner := b.children[0]
			// sh(wpkh(@N)), BIP-49. StripToTemplate still writes this one's path.
			if isShWpkh(tree) {
				return mkOrigin(pathComponent{true, 49}, pathComponent{true, 0}, pathComponent{true, 0}), true
			}
			if inner.tag == tagWsh {
				if gb, ok := inner.body.(childrenBody); ok && len(gb.children) == 1 && isWshInnerMulti(gb.children[0].tag) {
					return mkOrigin(pathComponent{true, 48}, pathComponent{true, 0}, pathComponent{true, 0}, pathComponent{true, 1}), true
				}
			}
		}
	}
	return originPath{}, false
}

// ─── decodePayloadValidated (decode.rs:56-69 ordering) ───────────────────────

func decodePayloadValidated(b []byte, totalBits int) (*descriptor, error) {
	d, err := decodePayload(b, totalBits)
	if err != nil {
		return nil, err
	}
	if len(d.tlv.unknown) > 0 {
		return nil, &UnknownFieldError{Tag: d.tlv.unknown[0].tag}
	}
	if err := validatePlaceholderUsage(d.tree, d.n); err != nil {
		return nil, err
	}
	if d.tlv.useSitePresent {
		if err := validateMultipathConsistency(d.useSite, d.tlv.useSiteOverrides); err != nil {
			return nil, err
		}
		if err := validateUseSiteOverridesCanonical(d.useSite, d.tlv.useSiteOverrides); err != nil {
			return nil, err
		}
	}
	if d.tree.tag == tagTr {
		if b, ok := d.tree.body.(trBody); ok && b.tree != nil {
			if err := validateTapScriptTree(*b.tree); err != nil {
				return nil, err
			}
		}
	}
	if err := validateTapTreePlacement(d.tree); err != nil {
		return nil, err
	}
	if err := validateNoEmptyOriginOverrides(d); err != nil {
		return nil, err
	}
	if err := validateExplicitOriginRequired(d); err != nil {
		return nil, err
	}
	if err := validateXpubBytes(d); err != nil {
		return nil, err
	}
	if err := validateMultisigKeyCount(d.tree); err != nil {
		return nil, err
	}
	if err := validateBareShScriptSize(d.tree, d.n); err != nil {
		return nil, err
	}
	return d, nil
}

var (
	errBaselineUseSiteOverride  = errors.New("md: use-site override keyed on baseline @0")
	errRedundantUseSiteOverride = errors.New("md: redundant use-site override (equals the baseline use-site path)")
	errEmptyOriginOverride      = errors.New("md: origin-path override present but empty")
)

// validateUseSiteOverridesCanonical refuses the two use-site override shapes no
// encoder writes: an entry keyed on @0 (the baseline cannot be overridden) and
// an entry equal to the baseline. Port of md-codec validate.rs
// validate_use_site_overrides_canonical (md-codec 0.37.0), in its order: the @0
// check first. Before it, Go applied an @0 override and derived @0 from it
// while every Rust tool refused the card (bug hunt 2026-11-25 SH#3).
func validateUseSiteOverridesCanonical(baseline useSitePath, overrides []idxUseSite) error {
	for _, o := range overrides {
		if o.idx == 0 {
			return errBaselineUseSiteOverride
		}
		if useSitePathEqual(o.path, baseline) {
			return errRedundantUseSiteOverride
		}
	}
	return nil
}

// useSitePathEqual is Rust's derived PartialEq on UseSitePath: multipath
// (None, or the same alternatives in order) and the wildcard's hardening.
func useSitePathEqual(a, b useSitePath) bool {
	if a.hasMultipath != b.hasMultipath || a.wildcardHardened != b.wildcardHardened {
		return false
	}
	if !a.hasMultipath {
		return true
	}
	if len(a.multipath) != len(b.multipath) {
		return false
	}
	for i := range a.multipath {
		if a.multipath[i] != b.multipath[i] {
			return false
		}
	}
	return true
}

// validateNoEmptyOriginOverrides refuses an origin-path override that is
// present with zero components, unconditionally (port of md-codec validate.rs
// validate_no_empty_origin_overrides, md-codec 0.42.0; bug hunt 2026-11-25
// SH#3).
func validateNoEmptyOriginOverrides(d *descriptor) error {
	for _, o := range d.tlv.originOverrides {
		if len(o.path.components) == 0 {
			return errEmptyOriginOverride
		}
	}
	return nil
}

// ─── Public template types ───────────────────────────────────────────────────

// ScriptKind is the top-level descriptor wrapper.
type ScriptKind int

const (
	ScriptWpkh ScriptKind = iota
	ScriptPkh
	ScriptSh
	ScriptWsh
	ScriptTr
	// ScriptShWpkh is APPENDED after ScriptTr (R0-M2): a BIP-49 nested-segwit
	// sh(wpkh) single-sig wrapper. It is an EncodeSingleSig input discriminant
	// only — the decoder summarizes an sh(wpkh) wire to Root==ScriptSh (the
	// on-wire root tag is Sh) and carries the Template.InnerWpkh discriminant so
	// the projection picks P2SH_P2WPKH. Appending (not inserting) preserves the
	// existing values so rootScriptKind/#10b consumers are unaffected.
	ScriptShWpkh
)

// PolicyKind is the spending-policy shape.
type PolicyKind int

const (
	PolicySingle PolicyKind = iota
	PolicyMulti
	PolicySortedMulti
	PolicyMultiA
	PolicySortedMultiA
	PolicyComplex
)

// KeyOrigin is the per-@N renderable key info: the key's placeholder index, its
// xpub fingerprint (8-hex lowercase or ""), its DECODED origin path ("m" for an
// elided origin), and its use-site path (e.g. "<0;1>/*").
type KeyOrigin struct {
	Index       int
	Fingerprint string
	OriginPath  string
	UseSite     string
}

// Template is the decoded, renderable BIP-388 descriptor summary.
type Template struct {
	N          int
	Root       ScriptKind
	Policy     PolicyKind
	K, M       int
	Keys       []KeyOrigin
	Renderable bool
	// InnerWsh is the sh-nesting discriminant (R0-C2): true iff Root==ScriptSh
	// AND the immediate sh child is a wsh wrapper (sh(wsh(multi/sortedmulti))).
	// It distinguishes a nested-segwit P2SH-P2WSH from a bare legacy P2SH
	// multisig — both summarize to ScriptSh+PolicySortedMulti, but they hash to
	// DIFFERENT addresses, so a consumer building a *bip380.Descriptor MUST use
	// this to pick P2SH_P2WSH vs P2SH and never verify one against the other.
	// Meaningful only when Root==ScriptSh; false for every other root.
	InnerWsh bool
	// InnerWpkh is the sh(wpkh) single-sig discriminant: true iff Root==ScriptSh
	// AND the immediate sh child is a wpkh key (sh(wpkh) — BIP-49 P2SH-P2WPKH).
	// A consumer building a *bip380.Descriptor uses it to pick P2SH_P2WPKH for the
	// single-sig sh root, symmetric with InnerWsh for the sorted-multi sh root.
	// Meaningful only when Root==ScriptSh && Policy==PolicySingle.
	InnerWpkh bool
	// KeyPath is the root taproot internal key's kind (F-449 stage 4, SPEC §7:
	// the inspect screen must name it), or KeyPathNone for a non-tr root.
	KeyPath KeyPathKind
}

// Decode decodes a single-string md1 descriptor into a Template. It refuses
// chunked md1 (ErrChunkedUnsupported) and returns an error for any malformed or
// out-of-spec wire payload.
func Decode(s string) (Template, error) {
	d, err := decodeString(s)
	if err != nil {
		return Template{}, err
	}
	return summarize(d), nil
}

func decodeString(s string) (*descriptor, error) {
	syms, err := codex32.MDDataSymbols(s)
	if err != nil {
		return nil, err
	}
	// readHeader reads the version first, then refuses a chunk
	// (ErrChunkedUnsupported) by its flag.
	b := symbolsToBytes(syms)
	return decodePayloadValidated(b, 5*len(syms))
}

// ─── summarize (spec §4.2 renderable-shape classifier) ───────────────────────

func rootScriptKind(t tag) ScriptKind {
	switch t {
	case tagPkh:
		return ScriptPkh
	case tagSh:
		return ScriptSh
	case tagWsh:
		return ScriptWsh
	case tagTr:
		return ScriptTr
	default:
		return ScriptWpkh
	}
}

// classifyPolicy walks the renderable shapes and returns (policy, k, m). A
// non-renderable shape returns PolicyComplex.
func classifyPolicy(tree node) (PolicyKind, int, int) {
	switch tree.tag {
	case tagWpkh, tagPkh:
		if _, ok := tree.body.(keyArgBody); ok {
			return PolicySingle, 0, 0
		}
	case tagTr:
		if b, ok := tree.body.(trBody); ok {
			// A tr is renderable ONLY as a single-key taproot: no NUMS internal
			// key AND no script tree. ANY tr with a script tree is refused
			// (spec §4.2): summarizing a tapscript leaf would omit the key-path
			// and other-leaf spend conditions and mislead the operator
			// (invariant 2.4). The !b.isNums guard makes the keyspend
			// classification locally robust — a NUMS-keypath-only tr (no @i
			// referenced) is already rejected by validatePlaceholderUsage before
			// summarize, but we never claim a single-key policy for is_nums here.
			if !b.isNums() && b.tree == nil {
				return PolicySingle, 0, 0 // tr(@N) key-path only
			}
		}
	case tagWsh:
		if b, ok := tree.body.(childrenBody); ok && len(b.children) == 1 {
			if pol, k, m, ok := multiPolicy(b.children[0]); ok {
				return pol, k, m
			}
		}
	case tagSh:
		if b, ok := tree.body.(childrenBody); ok && len(b.children) == 1 {
			inner := b.children[0]
			// sh(wpkh) — BIP-49 P2SH-P2WPKH single-sig nested-segwit.
			if inner.tag == tagWpkh {
				if _, ok := inner.body.(keyArgBody); ok {
					return PolicySingle, 0, 0
				}
			}
			// sh(wsh(multi/sortedmulti))
			if inner.tag == tagWsh {
				if gb, ok := inner.body.(childrenBody); ok && len(gb.children) == 1 {
					if pol, k, m, ok := multiPolicy(gb.children[0]); ok {
						return pol, k, m
					}
				}
			}
			// sh(multi/sortedmulti) legacy P2SH multisig
			if pol, k, m, ok := multiPolicy(inner); ok {
				return pol, k, m
			}
		}
	}
	return PolicyComplex, 0, 0
}

func multiPolicy(n node) (PolicyKind, int, int, bool) {
	if b, ok := n.body.(multiKeysBody); ok {
		switch n.tag {
		case tagMulti:
			return PolicyMulti, int(b.k), len(b.indices), true
		case tagSortedMulti:
			return PolicySortedMulti, int(b.k), len(b.indices), true
		}
	}
	return PolicyComplex, 0, 0, false
}

// innerWshNesting reports whether tree is an sh(wsh(...)) wrapper — the
// nesting discriminant for the ScriptSh + PolicySortedMulti collapse (R0-C2).
// It mirrors the sh→wsh test in canonicalOrigin (md.go:1110-1118): an sh with a
// single wsh child. Returns false for a bare sh(sortedmulti) and for any
// non-sh root.
func innerWshNesting(tree node) bool {
	if tree.tag != tagSh {
		return false
	}
	b, ok := tree.body.(childrenBody)
	if !ok || len(b.children) != 1 {
		return false
	}
	return b.children[0].tag == tagWsh
}

func summarize(d *descriptor) Template {
	root := rootScriptKind(d.tree.tag)
	policy, k, m := classifyPolicy(d.tree)
	renderable := policy != PolicyComplex

	keys := make([]KeyOrigin, 0, d.n)
	for idx := uint8(0); idx < d.n; idx++ {
		keys = append(keys, KeyOrigin{
			Index:       int(idx),
			Fingerprint: fingerprintFor(d, idx),
			OriginPath:  originPathStringFor(d, idx),
			UseSite:     useSiteStringFor(d, idx),
		})
	}
	return Template{
		N:          int(d.n),
		Root:       root,
		Policy:     policy,
		K:          k,
		M:          m,
		Keys:       keys,
		Renderable: renderable,
		InnerWsh:   innerWshNesting(d.tree),
		InnerWpkh:  isShWpkh(d.tree),
		KeyPath:    rootKeyPath(d.tree),
	}
}

// rootKeyPath is keyPathOf for a root tr(), KeyPathNone otherwise -- including
// for a kind keyPathOf has no name for, which summarize then reports as no key
// path rather than as a guessed one.
func rootKeyPath(tree node) KeyPathKind {
	b, ok := tree.body.(trBody)
	if tree.tag != tagTr || !ok {
		return KeyPathNone
	}
	kp, _ := keyPathOf(b.ik)
	return kp
}

// fingerprintFor returns the 8-hex lowercase fingerprint for @idx, or "".
func fingerprintFor(d *descriptor, idx uint8) string {
	if !d.tlv.fpPresent {
		return ""
	}
	for _, fp := range d.tlv.fingerprints {
		if fp.idx == idx {
			return hexLower(fp.fp[:])
		}
	}
	return ""
}

// originPathStringFor returns the DECODED origin path for @idx ("m" if elided).
// Override (TLV) takes precedence over path_decl. Never substitutes the
// canonical implied path.
func originPathStringFor(d *descriptor, idx uint8) string {
	if d.tlv.originPresent {
		for _, o := range d.tlv.originOverrides {
			if o.idx == idx {
				return pathString(o.path.components)
			}
		}
	}
	if d.pathDecl.divergent != nil {
		if int(idx) < len(d.pathDecl.divergent) {
			return pathString(d.pathDecl.divergent[idx].components)
		}
		return "m"
	}
	if d.pathDecl.shared != nil {
		return pathString(d.pathDecl.shared.components)
	}
	return "m"
}

// useSiteStringFor returns the use-site path for @idx (override or shared).
func useSiteStringFor(d *descriptor, idx uint8) string {
	if d.tlv.useSitePresent {
		for _, o := range d.tlv.useSiteOverrides {
			if o.idx == idx {
				return useSiteString(o.path)
			}
		}
	}
	return useSiteString(d.useSite)
}

// pathString renders BIP-32 path components from master (e.g. "m/84h/0h/0h").
// Empty components → "m". The hardened marker is the "h" form, matching the GUI's
// dominant notation (bip32.Path.String / bip380 descriptor Encode) so the inspect
// screen agrees with the derive/verify/restore screens (t4-M1). Display-only —
// the path string is never serialized; only components go on-card.
func pathString(comps []pathComponent) string {
	s := "m"
	for _, c := range comps {
		s += "/" + u32str(c.value)
		if c.hardened {
			s += "h"
		}
	}
	return s
}

// useSiteString renders a use-site path: "<0;1>/*" for the standard multipath,
// "*" for a bare wildcard, with a trailing "h" if the wildcard is hardened. The
// hardened marker is the "h" form, matching pathString and the GUI's dominant
// notation (t4-M1). Display-only.
func useSiteString(us useSitePath) string {
	var s string
	if us.hasMultipath {
		s = "<"
		for i, a := range us.multipath {
			if i > 0 {
				s += ";"
			}
			s += u32str(a.value)
			if a.hardened {
				s += "h"
			}
		}
		s += ">/*"
	} else {
		s = "*"
	}
	if us.wildcardHardened {
		s += "h"
	}
	return s
}

func u32str(v uint32) string {
	if v == 0 {
		return "0"
	}
	var buf [10]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func hexLower(b []byte) string {
	const hexdigits = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, v := range b {
		out[i*2] = hexdigits[v>>4]
		out[i*2+1] = hexdigits[v&0x0f]
	}
	return string(out)
}
