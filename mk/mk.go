// Package mk decodes mk1 (account-xpub) constellation strings into the
// account metadata they carry: network, derivation path, origin fingerprint,
// wallet ties, and the BIP-32 account xpub. mk1 is PUBLIC; this package
// performs no secret handling. Wire format: mnemonic-key/crates/mk-codec
// (version 1 of the format, mnemonic-key 4d20b756; SPEC_mk1_optional_wallet_tie_v0_4
// section 3.3). Its corpora are in testdata/.
//
// PROVENANCE PIN (Rust-primary rule). Encode's mint-time refusals track
// mk-codec 0.6.0's check_key_rules (mnemonic-key 113d8b6, unreleased at the
// time; bug hunt 2026-11-25 SH#4) and its 2^31 path-index rule (via
// bip32.ParsePath). The rest of mk-codec 0.3-0.6 has not been audited against
// this port.
package mk

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"seedhammer.com/codex32"
)

// Decode/reassembly error sentinels.
var (
	errEmptyInput             = errors.New("mk: empty input")
	errUnexpectedEnd          = errors.New("mk: unexpected end of data")
	errTrailingBytes          = errors.New("mk: trailing bytes after xpub")
	ErrReservedBits           = errors.New("mk1: reserved bits are not 0")
	ErrTieCountZero           = errors.New("mk1: the card says that it names a wallet, and names none")
	ErrTiesNotInOrder         = errors.New("mk1: the wallets on the card are not in order")
	errMalformedPadding       = errors.New("mk: malformed payload padding")
	errChunkedHeaderMalformed = errors.New("mk: chunked header malformed")
	errMixedHeaderTypes       = errors.New("mk: mixed header types in chunk set")
	errChunkSetIDMismatch     = errors.New("mk: chunk_set_id mismatch")
	errDuplicateChunk         = errors.New("mk: duplicate chunk index")
	errCrossChunkHash         = errors.New("mk: cross-chunk integrity hash mismatch")
	errPathTooDeep            = errors.New("mk: path too deep")
	errPathComponent          = errors.New("mk: invalid path component")
)

const (
	mkVersion         = 0x01
	typeSingle        = 0x00
	typeChunked       = 0x01
	singleHeaderSyms  = 2
	chunkedHeaderSyms = 8
	maxChunks         = 32
)

// VersionError refuses an mk1 string of a version this release does not read.
type VersionError struct{ Got int }

func (e *VersionError) Error() string {
	return fmt.Sprintf("mk1 version %d is not one this release reads (it reads 1)", e.Got)
}

// VersionDisagreesError refuses a card whose content names another version than
// its strings.
type VersionDisagreesError struct{ Strings, Content int }

func (e *VersionDisagreesError) Error() string {
	return fmt.Sprintf("mk1: the strings say version %d and their content says version %d", e.Strings, e.Content)
}

// TypeError refuses an mk1 string of a header type this release does not read.
type TypeError struct{ Got int }

func (e *TypeError) Error() string {
	return fmt.Sprintf("mk1 type %d is not one this release reads (it reads 0, 1)", e.Got)
}

// checkVersion reads the version symbol, the first after "mk1".
func checkVersion(syms []byte) error {
	if len(syms) == 0 {
		return errUnexpectedEnd
	}
	if v := int(syms[0] & 0x1f); v != mkVersion {
		return &VersionError{Got: v}
	}
	return nil
}

// Header is a parsed string-layer header for one mk1 string.
type Header struct {
	Chunked     bool
	ChunkSetID  uint32
	TotalChunks int // 1 for single-string; >=2 in practice.
	ChunkIndex  int // 0-based.
}

// ParseHeader extracts the string-layer header from one BCH-valid mk1 string.
func ParseHeader(s string) (Header, error) {
	syms, err := codex32.MKDataSymbols(s)
	if err != nil {
		return Header{}, err
	}
	h, _, err := parseHeaderSyms(syms)
	return h, err
}

// parseHeaderSyms reads the string-layer header off the front of syms and
// returns it plus the number of symbols consumed (2 single / 8 chunked).
func parseHeaderSyms(syms []byte) (Header, int, error) {
	if err := checkVersion(syms); err != nil {
		return Header{}, 0, err
	}
	if len(syms) < singleHeaderSyms {
		return Header{}, 0, errUnexpectedEnd
	}
	switch syms[1] & 0x1f {
	case typeSingle:
		return Header{Chunked: false, TotalChunks: 1, ChunkIndex: 0}, singleHeaderSyms, nil
	case typeChunked:
		if len(syms) < chunkedHeaderSyms {
			return Header{}, 0, errUnexpectedEnd
		}
		csid := uint32(syms[2]&0x1f)<<15 | uint32(syms[3]&0x1f)<<10 |
			uint32(syms[4]&0x1f)<<5 | uint32(syms[5]&0x1f)
		total := int(syms[6]&0x1f) + 1 // value-1 on the wire.
		index := int(syms[7] & 0x1f)   // verbatim, 0-based — NOT value-1 (R0-C1).
		if total > maxChunks || index >= total {
			return Header{}, 0, errChunkedHeaderMalformed
		}
		return Header{Chunked: true, ChunkSetID: csid, TotalChunks: total, ChunkIndex: index}, chunkedHeaderSyms, nil
	default:
		return Header{}, 0, &TypeError{Got: int(syms[1] & 0x1f)}
	}
}

// fiveBitToBytes repacks 5-bit symbols into bytes, rejecting any symbol >= 32,
// a leftover group of >= 5 bits, or non-zero trailing padding bits (mk-codec
// string_layer/bch.rs:78-100). Unlike codex32's parts.data() it never panics
// and never silently drops a partial byte.
func fiveBitToBytes(syms []byte) ([]byte, error) {
	var acc uint32
	var bits uint
	out := make([]byte, 0, len(syms)*5/8)
	for _, v := range syms {
		if v >= 32 {
			return nil, errMalformedPadding
		}
		acc = acc<<5 | uint32(v)
		bits += 5
		if bits >= 8 {
			bits -= 8
			out = append(out, byte(acc>>bits&0xff))
		}
	}
	if bits >= 5 {
		return nil, errMalformedPadding
	}
	if acc&(1<<bits-1) != 0 {
		return nil, errMalformedPadding
	}
	return out, nil
}

const (
	fingerprintFlagMask   = 0x04
	tieFlagMask           = 0x02
	reservedMask          = 0x01
	explicitPathIndicator = 0xFE
	maxPathComponents     = 10
	xpubCompactBytes      = 73
	crossChunkHashBytes   = 4
	hardenedBit           = 0x80000000
)

// Card is the decoded account metadata carried by an mk1 string set.
type Card struct {
	Network     string    // "mainnet" | "testnet"; Decode names it from the xpub version; Encode accepts "" or the matching name
	Path        string    // e.g. "m/48'/0'/0'/2'" ("m" for depth-0)
	Fingerprint string    // 8 lowercase hex, or "" if absent
	WalletTies  [][4]byte // the wallets the card names, ascending; empty: it names none
	Xpub        string    // base58 "xpub…"/"tpub…"
	ShortPath   bool      // the origin path is in its short form on the card
}

type chunkFrag struct {
	header   Header
	fragment []byte
}

// Decode reassembles a complete set of BCH-valid mk1 chunk strings (any order)
// and decodes to a Card.
func Decode(in []string) (Card, error) {
	if len(in) == 0 {
		return Card{}, errEmptyInput
	}
	// Every checksum, then every string's version, before any header field.
	all := make([][]byte, 0, len(in))
	for _, s := range in {
		syms, err := codex32.MKDataSymbols(s)
		if err != nil {
			return Card{}, err
		}
		all = append(all, syms)
	}
	for _, syms := range all {
		if err := checkVersion(syms); err != nil {
			return Card{}, err
		}
	}
	frags := make([]chunkFrag, 0, len(in))
	for _, syms := range all {
		h, n, err := parseHeaderSyms(syms)
		if err != nil {
			return Card{}, err
		}
		frag, err := fiveBitToBytes(syms[n:])
		if err != nil {
			return Card{}, err
		}
		frags = append(frags, chunkFrag{header: h, fragment: frag})
	}
	bytecode, err := reassemble(frags)
	if err != nil {
		return Card{}, err
	}
	return decodeBytecode(bytecode)
}

func reassemble(frags []chunkFrag) ([]byte, error) {
	first := frags[0].header
	if !first.Chunked {
		if len(frags) != 1 {
			return nil, errChunkedHeaderMalformed
		}
		return frags[0].fragment, nil // single-string fragment IS the bytecode (no hash).
	}
	total := first.TotalChunks
	if len(frags) != total {
		return nil, fmt.Errorf("mk: received %d chunks, header declares %d", len(frags), total)
	}
	slots := make([][]byte, total)
	for _, f := range frags {
		if !f.header.Chunked {
			return nil, errMixedHeaderTypes
		}
		if f.header.ChunkSetID != first.ChunkSetID {
			return nil, errChunkSetIDMismatch
		}
		if f.header.TotalChunks != total {
			return nil, errChunkedHeaderMalformed
		}
		idx := f.header.ChunkIndex
		if idx >= total {
			return nil, errChunkedHeaderMalformed
		}
		if slots[idx] != nil {
			return nil, errDuplicateChunk
		}
		// Any division into strings is read, but each carries a part of the
		// content: an empty one would make one card many.
		if len(f.fragment) == 0 {
			return nil, errChunkedHeaderMalformed
		}
		slots[idx] = f.fragment
	}
	var stream []byte
	for i, frag := range slots {
		if frag == nil {
			return nil, fmt.Errorf("mk: missing chunk %d", i)
		}
		stream = append(stream, frag...)
	}
	if len(stream) < crossChunkHashBytes {
		return nil, errCrossChunkHash
	}
	split := len(stream) - crossChunkHashBytes
	bytecode := stream[:split]
	sum := sha256.Sum256(bytecode)
	if !bytes.Equal(sum[:crossChunkHashBytes], stream[split:]) {
		return nil, errCrossChunkHash
	}
	return bytecode, nil
}

func decodeBytecode(b []byte) (Card, error) {
	cur := 0
	read := func(n int) ([]byte, error) {
		if cur+n > len(b) {
			return nil, errUnexpectedEnd
		}
		out := b[cur : cur+n]
		cur += n
		return out, nil
	}
	hdr, err := read(1)
	if err != nil {
		return Card{}, err
	}
	if v := int(hdr[0] >> 3); v != mkVersion {
		return Card{}, &VersionDisagreesError{Strings: mkVersion, Content: v}
	}
	if hdr[0]&reservedMask != 0 {
		return Card{}, ErrReservedBits
	}
	fpPresent := hdr[0]&fingerprintFlagMask != 0
	// The bit alone says whether the card names a wallet (F3).
	var ties [][4]byte
	if hdr[0]&tieFlagMask != 0 {
		count, err := read(1)
		if err != nil {
			return Card{}, err
		}
		if count[0] == 0 {
			return Card{}, ErrTieCountZero
		}
		ties = make([][4]byte, count[0])
		for i := range ties {
			b, err := read(4)
			if err != nil {
				return Card{}, err
			}
			copy(ties[i][:], b)
		}
		for i := 1; i < len(ties); i++ {
			if bytes.Compare(ties[i-1][:], ties[i][:]) >= 0 {
				return Card{}, ErrTiesNotInOrder
			}
		}
	}
	fp := ""
	if fpPresent {
		fpb, err := read(4)
		if err != nil {
			return Card{}, err
		}
		fp = hex.EncodeToString(fpb)
	}
	// The card keeps the form of its path: written again in the other one, it
	// would be other content, with another chunk_set_id.
	shortPath := cur < len(b) && isShortIndicator(b[cur])
	comps, err := decodePath(read)
	if err != nil {
		return Card{}, err
	}
	compact, err := read(xpubCompactBytes)
	if err != nil {
		return Card{}, err
	}
	if cur != len(b) {
		return Card{}, errTrailingBytes
	}
	xpub, network, err := reconstructXpub(compact, comps)
	if err != nil {
		return Card{}, err
	}
	card := Card{Network: network, Path: pathString(comps), Fingerprint: fp, WalletTies: ties, Xpub: xpub, ShortPath: shortPath}
	if err := checkKeyRules(card); err != nil {
		return Card{}, err
	}
	return card, nil
}

func h(i uint32) uint32 { return i | hardenedBit }

var standardPaths = map[byte][]uint32{
	0x01: {h(44), h(0), h(0)},
	0x02: {h(49), h(0), h(0)},
	0x03: {h(84), h(0), h(0)},
	0x04: {h(86), h(0), h(0)},
	0x05: {h(48), h(0), h(0), h(2)},
	0x06: {h(48), h(0), h(0), h(1)},
	0x07: {h(87), h(0), h(0)},
	0x11: {h(44), h(1), h(0)},
	0x12: {h(49), h(1), h(0)},
	0x13: {h(84), h(1), h(0)},
	0x14: {h(86), h(1), h(0)},
	0x15: {h(48), h(1), h(0), h(2)},
	0x16: {h(48), h(1), h(0), h(1)},
	0x17: {h(87), h(1), h(0)},
}

// oneBytePath is the steps of the path that the short form writes as the one
// byte ind, or nil for any other byte (mk-codec bytecode/path.rs): taproot
// multisig and the two bg002h templates at account 0, and the 32 Refugium seats
// of key round 0.
func oneBytePath(ind byte) []uint32 {
	switch ind {
	case 0x08:
		return []uint32{h(48), h(0), h(0), h(3)}
	case 0x0a:
		return []uint32{h(270028), h(0), h(0), h(0)}
	case 0x0b:
		return []uint32{h(270028), h(0), h(0), h(1)}
	case 0x18:
		return []uint32{h(48), h(1), h(0), h(3)}
	case 0x1a:
		return []uint32{h(270028), h(1), h(0), h(0)}
	case 0x1b:
		return []uint32{h(270028), h(1), h(0), h(1)}
	}
	switch {
	case ind >= 0x40 && ind <= 0x5f:
		return []uint32{h(270028), h(0), h(uint32(ind - 0x40))}
	case ind >= 0x60 && ind <= 0x7f:
		return []uint32{h(270028), h(1), h(uint32(ind - 0x60))}
	}
	return nil
}

// accountPath is a path of the short form that takes an account number A:
// m/purpose'/coin'/A', or m/purpose'/coin'/A'/last' when hasLast.
type accountPath struct {
	purpose, coin, last uint32
	hasLast             bool
}

func (p accountPath) steps(account uint32) []uint32 {
	out := []uint32{h(p.purpose), h(p.coin), h(account)}
	if p.hasLast {
		out = append(out, h(p.last))
	}
	return out
}

// accountPaths is mk-codec's ACCOUNT_PATHS: the indicators that are followed by
// the account number, as LEB128 without the hardening bit.
var accountPaths = map[byte]accountPath{
	0x21: {purpose: 44, coin: 0},
	0x22: {purpose: 49, coin: 0},
	0x23: {purpose: 84, coin: 0},
	0x24: {purpose: 86, coin: 0},
	0x25: {purpose: 48, coin: 0, last: 2, hasLast: true},
	0x26: {purpose: 48, coin: 0, last: 1, hasLast: true},
	0x27: {purpose: 87, coin: 0},
	0x28: {purpose: 48, coin: 0, last: 3, hasLast: true},
	0x29: {purpose: 270028, coin: 0},
	0x2a: {purpose: 270028, coin: 0, last: 0, hasLast: true},
	0x2b: {purpose: 270028, coin: 0, last: 1, hasLast: true},
	0x31: {purpose: 44, coin: 1},
	0x32: {purpose: 49, coin: 1},
	0x33: {purpose: 84, coin: 1},
	0x34: {purpose: 86, coin: 1},
	0x35: {purpose: 48, coin: 1, last: 2, hasLast: true},
	0x36: {purpose: 48, coin: 1, last: 1, hasLast: true},
	0x37: {purpose: 87, coin: 1},
	0x38: {purpose: 48, coin: 1, last: 3, hasLast: true},
	0x39: {purpose: 270028, coin: 1},
	0x3a: {purpose: 270028, coin: 1, last: 0, hasLast: true},
	0x3b: {purpose: 270028, coin: 1, last: 1, hasLast: true},
}

// isShortIndicator reports whether ind begins a path in the short form.
func isShortIndicator(ind byte) bool {
	_, account := accountPaths[ind]
	return account || oneBytePath(ind) != nil
}

func decodePath(read func(int) ([]byte, error)) ([]uint32, error) {
	ib, err := read(1)
	if err != nil {
		return nil, err
	}
	ind := ib[0]
	if ind == explicitPathIndicator {
		cb, err := read(1)
		if err != nil {
			return nil, err
		}
		count := int(cb[0])
		if count > maxPathComponents {
			return nil, errPathTooDeep
		}
		comps := make([]uint32, 0, count)
		for i := 0; i < count; i++ {
			v, err := readLEB128(read)
			if err != nil {
				return nil, err
			}
			comps = append(comps, v)
		}
		// One path, one form on the wire: a path of the table is written by its
		// indicator only.
		for _, p := range standardPaths {
			if slices.Equal(p, comps) {
				return nil, errPathComponent
			}
		}
		return comps, nil
	}
	if p, ok := standardPaths[ind]; ok {
		out := make([]uint32, len(p))
		copy(out, p)
		return out, nil
	}
	if p := oneBytePath(ind); p != nil {
		return p, nil
	}
	if row, ok := accountPaths[ind]; ok {
		account, err := readLEB128(read)
		if err != nil {
			return nil, err
		}
		if account >= hardenedBit {
			return nil, errPathComponent
		}
		comps := row.steps(account)
		// A path that has one byte is written with that byte, not with an
		// account number.
		if _, ok := standardPathIndicator(comps); ok {
			return nil, errPathComponent
		}
		if _, ok := oneByteIndicator(comps); ok {
			return nil, errPathComponent
		}
		return comps, nil
	}
	return nil, fmt.Errorf("mk: invalid path indicator byte: 0x%02x", ind)
}

func readLEB128(read func(int) ([]byte, error)) (uint32, error) {
	var result uint64
	var shift uint
	for {
		bb, err := read(1)
		if err != nil {
			return 0, err
		}
		result |= uint64(bb[0]&0x7f) << shift
		// One number, one form on the wire: a last byte of zero adds nothing.
		if bb[0] == 0 && shift > 0 {
			return 0, errPathComponent
		}
		if bb[0]&0x80 == 0 {
			break
		}
		shift += 7
		if shift >= 35 {
			return 0, errPathComponent
		}
	}
	if result > 0xffffffff {
		return 0, errPathComponent
	}
	return uint32(result), nil
}

// pathString renders the mk1 card's BIP-32 path for DISPLAY (e.g. "m/48h/0h/0h/2h").
// The hardened marker is the "h" form, matching the GUI's dominant notation
// (bip32.Path.String / bip380 Encode) so the mk1 inspect screen agrees with the
// other screens (t4-M1). Display-only — Encode re-parses Card.Path and accepts
// both "h" and "'" (bip32.ParsePathElement), and only components go on-card.
func pathString(comps []uint32) string {
	var b strings.Builder
	b.WriteString("m")
	for _, c := range comps {
		b.WriteByte('/')
		if c&hardenedBit != 0 {
			fmt.Fprintf(&b, "%dh", c&^uint32(hardenedBit))
		} else {
			fmt.Fprintf(&b, "%d", c)
		}
	}
	return b.String()
}

// networkOfVersion names the network of a 4-byte public xpub version, the one
// source of Card.Network for Decode and Encode alike: "mainnet", "testnet", or
// "" for any other version.
func networkOfVersion(version []byte) string {
	switch hex.EncodeToString(version) {
	case "0488b21e":
		return "mainnet"
	case "043587cf":
		return "testnet"
	}
	return ""
}

func reconstructXpub(compact []byte, comps []uint32) (xpub, network string, err error) {
	if len(compact) != xpubCompactBytes {
		return "", "", errUnexpectedEnd
	}
	version := compact[0:4]
	parentFP := compact[4:8]
	chainCode := compact[8:40]
	pubKey := compact[40:73]
	network = networkOfVersion(version)
	if network == "" {
		return "", "", fmt.Errorf("mk: invalid xpub version: %x", version)
	}
	if _, err := btcec.ParsePubKey(pubKey); err != nil {
		return "", "", fmt.Errorf("mk: invalid xpub public key: %w", err)
	}
	depth := uint8(len(comps))
	childNum := uint32(0)
	if len(comps) > 0 {
		childNum = comps[len(comps)-1] // raw, hardened bit included (R0-M1).
	}
	key := hdkeychain.NewExtendedKey(version, pubKey, chainCode, parentFP, depth, childNum, false)
	return key.String(), network, nil
}
