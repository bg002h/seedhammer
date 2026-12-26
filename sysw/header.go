package sysw

import (
	"encoding/binary"
	"errors"
	"fmt"
)

var (
	ErrTooShort = errors.New("sysw: shorter than a header")
	ErrBadMagic = errors.New("sysw: not a systemwide container")
	// ErrVersion and ErrReserved are SPEC_versioning_v0_1 R51's two refusals.
	// errors.Is matches ErrVersion for every other version; the text is
	// versionError's.
	ErrVersion        = errors.New("sysw: unknown version")
	ErrReserved       = errors.New("payload: reserved bits are not 0")
	ErrKDF            = errors.New("sysw: unknown kdf")
	ErrAEAD           = errors.New("sysw: unknown aead")
	ErrSectionTooLong = errors.New("sysw: section too long")
	ErrIterations     = errors.New("sysw: iteration count out of range")
	// ErrUnsealedField matches every unsealedFieldError.
	ErrUnsealedField = errors.New("sysw: a field that only a sealed container uses is set")
)

// versionError refuses a container of another version.
type versionError byte

func (v versionError) Error() string {
	return fmt.Sprintf("payload version %d is not one this release reads (it reads %d)", byte(v), Version)
}

func (versionError) Is(target error) bool { return target == ErrVersion }

// unsealedFieldError refuses a container in which nothing is encrypted and this
// field, which only a sealed one uses, is not zero. The words are the host's
// (me-cli sysw/wire.rs `WireError::holder_text`).
type unsealedFieldError string

func (f unsealedFieldError) Error() string {
	return "payload: " + string(f) + " must be zero when nothing is encrypted"
}

func (unsealedFieldError) Is(target error) bool { return target == ErrUnsealedField }

// ParseHeader bound-checks before anything else uses these numbers.
//
// EVERY check runs before any KDF work. The firmware has no active watchdog, so
// an unbounded iteration count is a hang rather than a slow open, and both
// section lengths are attacker-controlled until proven otherwise. Nothing below
// may be used for arithmetic before its bound.
func ParseHeader(buf []byte) (Header, error) {
	if len(buf) < HeaderLen {
		return Header{}, fmt.Errorf("%w: %d bytes", ErrTooShort, len(buf))
	}
	if [8]byte(buf[:8]) != MAGIC {
		return Header{}, ErrBadMagic
	}
	if buf[8] != Version {
		return Header{}, versionError(buf[8])
	}
	if buf[11] != 0 {
		return Header{}, ErrReserved
	}
	var h Header
	h.Iterations = binary.BigEndian.Uint32(buf[12:16])
	copy(h.Salt[:], buf[16:32])
	copy(h.IV[:], buf[32:44])
	h.PubLen = binary.BigEndian.Uint32(buf[44:48])
	h.CtLen = binary.BigEndian.Uint32(buf[48:52])

	// Compared as uint32, NOT widened to int. `int` is 32 bits on the device
	// (Cortex-M33 via tinygo), so `int(h.PubLen)` is NEGATIVE for any pub_len
	// with the top bit set and the cap is bypassed. Measured under GOARCH=386:
	// pub_len=0x80000000 gives int()=-2147483648, and pub_len=0xFFFFFFFF gives
	// int()=-1 with TotalLen()=67 -- a small POSITIVE length the device would
	// have accepted while the 64-bit host rejects the same bytes. The Rust
	// primary compares `as usize`, which is unsigned and correct on both widths;
	// this is a Go-only porting error, so it is fixed here as convergence.
	if h.PubLen > MaxSectionLen || h.CtLen > MaxSectionLen {
		return Header{}, fmt.Errorf("%w: pub_len=%d ct_len=%d cap=%d",
			ErrSectionTooLong, h.PubLen, h.CtLen, MaxSectionLen)
	}
	if h.Sealed() {
		if buf[9] != KDFPBKDF2SHA256 {
			return Header{}, fmt.Errorf("%w: %d", ErrKDF, buf[9])
		}
		if buf[10] != AEADAES256GCM {
			return Header{}, fmt.Errorf("%w: %d", ErrAEAD, buf[10])
		}
		if h.Iterations < MinIterations || h.Iterations > MaxIterations {
			return Header{}, fmt.Errorf("%w: %d", ErrIterations, h.Iterations)
		}
		return h, nil
	}
	// One payload has one container: a byte here would be read by nobody.
	for _, f := range [...]struct {
		name     string
		from, to int
	}{{"kdf", 9, 10}, {"aead", 10, 11}, {"iterations", 12, 16}, {"salt", 16, 32}, {"iv", 32, 44}} {
		for _, b := range buf[f.from:f.to] {
			if b != 0 {
				return Header{}, unsealedFieldError(f.name)
			}
		}
	}
	return h, nil
}

// Encode exists for TESTS and for the conformance harness. The device never
// writes a container; see the package comment.
func (h Header) Encode() [HeaderLen]byte {
	var out [HeaderLen]byte
	copy(out[:8], MAGIC[:])
	out[8] = Version
	if h.Sealed() {
		out[9] = KDFPBKDF2SHA256
		out[10] = AEADAES256GCM
	}
	binary.BigEndian.PutUint32(out[12:16], h.Iterations)
	copy(out[16:32], h.Salt[:])
	copy(out[32:44], h.IV[:])
	binary.BigEndian.PutUint32(out[44:48], h.PubLen)
	binary.BigEndian.PutUint32(out[48:52], h.CtLen)
	return out
}
