//go:build tinygo && rp2350

package main

import (
	"crypto/rand"
	"crypto/sha256"
	"device/rp"
	"encoding/binary"
	"errors"
	"time"
)

// TinyGo has no crypto/rand source for the RP2350: rand.Reader is nil there and
// rand.Read stops the machine with "no rng". The chip has a true random number
// generator, so the device build puts it behind rand.Reader itself.
func init() {
	rand.Reader = new(trng)
}

// errTRNG is returned when the generator keeps failing the tests it runs on its
// own output. scripts/refugium-elf-check.sh looks for this text in both ELFs.
var errTRNG = errors.New("the chip's random number generator failed its own tests")

const (
	trngTries   = 8
	trngTimeout = 2 * time.Second // a block takes about 1/3 s
	trngErrors  = rp.TRNG_RNG_ISR_AUTOCORR_ERR | rp.TRNG_RNG_ISR_CRNGT_ERR | rp.TRNG_RNG_ISR_VN_ERR
)

// trng reads the RP2350's generator with its reset settings: the von Neumann
// corrector and all three tests on, the longest sampling interval. Two blocks of
// 192 bits are hashed to 256 bits.
type trng struct {
	pool [sha256.Size]byte
	left int
}

func (t *trng) Read(p []byte) (int, error) {
	n := 0
	for n < len(p) {
		if t.left == 0 {
			if err := t.fill(); err != nil {
				return n, err
			}
		}
		src := t.pool[len(t.pool)-t.left:]
		c := copy(p[n:], src)
		clear(src[:c]) // no byte is given out twice
		t.left -= c
		n += c
	}
	return n, nil
}

func (t *trng) fill() error {
	var raw [48]byte
	if err := trngBlock(raw[:24]); err != nil {
		return err
	}
	if err := trngBlock(raw[24:]); err != nil {
		return err
	}
	t.pool = sha256.Sum256(raw[:])
	t.left = len(t.pool)
	clear(raw[:])
	return nil
}

func trngBlock(b []byte) error {
	defer rp.TRNG.RND_SOURCE_ENABLE.Set(0)
	for range trngTries {
		// A failed autocorrelation test is cleared by a reset only.
		rp.RESETS.RESET.SetBits(rp.RESETS_RESET_TRNG)
		rp.RESETS.RESET.ClearBits(rp.RESETS_RESET_TRNG)
		for !rp.RESETS.RESET_DONE.HasBits(rp.RESETS_RESET_DONE_TRNG) {
		}
		rp.TRNG.RND_SOURCE_ENABLE.Set(rp.TRNG_RND_SOURCE_ENABLE_RND_SRC_EN)
		for start := time.Now(); time.Since(start) < trngTimeout; time.Sleep(time.Millisecond) {
			if rp.TRNG.RNG_ISR.Get()&trngErrors != 0 {
				break
			}
			if !rp.TRNG.TRNG_VALID.HasBits(rp.TRNG_TRNG_VALID_EHR_VALID) {
				continue
			}
			binary.LittleEndian.PutUint32(b[0:], rp.TRNG.EHR_DATA0.Get())
			binary.LittleEndian.PutUint32(b[4:], rp.TRNG.EHR_DATA1.Get())
			binary.LittleEndian.PutUint32(b[8:], rp.TRNG.EHR_DATA2.Get())
			binary.LittleEndian.PutUint32(b[12:], rp.TRNG.EHR_DATA3.Get())
			binary.LittleEndian.PutUint32(b[16:], rp.TRNG.EHR_DATA4.Get())
			binary.LittleEndian.PutUint32(b[20:], rp.TRNG.EHR_DATA5.Get())
			return nil
		}
	}
	return errTRNG
}
