package gui

// §10.2.4's residency seam.
//
// "Resident" is a LIFETIME, not a buffer scan (§10.2.4 as amended 2026-08-09).
// seal.RecordsResident() reads false from the instant a plate is built, while
// the flow still holds codex32.String, the parsed words, and the plate's SPLINE
// CLOSURE -- an iter.Seq over the plaintext, not a rendering (F-83 as
// corrected). The spec therefore FORBIDS that predicate as the timer's key, and
// this guard's lifetime is the key instead.
//
// The bracket is unlockSecretSession's own first and last act, so the window is
// exactly "secrets decrypted and being offered" to "the last secret plate has
// left the screen". The gaps at its edges are frame-free straight-line code.
type wipeGuard struct {
	// job is the engrave job currently cutting a secret plate, nil otherwise.
	// Registered by the two unlock engrave arms around their Engrave call.
	job *engraveJob
	// subject overrides §10.2.4's warning text for a bracket whose walk-away
	// window is protecting something other than row 1's "decrypted seed
	// material" -- currently only row 4's in-flight passphrase
	// (unlockPassphraseFlow's own bracket). Empty means row 1's default.
	// Deliberately NOT read by armed(): the subject is what the warning SAYS,
	// never whether the timer runs, so it cannot become a second, harder-to-
	// audit way to gate arming.
	subject string
}

// wipeNowHook forces a wipe on Run's next tick. Nil in production.
//
// It exists so the UNWIND can be tested on the commit that introduces it:
// §10.2.4's timer arrives a task later, and `wiping` is a local inside
// runWithFlow with no other seam, so without this there is no reachable path
// that sets it and none of the unwind's mutation rows can be run.
var wipeNowHook func() bool

// armed reports whether §10.2.4's timer should be running.
//
// nil receiver -- no secret session open -- is the overwhelmingly common case
// and costs two nil checks per Run tick.
//
// A RUNNING job disarms it: §10.2.4 row 2, never wipe mid-plate with the needle
// down. engraveStopping does NOT disarm (secmn batch D, Brian 2026-12-06): a
// stop returns at the next knot (gui/engraver.go, quit is checked per knot), so
// the existing idle clock bounds it, and a stop that hangs must not hold the
// idle wipe off for ever. A stop starts the fresh window at the request
// (Running to Stopping), without waiting for Stopped. Note what is deliberately NOT
// here: screen visibility. Row 2 as amended keys on the JOB, so the
// hold-to-start and plate-done screens are ARMED -- they are walk-away states
// with secrets still held.
func (g *wipeGuard) armed() bool {
	if g == nil {
		return false
	}
	if j := g.job; j != nil {
		switch j.Status().State {
		case engraveRunning:
			return false
		}
	}
	return true
}

// warningSubject reports the sentence §10.2.4's warning should open with.
// Run only calls this once armed() has already read true, which itself
// requires g != nil -- the nil case is handled anyway so this needs no
// caller-side guard of its own.
func (g *wipeGuard) warningSubject() string {
	if g != nil && g.subject != "" {
		return g.subject
	}
	return wipeWarningSubjectSecret
}
