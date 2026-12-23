package gui

import (
	"testing"

	"seedhammer.com/internal/versionrule"
	"seedhammer.com/seal"
	"seedhammer.com/sysw"
)

// R49: the question asked before a plate is offered refuses no card that is
// read: every ok row of the vector file, each string once and twice, through
// each road that asks it.
func TestVersioningOkRowsNotRefused(t *testing.T) {
	mr := vrRow(t, "mr1", "mr1-ok-single").Strings[0]
	n := 0
	for _, format := range []string{"md1", "mk1"} {
		rows, err := versionrule.Load("../testdata/version-rule.tsv", format)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.Result != "ok" {
				continue
			}
			n++
			var twice []string
			for _, s := range row.Strings {
				twice = append(twice, s, s)
			}
			for _, l := range [][]string{row.Strings, twice} {
				var plates []unlockPlate
				for i, s := range l {
					if text, unread := unreadString(s); unread {
						t.Errorf("%s: scan refuses: %s", row.ID, text)
					}
					plates = append(plates, unlockPlate{rec: seal.AdmittedRecord{Class: seal.ClassMDMK, Record: []byte(s)}, idx: i})
				}
				for i := range plates {
					if err := unlockUnread(plates, i); err != nil {
						t.Errorf("%s: sealed list refuses plate %d: %v", row.ID, i, err)
					}
				}
				if text := unreadRecord(sessionWith(l...)); text != "" {
					t.Errorf("%s: payload doors name %q", row.ID, text)
				}
				for i, err := range sysw.MDMKUnread(l) {
					if err != nil {
						t.Errorf("%s: record %d refused: %v", row.ID, i, err)
					}
				}
				if d := sysw.EvaluateKit(append([]string{mr}, l...)).Refusal.Detail; d.Err != nil {
					t.Errorf("%s: kit refuses: %v", row.ID, d.Err)
				}
				var g bundleGatherer
				for _, s := range l {
					if st := g.offer(mdmkText(s)); st == bundleUnread || st == bundleUnsupportedMD1Version {
						t.Errorf("%s: the gather refuses %s", row.ID, s)
					}
				}
			}
		}
	}
	if n == 0 {
		t.Fatal("no ok md1 or mk1 row")
	}
	t.Logf("%d ok md1 and mk1 rows", n)
	// ms1 and mt1: the only new question that reads them is the payload doors'.
	for _, format := range []string{"ms1", "mt1"} {
		rows, err := versionrule.Load("../testdata/version-rule.tsv", format)
		if err != nil {
			t.Fatal(err)
		}
		ok := 0
		for _, row := range rows {
			if row.Result != "ok" {
				continue
			}
			ok++
			if text := unreadRecord(sessionWith(row.Strings...)); text != "" {
				t.Errorf("%s: payload doors name %q", row.ID, text)
			}
		}
		if ok == 0 {
			t.Errorf("no ok %s row", format)
		}
	}
	// mr1: no ok set is refused for its version.
	rows, err := versionrule.Load("../testdata/version-rule.tsv", "mr1")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Result != "ok" {
			continue
		}
		var twice []string
		for _, s := range row.Strings {
			twice = append(twice, s, s)
		}
		for _, l := range [][]string{row.Strings, twice} {
			if r := sysw.EvaluateKit(l).Refusal; r.Reason == sysw.MrVersion {
				t.Errorf("%s: kit refuses the version: %+v", row.ID, r.Detail)
			}
		}
	}
}
