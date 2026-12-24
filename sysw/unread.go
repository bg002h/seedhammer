package sysw

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"seedhammer.com/codex32"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// The faults T1 to T5 of SPEC_versioning_v0_1 as a list of records shows them
// (R49): a repeated string, or another card with the same set id, hides none.
// The strings are grouped by chunk-set id and count, not by their place in the
// list, and each different string counts once: a set is put together from one
// string at each index. This is the device's side of me-cli's card_fault.rs.
//
// A string of a choice that reads as a whole card is never blamed for another
// choice; only the strings that are in no good card carry a fault. A fault that
// can be laid on no string refuses the whole list ([ListFaultError]).

// maxChoices is the most sets read for one chunk-set id (me-cli's
// MAX_CHOICES). Above it none is read ([ManySetsError]).
const maxChoices = 256

// ManySetsError refuses every string of a set id whose strings make more than
// [maxChoices] sets: they are not read.
type ManySetsError struct{ SetID uint32 }

func (e *ManySetsError) Error() string {
	return fmt.Sprintf("too many different strings have the set id %05x to check them: give the strings of one card at a time", e.SetID)
}

// ListFaultError is the fault of a set that can be laid on no string, as each
// of its strings is in a good card. It refuses the whole list.
type ListFaultError struct{ Err error }

func (e *ListFaultError) Error() string { return e.Err.Error() }
func (e *ListFaultError) Unwrap() error { return e.Err }

// MDMKUnread returns, for each record, the refusal that names why its md1 or
// mk1 string is not read, or nil.
func MDMKUnread(records []string) []error {
	out, _ := MDMKRead(records)
	return out
}

// MDMKRead is [MDMKUnread] and, for each record, whether it is a string of a
// choice that reads as a whole card.
func MDMKRead(records []string) (unread []error, whole []bool) {
	unread, whole, _ = mdmkRead(records)
	return unread, whole
}

// MDMKCards returns every card that the records hold whole, as [MDMKRead] reads
// them: two cards of one set id are two cards. The strings are trimmed and in
// lower case ([MDMKString]).
func MDMKCards(records []string) [][]string {
	_, _, cards := mdmkRead(records)
	return cards
}

// MDMKString is the record in the form that [MDMKCards] gives its strings.
func MDMKString(record string) string { return readable(record) }

func mdmkRead(records []string) (unread []error, whole []bool, cards [][]string) {
	out := make([]error, len(records))
	copies := map[string][]int{}
	var order []string
	for i, r := range records {
		s := readable(r)
		if !codex32.ValidMD(s) && !codex32.ValidMK(s) {
			continue
		}
		if _, seen := copies[s]; !seen {
			order = append(order, s)
		}
		copies[s] = append(copies[s], i)
	}
	mark := func(s string, err error) {
		if !unreadByName(err) {
			return
		}
		for _, i := range copies[s] {
			if out[i] == nil {
				out[i] = err
			}
		}
	}

	type key struct {
		card
		count int
	}
	sets := map[key]map[int][]string{}
	var keys []key
	for _, s := range order {
		// The fault one string shows by itself.
		if err := cardError(s); unreadByName(err) {
			mark(s, err)
			continue
		}
		c, count, ok := cardKeyOf(s)
		if !ok {
			continue
		}
		if !c.chunked {
			err := decodeSet(c, []string{s})
			if err == nil {
				cards = append(cards, []string{s})
			}
			mark(s, err)
			continue
		}
		k := key{c, count}
		if sets[k] == nil {
			sets[k] = map[int][]string{}
			keys = append(keys, k)
		}
		index := mdmkChunkIndex(s)
		sets[k][index] = append(sets[k][index], s)
	}
	sort.Slice(keys, func(a, b int) bool {
		x, y := keys[a], keys[b]
		if x.hrp != y.hrp {
			return x.hrp < y.hrp
		}
		if x.csid != y.csid {
			return x.csid < y.csid
		}
		return x.count < y.count
	})
	// The sets that the strings of each set id make, over all its counts.
	made := map[card]int{}
	for _, k := range keys {
		if at, ok := byIndex(sets[k], k.count); ok {
			made[k.card] += setCount(at)
		}
	}
	good := map[string]bool{}
	type fault struct {
		set []string
		err error
	}
	var faults []fault
	for _, k := range keys {
		if made[k.card] > maxChoices {
			err := &ManySetsError{SetID: k.csid}
			for index := range k.count {
				for _, s := range sets[k][index] {
					mark(s, err)
				}
			}
			continue
		}
		at, ok := byIndex(sets[k], k.count)
		if !ok {
			continue
		}
		choices(at, func(set []string) {
			switch err := decodeSet(k.card, set); {
			case err == nil:
				cards = append(cards, slices.Clone(set))
				for _, s := range set {
					good[s] = true
				}
			case unreadByName(err):
				faults = append(faults, fault{slices.Clone(set), err})
			}
		})
	}
	var unlaid error
	for _, f := range faults {
		laid := false
		for _, s := range f.set {
			if !good[s] {
				mark(s, f.err)
				laid = true
			}
		}
		if !laid && unlaid == nil {
			unlaid = &ListFaultError{f.err}
		}
	}
	if unlaid != nil {
		for _, s := range order {
			mark(s, unlaid)
		}
	}
	whole = make([]bool, len(records))
	for i, r := range records {
		whole[i] = good[readable(r)]
	}
	return out, whole, cards
}

// readable is the record as it is read: trimmed, in lowercase. A record in
// mixed case is left as it is, and no codec takes it.
func readable(record string) string {
	t := strings.TrimSpace(record)
	if t == strings.ToUpper(t) {
		return strings.ToLower(t)
	}
	return t
}

// decodeSet is what the card's decoder says of one whole set. A variable so
// that a test can make a fault that no string can carry.
var decodeSet = func(c card, set []string) error {
	var err error
	switch {
	case c.hrp == 'k':
		_, err = mk.Decode(set)
	case c.chunked:
		_, err = md.Reassemble(set)
	default:
		_, err = md.Decode(set[0])
	}
	return err
}

// byIndex lists the strings of each index from 0 to count-1, or false when an
// index has none.
func byIndex(m map[int][]string, count int) ([][]string, bool) {
	at := make([][]string, 0, count)
	for i := range count {
		if len(m[i]) == 0 {
			return nil, false
		}
		at = append(at, m[i])
	}
	return at, len(at) > 0
}

// setCount is the number of sets that the strings at each index make, or
// maxChoices+1 for any larger number.
func setCount(at [][]string) int {
	n := 1
	for _, v := range at {
		if n *= len(v); n > maxChoices {
			return maxChoices + 1
		}
	}
	return n
}

// choices calls read with every set that the strings at each index make, one
// string per index. The caller keeps their number to maxChoices.
func choices(at [][]string, read func([]string)) {
	set := make([]string, len(at))
	for k := range setCount(at) {
		rest := k
		for i, v := range at {
			set[i] = v[rest%len(v)]
			rest /= len(v)
		}
		read(set)
	}
}

// mrStrings is the different mr1 chunks of the chunk-set id csid: by count and
// index, the counts in order, and the record each string is first seen at.
func mrStrings(trimmed []string, isMr []bool, csid uint32) (sets map[int]map[int][]string, counts []int, first map[string]int) {
	sets = map[int]map[int][]string{}
	first = map[string]int{}
	for i, r := range trimmed {
		if !isMr[i] || !isMrChunk(r) {
			continue
		}
		c := parseMrChunk(i, r)
		if _, seen := first[r]; seen || c.csid != csid || c.index >= c.count {
			continue
		}
		first[r] = i
		if sets[c.count] == nil {
			sets[c.count] = map[int][]string{}
			counts = append(counts, c.count)
		}
		sets[c.count][c.index] = append(sets[c.count][c.index], r)
	}
	slices.Sort(counts)
	return sets, counts, first
}

// mrManySets refuses the first set id of the list whose mr1 strings make more
// than maxChoices sets.
func mrManySets(trimmed []string, isMr []bool) (MrRefusal, bool) {
	seen := map[uint32]bool{}
	for i, r := range trimmed {
		if !isMr[i] || !isMrChunk(r) {
			continue
		}
		csid := parseMrChunk(i, r).csid
		if seen[csid] {
			continue
		}
		seen[csid] = true
		sets, counts, _ := mrStrings(trimmed, isMr, csid)
		n := 0
		for _, count := range counts {
			if at, ok := byIndex(sets[count], count); ok {
				n += setCount(at)
			}
		}
		if n > maxChoices {
			return MrRefusal{MrManySets, MrDetail{
				Begins: prefix(r, 8), Record: i, Err: &ManySetsError{SetID: csid},
			}}, true
		}
	}
	return MrRefusal{}, false
}

// mrContentVersion reads every set of the chunk-set id csid and returns the
// refusal of the first whose content has another version than its strings,
// named at a string that is in no good card. The caller has refused more than
// maxChoices sets ([mrManySets]).
func mrContentVersion(trimmed []string, isMr []bool, csid uint32) (refusal MrRefusal, found bool) {
	sets, counts, first := mrStrings(trimmed, isMr, csid)
	good := map[string]bool{}
	type fault struct {
		set []string
		ref MrRefusal
	}
	var faults []fault
	for _, count := range counts {
		at, ok := byIndex(sets[count], count)
		if !ok {
			continue
		}
		choices(at, func(set []string) {
			s := mrSet{csid: csid}
			for _, r := range set {
				s.chunks = append(s.chunks, parseMrChunk(first[r], r))
			}
			switch ref, bad := setProblem(s, trimmed); {
			case !bad:
				for _, r := range set {
					good[r] = true
				}
			case ref.Reason == MrVersion:
				faults = append(faults, fault{slices.Clone(set), ref})
			}
		})
	}
	for _, f := range faults {
		for _, r := range f.set {
			if !good[r] {
				f.ref.Detail.Record = first[r]
				f.ref.Detail.Begins = prefix(r, 8)
				return f.ref, true
			}
		}
	}
	return refusal, false
}
