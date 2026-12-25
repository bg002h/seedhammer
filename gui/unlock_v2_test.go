package gui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"seedhammer.com/backup"
	"seedhammer.com/bip39"
	"seedhammer.com/codex32"
	"seedhammer.com/engrave"
	"seedhammer.com/font/constant"
	"seedhammer.com/seal"
)

// SH-4 (fork plan work item A): the device half of MNEMBLOB v2. Spec S1b 14.4
// (titles on screen and steel, T-1/T-2), 14.5 (the n-word password). The KDF is
// the real seal.NewDeriver at the header's real iteration count (plan section 7:
// 600,000 measured 73 ms on the host); no fake key exists.

const (
	t1Text       = "This payload's plate titles do not match its seed records. Nothing was opened."
	wrongPwBody  = "Wrong password, or this payload has been altered."
	nWordNoticeA = "Enter the 6-word plates password for this payload."
	nWordNoticeB = "These words are the payload's password. They are NOT a seed and no wallet is derived from them."
)

// reach pumps up to budget frames (a 600,000-iteration derivation is about
// 1,200 frames on its own) and fails when want never appears.
func (h *unlockHarness) reach(budget int, want string) string {
	h.t.Helper()
	if !h.pump(budget, want) {
		h.t.Fatalf("never reached %q in %d frames; last frame %q", want, budget, h.content)
	}
	return h.content
}

// toPassword drives a sealed v2 payload from the flow's entry to the first word
// of its n-word entry, returning the notice's frame.
func (h *unlockHarness) toPassword(hasHash bool, n int) string {
	h.t.Helper()
	if hasHash {
		h.mustReach("Public data hash")
		h.tapNav(Button3)
	}
	notice := h.mustReach(fmt.Sprintf("Enter the %d-word plates password", n))
	h.tapNav(Button3)
	h.mustReach(fmt.Sprintf("Word 1 of %d", n))
	return notice
}

// typeWords types words into the entry the harness is already at.
func (h *unlockHarness) typeWords(words []string) {
	h.t.Helper()
	for _, w := range words {
		h.typeWord(w)
	}
}

func (h *unlockHarness) drain(n int) {
	for i := 0; i < n && !*h.done; i++ {
		c, ok := h.frame()
		if !ok {
			return
		}
		h.content = c
	}
}

func fieldsOf(s string) []string { return strings.Fields(s) }

func wordsMnemonic(t *testing.T, words []string) bip39.Mnemonic {
	t.Helper()
	var m bip39.Mnemonic
	for _, w := range words {
		bw, ok := bip39.ClosestWord(strings.ToUpper(w))
		if !ok {
			t.Fatalf("%q is not a BIP-39 word", w)
		}
		m = append(m, bw)
	}
	return m
}

// ---------------------------------------------------------------------------
// 14.5: the n-word password
// ---------------------------------------------------------------------------

func TestUnlockNWordNotice(t *testing.T) {
	// V2-A, pw_form 6: the password notice, once.
	a := v2Vector(t, "V2-A")
	h := newUnlockHarness(t, payloadReaderFrom(t, a.blob(t)))
	c := h.mustReach(nWordNoticeA)
	if !uiContains(c, nWordNoticeB) {
		t.Errorf("the n-word notice's second paragraph is wrong: %q", c)
	}
	if !uiContains(c, "Sealed Payload") {
		t.Errorf("the notice is not under the program's title: %q", c)
	}
	if uiContains(c, "passphrase") {
		t.Errorf("a pw_form 6 notice still says passphrase: %q", c)
	}
	// V2-B, pw_form 12: n comes from the header.
	b := v2Vector(t, "V2-B")
	h = newUnlockHarness(t, payloadReaderFrom(t, b.blob(t)))
	if c := h.mustReach("Enter the 12-word plates password for this payload."); uiContains(c, "passphrase") {
		t.Errorf("a pw_form 12 notice still says passphrase: %q", c)
	}
	// V2-C, pw_form 0: today's notice (public section, so the hash screen first).
	cv := v2Vector(t, "V2-C")
	h = newUnlockHarness(t, payloadReaderFrom(t, cv.blob(t)))
	h.mustReach("Public data hash")
	h.tapNav(Button3)
	c = h.mustReach("Enter the 12-word passphrase for this payload.")
	if !uiContains(c, "These words are the payload's passphrase. They are NOT a seed and no wallet is derived from them.") {
		t.Errorf("V2-C does not keep today's notice: %q", c)
	}
	if uiContains(c, "plates password") {
		t.Errorf("V2-C shows the password notice: %q", c)
	}
}

func TestUnlockNWordEntry(t *testing.T) {
	// V2-B: twelve words with NO checksum gate. zoo x 12 is not a valid mnemonic
	// (its checksum word is "vote"), and it must open the payload anyway.
	b := v2Vector(t, "V2-B")
	if fieldsOf(b.Passphrase)[0] != "zoo" || len(fieldsOf(b.Passphrase)) != 12 {
		t.Fatalf("premise broken: V2-B's password is %q", b.Passphrase)
	}
	if wordsMnemonic(t, fieldsOf(b.Passphrase)).Valid() {
		t.Fatal("premise broken: zoo x 12 must not be checksum-valid")
	}
	kc := installKDFCounter(t)
	h := newUnlockHarness(t, payloadReaderFrom(t, b.blob(t)))
	h.toPassword(false, 12)
	h.typeWords(fieldsOf(b.Passphrase))
	h.reach(4096, "SECRET seed material")
	if kc.calls != 1 {
		t.Errorf("V2-B ran the KDF %d times, want 1", kc.calls)
	}

	// A complete but invalid V2-C passphrase cannot normally pass the
	// last-word picker. Inject it at entry and leave the picker with Back.
	t.Run("V2-C invalid checksum", func(t *testing.T) {
		counter := installKDFCounter(t)
		bad := wordsMnemonic(t, fieldsOf(b.Passphrase))
		unlockPassphraseWordsHook = func(m bip39.Mnemonic) { copy(m, bad) }
		t.Cleanup(func() { unlockPassphraseWordsHook = nil })
		check := newUnlockHarness(t, payloadReaderFrom(t, v2Vector(t, "V2-C").blob(t)))
		check.toPassphrase(true)
		check.tapNav(Button1)
		check.reach(128, "Not a valid passphrase, check the words.")
		if counter.calls != 0 {
			t.Fatal("invalid checksum reached the deriver")
		}
	})

	// V2-A: six slots; entry ends at slot 6 with no `done`, and the KDF starts.
	a := v2Vector(t, "V2-A")
	kc = installKDFCounter(t)
	h = newUnlockHarness(t, payloadReaderFrom(t, a.blob(t)))
	h.toPassword(false, 6)
	h.typeWords(fieldsOf(a.Passphrase))
	// The accepting OK of word 6 pumps the flow's next frame, which is the KDF's
	// first (drawn before any step); a later frame carries the measured countdown.
	c := h.content
	if !uiContains(c, "Unlocking") {
		c = h.reach(4096, "Unlocking")
	}
	if !uiContains(c, "Unlocking. This takes about 80 seconds.") {
		t.Errorf("the first KDF frame of a 600,000-iteration payload is not the 80-second estimate: %q", c)
	}
	if uiContains(c, "Word 7") {
		t.Errorf("entry did not end at slot 6: %q", c)
	}
	h.reach(4096, "SECRET seed material")
	if kc.calls != 1 || kc.iterations[0] != 600000 {
		t.Errorf("V2-A KDF calls %d iterations %v, want one run of 600000", kc.calls, kc.iterations)
	}
	if len(kc.passText) == 1 && kc.passText[0] != "beef beef beef beef beef beef" {
		t.Errorf("the password handed to the deriver is %q", kc.passText[0])
	}

	// Back after three words: no KDF, no error, the program is left.
	kc = installKDFCounter(t)
	h = newUnlockHarness(t, payloadReaderFrom(t, a.blob(t)))
	h.toPassword(false, 6)
	h.typeWords(fieldsOf(a.Passphrase)[:3])
	h.tapNav(Button1)
	for i := 0; i < 64 && !*h.done; i++ {
		c, ok := h.frame()
		if !ok {
			break
		}
		h.content = c
		for _, bad := range []string{"unreadable", "Wrong", "Unlocking", "Not a valid"} {
			if uiContains(c, bad) {
				t.Fatalf("Back after 3 words showed %q: %q", bad, c)
			}
		}
	}
	if !*h.done {
		t.Fatal("Back after 3 words did not leave the program")
	}
	if kc.calls != 0 {
		t.Errorf("Back after 3 words ran the KDF %d times", kc.calls)
	}
}

func TestUnlockNWordFirstFrame(t *testing.T) {
	h6 := seal.Header{Version: seal.VersionV2, PwForm: 6, Iterations: 600000}
	if got, want := unlockKDFLeadFor(h6, 0, 600000, 0), "Unlocking. This takes about 80 seconds."; got != want {
		t.Errorf("600,000 first frame = %q, want %q", got, want)
	}
	h6.Iterations = 600001
	if got, want := unlockKDFLeadFor(h6, 0, 600001, 0), "Unlocking. This takes about 90 seconds."; got != want {
		t.Errorf("600,001 first frame = %q, want %q", got, want)
	}
	// The same, through a real 600,001-iteration header built by sealBlobWith.
	var salt [seal.SaltLen]byte
	var iv [seal.IVLen]byte
	a := v2Vector(t, "V2-A")
	blob := sealBlobWith(t, nil, a.seedSecrets(), a.Passphrase, 600001, salt, iv, sealV2(6), sealTitles(a.Titles...))
	p := inspected(t, blob)
	if got, want := unlockKDFLeadFor(p.Header, 0, int(p.Header.Iterations), 0), "Unlocking. This takes about 90 seconds."; got != want {
		t.Errorf("sealed 600,001 header first frame = %q, want %q", got, want)
	}
	// A zero elapsed time is "no rate yet" too.
	if got, want := unlockKDFLeadFor(h6, 500, 600001, 0), "Unlocking. This takes about 90 seconds."; got != want {
		t.Errorf("zero elapsed first frame = %q, want %q", got, want)
	}
	// Later frames keep today's measured countdown.
	if got := unlockKDFLeadFor(h6, 1000, 600001, 5*time.Second); !strings.HasPrefix(got, "Unlocking. About ") {
		t.Errorf("a measured frame reads %q", got)
	}
	// A v1 or pw_form 0 payload keeps 30 seconds.
	v1 := seal.Header{Version: seal.Version, Iterations: 100000}
	if got, want := unlockKDFLeadFor(v1, 0, 100000, 0), "Unlocking. This takes about 30 seconds."; got != want {
		t.Errorf("v1 first frame = %q, want %q", got, want)
	}
	v2c := seal.Header{Version: seal.VersionV2, PwForm: 0, Iterations: 600000}
	if got, want := unlockKDFLeadFor(v2c, 0, 600000, 0), "Unlocking. This takes about 30 seconds."; got != want {
		t.Errorf("v2 pw_form 0 first frame = %q, want %q", got, want)
	}
}

func TestUnlockNWordWrongPasswordBody(t *testing.T) {
	wrong := []string{"beef", "beef", "beef", "beef", "beef", "bacon"}
	notRepeated := func(t *testing.T, h *unlockHarness) {
		t.Helper()
		h.tapNav(Button3)
		reached := false
		for i := 0; i < 64; i++ {
			c, ok := h.frame()
			if !ok {
				break
			}
			h.content = c
			if uiContains(c, "plates password for this payload") {
				t.Fatalf("the notice was shown again on the retry: %q", c)
			}
			if uiContains(c, "Word 1 of 6") {
				reached = true
				break
			}
		}
		if !reached {
			t.Fatalf("dismissing the retry body did not return to entry; last frame %q", h.content)
		}
	}

	// V2-A (no public section): password wording, "Check the words", no hash.
	a := v2Vector(t, "V2-A")
	h := newUnlockHarness(t, payloadReaderFrom(t, a.blob(t)))
	h.toPassword(false, 6)
	h.typeWords(wrong)
	c := h.reach(4096, "has been altered")
	if !uiContains(c, wrongPwBody) || !uiContains(c, "Check the words and try again.") {
		t.Errorf("V2-A wrong-password body: %q", c)
	}
	if uiContains(c, "passphrase") || uiContains(c, "Public data hash") {
		t.Errorf("V2-A wrong-password body carries passphrase or a hash: %q", c)
	}
	notRepeated(t, h)

	// V2-C keeps "Wrong passphrase" (pw_form 0): checksum-valid wrong words.
	cv := v2Vector(t, "V2-C")
	h = newUnlockHarness(t, payloadReaderFrom(t, cv.blob(t)))
	h.toPassphrase(true)
	h.typePassphrase(fieldsOf("abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about"))
	c = h.reach(1024, "has been altered")
	if !uiContains(c, "Wrong passphrase, or this payload has been altered.") || uiContains(c, "Wrong password") {
		t.Errorf("V2-C wrong-passphrase body: %q", c)
	}

	// New leg (S1b 14.5 item 4): pw_form 6, 600,000 iterations, the five D_PUBLIC
	// cards in the public section and [A16] encrypted: the hash lines are
	// unchanged, V2-C's.
	var salt [seal.SaltLen]byte
	var iv [seal.IVLen]byte
	for i := range salt {
		salt[i] = byte(i + 1)
	}
	for i := range iv {
		iv[i] = byte(i + 0x40)
	}
	blob := sealBlobWith(t, cv.Public, []string{a.Secret[0]}, a.Passphrase, 600000, salt, iv, sealV2(6))
	h = newUnlockHarness(t, payloadReaderFrom(t, blob))
	h.toPassword(true, 6)
	h.typeWords(wrong)
	c = h.reach(4096, "has been altered")
	for _, want := range []string{
		wrongPwBody,
		"Public data hash (5 records, SEALED):",
		"9deb feee 4b3f 57aa 2c6f 922f 030d 6af3",
		"Compare this against the value you recorded.",
	} {
		if !uiContains(c, want) {
			t.Errorf("the public-section retry body lacks %q: %q", want, c)
		}
	}
	if cv.PubhashSealed == nil || !uiContains(c, *cv.PubhashSealed) {
		t.Errorf("the retry body's hash is not V2-C's pubhash_sealed: %q", c)
	}
	if uiContains(c, "Check the words") || uiContains(c, "passphrase") {
		t.Errorf("the public-section retry body is the no-hash body or says passphrase: %q", c)
	}
	notRepeated(t, h)
}

func TestUnlockNWordPasswordBufferZeroed(t *testing.T) {
	a := v2Vector(t, "V2-A")
	check := func(t *testing.T, kc *kdfCounter, what string) {
		t.Helper()
		if len(kc.pass) != 1 {
			t.Fatalf("%s: the deriver was handed %d passwords, want 1", what, len(kc.pass))
		}
		if cap(kc.pass[0]) != 128 {
			t.Errorf("%s: the password buffer has capacity %d, want 128 (never regrown)", what, cap(kc.pass[0]))
		}
		if len(kc.pass[0]) == 0 {
			t.Fatalf("%s: positive control failed: the password buffer is empty", what)
		}
		if !allZeroBytes(kc.pass[0][:cap(kc.pass[0])]) {
			t.Errorf("%s: the password buffer SURVIVED: %x", what, kc.pass[0][:cap(kc.pass[0])])
		}
		if kc.passText[0] == "" || strings.Trim(kc.passText[0], "\x00") == "" {
			t.Errorf("%s: the deriver saw no password text at hand-over", what)
		}
	}

	// success
	kc := installKDFCounter(t)
	h := newUnlockHarness(t, payloadReaderFrom(t, a.blob(t)))
	h.toPassword(false, 6)
	h.typeWords(fieldsOf(a.Passphrase))
	h.reach(4096, "SECRET seed material")
	check(t, kc, "success")
	if kc.passText[0] != "beef beef beef beef beef beef" {
		t.Errorf("success: the password at hand-over was %q", kc.passText[0])
	}

	// wrong password
	kc = installKDFCounter(t)
	h = newUnlockHarness(t, payloadReaderFrom(t, a.blob(t)))
	h.toPassword(false, 6)
	h.typeWords([]string{"beef", "beef", "beef", "beef", "beef", "bacon"})
	h.reach(4096, "has been altered")
	check(t, kc, "wrong password")

	// Back while the KDF runs
	kc = installKDFCounter(t)
	h = newUnlockHarness(t, payloadReaderFrom(t, a.blob(t)))
	h.toPassword(false, 6)
	h.typeWords(fieldsOf(a.Passphrase))
	h.reach(4096, "Unlocking")
	h.tapNav(Button1)
	h.drain(64)
	if !*h.done {
		t.Fatalf("Back during the KDF did not leave the program; last frame %q", h.content)
	}
	check(t, kc, "Back")
}

// ---------------------------------------------------------------------------
// 14.4: T-1 and T-2
// ---------------------------------------------------------------------------

// runToRefusal types the vector's password and returns the refusal frame; it
// then checks the program returns to the menu with no plate ever offered.
func runToRefusal(t *testing.T, v v2TestVector, want string) {
	t.Helper()
	kc := installKDFCounter(t)
	h := newUnlockHarness(t, payloadReaderFrom(t, v.blob(t)))
	n := len(fieldsOf(v.Password))
	h.toPassword(false, n)
	h.typeWords(fieldsOf(v.Password))
	offered := false
	c := ""
	for i := 0; i < 4096; i++ {
		f, ok := h.frame()
		if !ok {
			break
		}
		h.content = f
		if uiContains(f, "SECRET seed material") {
			offered = true
			break
		}
		if uiContains(f, "Nothing was opened.") {
			c = f
			break
		}
	}
	if offered {
		t.Fatalf("%s: a plate was offered", v.Name)
	}
	if c == "" {
		t.Fatalf("%s: never reached the refusal; last frame %q", v.Name, h.content)
	}
	if !uiContains(c, want) {
		t.Errorf("%s: refusal reads %q, want %q", v.Name, c, want)
	}
	if !uiContains(c, "Sealed Payload") {
		t.Errorf("%s: the refusal is not under the title Sealed Payload: %q", v.Name, c)
	}
	if kc.calls != 1 {
		t.Errorf("%s: %d KDF runs, want 1", v.Name, kc.calls)
	}
	h.tapNav(Button3)
	for i := 0; i < 64 && !*h.done; i++ {
		f, ok := h.frame()
		if !ok {
			break
		}
		h.content = f
		if uiContains(f, "SECRET seed material") || uiContains(f, "Cut this plate") {
			t.Fatalf("%s: a plate was offered after the refusal: %q", v.Name, f)
		}
	}
	if !*h.done {
		t.Fatalf("%s: the program did not return to the menu; last frame %q", v.Name, h.content)
	}
}

func TestUnlockV2TitlesRefusalT1(t *testing.T) {
	for _, name := range []string{
		"N-count", "N-magic", "N-two", "N-not-last", "N-title-set", "N-no-final-lf",
		"N-empty", "N-share", "N-not-hex", "N-mnemonic", "N-id",
	} {
		t.Run(name, func(t *testing.T) {
			runToRefusal(t, v2Vector(t, name), t1Text)
		})
	}
}

func TestUnlockV2TitlesRefusalT2(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"N-letter", "This payload titles a plate SEED C, but that seed's letter is B. Nothing was opened."},
		{"N-hot-letter", "This payload titles a plate HOT SEED F, but that seed's letter is G. Nothing was opened."},
		{"N-device-letter", "This payload titles a plate SEED C: DEVICE, but that seed's letter is B. Nothing was opened."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runToRefusal(t, v2Vector(t, tc.name), tc.want)
		})
	}
}

func TestUnlockHeaderRefusalsUnreadable(t *testing.T) {
	a := v2Vector(t, "V2-A")
	v3 := append([]byte(nil), a.blob(t)...)
	v3[8] = 0x03
	for _, tc := range []struct {
		name string
		blob []byte
	}{
		{"version 3", v3},
		{"N-floor-599999", v2Vector(t, "N-floor-599999").blob(t)},
		{"N-public-titles", v2Vector(t, "N-public-titles").blob(t)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kc := installKDFCounter(t)
			h := newUnlockHarness(t, payloadReaderFrom(t, tc.blob))
			c := h.mustReach("Payload unreadable.")
			if uiContains(c, "plates password") || uiContains(c, "passphrase for this payload") {
				t.Errorf("a notice was shown for an unreadable payload: %q", c)
			}
			h.tapNav(Button3)
			h.drain(64)
			if !*h.done {
				t.Errorf("the program did not return to the menu")
			}
			if kc.calls != 0 {
				t.Errorf("the KDF ran %d times for an unreadable payload", kc.calls)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 14.4: the title on the plate screen and on steel
// ---------------------------------------------------------------------------

// md1mk1V2Blob is the new leg of the title rows: V2-C's five md1/mk1 cards,
// then A-sequence seed P and seed B, titled ROOT 1: OFFLINE PC and SEED B.
func md1mk1V2Blob(t *testing.T) []byte {
	t.Helper()
	c := v2Vector(t, "V2-C")
	pRec := v2Vector(t, "V2-A").Secret[1]
	bRec := v2Vector(t, "V2-B").Secret[1]
	secret := append(append([]string(nil), c.Public...), pRec, bRec)
	var salt [seal.SaltLen]byte
	var iv [seal.IVLen]byte
	for i := range salt {
		salt[i] = [2]byte{0xbe, 0xef}[i%2]
	}
	for i := range iv {
		iv[i] = [2]byte{0xbe, 0xef}[i%2]
	}
	return sealBlobWith(t, nil, secret, "  BEEF\tbeef beef  Beef beef\nbeef ", 600000, salt, iv,
		sealV2(6), sealTitles("ROOT 1: OFFLINE PC", "SEED B"))
}

const md1mk1V2Password = "beef beef beef beef beef beef"

func TestUnlockV2TitleLeadLine(t *testing.T) {
	type plate struct{ label, lead string }
	check := func(t *testing.T, p *seal.Payload, want []plate) {
		t.Helper()
		h := runSecretSession(t, p)
		for i, w := range want {
			c := h.mustReach("SECRET seed material")
			if !uiContains(c, w.label) {
				t.Errorf("plate %d: the screen title is not %q: %q", i+1, w.label, c)
			}
			if !uiContains(c, w.lead) {
				t.Errorf("plate %d: the lead is not %q: %q", i+1, w.lead, c)
			}
			h.choose(1) // Skip
		}
	}
	a := v2Vector(t, "V2-A")
	t.Run("V2-A", func(t *testing.T) {
		check(t, unlockedV2(t, a.blob(t), a.Password), []plate{
			{"ms1 1/2", "title SEED A SECRET seed material"},
			{"ms1 2/2", "title KEEP; DO NOT LOAD SECRET seed material"},
		})
	})
	d := v2Vector(t, "V2-D")
	t.Run("V2-D", func(t *testing.T) {
		check(t, unlockedV2(t, d.blob(t), d.Password), []plate{
			{"ms1 1/3", "title ROOT 1: OFFLINE PC SECRET seed material"},
			{"ms1 2/3", "title SEED B: DEVICE SECRET seed material"},
			{"ms1 3/3", "title HOT SEED G SECRET seed material"},
		})
	})
	t.Run("V2-C", func(t *testing.T) {
		cv := v2Vector(t, "V2-C")
		p := unlockedV2(t, cv.blob(t), cv.Password)
		h := runSecretSession(t, p)
		c := h.mustReach("SECRET seed material")
		if uiContains(c, "title") {
			t.Errorf("V2-C (no titles record) gained a title line: %q", c)
		}
	})
	t.Run("md1/mk1 leg", func(t *testing.T) {
		p := unlockedV2(t, md1mk1V2Blob(t), md1mk1V2Password)
		check(t, p, []plate{
			{"ms1 1/2", "title ROOT 1: OFFLINE PC SECRET seed material"},
			{"ms1 2/2", "title SEED B SECRET seed material"},
		})
		// The plate list: the five md1/mk1 entries by their plateLabel, no Title.
		plates := unlockPlates(p)
		if len(plates) != 5 {
			t.Fatalf("the plate list has %d entries, want 5", len(plates))
		}
		frame, _, _, _, quit := runPlateList(t, newPlatform(), plates)
		defer quit()
		body, ok := frame()
		if !ok {
			t.Fatal("no plate-list frame")
		}
		for _, pl := range plates {
			want := unlockPlateLabel(pl.rec, pl.idx, pl.sealed, false)
			if !uiContains(body, want) {
				t.Errorf("the plate list lacks %q: %q", want, body)
			}
		}
		if uiContains(body, "ROOT 1") || uiContains(body, "SEED B") || uiContains(body, "title") {
			t.Errorf("a plate title leaked into the md1/mk1 list: %q", body)
		}
	})
}

// cutPlan runs the secret session over p, skips the first `nth` seed plates,
// cuts the next and returns the plan the session handed to the engraver.
func cutPlan(t *testing.T, p *seal.Payload, nth int) engrave.Engraving {
	t.Helper()
	var got engrave.Engraving
	fired := 0
	unlockPlanHook = func(e engrave.Engraving) { got = e; fired++ }
	t.Cleanup(func() { unlockPlanHook = nil })
	h := runSecretSession(t, p)
	for i := 0; i < nth; i++ {
		h.mustReach("SECRET seed material")
		h.choose(1)
	}
	h.mustReach("SECRET seed material")
	h.choose(0) // Cut this plate
	h.answerMS1Plate()
	h.drain(8)
	if fired != 1 {
		t.Fatalf("the plan hook fired %d times for one cut, want 1", fired)
	}
	return got
}

// wantDefaultPlan is the default build's plate: text + QR of the string.
func wantDefaultPlan(t *testing.T, rec, title string) []byte {
	t.Helper()
	s, err := codex32.New(rec)
	if err != nil {
		t.Fatalf("codex32.New(%q): %v", rec, err)
	}
	if title == "" {
		title, _, _ = s.Split()
	}
	e, err := backup.EngraveSeedString(engraverParams, backup.SeedString{Title: title, Seed: s.String(), Font: constant.Font})
	if err != nil {
		t.Fatal(err)
	}
	return engravingBytes(t, e)
}

func TestUnlockV2TitleOnSteel(t *testing.T) {
	skipUnderRefugium(t, refugiumSkipSealedMS1SeedQR)
	a, d, cv := v2Vector(t, "V2-A"), v2Vector(t, "V2-D"), v2Vector(t, "V2-C")
	for i, ti := range a.Titles {
		got := engravingBytes(t, cutPlan(t, unlockedV2(t, a.blob(t), a.Password), i))
		if string(got) != string(wantDefaultPlan(t, a.Secret[i], ti)) {
			t.Errorf("V2-A plate %d is not EngraveSeedString titled %q", i+1, ti)
		}
	}
	for i, ti := range d.Titles {
		got := engravingBytes(t, cutPlan(t, unlockedV2(t, d.blob(t), d.Password), i))
		if string(got) != string(wantDefaultPlan(t, d.Secret[i], ti)) {
			t.Errorf("V2-D plate %d is not EngraveSeedString titled %q", i+1, ti)
		}
	}
	// V2-C: no titles record, the id title as in v1.
	got := engravingBytes(t, cutPlan(t, unlockedV2(t, cv.blob(t), cv.Password), 0))
	if string(got) != string(wantDefaultPlan(t, cv.Secret[0], "")) {
		t.Errorf("V2-C plate is not titled with its id")
	}
	// New leg: titles go by seed record, not by position in Payload.Secret.
	blob := md1mk1V2Blob(t)
	pRec := v2Vector(t, "V2-A").Secret[1]
	bRec := v2Vector(t, "V2-B").Secret[1]
	got = engravingBytes(t, cutPlan(t, unlockedV2(t, blob, md1mk1V2Password), 0))
	if string(got) != string(wantDefaultPlan(t, pRec, "ROOT 1: OFFLINE PC")) {
		t.Errorf("md1/mk1 leg: plate P is not titled ROOT 1: OFFLINE PC")
	}
	got = engravingBytes(t, cutPlan(t, unlockedV2(t, blob, md1mk1V2Password), 1))
	if string(got) != string(wantDefaultPlan(t, bRec, "SEED B")) {
		t.Errorf("md1/mk1 leg: plate B is not titled SEED B")
	}
}

func (h *sessionHarness) drain(n int) {
	for i := 0; i < n && !*h.done; i++ {
		c, ok := h.frame()
		if !ok {
			return
		}
		h.content = c
	}
}

// engravingBytes renders an engraving as comparable bytes (the same shape as
// planBytes, which lives in the refugium-tagged file).
func engravingBytes(t *testing.T, e engrave.Engraving) []byte {
	t.Helper()
	var b strings.Builder
	for c := range e {
		fmt.Fprintf(&b, "%v\n", c)
	}
	return []byte(b.String())
}

// SH-4 fold r1 (review s1 M1): the idle wipe warning on the n-word entry says
// "password", and the 12-word entry keeps "passphrase".
func TestUnlockNWordWipeWarningSubject(t *testing.T) {
	const (
		nWord  = "This machine holds a partly typed password and has been idle."
		twelve = "This machine holds a partly typed passphrase and has been idle."
	)
	a := v2Vector(t, "V2-A")
	h := newUnlockHarness(t, payloadReaderFrom(t, a.blob(t)))
	h.toPassword(false, 6)
	if h.ctx.wipe == nil {
		t.Fatal("ctx.wipe is nil during n-word entry")
	}
	if got := h.ctx.wipe.warningSubject(); got != nWord {
		t.Errorf("n-word warning subject = %q, want %q", got, nWord)
	}

	cv := v2Vector(t, "V2-C")
	h = newUnlockHarness(t, payloadReaderFrom(t, cv.blob(t)))
	h.toPassphrase(true)
	if h.ctx.wipe == nil {
		t.Fatal("ctx.wipe is nil during 12-word entry")
	}
	if got := h.ctx.wipe.warningSubject(); got != twelve {
		t.Errorf("12-word warning subject = %q, want %q", got, twelve)
	}
}
