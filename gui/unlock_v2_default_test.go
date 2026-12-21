//go:build !refugium

package gui

import "testing"

// GUARD (green today): the default build keeps the ms1 plate as text + QR of
// the string, titled with its id. SH-4's SeedQR selector is profile-gated.
func TestDefaultBuildSealedMS1Unchanged(t *testing.T) {
	c := unlockedPayload(t, "C")
	rec := string(c.Secret[0].Record)
	got := engravingBytes(t, cutPlan(t, c, 0))
	if string(got) != string(wantDefaultPlan(t, rec, "")) {
		t.Errorf("vector C's ms1 plate is not EngraveSeedString titled with its id")
	}
}
