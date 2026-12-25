package gui

import (
	"strings"
	"testing"

	"seedhammer.com/md"
)

// TestComposerOriginMismatch: which declared origins are not the ones a slot of
// this script asks for. The account is the holder's own and never a mismatch.
func TestComposerOriginMismatch(t *testing.T) {
	h := func(vs ...uint32) (out []md.PathComponent) {
		for _, v := range vs {
			out = append(out, md.PathComponent{Hardened: true, Value: v})
		}
		return out
	}
	unhardened := h(48, 0, 0, 3)
	unhardened[3].Hardened = false
	for _, tc := range []struct {
		name   string
		w      md.ComposeWrapper
		origin []md.PathComponent
		want   string // the expected origin, "" for no warning
	}{
		{"tr, P2TR", md.ComposeTr, h(48, 0, 0, 3), ""},
		{"tr, P2TR at account 7", md.ComposeTr, h(48, 0, 7, 3), ""},
		{"tr, P2WSH", md.ComposeTr, h(48, 0, 5, 2), "m/48'/0'/5'/3'"},
		{"tr, BIP-86", md.ComposeTr, h(86, 0, 1), "m/48'/0'/1'/3'"},
		{"tr, last step not hardened", md.ComposeTr, unhardened, "m/48'/0'/0'/3'"},
		{"tr, no origin", md.ComposeTr, nil, "m/48'/0'/0'/3'"},
		{"wsh, P2WSH", md.ComposeWsh, h(48, 0, 0, 2), ""},
		{"wsh, P2TR", md.ComposeWsh, h(48, 0, 0, 3), "m/48'/0'/0'/2'"},
		{"sh-wsh, nested", md.ComposeShWsh, h(48, 0, 0, 1), ""},
		{"sh-wsh, P2WSH", md.ComposeShWsh, h(48, 0, 0, 2), "m/48'/0'/0'/1'"},
	} {
		want, off := composerOriginMismatch(tc.w, tc.origin)
		got := ""
		if off {
			got = composerOriginText(want)
		}
		if got != tc.want {
			t.Errorf("%s: expected origin %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestComposerSeatingWarnsOfAnotherScriptsKey (F-521): under tr a key declared
// at a P2WSH origin was seated without a word. It still seats, with a warning
// that names both origins, when it is seated and on Key mapping.
//
// MUTATION: drop the notice in composerSeatFlow, or the line in
// composerMappingLines.
func TestComposerSeatingWarnsOfAnotherScriptsKey(t *testing.T) {
	seat := func(w md.ComposeWrapper) (screens string, mapping string) {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		ctx.sysw = composerSessionWith([]string{composerTestKeyRecord, composerTestKeyRecord2}, nil)
		st := &composerState{reg: &seedRegistry{}, list: md.PathList{Wrapper: w,
			Paths: []md.SpendPath{{Keys: &md.KeySet{K: 2, N: 2, Sorted: true}}}}}
		composerSizeAssignments(st)
		st.sources = composerKeySources(ctx)
		done := false
		frame, quit := runUI(ctx, func() {
			composerSeatFlow(ctx, &descriptorTheme, st)
			done = true
		})
		defer quit()
		var seen []string
		for i := 0; i < 24 && !done; i++ {
			c, ok := frame()
			if !ok {
				break
			}
			seen = append(seen, c)
			click(&ctx.Router, Button3)
		}
		if st.assigned[0].src < 0 || st.assigned[1].src < 0 {
			t.Fatalf("wrapper %v: the two keys were not seated.\nFrames: %q", w, seen)
		}
		return strings.Join(seen, "\n"), strings.Join(composerMappingLines(st), "\n")
	}

	assertModalBodyFits(t, "the F-521 path warning", errorScreenBody,
		composerCopyNotExpectedPath(31, "m/48'/0'/2147483647'/2'", "m/48'/0'/2147483647'/3'"))

	const head = "NOT THE EXPECTED PATH"
	screens, mapping := seat(md.ComposeWsh)
	if uiContains(screens, head) || strings.Contains(mapping, head) {
		t.Fatalf("control: a P2WSH key warns under wsh.\nscreens %q\nmapping %q", screens, mapping)
	}
	screens, mapping = seat(md.ComposeTr)
	for _, want := range []string{head, "Slot @0", "Slot @1", "/2'", "/3'"} {
		if !uiContains(screens, want) {
			t.Errorf("seating under tr never says %q.\nFrames: %q", want, screens)
		}
		if !strings.Contains(mapping, want) {
			t.Errorf("Key mapping under tr does not say %q:\n%s", want, mapping)
		}
	}
}

func TestLegacyOriginWarning(t *testing.T) {
	var st composerState
	st.list.Wrapper = md.ComposeSh
	st.assigned = []composerAssignment{{src: 0, origin: []md.PathComponent{{Value: 45, Hardened: true}}}}
	got := composerOriginWarning(&st, 0)
	if !strings.Contains(got, "m/45'") || !strings.Contains(got, "device default") || strings.Contains(got, "expects a key") {
		t.Errorf("misleading legacy warning: %s", got)
	}
	assertModalBodyFits(t, "legacy origin", errorScreenBody, got)
}
