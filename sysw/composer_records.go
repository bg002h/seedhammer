package sysw

// The wallet-policy composer's three payload record classes -- key:, hash:,
// now: -- ported predicate by predicate from the host's
// crates/me-cli/src/sysw/composer_records.rs (SPEC_wallet_policy_composer.md
// §6a) and measured against the vendored record_class_vectors.json (§12 item 8:
// "classifies identically on the host and on the device").
//
// The device parses and classifies; it prints no §8n line (that is host copy)
// and leaves a malformed record inert. The hex rule is this file's own, like
// the host's, so the port stays one unit rather than inheriting record.go's
// history through a shared helper.

import (
	"bytes"
	"encoding/hex"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip32"
	"seedhammer.com/hashlock"
	"seedhammer.com/md"
)

const (
	KeyPrefix  = "key:"
	HashPrefix = "hash:"
	NowPrefix  = "now:"
	// PhrasePrefix carries a hashlock PHRASE and its method, as
	// `phrase:<hex of "<method>,<phrase>">` -- the now: idiom exactly: hex of a
	// UTF-8 text, one comma, cut on the FIRST comma so the phrase may itself
	// contain commas. RESERVED like the other three, so a phrase: record whose
	// body is not valid lowercase hex is ClassUnknown and refused rather than
	// treated as free text.
	PhrasePrefix = "phrase:"

	composerMaxHeight  uint64 = 499_999_999
	composerMaxSeconds uint64 = 2_147_483_647
)

var (
	ErrKeyRecord = errors.New("sysw: key: needs [fingerprint/path]xpub with an origin")
	// ErrHashRecord is the body failing its rule under a KNOWN kind. The §8n
	// line names that kind's own width -- told "must be exactly 64 hex
	// characters", a ripemd160 record given 64 hex learns nothing.
	//
	// It carries the kind, unlike ErrPhraseRecord which is deliberately one
	// error: a digest is PUBLIC and a phrase is not.
	ErrHashRecord = errors.New("sysw: hash: body is not that kind's width in lowercase hex")
	// ErrHashKind is the TOKEN itself being unknown or wrongly cased. Its own
	// error, never a fallback to sha256: reading hash:sha512:<hex> AS sha256
	// composes a wallet nobody can spend, silently, which is what §6's
	// fail-closed paragraph rules out.
	ErrHashKind  = errors.New("sysw: hash: unknown hash kind")
	ErrNowRecord = errors.New("sysw: now: must be <seconds>[,<height>] in range")
	// ErrPhraseRecord covers every failure of the phrase: body -- not hex, not
	// UTF-8, no comma, an unknown method selector, or a phrase the rule
	// refuses. One error, one §8n line, exactly as the other three have.
	ErrPhraseRecord = errors.New("sysw: phrase: must be <method>,<phrase> with method hardened or sha256")
)

// HashlockMethod is the method SELECTOR a phrase: record carries. The wire
// carries a selector and the PLATE carries the method DEFINITION (H6 §8.6), and
// the difference is deliberate: a wire record is read by a tool that already
// knows the parameter set, while a plate is read by a person who may have
// neither the tool nor this firmware.
type HashlockMethod int

const (
	// HashlockHardened is `hardened`: PBKDF2-HMAC-SHA256 over the phrase
	// (hashlock.PreimageHardened, 100,000 iterations, salt "ms-hashlock-v1").
	HashlockHardened HashlockMethod = iota
	// HashlockSHA256 is `sha256`: a single SHA-256 of the phrase.
	HashlockSHA256
)

func (m HashlockMethod) String() string {
	if m == HashlockSHA256 {
		return "sha256"
	}
	return "hardened"
}

// PhraseRecord is a parsed phrase: record. Phrase is SECRET and is bytes so
// that it can be wiped: the record owns it, and the caller calls Wipe when it
// is done (or hands the slice to an owner that wipes it).
type PhraseRecord struct {
	Method HashlockMethod
	Phrase []byte
}

// Wipe zeroes the phrase and drops it.
func (r *PhraseRecord) Wipe() {
	clear(r.Phrase)
	r.Phrase = nil
}

// KeyRecord is a parsed key: record.
type KeyRecord struct {
	Fingerprint [4]byte
	Origin      bip32.Path
	Xpub        string
	Text        string
}

// NowRecord is a parsed now: record -- a LOWER BOUND on the present that the
// device echoes and never encodes (C24).
type NowRecord struct {
	Seconds   uint32
	Height    uint32
	HasHeight bool
}

// IsComposerRecord reports whether the record carries one of the three
// prefixes, well-formed or not (a malformed one is still OURS: refused, never
// passed to the sniffers).
func IsComposerRecord(record string) bool {
	return strings.HasPrefix(record, KeyPrefix) || strings.HasPrefix(record, HashPrefix) ||
		strings.HasPrefix(record, NowPrefix) || strings.HasPrefix(record, PhrasePrefix)
}

func classifyComposer(record string) Class {
	switch {
	case strings.HasPrefix(record, KeyPrefix):
		if _, err := ParseKeyRecord(record); err == nil {
			return ClassKey
		}
	case strings.HasPrefix(record, HashPrefix):
		if _, err := ParseHashRecord(record); err == nil {
			return ClassHash
		}
	case strings.HasPrefix(record, NowPrefix):
		if _, err := ParseNowRecord(record); err == nil {
			return ClassNow
		}
	case strings.HasPrefix(record, PhrasePrefix):
		// Parsed only to be judged: the phrase is wiped before it is dropped.
		rec, err := ParsePhraseRecord(record)
		rec.Wipe()
		if err == nil {
			return ClassPhrase
		}
	}
	return ClassUnknown
}

// ParsePhraseRecord: hex of "<method>,<phrase>", cut on the FIRST comma.
//
// The order of the checks is the host's and is not decorative: hex, UTF-8,
// a comma, the method selector, then the phrase rule of SPEC_ms_hashlock §4.3
// in ITS host order (empty, printable ASCII, ms1-shaped, the 100-character cap,
// 64 hex). hashlock.ValidatePhrase is that rule and is called here rather than
// re-spelled, so the record parser and the keyboard cannot disagree about what
// a phrase is.
//
// CUT ON THE FIRST COMMA, never the last: a phrase may contain commas, and
// cutting on the last would take everything after the final comma as the phrase
// and derive a different preimage from the one the host packed.
func ParsePhraseRecord(record string) (PhraseRecord, error) {
	body, ok := strings.CutPrefix(record, PhrasePrefix)
	if !ok {
		return PhraseRecord{}, ErrPhraseRecord
	}
	b, ok := unhexLower(body)
	// The decoded buffer holds the phrase: wiped on EVERY return, including
	// the refusals below. The returned phrase is a copy the record owns.
	defer clear(b)
	if !ok || !utf8.Valid(b) {
		return PhraseRecord{}, ErrPhraseRecord
	}
	comma := bytes.IndexByte(b, ',')
	if comma < 0 {
		return PhraseRecord{}, ErrPhraseRecord
	}
	phrase := b[comma+1:]
	var method HashlockMethod
	switch string(b[:comma]) {
	case "hardened":
		method = HashlockHardened
	case "sha256":
		method = HashlockSHA256
	default:
		return PhraseRecord{}, ErrPhraseRecord
	}
	if err := hashlock.ValidatePhrase(phrase); err != nil {
		return PhraseRecord{}, ErrPhraseRecord
	}
	// THE WIRE STILL REFUSES A DIGEST-SHAPED PHRASE, and this is deliberate
	// lockstep rather than an oversight (F-539, F-546).
	//
	// F-546, 2026-09-16: the pin IS bumped, so this block is gone.
	//
	// A digest-shaped phrase is an ADVISORY on the typed screen -- warn and
	// confirm, never refuse (operator ruling 2026-09-16, F-539). That changed
	// ms-codec's `validate_phrase`, the Rust primary, and this parser refused
	// it only for as long as `me-cli` pinned an ms-codec that predated the
	// change. Its contract is to classify exactly as the host does, and the
	// host now admits this record: `phrase-64-hex` is `Phrase`, not `Unknown`.
	//
	// The vendored `sysw/testdata/record_class_vectors.json` moved in the same
	// commit, which is what the lockstep fixture exists to force -- the device
	// must never admit a record the host calls malformed, or refuse one it
	// accepts.
	return PhraseRecord{Method: method, Phrase: bytes.Clone(phrase)}, nil
}

// PhraseRecordString builds a phrase: record. The text is NOT validated here;
// ParsePhraseRecord is the gate, so a test can build a malformed record on
// purpose. The returned string is SECRET.
func PhraseRecordString(method HashlockMethod, phrase string) string {
	return PhrasePrefix + hex.EncodeToString([]byte(method.String()+","+phrase))
}

// unhexLower is the host's unhex_lower: even length, every character in
// [0-9a-f]. Uppercase is refused, not folded (§6.6 hashes the wire spelling).
func unhexLower(s string) ([]byte, bool) {
	if len(s)%2 != 0 {
		return nil, false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return nil, false
		}
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return nil, false
	}
	return b, true
}

// ParseHashRecord parses `hash: [<kind>:] <hex>` (SPEC_hashlock_kinds §6), with
// the hex at kind.DigestLen()*2 -- 64 for sha256 and hash256, 40 for ripemd160
// and hash160. An ABSENT kind means sha256, which is what keeps every payload
// packed before this cycle byte-identical and is the only form firmware without
// kind support understands.
func ParseHashRecord(record string) (*md.HashLock, error) {
	body, ok := strings.CutPrefix(record, HashPrefix)
	if !ok {
		return nil, ErrHashRecord
	}
	// SPEC_hashlock_kinds §6: `hash: [<kind>:] <hex>`. An ABSENT kind means
	// sha256 -- that is what keeps every payload packed before this cycle
	// byte-identical, and it is the only form firmware without kind support
	// understands.
	//
	// Split on the LAST colon: the body is either <hex> or <kind>:<hex>, and
	// hex contains no colon, so the tail after a colon is always the digest.
	kind := md.KindSha256
	hexBody := body
	if i := strings.LastIndex(body, ":"); i >= 0 {
		k, ok := md.HashKindFromToken(body[:i])
		if !ok {
			return nil, ErrHashKind
		}
		kind, hexBody = k, body[i+1:]
	}
	if len(hexBody) != kind.DigestLen()*2 {
		return nil, ErrHashRecord
	}
	b, ok := unhexLower(hexBody)
	if !ok {
		return nil, ErrHashRecord
	}
	lock, ok := md.NewHashLock(kind, b)
	if !ok {
		return nil, ErrHashRecord
	}
	return lock, nil
}

// HashRecord renders a lock as its §6 record: BARE for sha256, tagged for the
// other three. "Input is liberal, output is conservative" -- an explicit
// hash:sha256: is accepted on input and never emitted, so every payload that
// exists today stays byte-identical.
func HashRecord(h *md.HashLock) string {
	if h.Kind() == md.KindSha256 {
		return HashPrefix + hex.EncodeToString(h.Digest())
	}
	return HashPrefix + h.Kind().Token() + ":" + hex.EncodeToString(h.Digest())
}

// digitsInRange is the host's digits_in_range: ASCII digits only (no sign, no
// blank), at most maxDigits of them and no zero in front, value within [lo, hi].
func digitsInRange(s string, maxDigits int, lo, hi uint64) (uint32, bool) {
	if s == "" || s[0] == '0' || len(s) > maxDigits {
		return 0, false
	}
	var v uint64
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		v = v*10 + uint64(c-'0')
	}
	if v < lo || v > hi {
		return 0, false
	}
	return uint32(v), true
}

// ParseNowRecord: hex of "<seconds>[,<height>]", seconds 1..=2^31-1 (10 digits
// at most), height 1..=499,999,999 (9 digits at most).
func ParseNowRecord(record string) (NowRecord, error) {
	body, ok := strings.CutPrefix(record, NowPrefix)
	if !ok {
		return NowRecord{}, ErrNowRecord
	}
	b, ok := unhexLower(body)
	if !ok || !utf8.Valid(b) {
		return NowRecord{}, ErrNowRecord
	}
	text := string(b)
	secText, heightText, hasHeight := strings.Cut(text, ",")
	secs, ok := digitsInRange(secText, 10, 1, composerMaxSeconds)
	if !ok {
		return NowRecord{}, ErrNowRecord
	}
	out := NowRecord{Seconds: secs}
	if hasHeight {
		h, ok := digitsInRange(heightText, 9, 1, composerMaxHeight)
		if !ok {
			return NowRecord{}, ErrNowRecord
		}
		out.Height, out.HasHeight = h, true
	}
	return out, nil
}

// parseOriginPath is the host's key: path grammar as applied to the text
// between "fp/" and "]": one or more elements, each ASCII digits with an
// optional ' or h hardening marker, no signs, no blanks, no empty element, and
// every index below 2^31. The range check is not decorative: bip32's in-band
// hardening convention spells hardened 0 as 2147483648, so an UNHARDENED
// component written "2147483648" would otherwise be re-read as 0h -- a
// different origin from the one on the record (composer-S2-exec-review-r0 C-1;
// the host refuses it via ChildNumber::from_normal_idx).
func parseOriginPath(s string) (bip32.Path, bool) {
	if s == "" {
		return nil, false
	}
	var out bip32.Path
	for _, el := range strings.Split(s, "/") {
		digits := strings.TrimSuffix(strings.TrimSuffix(el, "'"), "h")
		if len(digits) == len(el) {
			// unhardened: nothing was trimmed
		} else if len(el)-len(digits) != 1 {
			return nil, false
		}
		if digits == "" {
			return nil, false
		}
		var idx uint64
		for i := 0; i < len(digits); i++ {
			if digits[i] < '0' || digits[i] > '9' {
				return nil, false
			}
			idx = idx*10 + uint64(digits[i]-'0')
			if idx >= 1<<31 {
				return nil, false
			}
		}
		v, err := bip32.ParsePathElement(el)
		if err != nil {
			return nil, false
		}
		out = append(out, v)
	}
	return out, true
}

// ParseKeyRecord: hex of "[<8 lowercase hex fp>/<path>]<xpub>" where the xpub
// is a public extended key of depth 3 or 4, the path has as many components as
// the xpub's depth, and its last component is the xpub's own child number.
// The fingerprint, account and interior components are DECLARATIONS nothing
// here can verify (F-217); the mapping review says so.
func ParseKeyRecord(record string) (KeyRecord, error) {
	body, ok := strings.CutPrefix(record, KeyPrefix)
	if !ok {
		return KeyRecord{}, ErrKeyRecord
	}
	b, ok := unhexLower(body)
	if !ok || !utf8.Valid(b) {
		return KeyRecord{}, ErrKeyRecord
	}
	text := string(b)
	rest, ok := strings.CutPrefix(text, "[")
	if !ok {
		return KeyRecord{}, ErrKeyRecord
	}
	originText, xpubText, ok := strings.Cut(rest, "]")
	if !ok {
		return KeyRecord{}, ErrKeyRecord
	}
	fpText, pathText, ok := strings.Cut(originText, "/")
	if !ok {
		return KeyRecord{}, ErrKeyRecord
	}
	fpBytes, ok := unhexLower(fpText)
	if !ok || len(fpBytes) != 4 {
		return KeyRecord{}, ErrKeyRecord
	}
	origin, ok := parseOriginPath(pathText)
	if !ok {
		return KeyRecord{}, ErrKeyRecord
	}
	ek, err := hdkeychain.NewKeyFromString(xpubText)
	if err != nil || ek.IsPrivate() {
		return KeyRecord{}, ErrKeyRecord
	}
	// THE NETWORK IS CHECKED, AND IT IS CHECKED ON THE VERSION BYTES (composer
	// fable review r0 M-6 = lens 1 M-2 = lens 3 M-2). This checked depth and
	// the last child index and never the version, so
	// `[73c5da0a/48'/1'/0'/2']tpub...` parsed, Classify returned ClassKey, the
	// door counted it and seating offered it -- and the consent then printed
	// mainnet bc1q addresses for material derived under coin type 1'. §4f:
	// complex-policy derivation is mainnet-only by construction.
	//
	// ON THE VERSION BYTES, NOT THE "tpub" PREFIX: the prefix is what those
	// bytes base58-encode to, and a check on the string is a check on one
	// spelling of one network's one public version. IsForNet asks the
	// question the wire actually settles.
	//
	// The Rust primary refused it first (mnemonic-engrave 1cbecbfd, the
	// Rust-primary rule), and the shared record_class_vectors table came back
	// with `key-testnet-tpub-valid` retired in place to
	// `key-testnet-tpub-refused-s1`; this is the convergence port, driven by
	// that table.
	if !ek.IsForNet(&chaincfg.MainNetParams) {
		return KeyRecord{}, ErrKeyRecord
	}
	depth := int(ek.Depth())
	if depth != 3 && depth != 4 {
		return KeyRecord{}, ErrKeyRecord
	}
	if len(origin) != depth {
		return KeyRecord{}, ErrKeyRecord
	}
	if origin[len(origin)-1] != ek.ChildIndex() {
		return KeyRecord{}, ErrKeyRecord
	}
	var fp [4]byte
	copy(fp[:], fpBytes)
	return KeyRecord{Fingerprint: fp, Origin: origin, Xpub: xpubText, Text: text}, nil
}
