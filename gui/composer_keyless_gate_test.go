package gui

import (
	"testing"
	"testing/synctest"

	"seedhammer.com/md"
)

// TestComposerFinalGateNamesACheckThatExists (F-522): the last gate told the
// holder of a key-less template to compare its first receive address, and a
// key-less template has none. It names the Template-ID there, and keeps the
// address for a policy that has its keys.
//
// MUTATION: draw composerCopyNothingChecked for both.
func TestComposerFinalGateNamesACheckThatExists(t *testing.T) {
	seated, _, keyed := composerCardFixture(t)
	bare := &composerState{reg: &seedRegistry{}, list: md.PathList{Wrapper: md.ComposeWsh,
		Paths: []md.SpendPath{{Keys: &md.KeySet{K: 2, N: 3, Sorted: true}}}}}
	composerSizeAssignments(bare)
	template, err := composerTemplateChunksFor(bare)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name         string
		st           *composerState
		chunks       []string
		want, absent string
	}{
		{"key-less", bare, template, "md inspect", "compare your own first two receive addresses"},
		{"seated", seated, keyed, "compare your own first two receive addresses", "md inspect"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newPlatform()
				p.display = sh2DisplaySize
				ctx := NewContext(p)
				frame, quit := runUI(ctx, func() {
					composerConsentFlow(ctx, &descriptorTheme, tc.st, tc.chunks)
				})
				defer quit()
				if got, ok := pumpUntil(frame, "Review", 12); !ok {
					t.Fatalf("the review never drew.\nLast frame: %q", got)
				}
				composerPageToEnd(t, ctx, frame)
				got, ok := pumpUntil(frame, "Nothing outside this device", 12)
				if !ok {
					t.Fatalf("the final gate never drew.\nLast frame: %q", got)
				}
				if !uiContains(got, tc.want) {
					t.Errorf("the gate does not say %q.\nFrame: %q", tc.want, got)
				}
				if uiContains(got, tc.absent) {
					t.Errorf("the gate says %q, which this artefact cannot answer.\nFrame: %q", tc.absent, got)
				}
			})
		})
	}
	assertModalBodyFits(t, "the key-less final gate", confirmWarningBody,
		composerConfirmBody(composerCopyNothingCheckedKeyless()))
}
