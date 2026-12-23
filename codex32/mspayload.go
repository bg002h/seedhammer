package codex32

import (
	"errors"
	"fmt"
	"strings"
)

// m-format ms1 payload prefix bytes (ms-codec consts.rs:17,39). The prefix is
// the FIRST byte of the codex32 data payload (Seed()[0]) — NOT the 4-char
// id/Tag, which is "entr" for both entr and mnem secrets.
const (
	msPrefixEntr     = 0x00 // RESERVED_PREFIX: payload = [0x00][entropy]
	msPrefixMnem     = 0x02 // MNEM_PREFIX:     payload = [0x02][language][entropy]
	msPrefixPreimage = 0x03 // PREIMAGE_PREFIX: payload = [0x03][32-byte hashlock preimage] (SPEC_ms_hashlock §1)
	msMaxLanguage    = 9    // MNEM_LANGUAGE_NAMES indices 0..9
)

var (
	errMSBadPrefix   = errors.New("codex32: not an m-format secret payload")
	errMSBadLanguage = errors.New("codex32: invalid mnem wordlist language")
	errMSBadLength   = errors.New("codex32: invalid entropy length")
)

// MSLanguageNames are the BIP-39 wordlist names indexed by the mnem language
// byte (ms-codec consts.rs:47-58).
var MSLanguageNames = [10]string{
	"English", "Japanese", "Korean", "Spanish",
	"Chinese (Simplified)", "Chinese (Traditional)",
	"French", "Italian", "Czech", "Portuguese",
}

// MSVersionError refuses an ms1 card of a version this release does not read.
type MSVersionError struct{ Got int }

func (e *MSVersionError) Error() string {
	return fmt.Sprintf("ms1 version %d is not one this release reads (it reads 0)", e.Got)
}

// MSKindError refuses an ms1 card of a kind this release does not read.
type MSKindError struct{ Got int }

func (e *MSKindError) Error() string {
	return fmt.Sprintf("ms1 kind %d is not one this release reads (it reads 0, 2, 3)", e.Got)
}

// CheckMS1 refuses an m-format card of another version or kind. The first
// content byte of an unshared string under the id `entr` or `hash` is
// version:5, kind:3. A share, any other id and an empty payload are not such a
// card and pass.
func CheckMS1(s String) error {
	f, err := ParsePrefix(s.String())
	if err != nil || !f.Unshared {
		return nil
	}
	if id, _, _ := s.Split(); !strings.EqualFold(id, "entr") && !strings.EqualFold(id, "hash") {
		return nil
	}
	d := s.Seed()
	if len(d) == 0 {
		return nil
	}
	if v := int(d[0] >> 3); v != 0 {
		return &MSVersionError{Got: v}
	}
	switch k := int(d[0] & 7); k {
	case msPrefixEntr, msPrefixMnem, msPrefixPreimage:
		return nil
	default:
		return &MSKindError{Got: k}
	}
}

// DecodeMS1 decodes the m-format ms1 secret payload from a New-valid, UNSHARED
// codex32 string: prefix = Seed()[0] (msPrefixEntr/msPrefixMnem); for mnem,
// language = Seed()[1] (0..9); entropy = the remaining 16/20/24/28/32 bytes.
// language is 0 for entr. Deterministic; the returned entropy is SECRET (caller
// scrubs). Callers MUST pass only the unshared secret — a K-of-N share carries
// an SSS-evaluated point, not an m-format payload, and yields errMSBadPrefix/Length.
func DecodeMS1(s String) (prefix, language int, entropy []byte, err error) {
	if err := CheckMS1(s); err != nil {
		return 0, 0, nil, err
	}
	data := s.Seed()
	if len(data) < 2 {
		return 0, 0, nil, errMSBadPrefix
	}
	switch data[0] {
	case msPrefixEntr:
		prefix, language, entropy = msPrefixEntr, 0, data[1:]
	case msPrefixMnem:
		if len(data) < 3 {
			return 0, 0, nil, errMSBadLength
		}
		language = int(data[1])
		if language > msMaxLanguage {
			return 0, 0, nil, errMSBadLanguage
		}
		prefix, entropy = msPrefixMnem, data[2:]
	default:
		return 0, 0, nil, errMSBadPrefix
	}
	switch len(entropy) {
	case 16, 20, 24, 28, 32:
	default:
		return 0, 0, nil, errMSBadLength
	}
	return prefix, language, entropy, nil
}

// IsPreimage reports whether a New-valid string carries the m-format HASHLOCK
// PREIMAGE kind (SPEC_ms_hashlock §1: payload = [0x03][32 bytes], id `hash`).
//
// H0 (SPEC_ms_hashlock §9): such a string is INERT on this device — never a
// codex32 SECRET and no class of its own — because every path that admits
// ClassCodex32Secret ends at backup.EngraveSeedString, and a hashlock
// preimage is not a seed: engraved as one it exposes a spend secret as a
// backup. DecodeMS1 is deliberately unchanged and still refuses the prefix.
// (This header used to end "the device learns to USE a preimage in stage H2,
// not here", which H6 makes false in its second half: H2 taught the device to
// USE one and H6 to CUT one -- EncodeMS1Preimage at codex32/msencode.go:48,
// IsPreimagePlate at :145 of this file, backup.EngraveHashlock. None of that
// runs through IsPreimage, whose answer is still "not a seed".)
//
// The question is "is this a preimage SINGLE", not "does some byte equal 3":
// the check is singles-only (§1 rule 2 -- a share's data part is an SSS
// point, and its first byte is whatever the polynomial gave it), and the
// preimage payload is exactly [0x03][32 bytes]. The id is NOT consulted: the
// kind is the prefix byte (§1), a 0x03 single under any other id is a
// mismatch the host refuses, and it is not a seed either way.
//
// THE COLLISION, stated plainly (post-implementation review I-1). A plain
// BIP-93 33-byte seed that begins 0x03 is indistinguishable from a preimage
// plate -- same width, same prefix byte, and the id is not consulted -- and
// IS REFUSED. Roughly 1 in 256 of 33-byte seeds. The 16-, 20-, 24-, 28- and
// 32-byte seeds are untouched under every id but `hash` (F-503: see
// IsPreimageKind), and so is every share. That is accepted, not
// overlooked: the constellation profile pins a 33-byte payload to a kind
// byte, `me` refuses the identical string (ms-codec 0.7 at the prefix gate,
// 0.8 as a TagKindMismatch), so this is CONVERGENCE with the Rust primary
// rather than a device narrowing; and the alternative -- keying on the id
// `hash` -- would engrave a MISTAGGED REAL PREIMAGE as a seed. A refusal
// costs a re-encode; a wrong cut exposes a spend secret. Pinned by the seam
// corpus row bip93-plain-33-byte-payload-0x03 in both repos.
//
// Reads the prefix fields and one payload byte; nothing new is retained.
func IsPreimage(s String) bool {
	f, err := ParsePrefix(s.String())
	if err != nil || !f.Unshared {
		return false
	}
	d := s.Seed()
	return len(d) == 33 && d[0] == msPrefixPreimage
}

// IsPreimageKind is the KIND alone: an unshared string whose first payload
// byte is the preimage prefix 0x03, at ANY payload length. It is wider than
// IsPreimage (which also requires the 33-byte plate width) and narrower than
// nothing else: a share is never of any kind, because a share's bytes are SSS
// points and its first byte says nothing about the secret's kind.
//
// F-503 (operator ruling 2026-09-06). ms-codec's dispatch_payload reads the
// first payload byte as the kind at every width, so a 0x03 payload of the
// wrong length is `PreimageLengthMismatch` -- refused, never a seed. This
// device deliberately stays BIP-93-wide for every id but one: under the
// preimage id `hash`, sysw.isStrictMs1 treats this kind as inert at every
// length, so a damaged or hand-built plate (a 17-byte payload under `hash`,
// 50 characters) is ClassUnknown instead of a seed. Under any OTHER id the
// 16-, 20-, 24-, 28- and 32-byte seeds beginning 0x03 stay seeds, as the seam
// corpus row bip93-plain-payload-0x03 pins; the id is what keeps H0's
// argument above intact.
//
// Reads the prefix fields and one payload byte; nothing new is retained.
func IsPreimageKind(s String) bool {
	f, err := ParsePrefix(s.String())
	if err != nil || !f.Unshared {
		return false
	}
	d := s.Seed()
	return len(d) > 0 && d[0] == msPrefixPreimage
}

// DecodeMS1Preimage decodes the m-format HASHLOCK PREIMAGE kind (SPEC_ms_hashlock
// §1: payload = [0x03][32 bytes]) from a New-valid string: ONLY an unshared
// single whose data is exactly 33 bytes beginning 0x03 -- the shape IsPreimage
// tests. Every other input is refused with the same errors DecodeMS1 uses:
// errMSBadPrefix for a wrong first byte or a SHARE, errMSBadLength for an
// unshared 0x03 payload that is not 33 bytes.
//
// DecodeMS1 is deliberately NOT taught this kind (r2 review C-2): its five callers
// all treat the result as a SEED. The returned preimage is SECRET; the caller
// scrubs. No screen calls this in stage H2.
func DecodeMS1Preimage(s String) (preimage [32]byte, err error) {
	if err := CheckMS1(s); err != nil {
		return preimage, err
	}
	f, perr := ParsePrefix(s.String())
	if perr != nil || !f.Unshared {
		return preimage, errMSBadPrefix
	}
	d := s.Seed()
	if len(d) == 0 || d[0] != msPrefixPreimage {
		return preimage, errMSBadPrefix
	}
	if len(d) != 1+32 {
		return preimage, errMSBadLength
	}
	copy(preimage[:], d[1:])
	return preimage, nil
}

// IsPreimagePlate is IsPreimage PLUS the id `hash` (SPEC_ms_hashlock §1 rule 2,
// ruling L14). H0's kind-byte rule is unchanged and still governs INERTNESS
// everywhere else; this narrower predicate governs ADMISSION to a flow that
// ENGRAVES.
//
// The two predicates differ because H6 inverts the consequence of a false
// positive. Under H0 a false positive was a REFUSAL — "a refusal costs a
// re-encode; a wrong cut exposes a spend secret", which is why IsPreimage does
// not consult the id. On the H6 admission path a false positive routes a string
// INTO a flow that engraves it under a band reading NOT A SEED, so a plain
// BIP-93 33-byte secret beginning 0x03 — roughly 1 in 256 of them — must not
// arrive. Hence the id.
func IsPreimagePlate(s String) bool {
	if !IsPreimage(s) {
		return false
	}
	id, _, _ := s.Split()
	return id == "hash"
}
