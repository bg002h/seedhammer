// package bip39 represents and converts bitcoin bip39 mnemonic phrases.
package bip39

//go:generate go run seedhammer.com/cmd/wordlist -pkg bip39

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/pbkdf2"
	"golang.org/x/text/unicode/norm"
)

type Word int

type Mnemonic []Word

type Roll [5]int

const NumWords = Word(len(index))

const wordBits = 11

var ErrInvalidChecksum = errors.New("bip39: invalid checksum")

// DiceToWord converts a dice roll to its bip39 word index. It returns
// false if the roll doesn't have a word defined.
func DiceToWord(roll Roll) (Word, bool) {
	// Map 1-6 to 0-5; fail if out of bounds.
	for i, digit := range roll {
		digit--
		if digit < 0 || 5 < digit {
			return -1, false
		}
		// Last digit is a coin toss.
		if i == len(roll)-1 {
			if digit < 3 {
				digit = 0
			} else {
				digit = 1
			}
		}
		roll[i] = digit
	}
	const rowsPerSubcolumn = 5 * 16
	const rowsPerPage = 13 * 16
	page := roll[0]
	subcol := roll[len(roll)-1]
	row := 0
	exp := 1
	// Compute row from middle dice.
	for i := len(roll) - 1 - 1; i >= 1; i-- {
		row += roll[i] * exp
		exp *= 6
	}
	if row >= rowsPerPage {
		return -1, false
	}
	column := row / rowsPerSubcolumn
	word := column*2*rowsPerSubcolumn + row%rowsPerSubcolumn
	subrows := min((rowsPerPage - column*rowsPerSubcolumn), rowsPerSubcolumn)
	word += subrows * subcol
	word += page * 2 * rowsPerPage
	w := Word(word)
	if !w.valid() {
		return -1, false
	}
	return w, true
}

func LabelFor(w Word) string {
	if !w.valid() {
		return ""
	}
	start := index[w]
	end := uint16(len(words))
	if int(w+1) < len(index) {
		end = index[w+1]
	}
	return words[start:end]
}

func (w Word) valid() bool {
	return w >= 0 && int(w) < len(index)
}

func ClosestWord(word string) (Word, bool) {
	i := sort.Search(len(index), func(i int) bool {
		return LabelFor(Word(i)) >= word
	})
	if i == len(index) {
		return -1, false
	}
	match := LabelFor(Word(i))
	return Word(i), strings.HasPrefix(match, word)
}

// entropyResidueHook hands over each entropy-bearing []byte that splitMnemonic
// and its callers DISCARD, at the moment it is discarded and while it is still
// populated, so a test holds the same backing array and can read it after the
// call returns. nil in production.
//
// Same in-file seam style, and the same reason, as parseWordsHook: every one of
// these buffers is a local that no caller can reach, so without a seam the
// clear() beside it is deletable with the whole suite green.
var entropyResidueHook func(where string, ent []byte)

// validLength reports whether n is a word count BIP-39 defines: 12, 15, 18,
// 21 or 24 (ENT of 128 to 256 bits in steps of 32). FIX-sh-bip39-admission R3.
func validLength(n int) bool {
	return n >= 12 && n <= 24 && n%3 == 0
}

// Valid reports whether the mnemonic has a word count BIP-39 defines and a
// correct checksum.
func (m Mnemonic) Valid() bool {
	if !validLength(len(m)) {
		return false
	}
	// Word is an exported int: refuse a value outside the wordlist before
	// splitMnemonic's arithmetic (a high bit would OR into a neighbour or
	// overflow the padding).
	for _, w := range m {
		if w < 0 || w >= NumWords {
			return false
		}
	}
	ent, _ := splitMnemonic(m)
	if entropyResidueHook != nil {
		entropyResidueHook("Valid.ent", ent)
	}
	last := m[len(m)-1]
	ok := ChecksumWord(ent) == last
	// F-104 item 2. Valid returns a bool and DISCARDS ent -- which is the full
	// seed entropy with the checksum bits removed. This is the highest-count
	// residue on the typed-seed path: LastWordCandidates calls Valid once per
	// candidate word, i.e. 2,048 times over the operator's 11-word prefix on
	// every last-word screen, and seal.Classify calls it on every record of
	// every unlock. Zeroed explicitly rather than by defer because this is the
	// hot loop and the clear is the entire cost; the only paths that skip it
	// are panics, which are fatal on the device anyway.
	clear(ent)
	return ok
}

// FixChecksum returns a copy of the mnemonic with a correct checksum.
// This method defeats the purpose of the bip39 checksum, so it should
// only be used for generating new mnemonics.
func (m Mnemonic) FixChecksum() Mnemonic {
	m2 := make(Mnemonic, len(m))
	copy(m2, m)
	ent, _ := splitMnemonic(m2)
	if entropyResidueHook != nil {
		entropyResidueHook("FixChecksum.ent", ent)
	}
	m2[len(m2)-1] = ChecksumWord(ent)
	// F-104 item 2, the third site of the same discarded buffer: only the
	// checksum WORD survives this call, the entropy it was computed from does
	// not.
	clear(ent)
	return m2
}

// LastWordCandidates returns every word that, placed in the final slot,
// yields a checksum-valid mnemonic given the already-filled earlier words.
// It operates on a copy and does not mutate prefix. It returns nil if
// len(prefix) is not 12, 15, 18, 21 or 24 or if any of the first
// len(prefix)-1 words is unset
// (< 0) or out of range (>= NumWords). Otherwise it returns 8 candidates
// for a 24-word mnemonic and 128 for a 12-word one. The final slot of
// prefix is ignored.
func LastWordCandidates(prefix Mnemonic) []Word {
	if !validLength(len(prefix)) {
		return nil
	}
	for _, w := range prefix[:len(prefix)-1] {
		if w < 0 || w >= NumWords {
			return nil
		}
	}
	m := make(Mnemonic, len(prefix))
	copy(m, prefix)
	defer clear(m)
	if seedWorkHook != nil {
		seedWorkHook(m, nil, nil)
	}
	var cands []Word
	for w := Word(0); w < NumWords; w++ {
		m[len(m)-1] = w
		if m.Valid() {
			cands = append(cands, w)
		}
	}
	return cands
}

// Entropy returns the entropy represented by the mnemonic. It
// panics if the mnemonic is invalid.
func (m Mnemonic) Entropy() []byte {
	if !m.Valid() {
		panic("invalid mnemonic")
	}
	ent, _ := splitMnemonic(m)
	return ent
}

func (m Mnemonic) String() string {
	s := new(strings.Builder)
	for _, w := range m {
		if s.Len() > 0 {
			s.WriteByte(' ')
		}
		s.Write(bytes.ToLower([]byte(LabelFor(w))))
	}
	return s.String()
}

func splitMnemonic(m Mnemonic) (entropy []byte, checksum byte) {
	ent := big.NewInt(0)
	shift11 := big.NewInt(1 << wordBits)
	for _, w := range m {
		ent.Mul(ent, shift11)
		ent.Or(ent, big.NewInt(int64(w)))
	}
	if len(m)%3 != 0 {
		panic("mnemonic length not divisible with 3")
	}
	checkBits := len(m) / 3
	check := big.NewInt(0).And(ent, big.NewInt(1<<checkBits-1)).Int64()
	ent.Div(ent, big.NewInt(1<<checkBits))
	// Pad entropy bytes because BIP39 checksum is sensitive to
	// leading zeros.
	entBits := len(m)*wordBits - checkBits
	raw := ent.Bytes()
	padding := bytes.Repeat([]byte{0}, entBits/8-len(raw))
	entBytes := append(padding, raw...)
	if entropyResidueHook != nil {
		entropyResidueHook("splitMnemonic.raw", raw)
	}
	// F-104 item 2. `raw` is big.Int.Bytes()'s own freshly-allocated copy of
	// the entropy, and the append above always leaves it behind: append copies
	// OUT of raw into padding's array (or a grown one), so the returned slice
	// can never alias it. Unzeroed it is unreachable heap garbage holding the
	// seed entropy, minted once per splitMnemonic -- i.e. ~2,048 times per
	// last-word screen, via Valid.
	//
	// NOT fixed, and not fixable here: `ent`'s own math/big nat holds the same
	// value and math/big exposes no way to zero it. That is the other half of
	// F-104 item 2 and it stays filed as unwipeable.
	clear(raw)
	return entBytes, byte(check)
}

func checksum(entropy []byte) byte {
	h := sha256.New()
	h.Write(entropy)
	check := h.Sum(nil)[0]
	checkBits := len(entropy) / 4
	if checkBits > 8 {
		panic("entropy too long")
	}
	return check >> (8 - checkBits)
}

func ChecksumWord(entropy []byte) Word {
	checkBits := len(entropy) / 4
	last := entropy[len(entropy)-1]
	w := Word(last)<<checkBits | Word(checksum(entropy))
	return w % Word(len(index))
}

// seedWorkHook lets tests retain scratch storage across return. Nil on device.
var seedWorkHook func(Mnemonic, []byte, []byte)

// MnemonicSeed derives the BIP-39 seed. The passphrase is NFKD-normalised by
// golang.org/x/text/unicode/norm, whose Unicode version (15.0.0 in x/text
// v0.37.0, see norm.Version) is older than the Rust primary's
// unicode-normalization (17.0). A character assigned after Unicode 15.0 passes
// through unnormalised here, so a passphrase using one can derive a different
// seed than the Rust tools do. BIP-39 pins no Unicode version
// (design/FIX_sec_sh_passphrase_nfkd.md, R1).
func MnemonicSeed(m Mnemonic, password string) []byte {
	// Allocate once so no partial sentence is abandoned during growth.
	size := len(m)
	for _, w := range m {
		size += len(LabelFor(w))
	}
	sentence := make([]byte, 0, size)
	for i, w := range m {
		// BIP-39 English labels are ASCII.
		label := LabelFor(w)
		for j := 0; j < len(label); j++ {
			b := label[j]
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			sentence = append(sentence, b)
		}
		if i < len(m)-1 {
			sentence = append(sentence, ' ')
		}
	}
	defer clear(sentence)
	salt := seedSalt(password)
	defer clear(salt)
	if seedWorkHook != nil {
		seedWorkHook(nil, sentence, salt)
	}
	return pbkdf2.Key(sentence, salt, 2048, 64, sha512.New)
}

// seedSalt returns "mnemonic" followed by the NFKD form of password, as
// BIP-39 requires. ASCII is its own NFKD form and is copied unchanged.
// Invalid UTF-8 bytes pass through unchanged. No stream-safe U+034F is
// inserted (see appendNFKD).
func seedSalt(password string) []byte {
	salt := append(make([]byte, 0, len("mnemonic")+len(password)), "mnemonic"...)
	for i := 0; i < len(password); i++ {
		if password[i] >= 0x80 {
			return appendNFKD(salt, password)
		}
	}
	return append(salt, password...)
}

// appendNFKD appends the NFKD form of s to dst without the Stream-Safe Text
// Format (UAX #15 s.13) U+034F insertion that norm applies after 30
// non-starters: each rune is decomposed alone (no single decomposition reaches
// 30 non-starters), then each run of non-starters is stably sorted by CCC once,
// when the run ends (sorting after every mark is quadratic).
// Invalid UTF-8 bytes pass through unchanged as starters.
func appendNFKD(dst []byte, s string) []byte {
	// dst is exclusively owned by seedSalt. Erase the old prefix on growth.
	reserve := func(n int) {
		if cap(dst)-len(dst) < n {
			next := make([]byte, len(dst), 2*cap(dst)+n)
			copy(next, dst)
			clear(dst)
			dst = next
		}
	}
	start := len(dst)
	flush := func() {
		if start == len(dst) {
			return
		}
		run := make([]rune, 0, utf8.RuneCount(dst[start:]))
		for b := dst[start:]; len(b) > 0; {
			r, n := utf8.DecodeRune(b)
			run = append(run, r)
			b = b[n:]
		}
		ccc := func(r rune) uint8 {
			var b [utf8.UTFMax]byte
			n := utf8.EncodeRune(b[:], r)
			c := norm.NFD.Properties(b[:n]).CCC()
			clear(b[:])
			return c
		}
		sort.SliceStable(run, func(a, b int) bool { return ccc(run[a]) < ccc(run[b]) })
		dst = dst[:start]
		for _, r := range run {
			dst = utf8.AppendRune(dst, r)
		}
		clear(run)
	}
	var scratch [norm.MaxTransformChunkSize]byte
	defer clear(scratch[:])
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			flush()
			reserve(1)
			dst = append(dst, s[i])
			i++
			start = len(dst)
			continue
		}
		piece := norm.NFKD.AppendString(scratch[:0], s[i:i+n])
		for b := piece; len(b) > 0; {
			d, size := utf8.DecodeRune(b)
			starter := norm.NFD.Properties(b).CCC() == 0
			b = b[size:]
			reserve(size)
			if starter {
				flush()
				dst = utf8.AppendRune(dst, d)
				start = len(dst)
				continue
			}
			dst = utf8.AppendRune(dst, d)
		}
		clear(piece)
		i += n
	}
	flush()
	return dst
}

func New(entropy []byte) Mnemonic {
	if len(entropy) < 16 || 32 < len(entropy) {
		panic("invalid entropy length")
	}
	if len(entropy)%4 != 0 {
		panic("odd entropy length")
	}
	ent := big.NewInt(0).SetBytes(entropy)
	check := checksum(entropy)
	// Shift entropy and append checksum bits.
	checkBits := len(entropy) / 4
	ent.Mul(ent, big.NewInt(1<<checkBits))
	ent.Or(ent, big.NewInt(int64(check)))
	shift11 := big.NewInt(1 << wordBits)
	mask := big.NewInt(0).Add(shift11, big.NewInt(-1))
	w := big.NewInt(0)
	m := make(Mnemonic, (len(entropy)*8+checkBits)/wordBits)
	for i := range m {
		w.And(ent, mask)
		ent.Div(ent, shift11)
		idx := w.Int64()
		m[len(m)-1-i] = Word(idx)
	}
	if !m.Valid() {
		panic("unreachable")
	}
	return m
}

// parseWordsHook hands over Parse's and ParseMnemonic's accumulator at the
// moment it is ALLOCATED, so a test holds the same backing array through every
// exit and can read it afterwards. nil in production.
//
// It exists because the array is otherwise unreachable on exactly the paths
// that matter: Parse returns nil on all three ERROR exits, so there is no
// return value to assert on, and the accumulator is a local. Same in-file seam
// style as gui's unlockPassphraseWordsHook / unlockKeyHook and seal's
// unlockPlaintextHook, all added for the same §11.2 clause.
var parseWordsHook func(Mnemonic)

// English words and their abbreviations contain only ASCII letters.
// Check before uppercasing so Unicode case mappings cannot change the input
// into another spelling. This restriction does not apply to passphrases.
func englishWordLetters[T string | []byte](w T) bool {
	for i := 0; i < len(w); i++ {
		c := w[i]
		if !(('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')) {
			return false
		}
	}
	return len(w) > 0
}

func Parse(buf []byte) (Mnemonic, error) {
	// Preallocated to the maximum the loop below enforces, so append NEVER grows
	// and never orphans a partial copy. A growing Mnemonic leaves the caller's
	// clear() reaching only the LAST array: measured, a 12-word parse orphaned
	// copies holding 1, 2, 4 and 8 words — two thirds of the seed, unreachable
	// to any wipe. Found by the B2a-ii whole-diff review, lens 1 pass 3.
	m := make(Mnemonic, 0, 24)
	if parseWordsHook != nil {
		parseWordsHook(m[:cap(m)])
	}
	// Every ERROR exit zeroes the accumulator before returning nil (lens 7 M2).
	// The reallocation fix above stopped Parse orphaning PARTIAL copies; this
	// stops it orphaning the whole one. The materially interesting exit is
	// ErrInvalidChecksum, where m holds the COMPLETE word list — and
	// seal.Classify calls Parse on every record of BOTH sections, so a
	// mnemonic-shaped record with a bad checksum otherwise leaves a full
	// 12/24-word near-seed on the heap that neither Payload.Wipe nor
	// RecordsResident can reach. Only a non-conforming or attacker-supplied
	// blob gets there, and that payload is then rejected, so the exposure is a
	// REJECTED record and not the operator's own seed — but §10.2.1 explicitly
	// refuses to assume a conforming sealer.
	for w := range bytes.SplitSeq(buf, []byte(" ")) {
		if len(m) == 24 {
			clear(m)
			return nil, fmt.Errorf("bip39: parse: mnemonic too long")
		}
		if !englishWordLetters(w) {
			clear(m)
			return nil, fmt.Errorf("bip39: parse: unknown word at position %d", len(m)+1)
		}
		wu := bytes.ToUpper(w)
		closest, valid := ClosestWord(string(wu))
		if !valid || len(wu) < 3 ||
			!bytes.HasPrefix([]byte(LabelFor(closest)), wu) {
			clear(m)
			return nil, fmt.Errorf("bip39: parse: unknown word at position %d", len(m)+1)
		}
		// FIX-sh-bip39-admission R1 (T35): an abbreviation must name exactly
		// one word. ClosestWord returns the first word in sorted order with
		// this prefix, so it is ambiguous when it is not the word itself and
		// the next word shares the prefix.
		if LabelFor(closest) != string(wu) && int(closest)+1 < len(index) &&
			bytes.HasPrefix([]byte(LabelFor(closest+1)), wu) {
			clear(m)
			return nil, fmt.Errorf("bip39: parse: ambiguous word at position %d", len(m)+1)
		}
		m = append(m, closest)
	}
	if !validLength(len(m)) {
		clear(m)
		return nil, fmt.Errorf("bip39: parse: wrong word count: %d", len(m))
	}
	if !m.Valid() {
		clear(m)
		return nil, ErrInvalidChecksum
	}
	return m, nil
}

func ParseMnemonic(mnemonic string) (Mnemonic, error) {
	words := strings.Split(mnemonic, " ")
	if !validLength(len(words)) {
		return nil, fmt.Errorf("bip39: wrong word count: %d", len(words))
	}
	m := make(Mnemonic, len(words))
	if parseWordsHook != nil {
		parseWordsHook(m)
	}
	for i, w := range words {
		if !englishWordLetters(w) {
			clear(m)
			return nil, fmt.Errorf("bip39: unknown word at position %d", i+1)
		}
		wu := strings.ToUpper(w)
		closest, valid := ClosestWord(wu)
		if !valid || LabelFor(closest) != wu {
			clear(m)
			return nil, fmt.Errorf("bip39: unknown word at position %d", i+1)
		}
		m[i] = closest
	}
	if !m.Valid() {
		clear(m)
		return nil, ErrInvalidChecksum
	}
	return m, nil
}

func RandomWord() Word {
	var u16 [2]byte
	if _, err := rand.Read(u16[:]); err != nil {
		panic(err)
	}
	// Modulo reduction of a random number ok because the reduced
	// range (2^11) divides the full range (2^16). But be paranoid.
	const n = len(index)
	if math.MaxUint16%n != n-1 {
		panic("biased random distribution")
	}
	return Word(binary.BigEndian.Uint16(u16[:])) % Word(n)
}
