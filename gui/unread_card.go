package gui

import (
	"errors"

	"seedhammer.com/codex32"
	"seedhammer.com/md"
	"seedhammer.com/mk"
	"seedhammer.com/mt"
)

// unreadCard reports whether err refuses a card or secret this release does not read
// (SPEC_versioning_v0_1 section 4), and the sentence that says why. The device
// shows that sentence as it is (R24), never "does not decode" and never "not an
// mk1 string".
func unreadCard(err error) (string, bool) {
	var (
		wire     *md.WireVersionError
		mdDiffer *md.VersionDisagreesError
		field    *md.UnknownFieldError
		mkWire   *mk.VersionError
		mkDiffer *mk.VersionDisagreesError
		mkType   *mk.TypeError
		mtWire   *mt.VersionError
		msWire   *codex32.MSVersionError
		msKind   *codex32.MSKindError
	)
	switch {
	case errors.As(err, &wire):
		return wire.Error(), true
	case errors.As(err, &mdDiffer):
		return mdDiffer.Error(), true
	case errors.As(err, &field):
		return field.Error(), true
	case errors.As(err, &mkWire):
		return mkWire.Error(), true
	case errors.As(err, &mkDiffer):
		return mkDiffer.Error(), true
	case errors.As(err, &mkType):
		return mkType.Error(), true
	case errors.Is(err, mk.ErrReservedBits):
		return mk.ErrReservedBits.Error(), true
	case errors.As(err, &mtWire):
		return mtWire.Error(), true
	case errors.As(err, &msWire):
		return msWire.Error(), true
	case errors.As(err, &msKind):
		return msKind.Error(), true
	}
	return "", false
}

// unreadCardOr is unreadCard's sentence, or other for any other refusal.
func unreadCardOr(err error, other string) string {
	if text, ok := unreadCard(err); ok {
		return text
	}
	return other
}
