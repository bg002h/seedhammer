package gui

import "testing"

// sh-preloaded-edge-edit-advice: the seed-passphrase plate refuses every edit,
// and says so for an edge space too.
func TestFixHuntShPreloadedPlateEdgeSpaceIsAnEdit(t *testing.T) {
	for _, edit := range []string{"hunter2 ", " hunter2", " "} {
		h := newPPHarness(t)
		h.start(func() {
			engravePassphraseFlowPreloaded(h.ctx, &descriptorTheme, []byte("hunter2"), "A1B2C3D4", "5E6F7A8B", "1A2B3C4D")
		})
		h.mustReach("Source:")
		h.tapNav(Button3)
		h.mustReach("7/100")
		ftSetText(h, edit)
		h.tapWidget("ok")
		h.mustReach("The passphrase was changed.")
	}
}
