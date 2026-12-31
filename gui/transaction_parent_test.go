package gui

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
)

// A payment that spends a pay-to-anchor output, as a set and as a `tx:` record: cut
// beside the `parent:` record that proves the anchor, and refused without it.
func TestAPaymentThatSpendsAnAnchorIsCutBesideItsParent(t *testing.T) {
	raw, err := os.ReadFile("../mt/testdata/anchor_parent_v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var pair struct {
		Payment string
		Strings []string
		Bare    string `json:"parent_without_witness"`
	}
	if err := json.Unmarshal(raw, &pair); err != nil {
		t.Fatal(err)
	}
	const why = "An input that spends a pay-to-anchor output needs no signature: pack it with `me sysw pack --parent`. "
	parent := "parent:" + pair.Bare
	for name, records := range map[string][]string{"set": pair.Strings, "tx": {"tx:" + pair.Payment}} {
		alone := payloadCandidateFor(t, records)
		if alone.confirmed || !strings.Contains(alone.problem, why) {
			t.Errorf("%s without the parent: confirmed %v, %q", name, alone.confirmed, alone.problem)
		}
		// The record stands anywhere in the payload.
		for _, all := range [][]string{append(slices.Clone(records), parent), append([]string{parent}, records...)} {
			c := payloadCandidateFor(t, all)
			if !c.confirmed || c.problem != "" {
				t.Fatalf("%s beside its parent: confirmed %v, %q", name, c.confirmed, c.problem)
			}
			plates, _, _, err := planTransactionQRPlates(newPlatform(), c)
			if err != nil || len(plates) == 0 {
				t.Errorf("%s: no plates: %v", name, err)
			}
		}
	}
	// The whole way to a plate; the parent is never offered.
	synctest.Test(t, func(t *testing.T) {
		w := newTxWalk(t, append(slices.Clone(pair.Strings), parent)...)
		defer w.quit()
		w.until("Engrave this transaction?")
		readAndContinue(w.ctx, w.frame)
		w.until("Choose plate kind")
		w.confirm() // TEXT PLATES is choice 0
		w.until("Engrave?")
	})
}
