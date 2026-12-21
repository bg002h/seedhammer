package seal

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"seedhammer.com/codex32"
)

// The v2 titles record (S1b §14.4): one record of a v2 payload's ENCRYPTED
// section, `text:` and the lower-case hex of a titles block. The Rust twin is
// crates/me-cli/src/seal/titles.rs, which is normative; the ten checks, their
// order and their texts are its.

const (
	// titlesPrefix is the five characters every titles record begins with.
	titlesPrefix = "text:"
	// titlesMagic is the block's first line.
	titlesMagic = "refugium-plates 2"
	// titlesBlockMax is the largest titles block a legal record holds: a record
	// is at most MaxRecordLen (512) bytes, five of them `text:`, two hex digits
	// per block byte (S1b §14.8).
	titlesBlockMax = (MaxRecordLen - len(titlesPrefix)) / 2
)

// ErrTitles matches every *TitlesError: errors.Is(err, ErrTitles).
var ErrTitles = errors.New("seal: the titles record is refused")

// TitlesError is one of §14.4's ten checks failing. Check is the table's number
// (1 to 10); the other fields are that check's operands. Error is the Rust
// Display text.
type TitlesError struct {
	Check   int
	Line    int    // check 6: the line, counting from 1 (the magic line)
	Index   int    // checks 8 and 10: the seed record, counting from 0
	Titles  int    // check 9
	Secrets int    // check 9
	Title   string // check 10
	Letter  rune   // check 10: the letter of the seed record
}

func (e *TitlesError) Error() string {
	switch e.Check {
	case 1:
		return "the encrypted section holds more than one titles record"
	case 2:
		return "the titles record must be the last record of the encrypted section"
	case 3:
		return "the titles record is not text: followed by lower-case hex of UTF-8"
	case 4:
		return "the titles block must end with a line feed"
	case 5:
		return "the titles block must start with the line " + titlesMagic
	case 6:
		return fmt.Sprintf("titles block line %d is not one of the 59 plate titles", e.Line)
	case 7:
		return "the titles block names no plate"
	case 8:
		return fmt.Sprintf("titles apply only to ms1 entr records; secret record %d (records count from 0) is not one", e.Index)
	case 9:
		return fmt.Sprintf("the titles block names %d plates but the encrypted section holds %d seed records", e.Titles, e.Secrets)
	default:
		return fmt.Sprintf("secret record %d (records count from 0) is titled %s but its seed letter is %c", e.Index, e.Title, e.Letter)
	}
}

// Is makes errors.Is(err, ErrTitles) hold for every titles refusal.
func (e *TitlesError) Is(target error) bool { return target == ErrTitles }

// ms1LetterEntropyHook is called by ms1Letter with its OWN entropy slice, once
// per call in which codex32.DecodeMS1 returned entropy and never otherwise,
// while the slice still holds the secret. nil in production; a test keeps the
// slice and asserts it is zero after ms1Letter returns.
var ms1LetterEntropyHook func([]byte)

// titlesRefusalHook is called on any *TitlesError, after every admitted record
// has been cleared, with the admitted slice itself. nil in production. Open
// returns nil on every error, so this is the test's only way to see that the
// records were wiped.
var titlesRefusalHook func(admitted []AdmittedRecord)

// IsTitle reports whether t is one of the 59 titles of §14.4: the 48 lettered
// forms (`SEED <L>`, `HOT SEED <L>`, `SEED <L>: DEVICE`, L in A..P),
// `ROOT <n>: OFFLINE PC` for n one digit 1-9, `ROOT: OFFLINE PC` and
// `KEEP; DO NOT LOAD`.
func IsTitle(t string) bool {
	if t == "KEEP; DO NOT LOAD" || t == "ROOT: OFFLINE PC" || isRootN(t) {
		return true
	}
	_, ok := TitleLetter(t)
	return ok
}

// isRootN is `ROOT <n>: OFFLINE PC` with n one digit 1-9.
func isRootN(t string) bool {
	rest, ok := strings.CutPrefix(t, "ROOT ")
	if !ok {
		return false
	}
	d, ok := strings.CutSuffix(rest, ": OFFLINE PC")
	return ok && len(d) == 1 && d[0] >= '1' && d[0] <= '9'
}

// TitleLetter is the letter of a lettered title (`SEED <L>`, `HOT SEED <L>` or
// `SEED <L>: DEVICE`, L in A..P). It is false for the 11 unlettered titles and
// for any string that is not a title.
func TitleLetter(t string) (rune, bool) {
	l, ok := strings.CutPrefix(t, "HOT SEED ")
	if !ok {
		l, ok = strings.CutPrefix(t, "SEED ")
		if !ok {
			return 0, false
		}
		l = strings.TrimSuffix(l, ": DEVICE")
	}
	if len(l) != 1 || l[0] < 'A' || l[0] > 'P' {
		return 0, false
	}
	return rune(l[0]), true
}

// ms1Letter is the letter of a seed record (§14.4): 'A' plus the top four bits
// of the first entropy byte of an unshared ms1 entr string. It is false for
// anything else: a non-ms1, a share, a plain BIP-93 seed, a payload whose
// prefix is not 0x00.
//
// The threshold digit, the share index and the id (compared case-insensitively,
// codex32.ParsePrefix) are tested BEFORE codex32.DecodeMS1, so a share is never
// decoded. The entropy slice DecodeMS1 returns is a seed: it is cleared before
// this returns, on every path, before the next record is examined or any
// refusal is shown (s1b-r2-letter-check-materialise). LIVE, as everywhere in
// this package: the string copy codex32 needs (F-88).
func ms1Letter(rec []byte) (rune, bool) {
	s := string(rec)
	c, err := codex32.New(s)
	if err != nil {
		return 0, false
	}
	f, err := codex32.ParsePrefix(s)
	if err != nil {
		return 0, false
	}
	if !strings.EqualFold(f.HRP, "ms") ||
		!f.ThresholdKnown || f.Threshold != 0 ||
		!f.Unshared ||
		!f.IdentifierKnown || !strings.EqualFold(f.Identifier, "entr") {
		return 0, false
	}
	prefix, _, entropy, err := codex32.DecodeMS1(c)
	if err != nil {
		return 0, false
	}
	defer clear(entropy)
	if ms1LetterEntropyHook != nil {
		ms1LetterEntropyHook(entropy)
	}
	if prefix != 0 || len(entropy) == 0 {
		return 0, false
	}
	return 'A' + rune(entropy[0]>>4), true
}

// isSeedClass is §14.4's "seed record": a codex32 secret or a BIP-39 mnemonic.
// A titles record and an md1/mk1 record are not.
func isSeedClass(c Classification) bool {
	return c == ClassCodex32Secret || c == ClassMnemonic
}

// checkTitles runs §14.4's ten checks over a v2 encrypted section. recs are the
// section's records (the titles record included, wherever it is); admitted are
// the records that passed the per-record pass, in order, the titles record
// excluded. It returns (nil, nil) when the section holds no titles record
// (legal: STOP-1) and the title strings otherwise. The titles block is decoded
// into a fixed buffer, which is not secret and is cleared before return.
func checkTitles(recs [][]byte, admitted []AdmittedRecord) ([]string, *TitlesError) {
	first, n := -1, 0
	for i, r := range recs {
		if bytes.HasPrefix(r, []byte(titlesPrefix)) {
			if first < 0 {
				first = i
			}
			n++
		}
	}
	if first < 0 {
		return nil, nil
	}
	// 1.
	if n > 1 {
		return nil, &TitlesError{Check: 1}
	}
	// 2.
	if first != len(recs)-1 {
		return nil, &TitlesError{Check: 2}
	}
	// 3. An even number, at least 2, of lower-case hex digits that are UTF-8.
	digits := recs[first][len(titlesPrefix):]
	if len(digits) < 2 || len(digits)%2 != 0 || len(digits)/2 > titlesBlockMax {
		return nil, &TitlesError{Check: 3}
	}
	var buf [titlesBlockMax]byte
	defer clear(buf[:])
	block := buf[:len(digits)/2]
	for i := range block {
		hi, ok1 := hexNibble(digits[2*i])
		lo, ok2 := hexNibble(digits[2*i+1])
		if !ok1 || !ok2 {
			return nil, &TitlesError{Check: 3}
		}
		block[i] = hi<<4 | lo
	}
	if !utf8.Valid(block) {
		return nil, &TitlesError{Check: 3}
	}
	// 4.
	if block[len(block)-1] != '\n' {
		return nil, &TitlesError{Check: 4}
	}
	body := block[:len(block)-1]
	// 5. Line 1 is the magic.
	line, rest, more := bytes.Cut(body, []byte{'\n'})
	if string(line) != titlesMagic {
		return nil, &TitlesError{Check: 5}
	}
	// 6. Every later line is `title ` and one of the 59. `n` counts from 1, the
	// magic line being 1.
	var titles []string
	for lineNo := 2; more; lineNo++ {
		line, rest, more = bytes.Cut(rest, []byte{'\n'})
		t, ok := strings.CutPrefix(string(line), "title ")
		if !ok || !IsTitle(t) {
			return nil, &TitlesError{Check: 6, Line: lineNo}
		}
		titles = append(titles, t)
	}
	// 7.
	if len(titles) == 0 {
		return nil, &TitlesError{Check: 7}
	}
	// 8. Every seed record is an ms1 entr string. The letter of each is kept; the
	// entropy behind it is already cleared (ms1Letter).
	letters := make([]rune, 0, len(admitted))
	for _, r := range admitted {
		if !isSeedClass(r.Class) {
			continue
		}
		l, ok := rune(0), false
		if r.Class == ClassCodex32Secret {
			l, ok = ms1Letter(r.Record)
		}
		if !ok {
			return nil, &TitlesError{Check: 8, Index: len(letters)}
		}
		letters = append(letters, l)
	}
	// 9.
	if len(titles) != len(letters) {
		return nil, &TitlesError{Check: 9, Titles: len(titles), Secrets: len(letters)}
	}
	// 10. `KEEP; DO NOT LOAD` and the ROOT titles are not lettered, so unchecked.
	for i, t := range titles {
		if tl, ok := TitleLetter(t); ok && tl != letters[i] {
			return nil, &TitlesError{Check: 10, Index: i, Title: t, Letter: letters[i]}
		}
	}
	return titles, nil
}

func hexNibble(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	}
	return 0, false
}
