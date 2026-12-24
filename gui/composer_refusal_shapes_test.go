package gui

import (
	"fmt"
	"strings"
	"testing"

	"seedhammer.com/md"
)

// TestComposerBelowBoundLockIsRefusedOnThePad (F-525, I-3): a date or height
// before the payload was packed is refused on the pad itself, where the digits
// still stand, and not by a modal that leaves without a lock.
//
// MUTATION: return the band's own answer from composerLockEdit's date or height
// pad, without composerBoundEcho.
func TestComposerBelowBoundLockIsRefusedOnThePad(t *testing.T) {
	bound := composerBound{seconds: 1788220800, height: 905000, hasBound: true, hasHeight: true}
	for _, tc := range []struct {
		unit              int
		lead, past, later string
		says              string
	}{
		{0, "Date as YYYYMMDD", "20200101", "20300101", composerCopyBelowBoundDate()},
		{1, "Block height", "800000", "950000", composerCopyBelowBoundHeight()},
	} {
		t.Run(tc.lead, func(t *testing.T) {
			if _, lock := driveComposerLockPad(t, bound, 2, tc.unit, tc.lead, tc.later); lock == nil {
				t.Fatalf("control: %s was not stored", tc.later)
			}
			p := newPlatform()
			p.display = sh2DisplaySize
			ctx := NewContext(p)
			st := &composerState{reg: &seedRegistry{}, bound: bound, list: md.PathList{
				Wrapper: md.ComposeWsh,
				Paths:   []md.SpendPath{{Keys: &md.KeySet{K: 1, N: 1, Sorted: true}}},
			}}
			frame, quit := runUI(ctx, func() { composerLockEdit(ctx, &descriptorTheme, st, 0) })
			defer quit()
			pumpUntil(frame, "What kind of time lock?", 16)
			click(&ctx.Router, Down, Down, Button3)
			pumpUntil(frame, "Named how?", 16)
			for range tc.unit {
				click(&ctx.Router, Down)
			}
			click(&ctx.Router, Button3)
			pumpUntil(frame, tc.lead, 16)
			runes(&ctx.Router, tc.past)
			click(&ctx.Router, Button3)
			var got string
			for range 6 {
				c, ok := frame()
				if !ok {
					t.Fatalf("the lock editor returned after %s", tc.past)
				}
				got = c
			}
			for _, want := range []string{tc.lead, tc.past, tc.says} {
				if !uiContains(got, strings.ReplaceAll(want, "\n", " ")) {
					t.Errorf("after %s and the forward button the screen lacks %q.\nFrame: %q", tc.past, want, got)
				}
			}
			if st.list.Paths[0].Lock != nil {
				t.Errorf("%s was stored", tc.past)
			}
		})
	}
}

// TestComposerStubCommandCarriesBothStubs (F-525, I-9): the page says to stamp
// both stubs, so the command it prints stamps both. A key-less template has one
// stub and its command carries that one.
func TestComposerStubCommandCarriesBothStubs(t *testing.T) {
	_, template, keyed := composerCardFixture(t)
	tstub, err := md.FormAwareStubChunks(template)
	if err != nil {
		t.Fatal(err)
	}
	kstub, err := md.FormAwareStubChunks(keyed)
	if err != nil {
		t.Fatal(err)
	}
	one := fmt.Sprintf(" --policy-id-stub %x", tstub)
	for _, tc := range []struct {
		name  string
		keyed []string
		want  string
	}{
		{"key-less", nil, one},
		{"seated", keyed, one + fmt.Sprintf(" --policy-id-stub %x", kstub)},
	} {
		lines, err := composerStubLines(template, tc.keyed, composerStubUnchanged)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for i, l := range lines {
			if strings.HasPrefix(l, "mk encode") && i+1 < len(lines) {
				found = true
				if got := lines[i+1]; got != "  --origin-path <path>"+tc.want {
					t.Errorf("%s: the command ends %q, want the stubs %q", tc.name, got, tc.want)
				}
			}
		}
		if !found {
			t.Errorf("%s: no mk encode command on the page", tc.name)
		}
	}
}
