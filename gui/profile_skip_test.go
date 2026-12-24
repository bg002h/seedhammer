package gui

import "testing"

// skipUnderRefugium is how a DEFAULT-build test steps aside under -tags
// refugium (Refugium plan F7 §4.5, R0 M-4). It skips only when the profile is
// on, so the default suite runs every one of these tests as before; and the
// skip message always starts "refugium profile:", which is what
// scripts/refugium-tagged-test.sh accepts and counts -- any other SKIP fails
// that run.
//
// A test skips for one of the reasons below, each a behaviour the Refugium
// build changes on purpose. The Refugium side of each is pinned by the
// refugium-tagged test files.
func skipUnderRefugium(t testing.TB, why string) {
	t.Helper()
	if refugiumProfile {
		t.Skip("refugium profile: " + why)
	}
}

const (
	// §4.2: no tag is read, and the scan rows/offers are gone, so a test that
	// presents a tag or selects a row by its index is driving another build.
	refugiumSkipNFC = "no tag is read and no scan is offered (F7 §4.2)"
	// The passphrase is typed on the device only.
	refugiumSkipPassRecord = "a payload holding a pass: record is refused at load (F7 §4.3)"
	// §4.2: both verify flows refuse the readback before the seed is retyped.
	refugiumSkipVerify = "verify refuses the readback: this build reads no card (F7 §4.2)"
	// FIX sec-sh-sysw-plaintext-refuse: an unsealed payload holding a secret
	// class is refused at load, before the digest.
	refugiumSkipPlaintextSecret = "an unsealed payload holding a secret is refused at load (FIX sec-sh-sysw-plaintext-refuse)"

	// S1b 14.6: the sealed ms1 plate is cut as a Standard SeedQR plate, not
	// as the string's text and QR.
	refugiumSkipSealedMS1SeedQR = "the sealed ms1 plate is a SeedQR plate in this build (S1b 14.6)"
)

// ppQuestion is the passphrase step's needle, the same in both builds.
const ppQuestion = "Add a BIP-39 passphrase?"

// carouselRights is how many Right steps reach program p from Backup Wallet.
// Drivers navigate by program with it instead of by a fixed count.
func carouselRights(p program) int { return int(p - backupWallet) }

// composerDoorRow is the index of the composer door's row labelled label, in
// THIS build and session (recheck I-2r): drivers pick door rows by label,
// because the profile drops "Scan cards" from the head of the door.
func composerDoorRow(t testing.TB, ctx *Context, label string) int {
	t.Helper()
	choices, _ := composerDoorRows(ctx)
	for i, c := range choices {
		if c == label {
			return i
		}
	}
	t.Fatalf("the composer door has no %q row: %q", label, choices)
	return -1
}

// takePayloadOffer answers a payload offer ("Cards from where?") with its
// FROM PAYLOAD row in the default build. Under the Refugium profile syswChoose
// takes the payload without drawing the offer (there is nothing to choose
// against), so there is nothing to wait for or press (recheck I-2r).
func takePayloadOffer(t testing.TB, ctx *Context, frame func() (string, bool), needle string, frames int) {
	t.Helper()
	if refugiumProfile {
		return
	}
	if got, ok := pumpUntil(frame, needle, frames); !ok {
		t.Fatalf("the payload offer %q never drew.\nLast frame: %q", needle, got)
	}
	click(&ctx.Router, Button3) // FROM PAYLOAD, row 0
}
