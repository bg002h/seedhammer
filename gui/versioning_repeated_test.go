package gui

import (
	"slices"
	"strings"
	"testing"

	"seedhammer.com/seal"
	"seedhammer.com/sysw"
)

// vrListing is a list of card strings, the sentence it must give, and the
// positions of the strings that are not read.
type vrListing struct {
	name    string
	records []string
	want    string
	bad     []int
}

func vrListings(t *testing.T) []vrListing {
	t.Helper()
	var out []vrListing
	for _, id := range [][2]string{
		{"md1", "md1-field-4-set"}, {"md1", "md1-content-version-2"}, {"md1", "md1-version-2-set"},
		{"mk1", "mk1-content-version-2"}, {"mk1", "mk1-content-reserved-09"}, {"mk1", "mk1-version-0-set"},
	} {
		row := vrRow(t, id[0], id[1])
		s := row.Strings
		twice := append([]string{s[0]}, s...)
		thrice := append([]string{s[0], s[0]}, s...)
		var each []string
		for _, x := range s {
			each = append(each, x, x)
		}
		for name, l := range map[string][]string{"once": s, "first twice": twice, "first thrice": thrice, "each twice": each} {
			bad := make([]int, len(l))
			for i := range bad {
				bad[i] = i
			}
			out = append(out, vrListing{id[1] + " " + name, l, row.Sentence, bad})
		}
	}
	ok := vrRow(t, "mk1", "mk1-ok-set").Strings
	for _, twin := range []struct {
		name, want string
		strs       []string
	}{
		{"reserved", "mk1: reserved bits are not 0", vrTwinReserved},
		{"version", "mk1: the strings say version 1 and their content says version 2", vrTwinVersion},
	} {
		x := twin.strs
		out = append(out,
			vrListing{"good first, " + twin.name, []string{ok[0], x[0], ok[1], x[1]}, twin.want, []int{1, 3}},
			vrListing{"bad first, " + twin.name, []string{x[0], ok[0], x[1], ok[1]}, twin.want, []int{0, 2}},
			vrListing{"good set then bad, " + twin.name, []string{ok[0], ok[1], x[0], x[1]}, twin.want, []int{2, 3}},
		)
	}
	other := vrRow(t, "md1", "md1-field-4-set")
	out = append(out, vrListing{"two sets mixed",
		[]string{ok[0], other.Strings[0], ok[1], other.Strings[1], other.Strings[0]}, other.Sentence, []int{1, 3, 4}})
	for i, s := range []string{vrType2, vrType15, vrType31} {
		want := "mk1 type " + []string{"2", "15", "31"}[i] + " is not one this release reads (it reads 0, 1)"
		out = append(out, vrListing{want, []string{s, s, ok[0], ok[1]}, want, []int{0, 1}})
	}
	return out
}

// R49: a string given twice, or another card with the same set id, hides no
// fault from the kit.
func TestVersioningRepeatedKit(t *testing.T) {
	mr := vrRow(t, "mr1", "mr1-ok-single").Strings[0]
	for _, l := range vrListings(t) {
		kit := sysw.EvaluateKit(append([]string{mr}, l.records...))
		d := kit.Refusal.Detail
		if d.Err == nil || d.Err.Error() != l.want || d.Record != l.bad[0]+1 {
			t.Errorf("%s: kit refusal %q record %d error %v, want record %d %q",
				l.name, kit.Refusal.Reason, d.Record, d.Err, l.bad[0]+1, l.want)
		}
	}
	// mr1: the content's version, with a string repeated.
	row := vrRow(t, "mr1", "mr1-content-version-2")
	s := row.Strings
	for name, l := range map[string][]string{
		"first twice": append([]string{s[0]}, s...),
		"last twice":  append(append([]string{}, s...), s[len(s)-1]),
	} {
		kit := sysw.EvaluateKit(l)
		if r := kit.Refusal; r.Reason != sysw.MrVersion || !r.Detail.Mismatch || r.Detail.Got != 2 || r.Detail.Record != 0 {
			t.Errorf("mr1 %s: kit refusal %q %+v, want the content's version 2", name, r.Reason, r.Detail)
		}
	}
}

// The same lists on the sealed plate list: a string that is not read gets the
// sentence and no plate, any other string of the list its plates.
func TestVersioningRepeatedSealed(t *testing.T) {
	for _, l := range vrListings(t) {
		var plates []unlockPlate
		for i, s := range l.records {
			plates = append(plates, unlockPlate{rec: seal.AdmittedRecord{Class: seal.ClassMDMK, Record: []byte(s)}, idx: i})
		}
		for i := range plates {
			// The plate in question is put first, where OK selects it.
			order := append(append([]unlockPlate{}, plates[i:]...), plates[:i]...)
			p := newPlatform()
			p.display = sh2DisplaySize
			ctx := NewContext(p)
			frame, quit := runUI(ctx, func() { unlockPlateListFlow(ctx, &descriptorTheme, order) })
			frame()
			click(&ctx.Router, Button3)
			c, _ := frame()
			if bad := slices.Contains(l.bad, i); bad && (!uiContains(c, l.want) || uiContains(c, "QR ONLY")) {
				t.Errorf("%s: plate %d: want %q and no plate; got %q", l.name, i, l.want, c)
			} else if !bad && !uiContains(c, "QR ONLY") {
				t.Errorf("%s: plate %d is good and got no plate: %q", l.name, i, c)
			}
			quit()
		}
	}
}

// The same lists through the gather of cards: the sentence is shown, no card
// holds a string that is not read, and a good card of the list is still made.
func TestVersioningRepeatedGather(t *testing.T) {
	ok := vrRow(t, "mk1", "mk1-ok-set").Strings
	for _, l := range vrListings(t) {
		var g bundleGatherer
		scr := &bundleGatherScreen{g: &g}
		var said []string
		for _, s := range l.records {
			said = append(said, scr.feedback(g.offer(mdmkText(s))))
		}
		if !slices.Contains(said, l.want) {
			t.Errorf("%s: the gather never says %q; said %q", l.name, l.want, strings.Join(said, " / "))
		}
		for _, c := range g.cards {
			for _, s := range c.strings {
				if slices.Contains(l.bad, slices.Index(l.records, s)) {
					t.Errorf("%s: a card holds a string that is not read: %s", l.name, s)
				}
			}
		}
		if slices.Contains(l.records, ok[0]) && slices.Contains(l.records, ok[1]) {
			if len(g.cards) != 1 || !slices.Equal(g.cards[0].strings, ok) {
				t.Errorf("%s: the good card is not the one card gathered: %d cards", l.name, len(g.cards))
			}
		}
	}
}
