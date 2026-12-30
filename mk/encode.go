package mk

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"

	btcaddr "github.com/btcsuite/btcd/address/v2"
	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"seedhammer.com/bip32"
	"seedhammer.com/codex32"
)

// Encode errors.
var (
	errEncodeXpub      = errors.New("mk: invalid account xpub")
	errEncodeInvariant = errors.New("mk: xpub depth/child does not match path")
	errEncodeFP        = errors.New("mk: invalid fingerprint")
	errEncodePath      = errors.New("mk: invalid path")
	errEncodeCompact   = errors.New("mk: compact-73 length mismatch")
	errEncodeNetwork   = errors.New("mk: network does not match the xpub version")
	errNoShortPath     = errors.New("mk1: this origin path has no short form")
	// The key-origin rules of mk-codec 0.6.0 (bytecode/encode.rs
	// check_key_rules, R2-R4): mint-time refusals only.
	errEncodeMasterParentFP = errors.New("mk: depth-0 key has a non-zero parent fingerprint")
	errEncodeMasterFP       = errors.New("mk: depth-0 origin fingerprint is not the key's own")
	errEncodeOriginParentFP = errors.New("mk: depth-1 origin fingerprint is not the xpub's parent fingerprint")
)

const (
	// CHUNKED_FRAGMENT_LONG_BYTES — the max bytes per chunk fragment of the
	// cross-chunk stream (mk-codec chunk.rs). The stream is always > 53 bytes for
	// an untied card (~79 B), so a T4 card always splits into >= 2 chunks.
	chunkedFragmentBytes = 53
)

// Encode is the inverse of Decode: it builds a complete, BCH-valid set of mk1
// chunk strings (>= 2) from a Card. It is deterministic — same Card yields
// byte-identical strings (the chunk_set_id is derived from the bytecode, never
// from randomness). The round-trip Decode(Encode(card)) == card and per-chunk
// codex32.ValidMK are the load-bearing correctness gates.
//
// Card.Network is checked, never serialized: the wire carries only the xpub's
// version bytes. A non-empty Network must be exactly the name Decode gives those
// bytes ("mainnet" for an xpub, "testnet" for a tpub, signet and regtest keys
// included), else Encode returns an error; an empty Network takes the xpub's.
//
// Encode handles ONLY public material: it parses the account xpub and never
// touches private keys.
func Encode(card Card) ([]string, error) {
	bytecode, err := encodeBytecode(card)
	if err != nil {
		return nil, err
	}
	// After the structural checks, as in Rust's validate_card.
	if err := checkKeyRules(card); err != nil {
		return nil, err
	}
	return encodeChunks(bytecode)
}

// checkKeyRules is the port of mk-codec's check_key_rules (mnemonic-key
// crates/mk-codec/src/bytecode/encode.rs). A card that breaks one is neither
// written (Encode; the composer's re-mint of a card reaches it) nor read (Decode).
//
//   - R2, depth 0: the parent fingerprint must be 00000000.
//   - R3, depth 0: a present origin fingerprint must be the key's own
//     (hash160(pubkey)[0:4]); the one exemption is an all-zero chain code
//     with origin 00000000.
//   - R4, depth 1: a present origin fingerprint must be the xpub's parent
//     fingerprint. No exemption.
//
// Depth 2 and deeper carry no rule. Called only after encodeBytecode accepted
// the card, so the xpub and the fingerprint are already known to parse.
func checkKeyRules(card Card) error {
	key, err := hdkeychain.NewKeyFromString(card.Xpub)
	if err != nil {
		return errEncodeXpub
	}
	var fp []byte
	if card.Fingerprint != "" {
		if fp, err = hex.DecodeString(card.Fingerprint); err != nil || len(fp) != 4 {
			return errEncodeFP
		}
	}
	fpU32 := func(b []byte) uint32 {
		return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	}
	switch key.Depth() {
	case 0:
		if key.ParentFingerprint() != 0 {
			return errEncodeMasterParentFP
		}
		if fp == nil {
			return nil
		}
		pub, err := key.ECPubKey()
		if err != nil {
			return errEncodeXpub
		}
		own := btcaddr.Hash160(pub.SerializeCompressed())[:4]
		if bytes.Equal(fp, own) {
			return nil
		}
		zeroOK := bytes.Equal(key.ChainCode(), make([]byte, 32)) && fpU32(fp) == 0
		if !zeroOK {
			return errEncodeMasterFP
		}
	case 1:
		if fp != nil && fpU32(fp) != key.ParentFingerprint() {
			return errEncodeOriginParentFP
		}
	}
	return nil
}

// DerivedChunkSetID is the SPEC "device-csid-warning" Contract 1 export: the
// chunk_set_id that card's OWN CONTENT computes to, independent of whatever
// chunk_set_id the wire header of the strings it was decoded from happens to
// declare -- top20(encodeBytecode(card)), a thin wrapper over the encoder's
// ALREADY-FACTORED bytecode builder (Encode itself is untouched: Encode is
// still the two-line composition at :39-45).
//
// This is the HOST OPERAND, matching
// crates/me-cli/src/csid_warn.rs's derived_chunk_set_id(card) exactly:
// derive_chunk_set_id(encode_bytecode(card)) -- the canonical RE-ENCODE of an
// already-decoded card, not a re-derivation from the raw reassembled wire
// bytes (a foreign encoder whose canonicalization drifts would otherwise
// stamp an id consistent with its own bytes; only the re-encode route
// detects that drift). A caller compares this against the DECLARED id off
// the wire header (mk.ParseHeader's ChunkSetID / Header.ChunkSetID) to
// detect a card whose chunk_set_id was pinned rather than derived (e.g. `mk
// encode --chunk-set-id ...`).
func DerivedChunkSetID(card Card) (uint32, error) {
	bytecode, err := encodeBytecode(card)
	if err != nil {
		return 0, err
	}
	return top20(bytecode), nil
}

// encodeBytecode builds the bytecode body (the inverse of decodeBytecode):
//
//	header(1) | [count(1) | ties(4*N) iff header&0x02] | [fp(4) iff header&0x04] | path | compact73
//
// The ties are written ascending and each once (F4), however the card lists them.
func encodeBytecode(card Card) ([]byte, error) {
	ties := sortedTies(card.WalletTies)
	if len(ties) > 0xff {
		return nil, fmt.Errorf("mk1: a card can name at most 255 wallets, not %d", len(ties))
	}

	// Resolve the path string to raw components (hardened bit included).
	comps, err := resolvePath(card.Path)
	if err != nil {
		return nil, err
	}

	// Build compact-73 from the xpub, validating the depth/child invariant.
	compact, err := compactFromXpub(card.Xpub, comps)
	if err != nil {
		return nil, err
	}

	// FIX-sh-mk-encode-network (bh-sh-I10, T36): the network comes from the
	// xpub version; a non-empty Card.Network that disagrees is refused.
	if card.Network != "" && card.Network != networkOfVersion(compact[0:4]) {
		return nil, errEncodeNetwork
	}

	// Header byte: the version in the top five bits; fingerprint flag (bit 2) iff
	// a fingerprint is present; tie flag (bit 1) iff the card names a wallet. The
	// reserved bit is zero.
	var fp []byte
	hdr := byte(mkVersion << 3)
	if len(ties) > 0 {
		hdr |= tieFlagMask
	}
	if card.Fingerprint != "" {
		fp, err = hex.DecodeString(card.Fingerprint)
		if err != nil || len(fp) != 4 {
			return nil, errEncodeFP
		}
		hdr |= fingerprintFlagMask
	}

	var pathBytes []byte
	if card.ShortPath {
		var ok bool
		if pathBytes, ok = encodeShortPath(comps); !ok {
			return nil, errNoShortPath
		}
	} else if pathBytes, err = encodePath(comps); err != nil {
		return nil, err
	}

	out := make([]byte, 0, 2+4*len(ties)+len(fp)+len(pathBytes)+xpubCompactBytes)
	out = append(out, hdr)
	if len(ties) > 0 {
		out = append(out, byte(len(ties)))
	}
	for _, t := range ties {
		out = append(out, t[:]...)
	}
	out = append(out, fp...) // empty when no fingerprint
	out = append(out, pathBytes...)
	out = append(out, compact...)
	return out, nil
}

// resolvePath parses a path string ("m/84'/0'/0'") into raw uint32 components
// with the hardened bit set as appropriate. "m" (depth 0) yields an empty slice.
func resolvePath(path string) ([]uint32, error) {
	p, err := bip32.ParsePath(path)
	if err != nil {
		return nil, errEncodePath
	}
	if len(p) > maxPathComponents {
		return nil, errPathTooDeep
	}
	return []uint32(p), nil
}

// compactFromXpub parses the base58 account xpub and serializes the 73-byte
// compact form: version(4) | parentFP(4) | chainCode(32) | compressedPubKey(33).
// It enforces the encode invariant: the xpub's depth equals len(comps) AND the
// xpub's child number equals the terminal path component (raw, hardened bit
// included). Public-only — never touches a private key.
func compactFromXpub(xpub string, comps []uint32) ([]byte, error) {
	key, err := hdkeychain.NewKeyFromString(xpub)
	if err != nil {
		return nil, errEncodeXpub
	}
	if key.IsPrivate() {
		// Defensive: Encode must never serialize private material.
		return nil, errEncodeXpub
	}
	// Depth/child invariant.
	if int(key.Depth()) != len(comps) {
		return nil, errEncodeInvariant
	}
	if len(comps) > 0 {
		if key.ChildIndex() != comps[len(comps)-1] {
			return nil, errEncodeInvariant
		}
	} else if key.ChildIndex() != 0 {
		return nil, errEncodeInvariant
	}

	version := key.Version()
	if len(version) != 4 {
		return nil, errEncodeXpub
	}
	// Only mainnet/testnet public versions are representable on the wire.
	if networkOfVersion(version) == "" {
		return nil, errEncodeXpub
	}
	chainCode := key.ChainCode() // returns a copy
	if len(chainCode) != 32 {
		return nil, errEncodeXpub
	}
	pub, err := key.ECPubKey()
	if err != nil {
		return nil, errEncodeXpub
	}
	pubBytes := pub.SerializeCompressed()
	if len(pubBytes) != 33 {
		return nil, errEncodeXpub
	}

	var parentFP [4]byte
	parentFP[0] = byte(key.ParentFingerprint() >> 24)
	parentFP[1] = byte(key.ParentFingerprint() >> 16)
	parentFP[2] = byte(key.ParentFingerprint() >> 8)
	parentFP[3] = byte(key.ParentFingerprint())

	out := make([]byte, 0, xpubCompactBytes)
	out = append(out, version...)
	out = append(out, parentFP[:]...)
	out = append(out, chainCode...)
	out = append(out, pubBytes...)
	if len(out) != xpubCompactBytes {
		return nil, errEncodeCompact
	}
	return out, nil
}

// encodePath is the inverse of decodePath: a 1-byte standard-table indicator
// for one of the 14 standard paths, else 0xFE + count + LEB128-per-component.
func encodePath(comps []uint32) ([]byte, error) {
	if ind, ok := standardPathIndicator(comps); ok {
		return []byte{ind}, nil
	}
	if len(comps) > maxPathComponents {
		return nil, errPathTooDeep
	}
	out := make([]byte, 0, 2+len(comps)*5)
	out = append(out, explicitPathIndicator)
	out = append(out, byte(len(comps)))
	for _, c := range comps {
		out = appendLEB128(out, c)
	}
	return out, nil
}

// standardPathIndicator returns the standard-table indicator byte for comps if
// it matches one of the 14 standard paths, mirroring the decoder's table.
func standardPathIndicator(comps []uint32) (byte, bool) {
	for ind, p := range standardPaths {
		if len(p) != len(comps) {
			continue
		}
		match := true
		for i := range p {
			if p[i] != comps[i] {
				match = false
				break
			}
		}
		if match {
			return ind, true
		}
	}
	return 0, false
}

// oneByteIndicator returns the byte of the short form that names comps by
// itself, the inverse of oneBytePath.
func oneByteIndicator(comps []uint32) (byte, bool) {
	for i := range 256 {
		if p := oneBytePath(byte(i)); p != nil && slices.Equal(p, comps) {
			return byte(i), true
		}
	}
	return 0, false
}

// encodeShortPath is the short form of comps (mk-codec encode_short_path). A
// path has none when the standard table has it (one byte already), or when the
// two tables of the short form do not name it.
func encodeShortPath(comps []uint32) ([]byte, bool) {
	if _, ok := standardPathIndicator(comps); ok {
		return nil, false
	}
	if ind, ok := oneByteIndicator(comps); ok {
		return []byte{ind}, true
	}
	if len(comps) < 3 {
		return nil, false
	}
	account := comps[2] &^ uint32(hardenedBit)
	// At most one row has these steps, so the order of the map does not show.
	// steps hardens every step, so a path with a step that is not matches none.
	for ind, row := range accountPaths {
		if slices.Equal(row.steps(account), comps) {
			return appendLEB128([]byte{ind}, account), true
		}
	}
	return nil, false
}

// HasShortPath reports whether path has a short form, so that a card at it can
// be written with ShortPath. A path that does not parse has none.
func HasShortPath(path string) bool {
	comps, err := resolvePath(path)
	if err != nil {
		return false
	}
	_, ok := encodeShortPath(comps)
	return ok
}

// appendLEB128 appends the unsigned LEB128 encoding of v (the inverse of
// readLEB128).
func appendLEB128(dst []byte, v uint32) []byte {
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		dst = append(dst, b)
		if v == 0 {
			return dst
		}
	}
}

// encodeChunks splits the bytecode (plus its 4-byte integrity hash) into >= 2
// chunk strings, each with an 8-symbol chunked header and a per-chunk BCH
// checksum. The chunk_set_id is derived deterministically from the bytecode.
func encodeChunks(bytecode []byte) ([]string, error) {
	csid := top20(bytecode)
	sum := sha256.Sum256(bytecode)
	stream := make([]byte, 0, len(bytecode)+crossChunkHashBytes)
	stream = append(stream, bytecode...)
	stream = append(stream, sum[:crossChunkHashBytes]...)

	// Split the stream into <= 53-byte fragments.
	var frags [][]byte
	for off := 0; off < len(stream); off += chunkedFragmentBytes {
		end := off + chunkedFragmentBytes
		if end > len(stream) {
			end = len(stream)
		}
		frags = append(frags, stream[off:end])
	}
	total := len(frags)

	// The chunked header packs total-1 and the chunk index into 5-bit symbols
	// (0..31). maxChunks is 32 today so total-1 and i always fit, but guard
	// against a future limit increase silently wrapping the masked symbols.
	if total > maxChunks {
		return nil, fmt.Errorf("mk: %d chunks exceeds limit of %d", total, maxChunks)
	}

	out := make([]string, total)
	for i, frag := range frags {
		hdr := []byte{
			mkVersion,
			typeChunked,
			byte(csid >> 15 & 0x1f),
			byte(csid >> 10 & 0x1f),
			byte(csid >> 5 & 0x1f),
			byte(csid & 0x1f),
			byte(total-1) & 0x1f, // value-1 on the wire
			byte(i) & 0x1f,       // chunk index, verbatim 0-based
		}
		dataSyms := append(hdr, bytesToFiveBit(frag)...)
		s, err := assembleMK1(dataSyms)
		if err != nil {
			return nil, err
		}
		out[i] = s
	}
	return out, nil
}

// bytesToFiveBit repacks bytes into 5-bit symbols, MSB-first, zero-padding the
// trailing partial group (the inverse of fiveBitToBytes).
func bytesToFiveBit(b []byte) []byte {
	out := make([]byte, 0, (len(b)*8+4)/5)
	var acc uint32
	var bits uint
	for _, v := range b {
		acc = acc<<8 | uint32(v)
		bits += 8
		for bits >= 5 {
			bits -= 5
			out = append(out, byte(acc>>bits&0x1f))
		}
	}
	if bits > 0 {
		// Zero-pad the final partial group on the low bits.
		out = append(out, byte(acc<<(5-bits)&0x1f))
	}
	return out
}

// assembleMK1 renders an mk1 string: "mk1" + each data symbol + the BCH
// checksum symbols. It selects the regular (13-symbol) or long (15-symbol) code
// so the resulting data-part length lands in ValidMK's bracket (regular
// [14,93], long [96,108]); the per-chunk codex32.ValidMK gate proves the
// selection is correct.
func assembleMK1(dataSyms []byte) (string, error) {
	// Decide regular vs long by the resulting data-part length (data syms +
	// checksum syms after "mk1").
	long := len(dataSyms)+mdmkShortSyms > mkRegularMaxLen
	ck, err := codex32.MKChecksumSymbols(dataSyms, long)
	if err != nil {
		return "", err
	}

	buf := make([]byte, 0, 3+len(dataSyms)+len(ck))
	buf = append(buf, "mk1"...)
	for _, s := range dataSyms {
		buf = append(buf, symRune(s))
	}
	for _, s := range ck {
		buf = append(buf, symRune(s))
	}
	return string(buf), nil
}

// top20 derives the deterministic 20-bit chunk_set_id from the bytecode:
// the top 20 bits of SHA-256(bytecode). NO CSPRNG.
func top20(bytecode []byte) uint32 {
	h := sha256.Sum256(bytecode)
	return uint32(h[0])<<12 | uint32(h[1])<<4 | uint32(h[2])>>4
}

const (
	mkRegularMaxLen = 93 // ValidMK regular bracket upper bound (data-part chars)
	mdmkShortSyms   = 13 // regular checksum symbol count
)

// symRune renders a 5-bit symbol (0..31) to its lowercase bech32 character.
const bech32Alphabet = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"

func symRune(s byte) byte {
	return bech32Alphabet[s&0x1f]
}

// sortedTies is a copy of ties, ascending and each once.
func sortedTies(ties [][4]byte) [][4]byte {
	out := slices.Clone(ties)
	slices.SortFunc(out, func(a, b [4]byte) int { return bytes.Compare(a[:], b[:]) })
	return slices.Compact(out)
}
