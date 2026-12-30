package gui

import (
	"slices"
	"testing"

	"seedhammer.com/md"
)

// TestKeyedCardGivesTheSignersXpubs: the keys of the card carry the parent
// fingerprint that the xpubs state, so their text is the signers' own.
func TestKeyedCardGivesTheSignersXpubs(t *testing.T) {
	const xpub = "tpubDFH9dgzveyD8zTbPUFuLrGmCydNvxehyNdUXKJAQN8x4aZ4j6UZqGfnqFrD4NqyaTVGKbvEW54tsvPTK2UoSbCC1PJY8iCNiwTL3RWZEheQ"
	k, err := accountKeyFromXpub(xpub)
	if err != nil {
		t.Fatal(err)
	}
	if want := [4]byte{0xba, 0xc1, 0x48, 0x39}; k.ParentFingerprint != want {
		t.Errorf("parent fingerprint %x, want %x", k.ParentFingerprint, want)
	}
	keys, ok := expandedKeysToBip380([]md.ExpandedKey{{
		Xpub: k.Key, XpubPresent: true, ParentFingerprint: k.ParentFingerprint,
	}})
	if !ok || len(keys) != 1 || keys[0].ParentFingerprint != 0xbac14839 {
		t.Errorf("got %+v, %v", keys, ok)
	}
}

// TestReviewSaysWhatACardWithoutFingerprintsLacks: on both build flows.
func TestReviewSaysWhatACardWithoutFingerprintsLacks(t *testing.T) {
	const omitted = "A signing device finds its own key by its fingerprint. With the full policy md1 alone " +
		"you could watch this wallet but not sign for it. To include them, go back and build " +
		"again. For a template used for many wallets, leave them out."
	for _, include := range []bool{false, true} {
		lines := buildReviewLines(md.MultisigWsh, "wallet tie: 7cb27ebf", nil, nil, include, nil, nil)
		if got := slices.Contains(lines, omitted); got == include {
			t.Errorf("fingerprints included %v: the line is there: %v", include, got)
		}
	}

	st := &composerState{assigned: []composerAssignment{
		{src: 0, fpPresent: true, fingerprint: [4]byte{1}}, {src: 1}, {src: -1}, {src: 2, fpPresent: true},
	}}
	const want = "No fingerprint for @1, @3. A signing device finds its own key by it: with the full policy md1 " +
		"alone no device could sign for @1, @3."
	if !slices.Contains(composerMappingLines(st), want) {
		t.Error("the review does not show it")
	}
	if got := composerNoFingerprintBody(st); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	st.assigned[1].fpPresent = true
	st.assigned[1].fingerprint, st.assigned[3].fingerprint = [4]byte{1}, [4]byte{1}
	if got := composerNoFingerprintBody(st); got != "" {
		t.Errorf("every seated slot has one, and it says: %s", got)
	}
}

// TestBuildTemplateKeepsTheFingerprints: only when they were asked for.
func TestBuildTemplateKeepsTheFingerprints(t *testing.T) {
	for _, include := range []bool{false, true} {
		tmpl, err := buildTemplate(wshSortedmultiChunks, include)
		if err != nil {
			t.Fatal(err)
		}
		_, keys, err := md.ExpandWalletPolicyChunks(tmpl)
		if err != nil {
			t.Fatal(err)
		}
		for i, k := range keys {
			if k.XpubPresent || k.FingerprintPresent != include {
				t.Errorf("include %v: @%d has a key: %v, a fingerprint: %v", include, i, k.XpubPresent, k.FingerprintPresent)
			}
		}
	}
}
