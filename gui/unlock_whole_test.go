package gui

import (
	"runtime"
	"seedhammer.com/seal"
	"testing"
)

// Exercise all pages, both sections and wrap at the 372 + 372 workload.
// The label records stand in for the two admitted sections. No engraver.
func TestPlateListWholeLargePayload(t *testing.T) {
	const n = 372
	var p seal.Payload
	for i := 1; i <= n; i++ {
		r := seal.AdmittedRecord{Class: seal.ClassMDMK, HRP: 'd', CardIndex: i, CardTotal: n, PlateIndex: 1, PlateTotal: 1}
		p.Public = append(p.Public, r)
		p.Secret = append(p.Secret, r)
	}
	plates := unlockPlates(&p)
	if len(plates) != 2*n {
		t.Fatal("plate count")
	}
	// Only the wrapped selection can have these public fixture bytes.
	plates[0].rec.Record = plateRecords(t, "G")[0].Record
	var got []byte
	var title string
	unlockEngraveHook = func(label string, rec []byte) { title = label; got = rec }
	t.Cleanup(func() { unlockEngraveHook = nil })
	frame, drawer, _, ctx, quit := runPlateList(t, newPlatform(), plates)
	defer quit()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	next, pages := 0, 0
	for next < len(plates) {
		body, ok := frame()
		if !ok {
			t.Fatal("early exit")
		}
		count := len(plateHitPoints(ctx, drawer()))
		if count == 0 || next+count > len(plates) {
			t.Fatalf("bad page size %d at %d", count, next)
		}
		for _, v := range plates[next : next+count] {
			want := unlockPlateLabel(v.rec, v.idx, v.sealed, false)
			if !uiContains(body, want) {
				t.Fatalf("missing %s on page %d", want, pages+1)
			}
		}
		next += count
		pages++
		tapNavSlot(t, ctx, drawer(), Button2)
	}
	body, ok := frame()
	if !ok || !uiContains(body, unlockPlateLabel(plates[0].rec, 0, false, false)) {
		t.Fatal("missing wrap")
	}
	runtime.ReadMemStats(&after)
	tapNavSlot(t, ctx, drawer(), Button3)
	if _, ok := pumpUntil(frame, "Choose engraving", 32); !ok {
		t.Fatal("wrapped selection did not reach variant choice")
	}
	if len(got) == 0 || string(got) != string(plates[0].rec.Record) || title != unlockPlateLabel(plates[0].rec, 0, false, false) {
		t.Fatal("wrong label or bytes selected after wrap")
	}

	t.Logf("host %s: %d plates, %d pages and wrap, total allocated bytes including test harness %d", runtime.GOARCH, next, pages, after.TotalAlloc-before.TotalAlloc)
}
