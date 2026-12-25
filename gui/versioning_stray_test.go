package gui

import (
	"slices"
	"testing"

	"seedhammer.com/seal"
	"seedhammer.com/sysw"
)

// R49: a string of a good card is never blamed for another choice, and a card
// gathered as good stays; a stray chunk with the same set id carries the fault.

type vrStrayCase struct {
	name, format string
	records      []string
	// sentence of each record that must be refused; every other is read.
	bad map[string]string
	// good is the whole good card among the records, nil when there is none.
	good []string
}

func vrStrayCases(t *testing.T) []vrStrayCase {
	t.Helper()
	const (
		md2 = "md1: the strings say version 1 and their content says version 2"
		md3 = "md1: the strings say version 1 and their content says version 3"
		mkR = "mk1: reserved bits are not 0"
		mkV = "mk1: the strings say version 0 and their content says version 1"
	)
	var out []vrStrayCase
	for _, f := range []struct {
		format string
		good   []string
		x, y   []string
		xs, ys string
		// mixes is true when a stray makes a faulty card with the good set
		// short of its first chunk (mk1's hash stops that).
		mixes bool
	}{
		{"md1", vrRow(t, "md1", "md1-ok-seven-leaves").Strings, vrStrayMD1[:1], vrStrayMD1[1:], md2, md3, true},
		// A lone mk1 chunk of another card fails the set's hash, so the
		// stray that shows a fault is the whole other card.
		{"mk1", vrRow(t, "mk1", "mk1-ok-set").Strings, vrTwinReserved, vrTwinVersion, mkR, mkV, false},
	} {
		g := f.good
		join := func(parts ...[]string) []string {
			return slices.Concat(parts...)
		}
		x, y := f.x, f.y
		one := map[string]string{}
		two := map[string]string{}
		for _, s := range x {
			one[s], two[s] = f.xs, f.xs
		}
		for _, s := range y {
			two[s] = f.ys
		}
		out = append(out,
			vrStrayCase{f.format + " stray before", f.format, join(x, g), one, g},
			vrStrayCase{f.format + " stray between", f.format, join(g[:1], x, g[1:]), one, g},
			vrStrayCase{f.format + " stray after", f.format, join(g, x), one, g},
			vrStrayCase{f.format + " two strays before", f.format, join(x, y, g), two, g},
			vrStrayCase{f.format + " two strays between", f.format, join(g[:1], x, y, g[1:]), two, g},
			vrStrayCase{f.format + " two strays after", f.format, join(g, x, y), two, g},
		)
		// No good set: the first chunk of the good card is missing, so the
		// stray and the others make only a faulty card.
		none := map[string]string{}
		rest := []string(nil)
		if f.mixes {
			rest = g[1:]
		}
		for _, s := range join(x, rest) {
			none[s] = f.xs
		}
		out = append(out, vrStrayCase{f.format + " stray, no good set", f.format, join(x, rest), none, nil})
	}
	return out
}

func (c vrStrayCase) first() (int, string) {
	for i, s := range c.records {
		if want, ok := c.bad[s]; ok {
			return i, want
		}
	}
	return -1, ""
}

// Payload doors, sealed plate list and kit.
func TestVersioningStrayLists(t *testing.T) {
	mr := vrRow(t, "mr1", "mr1-ok-single").Strings[0]
	for _, c := range vrStrayCases(t) {
		i, want := c.first()
		if got := unreadRecord(sessionWith(c.records...)); got != want {
			t.Errorf("%s: payload doors say %q, want %q", c.name, got, want)
		}
		var plates []unlockPlate
		for j, s := range c.records {
			plates = append(plates, unlockPlate{rec: seal.AdmittedRecord{Class: seal.ClassMDMK, Record: []byte(s)}, idx: j})
		}
		for j, s := range c.records {
			got := ""
			if err := unlockUnread(plates, j); err != nil {
				got = err.Error()
			}
			if got != c.bad[s] {
				t.Errorf("%s: sealed plate %d says %q, want %q", c.name, j, got, c.bad[s])
			}
		}
		d := sysw.EvaluateKit(append([]string{mr}, c.records...)).Refusal.Detail
		if d.Err == nil || d.Err.Error() != want || d.Record != i+1 {
			t.Errorf("%s: kit refuses record %d with %v, want record %d %q", c.name, d.Record, d.Err, i+1, want)
		}
	}
}

// The gather of cards: the good card is made once and stays, the stray is
// named.
func TestVersioningStrayGather(t *testing.T) {
	for _, c := range vrStrayCases(t) {
		var g bundleGatherer
		scr := &bundleGatherScreen{g: &g}
		var said []string
		for _, s := range c.records {
			said = append(said, scr.feedback(g.offer(mdmkText(s))))
		}
		_, want := c.first()
		if !slices.Contains(said, want) {
			t.Errorf("%s: the gather never says %q; said %q", c.name, want, said)
		}
		switch {
		case c.good == nil:
			if len(g.cards) != 0 {
				t.Errorf("%s: %d cards, want none", c.name, len(g.cards))
			}
		case len(g.cards) != 1 || !slices.Equal(g.cards[0].strings, c.good):
			t.Errorf("%s: the good card is not the one card gathered: %d cards", c.name, len(g.cards))
		}
	}
}

// One mk1 chunk of another card shows no fault, and keeps no good string out,
// whatever its place.
func TestVersioningStrayLoneMK(t *testing.T) {
	g := vrRow(t, "mk1", "mk1-ok-set").Strings
	x := vrTwinReserved[0]
	for name, records := range map[string][]string{
		"before":  {x, g[0], g[1]},
		"between": {g[0], x, g[1]},
		"after":   {g[0], g[1], x},
	} {
		if got := unreadRecord(sessionWith(records...)); got != "" {
			t.Errorf("%s: payload doors say %q", name, got)
		}
		for i, err := range sysw.MDMKUnread(records) {
			if err != nil {
				t.Errorf("%s: record %d is refused: %v", name, i, err)
			}
		}
		var gather bundleGatherer
		for _, s := range records {
			gather.offer(mdmkText(s))
		}
		if len(gather.cards) != 1 || !slices.Equal(gather.cards[0].strings, g) {
			t.Errorf("%s: the good card is not the one card gathered: %d cards", name, len(gather.cards))
		}
	}
}

// mr1 is read only by the kit: the content's version is named at the stray,
// never at a string of the good set.
func TestVersioningStrayMR(t *testing.T) {
	g := vrRow(t, "mr1", "mr1-ok-two-chunks").Strings
	x, y := vrStrayMR1[0], vrStrayMR1[1]
	if r := sysw.EvaluateKit(g).Refusal; r.Reason != "" {
		t.Fatalf("the good set alone is refused: %+v", r)
	}
	for _, c := range []struct {
		name    string
		records []string
		record  int
	}{
		{"stray before", []string{x, g[0], g[1]}, 0},
		{"stray between", []string{g[0], x, g[1]}, 1},
		{"stray after", []string{g[0], g[1], x}, 2},
		{"two strays before", []string{x, y, g[0], g[1]}, 0},
		{"two strays between", []string{g[0], x, y, g[1]}, 1},
		{"two strays after", []string{g[0], g[1], x, y}, 2},
		{"stray, no good set", []string{g[1], x}, 1},
	} {
		r := sysw.EvaluateKit(c.records).Refusal
		if r.Reason != sysw.MrVersion || !r.Detail.Mismatch || r.Detail.Got != 2 || r.Detail.Record != c.record || r.Detail.Begins != x[:8] {
			t.Errorf("%s: kit refuses %q %+v, want version 2 at record %d", c.name, r.Reason, r.Detail, c.record)
		}
	}
}

const (
	vrManyMK = "too many different strings have the set id 83bb2 to check them: give the strings of one card at a time"
	vrBadMK  = "mk1: reserved bits are not 0"
)

// vrManyRecords is the mk1-ok-set card and n faulty cards with its set id:
// (n+1) strings at each of two indices.
func vrManyRecords(t *testing.T, n int) (records, good []string) {
	good = vrRow(t, "mk1", "mk1-ok-set").Strings
	return slices.Concat(good, vrManyMK10[:n], vrManyMK11[:n]), good
}

// Exactly 256 sets are read: the good card is read and every stray refused.
func TestVersioningManySetsAtCap(t *testing.T) {
	records, _ := vrManyRecords(t, 15)
	unread, whole := sysw.MDMKRead(records)
	for i, err := range unread {
		want := vrBadMK
		if i < 2 {
			want = ""
		}
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != want || whole[i] != (i < 2) {
			t.Errorf("record %d: %q whole %v, want %q", i, got, whole[i], want)
		}
	}
}

// Above 256 sets the strings of the set id are not read: each is refused, on
// every road; another card of the list is read.
func TestVersioningManySetsAboveCap(t *testing.T) {
	records, _ := vrManyRecords(t, 16)
	other := vrRow(t, "md1", "md1-ok-pkh").Strings
	all := slices.Concat(other, records)
	if got := unreadRecord(sessionWith(all...)); got != vrManyMK {
		t.Errorf("payload doors say %q", got)
	}
	var plates []unlockPlate
	for j, s := range all {
		plates = append(plates, unlockPlate{rec: seal.AdmittedRecord{Class: seal.ClassMDMK, Record: []byte(s)}, idx: j})
	}
	for j := range all {
		got, want := "", vrManyMK
		if j == 0 {
			want = ""
		}
		if err := unlockUnread(plates, j); err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("sealed plate %d says %q, want %q", j, got, want)
		}
	}
	kit := append(vrRow(t, "mr1", "mr1-ok-single").Strings, all...)
	k := sysw.EvaluateKit(kit)
	if got := kitSentence(k.Refusal, kit); k.Eligible || got != vrManyMK {
		t.Errorf("kit says %q", got)
	}
}

// The gather keeps a card made before the sets passed 256, and makes none after.
func TestVersioningManySetsGather(t *testing.T) {
	strays := slices.Concat(vrManyMK10[:16], vrManyMK11[:16])
	_, good := vrManyRecords(t, 0)
	for name, records := range map[string][]string{
		"card first": slices.Concat(good, strays),
		"junk first": slices.Concat(strays, good),
	} {
		var g bundleGatherer
		scr := &bundleGatherScreen{g: &g}
		var last string
		for _, s := range records {
			last = scr.feedback(g.offer(mdmkText(s)))
		}
		if last != vrManyMK {
			t.Errorf("%s: the gather says %q last", name, last)
		}
		if name == "junk first" {
			if len(g.cards) != 0 {
				t.Errorf("%s: %d cards, want none", name, len(g.cards))
			}
		} else if len(g.cards) != 1 || !slices.Equal(g.cards[0].strings, good) {
			t.Errorf("%s: the good card did not stay: %d cards", name, len(g.cards))
		}
	}
}

// The mr1 strings of a kit: 256 sets are read, more are not.
func TestVersioningManySetsMR(t *testing.T) {
	good := vrRow(t, "mr1", "mr1-ok-two-chunks").Strings
	at := slices.Concat(good, vrJunkMR0[:15], vrJunkMR1[:15])
	if r := sysw.EvaluateKit(at).Refusal; r.Reason != sysw.MrVersion || r.Detail.Record != 2 {
		t.Errorf("256 sets: kit refuses %q %+v, want the first stray's version", r.Reason, r.Detail)
	}
	above := slices.Concat(good, vrJunkMR0, vrJunkMR1)
	const want = "too many different strings have the set id 2624b to check them: give the strings of one card at a time"
	r := sysw.EvaluateKit(above).Refusal
	if got := kitSentence(r, above); got != want {
		t.Errorf("above 256 sets: kit says %q", got)
	}
}

// Two good cards with one set id: nothing is refused.
func TestVersioningTwoCardsOneSetID(t *testing.T) {
	a, b := vrRow(t, "mk1", "mk1-ok-set").Strings, vrSecondMK
	records := []string{a[0], b[0], a[1], b[1]}
	if got := unreadRecord(sessionWith(records...)); got != "" {
		t.Errorf("payload doors say %q", got)
	}
	for i, err := range sysw.MDMKUnread(records) {
		if err != nil {
			t.Errorf("record %d is refused: %v", i, err)
		}
	}
	kit := slices.Concat(vrRow(t, "mr1", "mr1-ok-single").Strings, a, b)
	if k := sysw.EvaluateKit(kit); !k.Eligible {
		t.Errorf("kit refuses: %q", kitSentence(k.Refusal, kit))
	}
	var g bundleGatherer
	for _, s := range slices.Concat(a, b) {
		if st := g.offer(mdmkText(s)); st == bundleUnread {
			t.Errorf("the gather refuses a string: %q", g.unread)
		}
	}
	if len(g.cards) == 0 || !slices.Equal(g.cards[0].strings, a) {
		t.Errorf("the first card did not stay: %d cards", len(g.cards))
	}
}

// A repeated string makes no new set, so the sets are not read again.
func TestVersioningRepeatNotReadAgain(t *testing.T) {
	records := slices.Concat(vrManyMK10[:15], vrManyMK11[:15])
	var g bundleGatherer
	for _, s := range records {
		g.offer(mdmkText(s))
	}
	last := records[len(records)-1]
	if n := testing.AllocsPerRun(3, func() { g.scan(mdmkText(last)) }); n > 100 {
		t.Errorf("%v allocations for a repeated string, want at most 100", n)
	}
}

// The sentence's advice can be followed in the same gather: the strings of one
// card, given by hand after too many, make the card.
func TestVersioningManySetsAdvice(t *testing.T) {
	_, good := vrManyRecords(t, 0)
	var g bundleGatherer
	for _, s := range slices.Concat(vrManyMK10[:16], vrManyMK11[:16], good[:1]) {
		g.scan(mdmkText(s))
	}
	if len(g.cards) != 0 {
		t.Fatalf("%d cards, want none", len(g.cards))
	}
	for _, s := range good {
		g.scan(mdmkText(s))
	}
	if len(g.cards) != 1 || !slices.Equal(g.cards[0].strings, good) {
		t.Errorf("%d cards after the strings of one card, want that card", len(g.cards))
	}
}

func TestNonChunkDoesNotRestartZeroSet(t *testing.T) {
	id := bundleSetID{clsChunkedMK1, 0}
	g := bundleGatherer{mkGiven: map[uint32][]string{0: {"held"}}, overLimit: map[bundleSetID]bool{id: true}}
	g.scan(mdmkText("not a chunk"))
	if !g.overLimit[id] || !slices.Equal(g.mkGiven[0], []string{"held"}) {
		t.Fatal("unrelated scan reset zero set")
	}
}
