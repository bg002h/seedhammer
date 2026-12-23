package sysw

import (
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

// maxChoices is the most sets read whole for one chunk-set id (me-cli's
// MAX_CHOICES). Above it, see [choices].
const maxChoices = 256

// MDMKUnread returns, for each record, the refusal that names why its md1 or
// mk1 string is not read, or nil.
func MDMKUnread(records []string) []error {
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
			mark(s, decodeSet(c, []string{s}))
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
	for _, k := range keys {
		at, whole := byIndex(sets[k], k.count)
		if !whole {
			continue
		}
		choices(at, func(set []string) {
			if err := decodeSet(k.card, set); unreadByName(err) {
				for _, s := range set {
					mark(s, err)
				}
			}
		})
	}
	return out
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

// decodeSet is what the card's decoder says of one whole set.
func decodeSet(c card, set []string) error {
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

// choices calls read with every set that the strings at each index make, one
// string per index, up to maxChoices. Above that the number grows too fast to
// read them all, and only these are read: the k-th string at every index, and
// the first set with one string changed.
func choices(at [][]string, read func([]string)) {
	n, deepest := 1, 0
	for _, v := range at {
		deepest = max(deepest, len(v))
		if n <= maxChoices {
			n *= len(v)
		}
	}
	set := make([]string, len(at))
	if n <= maxChoices {
		for k := range n {
			rest := k
			for i, v := range at {
				set[i] = v[rest%len(v)]
				rest /= len(v)
			}
			read(set)
		}
		return
	}
	for k := range deepest {
		for i, v := range at {
			set[i] = v[min(k, len(v)-1)]
		}
		read(set)
	}
	for index, v := range at {
		for _, s := range v[1:] {
			for i := range at {
				set[i] = at[i][0]
			}
			set[index] = s
			read(set)
		}
	}
}

// mrContentVersion reads every set of the chunk-set id csid and returns the
// refusal of the first whose content has another version than its strings.
func mrContentVersion(trimmed []string, isMr []bool, csid uint32) (refusal MrRefusal, found bool) {
	sets := map[int]map[int][]string{} // count -> index -> different strings
	first := map[string]int{}
	var counts []int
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
	for _, count := range counts {
		at, whole := byIndex(sets[count], count)
		if !whole {
			continue
		}
		choices(at, func(set []string) {
			if found {
				return
			}
			s := mrSet{csid: csid}
			for _, r := range set {
				s.chunks = append(s.chunks, parseMrChunk(first[r], r))
			}
			if ref, bad := setProblem(s, trimmed); bad && ref.Reason == MrVersion {
				refusal, found = ref, true
			}
		})
		if found {
			break
		}
	}
	return refusal, found
}
