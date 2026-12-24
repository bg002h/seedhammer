package gui

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
	"unicode/utf8"

	"seedhammer.com/sysw"
)

// A pass: record longer than the 100-byte passphrase buffer is refused on both
// roads into BIP-39 Password. Cut to fit, it would be engraved as a passphrase
// that opens a different wallet (sh-pass-record-truncated-at-100).

var ppOverLimitRecords = []struct {
	name, record, says string
}{
	{"101 characters", strings.Repeat("a", 101), "Too long: 101 characters."},
	{"104 characters", strings.Repeat("ab12", 26), "Too long: 104 characters."},
	// The cut would fall inside the two bytes of the e-acute.
	{"100 characters in 101 bytes", strings.Repeat("a", 99) + "é", "Too long: 101 bytes."},
	// The cut would leave 100 printable ASCII characters, which pass every check.
	{"100 ASCII then one more", strings.Repeat("a", 100) + "é", "Too long: 101 characters."},
	{"multi-byte across the limit", strings.Repeat("a", 97) + "€€€€", "Too long: 101 characters."},
	{"60 characters in 120 bytes", strings.Repeat("é", 60), "Too long: 120 bytes."},
}

func ppRecordRefused(t *testing.T, h *ppHarness, says string, secret *[]byte, built *int, done *bool) {
	t.Helper()
	h.mustReach(says)
	if want := "At most 100 characters fit on one plate. A shortened passphrase opens a different wallet, so keep an existing one another way."; !uiContains(h.content, want) {
		t.Fatalf("the refusal does not name the limit; got %q", h.content)
	}
	ppLeftWithNothing(t, h, secret, built, done)
}

// ppUndrawableRecordSays is the text a holder reads; it is written out here so
// that the row fails if the device says something else.
const ppUndrawableRecordSays = "The record has a character that is not printable ASCII, so it was not used. A changed passphrase opens a different wallet, so keep an existing one another way."

// ppLeftWithNothing dismisses a refusal and checks that the program left, built
// no plate and wiped its buffer.
func ppLeftWithNothing(t *testing.T, h *ppHarness, secret *[]byte, built *int, done *bool) {
	t.Helper()
	h.tapNav(Button3)
	for i := 0; i < 8 && !*done; i++ {
		h.frame()
	}
	if !*done {
		t.Fatalf("the program did not leave after the refusal; last frame %q", h.content)
	}
	if *built != 0 {
		t.Fatalf("a plate was built %d times from a refused record", *built)
	}
	if len(*secret) == 0 || !bytes.Equal(*secret, make([]byte, len(*secret))) {
		t.Fatalf("the flow's buffer was not wiped: %d bytes, %d not zero", len(*secret), len(*secret)-bytes.Count(*secret, []byte{0}))
	}
}

func ppRecordHooks(t *testing.T) (secret *[]byte, plate *[]byte, built *int) {
	t.Helper()
	secret, plate, built = new([]byte), new([]byte), new(int)
	passphraseSecretHook = func(s []byte) { *secret = s }
	passphrasePlateHook = func(s []byte, _, _ string, _ bool) {
		*built++
		*plate = append([]byte(nil), s...)
	}
	t.Cleanup(func() { passphraseSecretHook, passphrasePlateHook = nil, nil })
	return secret, plate, built
}

// ppScanRecord reads a pass: record the way a tag is read.
func ppScanRecord(t *testing.T, record string) passScan {
	t.Helper()
	r := strings.NewReader(sysw.PassPrefix + hex.EncodeToString([]byte(record)))
	s := new(scanner)
	for {
		obj, err := s.Scan(r)
		if errors.Is(err, errScanInProgress) {
			continue
		}
		if err != nil && !errors.Is(err, io.EOF) {
			t.Fatal(err)
		}
		if obj == nil {
			continue
		}
		scan, ok := obj.(passScan)
		if !ok {
			t.Fatalf("the tag scanned as %T", obj)
		}
		return scan
	}
}

func TestPassphraseRecordOverLimitRefusedFromTag(t *testing.T) {
	for _, tc := range ppOverLimitRecords {
		t.Run(tc.name, func(t *testing.T) {
			h := newPPHarness(t)
			secret, _, built := ppRecordHooks(t)
			scan := ppScanRecord(t, tc.record)
			done := false
			h.start(func() {
				engraveObjectFlow(h.ctx, &descriptorTheme, scan)
				done = true
			})
			ppRecordRefused(t, h, tc.says, secret, built, &done)
			if !bytes.Equal(scan, make([]byte, len(scan))) {
				t.Fatal("the scanned record was not wiped")
			}
		})
	}
}

func TestPassphraseRecordOverLimitRefusedFromPayload(t *testing.T) {
	for _, tc := range ppOverLimitRecords {
		t.Run(tc.name, func(t *testing.T) {
			h := newPPHarness(t)
			h.ctx.sysw = sessionHolding(sysw.PassPrefix + hex.EncodeToString([]byte(tc.record)))
			secret, _, built := ppRecordHooks(t)
			done := false
			h.start(func() {
				engravePassphraseFlow(h.ctx, &descriptorTheme)
				done = true
			})
			h.mustReach("Password from where?")
			h.tapNav(Button3) // FROM PAYLOAD
			ppRecordRefused(t, h, tc.says, secret, built, &done)
		})
	}
}

// A record with a character the passphrase screen cannot draw is refused before
// that screen. Shown there, "café" reads "caf", and one backspace after the
// printable-ASCII refusal takes off the unseen letter and cuts a plate for "caf".
func TestPassphraseRecordWithUndrawableCharacterRefused(t *testing.T) {
	for _, tc := range []struct{ name, record string }{
		{"e-acute at the end", "café"},
		{"e-acute first", "état"},
		{"tab", "ab\tcd"},
		{"newline at the end", "abcd\n"},
		{"DEL", "abcd\x7f"},
		{"100 bytes, the last two one letter", strings.Repeat("a", 98) + "é"},
	} {
		for _, road := range []string{"tag", "payload"} {
			t.Run(tc.name+" from "+road, func(t *testing.T) {
				h := newPPHarness(t)
				secret, _, built := ppRecordHooks(t)
				done := false
				var scan passScan
				if road == "tag" {
					scan = ppScanRecord(t, tc.record)
					h.start(func() {
						engraveObjectFlow(h.ctx, &descriptorTheme, scan)
						done = true
					})
				} else {
					h.ctx.sysw = sessionHolding(sysw.PassPrefix + hex.EncodeToString([]byte(tc.record)))
					h.start(func() {
						engravePassphraseFlow(h.ctx, &descriptorTheme)
						done = true
					})
					h.mustReach("Password from where?")
					h.tapNav(Button3) // FROM PAYLOAD
				}
				h.mustReach(ppUndrawableRecordSays)
				ppLeftWithNothing(t, h, secret, built, &done)
				if !bytes.Equal(scan, make([]byte, len(scan))) {
					t.Fatal("the scanned record was not wiped")
				}
			})
		}
	}
	assertModalBodyFits(t, ppUndrawableRecordSays, errorScreenBody, ppUndrawableRecordSays)
}

// A record of exactly 100 characters reaches the plate whole, from both roads.
func TestPassphraseRecordAtLimitReachesThePlate(t *testing.T) {
	record := strings.Repeat("Zx9#", 25)
	if utf8.RuneCountInString(record) != 100 {
		t.Fatal("fixture is not 100 characters")
	}
	for _, road := range []string{"tag", "payload"} {
		t.Run(road, func(t *testing.T) {
			h := newPPHarness(t)
			_, plate, built := ppRecordHooks(t)
			if road == "tag" {
				scan := ppScanRecord(t, record)
				h.start(func() { engraveObjectFlow(h.ctx, &descriptorTheme, scan) })
			} else {
				h.ctx.sysw = sessionHolding(sysw.PassPrefix + hex.EncodeToString([]byte(record)))
				h.start(func() { engravePassphraseFlow(h.ctx, &descriptorTheme) })
				h.mustReach("Password from where?")
				h.tapNav(Button3)
			}
			h.mustReach("Source")
			h.tapNav(Button3)
			h.mustReach("100/100")
			h.tapWidget("ok")
			h.mustReach("Seed FP")
			h.tapWidget("ok")
			h.mustReach("Comb FP")
			h.tapWidget("ok")
			h.mustReach("A QR is")
			h.tapNav(Button3)
			h.mustReach("Confirm")
			h.tapNav(Button3)
			for i := 0; i < 8 && *built == 0; i++ {
				h.frame()
			}
			if string(*plate) != record {
				t.Fatalf("the plate got %d bytes, not the record", len(*plate))
			}
		})
	}
}

// The refusal is read without scrolling, at the largest count a tag can carry.
func TestPassphraseRecordTooLongFitsTheModal(t *testing.T) {
	for _, body := range []string{
		"Too long: 4090 characters. At most 100 characters fit on one plate. A shortened passphrase opens a different wallet, so keep an existing one another way.",
		"Too long: 4090 bytes. At most 100 characters fit on one plate. A shortened passphrase opens a different wallet, so keep an existing one another way.",
	} {
		assertModalBodyFits(t, body, errorScreenBody, body)
	}
}
