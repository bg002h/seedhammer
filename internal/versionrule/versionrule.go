// Package versionrule reads the shared version-rule vector file
// (testdata/version-rule.tsv, SPEC_versioning_v0_1 section 9) for the tests
// of every package that reads a card. The file is a byte-identical copy of
// descriptor-mnemonic's; a row is never edited here.
package versionrule

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
)

// SHA256 is R58's pinned digest of the vector file.
const SHA256 = "0830e6a6f93930ac661bfc46ba0cff49c79c06d3f3ad9f937d83aa4ca3879fed"

// Counts is the number of rows the file has for each format.
var Counts = map[string]int{"md1": 122, "mr1": 114, "mk1": 109, "mt1": 65, "ms1": 57}

// Row is one line of the file.
type Row struct {
	ID, Format, Result string
	Strings            []string
	Sentence           string
	Corrected          []string
}

// Refused reports whether err is the refusal the row asks for: any error for
// an empty sentence, else the sentence itself, which a set reader may put
// "string <i>: " before.
func (r Row) Refused(err error) error {
	if err == nil {
		return fmt.Errorf("read")
	}
	text := err.Error()
	if rest, ok := strings.CutPrefix(text, "string "); ok {
		if i, after, ok := strings.Cut(rest, ": "); ok && strings.Trim(i, "0123456789") == "" {
			text = after
		}
	}
	if r.Sentence != "" && text != r.Sentence {
		return fmt.Errorf("says %q, want %q", err.Error(), r.Sentence)
	}
	return nil
}

// Load reads the rows of one format from the file at path. It fails on a file
// that is not the pinned one, or that holds another number of rows.
func Load(path, format string) ([]Row, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != SHA256 {
		return nil, fmt.Errorf("%s: SHA-256 %s is not the pinned %s", path, got, SHA256)
	}
	var rows []Row
	for _, line := range strings.Split(string(b), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 4 {
			return nil, fmt.Errorf("%s: short row %q", path, line)
		}
		for len(f) < 6 {
			f = append(f, "")
		}
		if f[1] != format {
			continue
		}
		r := Row{ID: f[0], Format: f[1], Result: f[2], Strings: strings.Split(f[3], ","), Sentence: f[4]}
		if f[5] != "" {
			r.Corrected = strings.Split(f[5], ",")
		}
		rows = append(rows, r)
	}
	if len(rows) != Counts[format] {
		return nil, fmt.Errorf("%s: %d rows of %s, want %d", path, len(rows), format, Counts[format])
	}
	return rows, nil
}
