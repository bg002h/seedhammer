package gui

import (
	"errors"
	"fmt"
	"strings"

	"seedhammer.com/bip39"
	"seedhammer.com/sysw"
)

// syswHeaderRefusal is the header's own sentence for a container of another
// version or with a reserved byte set (SPEC_versioning_v0_1 R51), or with a field
// set that only a sealed container uses, else other.
// Read refuses both too: it parses the header to size the region.
func syswHeaderRefusal(err error, other string) string {
	if errors.Is(err, sysw.ErrVersion) || errors.Is(err, sysw.ErrReserved) ||
		errors.Is(err, sysw.ErrUnsealedField) {
		return err.Error()
	}
	return other
}

// syswLoadFlow reads the SYSTEMWIDE region, opens what it finds, shows the
// operator the number they must compare, and fills the session.
//
// THIS IS THE STEP THE PLAN NEVER HAD (F-144). Every other piece existed:
// Platform.SyswReader() reads 0x10D00000, syswSession stores records, the eight
// programs already ask it for them. Nothing joined the two, so `ctx.sysw` was
// read in seven places and assigned in none, and the feature was inert.
//
// NOT the Sealed Payload. That is a different container in a different region
// (0xE1000000), reached by a different program, and it is FROZEN. Nothing here
// touches seal/, unlock_kdf.go or unlockPayload — including its conditional
// place at the end of the carousel, which its lastNav bound depends on.
//
// Returns true when a payload was loaded into the session.
func syswLoadFlow(ctx *Context, th *Colors, r sysw.Reader, atBoot bool) bool {
	// nil is a supported Platform value, not a stub: a build with no systemwide
	// region says so by returning nil. At boot that must be silent — a machine
	// without a payload has to behave exactly as it did before.
	if r == nil || !r.Probe() {
		if !atBoot {
			showError(ctx, th, "Load Payload",
				"No payload found at 0x10D00000. Write one with `me sysw pack --region`.")
		}
		return false
	}

	if atBoot {
		// LOAD FIRST, so it is the highlighted default: ChoiceScreen opens on
		// index 0, and a payload the operator deliberately wrote to flash is
		// almost always one they mean to use. SKIP stays one tap away, and Back
		// still skips, so nothing is forced -- only the cheap path is the
		// expected one (operator ruling 2026-08-12).
		cs := &ChoiceScreen{
			Title:   "Payload",
			Lead:    "A systemwide payload is present. Load it?",
			Choices: []string{"LOAD", "SKIP"},
		}
		choice, ok := cs.Choose(ctx, th)
		// !ok is Back, which must remain a skip: backing out of a prompt has
		// never meant "yes" anywhere else on this device.
		if !ok || choice == 1 {
			return false
		}
	}

	blob, err := r.Read()
	if err != nil {
		// §5.2: never the words "payload unreadable" for a structural failure —
		// that phrase teaches the operator to read a wrong file as tampering.
		showError(ctx, th, "Load Payload",
			syswHeaderRefusal(err, "Could not read the payload region."))
		return false
	}
	h, err := sysw.ParseHeader(blob)
	if err != nil {
		showError(ctx, th, "Load Payload",
			syswHeaderRefusal(err, "There is no systemwide container at 0x10D00000."))
		return false
	}
	if len(blob) < h.TotalLen() {
		showError(ctx, th, "Load Payload",
			"The payload is shorter than its header declares. Nothing was loaded.")
		return false
	}
	region := blob[:h.TotalLen()]
	identity := sysw.Identity(region)

	// [compared] (§12.2) has exactly TWO routes, and this is the only place both
	// are decided. Getting it from one route only is how a payload gets consumed
	// without ever being authenticated.
	var compared bool
	pass := ""

	if h.Sealed() {
		// Route 1: any successful AEAD open, whatever the passphrase. The
		// operator's ruling (§13) is that an open is an open; F2 still tells
		// them it was weakly protected and they proceed.
		// emptyBIP39Mnemonic, NOT make(). inputWordsFlow's empty-slot sentinel is
		// -1, and make() zero-fills — Word(0) is "ABANDON", a real wordlist entry,
		// so a zeroed buffer reads as 24 ALREADY-FILLED slots. Entry then ends
		// immediately and Open receives whatever the zeroes spell instead of what
		// was typed, so NO sealed payload could ever be opened: the AEAD route to
		// [compared] is closed and a sealed pub_len==0 payload is permanently
		// unconsumable. Every other caller in this package uses the helper; this
		// one did not, and that was the whole bug.
		m := emptyBIP39Mnemonic(24)
		var n int
		// §8c: THE COUNT IS CONFIRMED BEFORE THE KDF, and Back is not `done`.
		//
		// Variable-length entry adds a second way to be wrong that looks exactly
		// like the first: a stray `done` at three words of an intended twelve
		// produces a ~31 s wait and an error indistinguishable from having typed
		// the wrong words. The confirmation is the safety, not the key — it makes
		// the truncation visible while it still costs nothing.
		//
		// Back is separate now: it ABORTS the load outright. No KDF, and no error
		// screen, because the operator did not fail to unlock anything — they
		// left. Reporting a wrong passphrase there is the sentence that sends
		// someone hunting a typo in words they never finished typing.
		for {
			var done bool
			// checksumGate FALSE: a passphrase is not a seed and §12.5 puts no
			// checksum on it. terminator TRUE draws the `done` button, because a
			// passphrase has no fixed length to end on.
			//
			// Re-entry resumes at the first FREE slot, not at slot 1 — "with the
			// slots intact" is only true if the next keystroke does not overwrite
			// the first word. Clamped, because a full 24-slot buffer has no free
			// slot to resume at.
			n, done = inputWordsFlow(ctx, th, m, min(n, len(m)-1), "Passphrase",
				wordEntryOpts{checksumGate: false, terminator: true})
			if !done || n == 0 {
				// Back, or `done` on an empty keyboard. An empty passphrase opens
				// nothing and §12.2 refuses to treat one as absence, so both leave.
				return false
			}
			cs := &ChoiceScreen{
				Title:   "Passphrase",
				Lead:    fmt.Sprintf("%d %s - unlock?", n, map[bool]string{true: "word", false: "words"}[n == 1]),
				Choices: []string{"BACK", "UNLOCK"},
			}
			// BACK is choice 0 and therefore the DEFAULT: the confirmation exists
			// because the count may be wrong, so the resting position is the one
			// that costs nothing. Cancelling the screen re-enters entry too — it
			// is the same "no, take me back" the operator just expressed.
			if choice, ok := cs.Choose(ctx, th); ok && choice == 1 {
				break
			}
		}
		words := make([]string, 0, n)
		for i := 0; i < n; i++ {
			words = append(words, strings.ToLower(bip39.LabelFor(m[i])))
		}
		pass = strings.Join(words, " ")
	}

	p, err := sysw.Open(region, pass)
	if err != nil {
		if h.Sealed() {
			showError(ctx, th, "Load Payload",
				"That passphrase did not open this payload.")
		} else {
			showError(ctx, th, "Load Payload", "This payload could not be read.")
		}
		return false
	}
	if h.Sealed() {
		compared = true // the open IS the authentication
	}

	// THE REFUGIUM BUILD REFUSES A PAYLOAD HOLDING A pass: RECORD, WHOLE
	// (Refugium plan F7 §4.3). After Open, because a sealed payload's records
	// are visible only once it is open; before load, so no session holding the
	// secret is ever created. Whole rather than the one record dropped: a
	// secret this build cannot use never enters a session (sysw.Open has
	// already decrypted it into Go strings that cannot be wiped, so "never in
	// RAM" is not on offer), and a payload with a record silently missing is
	// not the payload the operator packed. This
	// departs from this flow's rule that nothing here refuses (§13), for that
	// reason only. The same block also refuses, by default, a payload holding a
	// secret class outside a sealed section (FIX sec-sh-sysw-plaintext-refuse):
	// every record of a plaintext payload, or a record in a sealed payload's
	// public section. That refusal alone has an override, LOAD ANYWAY, after
	// which the payload loads as before and warns (Q3 re-ruled 2026-11-22).
	if refugiumProfile {
		if n, found := syswFirstPassphraseRecord(p); found {
			showError(ctx, th, "Load Payload", syswPassphraseRecordRefusal(n))
			return false
		}
		if n, found := syswFirstSecretRecord(p); found {
			// A session already loaded here came from this same region (LOAD
			// AGAIN re-reads it, and it cannot change while the GUI runs), so
			// it holds this secret: drop it before the modal says "nothing
			// was loaded", as declining the digest drops one. LOAD ANYWAY
			// loads it again below.
			ctx.sysw = nil
			showError(ctx, th, "Load Payload", syswPlaintextSecretRefusal(n))
			// Refused BY DEFAULT, with an explicit override (Brian 2026-11-22,
			// Q3 re-ruled "Refuse, with override"). DO NOT LOAD is choice 0 and
			// therefore the default, as BACK is on the UNLOAD confirmation: the
			// resting position is the one that loads nothing. Back is DO NOT
			// LOAD. The answer is not remembered: every load asks again.
			cs := &ChoiceScreen{
				Title:   "Unsealed Secret",
				Lead:    syswPlaintextSecretOverrideLead,
				Choices: []string{"DO NOT LOAD", "LOAD ANYWAY"},
			}
			if choice, ok := cs.Choose(ctx, th); !ok || choice != 1 {
				return false
			}
		}
	}

	// Route 2: the operator compares the displayed digest. [digest-shown]
	// (§12.4) — shown wherever one EXISTS, that is whenever pub_len > 0, and
	// nowhere else. At pub_len == 0 the digest is a constant every such payload
	// shares, so showing it would invite a comparison that proves nothing.
	if h.PubLen > 0 {
		pub := strings.Split(string(region[sysw.HeaderLen:sysw.HeaderLen+int(h.PubLen)]), "\n")
		d := sysw.PublicDataHash(pub, h.Sealed())
		// G-P3.16 / SPEC §3.2. This named `me sysw pack` -- the WRITE path.
		// Re-running it means re-supplying every record and re-running the
		// whole ceremony, and on the sealed path it mints a fresh passphrase;
		// the operator standing at the machine has the FILE, not the records.
		// `me sysw show <file>` reads what they have and prints this number.
		lines := []string{
			"Compare this against",
			"`me sysw show <file>`",
			"on the host:",
			"",
			sysw.FormatHash(d),
		}
		if confirmReviewScreen(ctx, th, "Payload Digest", lines) {
			compared = true
		}
	}

	cliffAbove := pass != "" && sysw.CliffAbove(pass)
	ctx.sysw = &syswSession{}
	// h.PubLen > 0 is `[digest-shown]` (§12.4) — carried into the session
	// because the UNLOAD confirmation has to say what RELOADING will cost, and a
	// sealed payload with no digest can only be re-compared by entering the
	// passphrase again.
	ctx.sysw.load(p, identity, h.Sealed(), cliffAbove, compared, h.PubLen > 0)

	if !compared {
		// DECLINING THE COMPARISON UNLOADS (operator ruling 2026-08-13). An
		// uncompared session used to survive here, and it was the worst of both
		// states: `has` ignores `compared` so every picker DEFAULTED to the
		// payload, while `take` requires it and refused -- so the operator would
		// press the obvious button and get nothing, in ten places.
		//
		// Dropping the session removes the state rather than teaching ten call
		// sites to avoid it. It also makes the rule the operator asked for true
		// by construction: a payload is a default if and only if it is loaded,
		// and it is only loaded if it was compared.
		ctx.sysw = nil
		showError(ctx, th, "Not Loaded",
			"Digest not compared.\nNothing was loaded.")
		return false
	}

	// §3.3.3 flags are per-record-class, so they are summarised here over what
	// was actually loaded. None of them refuses anything (§13).
	if lines := syswLoadWarnings(ctx.sysw); len(lines) > 0 {
		confirmReviewScreen(ctx, th, "Payload Warnings", lines)
		// §3.3.3's F1 row reads "offers erase". Since §13 D10 there is no erase:
		// the offer is to UNLOAD, which drops the session and leaves the bytes
		// exactly where they are. Offered HERE because F1 is the moment the
		// operator learns a secret is sitting unencrypted in flash, and the
		// answer to "I did not want that" should not be a hunt through the
		// carousel.
		if syswHasFlag(ctx.sysw, flagSecretInPlaintext) || syswRefugiumLineShown(ctx.sysw) {
			cs := &ChoiceScreen{
				Title:   "Payload",
				Lead:    "Keep this payload loaded?",
				Choices: []string{"KEEP", "UNLOAD"},
			}
			if choice, ok := cs.Choose(ctx, th); ok && choice == 1 {
				if syswUnloadFlow(ctx, th) {
					// The session is gone, so nothing was left loaded.
					return false
				}
			}
		}
	}
	// "Kit Refused" comes after the Payload Warnings screen and its KEEP /
	// UNLOAD, and is not shown when the holder chose UNLOAD (the session is
	// gone above). It is shown by syswPayloadMenu, on every opening, and the
	// menu follows EVERY load of a payload that offers a kit (boot, the carousel
	// with nothing loaded, LOAD AGAIN: syswLoadThenMenu), so it shows once per
	// load on every route and never here.
	return true
}

// syswHasFlag reports whether any loaded record raises `f`, evaluated through
// syswFlags so the rule stays in one place — asking `class.IsSecret()` here
// would be §12.6's secrecy rule written a second time, which is the defect
// shape §12 exists to stop.
// Explicit secret-class records in the public section are plaintext even
// with a sealed header. Keep the independent unconfirmed-card policy.
func syswHasFlag(s *syswSession, f syswFlag) bool {
	for _, r := range s.records {
		for _, got := range syswFlags(r.class, r.unconfirmed, srcPayload, s.sealed && !(r.publicSection && r.class.IsSecret()), s.weak) {
			if got == f {
				return true
			}
		}
	}
	return false
}

// syswLoadWarnings renders the payload-level flags once, over the classes that
// are actually present, rather than repeating them at every point of use.
//
// DE-DUPLICATION IS BY (flag, cause), NOT BY FLAG. Since §12.6, F1 has two
// causes -- a genuinely secret class, and a ClassMDMK record the device could
// not confirm -- and they need different sentences. An operator who deliberately
// wrote one card of a chunked set has to be told THAT is what the machine is
// complaining about; the plain sentence would read as data loss on a payload
// that is exactly as intended. Keying `seen` on the flag alone would print
// whichever cause came first and silently drop the other.
func syswLoadWarnings(s *syswSession) []string {
	type cause struct {
		f           syswFlag
		unconfirmed bool
	}
	var out []string
	seen := map[cause]bool{}
	for _, r := range s.records {
		for _, f := range syswFlags(r.class, r.unconfirmed, srcPayload, s.sealed && !(r.publicSection && r.class.IsSecret()), s.weak) {
			// Only F1 and F2 read through secrecy AND are rendered here, so the
			// cause is only meaningful for them; the key carries it regardless so
			// a future flag cannot inherit the wrong sentence by omission.
			k := cause{f: f, unconfirmed: r.unconfirmed}
			if seen[k] {
				continue
			}
			seen[k] = true
			switch {
			case f == flagSecretInPlaintext && r.unconfirmed:
				out = append(out, "An md1/mk1 the device could not confirm - treated as a "+
					"secret - is stored unencrypted in flash.")
			case f == flagSecretInPlaintext:
				out = append(out, "A SECRET is stored unencrypted in flash.")
				// SPEC_systemwide_payloads.md 14f: in a plaintext payload the
				// Refugium line follows F1's SECRET line directly.
				if line, ok := syswRefugiumLine(s); ok && !s.sealed {
					out = append(out, line)
				}
			case f == flagWeakPassphrase && r.unconfirmed:
				out = append(out, "An md1/mk1 the device could not confirm - treated as a "+
					"secret - is protected by a passphrase below the word-count floor.")
			case f == flagWeakPassphrase:
				out = append(out, "The passphrase is below the word-count floor.")
			}
		}
	}
	// ...and in a sealed payload it is the screen's last line, after F2's when F2
	// is raised, and the screen shows for this line alone when no flag is.
	if s.sealed {
		if line, ok := syswRefugiumLine(s); ok {
			out = append(out, line)
		}
	}
	return out
}

// syswRefugiumLineShown reports whether the Refugium warning (section 14f) is on
// the Payload Warnings screen, so KEEP / UNLOAD follows it (the secret is in a
// sealed section, or outside one and loaded by LOAD ANYWAY).
func syswRefugiumLineShown(s *syswSession) bool {
	_, ok := syswRefugiumLine(s)
	return ok
}

// syswFirstPassphraseRecord returns the 1-based position of the first record
// carrying the `pass:` prefix, counted over the public then the secret section
// -- the order syswSession.load appends them in.
//
// The PREFIX, not sysw.Classify (review M-4): a `pass:` record whose body does
// not decode classifies as ClassUnknown, yet it is still a passphrase record
// and still secret, and plan §4.3 refuses "a payload holding a pass: record".
func syswFirstPassphraseRecord(p *sysw.Payload) (int, bool) {
	n := 0
	for _, sec := range [][]string{p.Public, p.Secret} {
		for _, r := range sec {
			n++
			if strings.HasPrefix(r, sysw.PassPrefix) {
				return n, true
			}
		}
	}
	return 0, false
}

// syswPassphraseRecordRefusal names the record by POSITION AND CLASS, never by
// its contents: ClassPassphrase is secret.
func syswPassphraseRecordRefusal(position int) string {
	return fmt.Sprintf("Record %d of this payload is a BIP-39 passphrase (pass:). "+
		"This build takes a BIP-39 passphrase only as typed on the device, so nothing was loaded. "+
		"Pack the payload again without it.", position)
}

// syswFirstSecretRecord returns the 1-based position of the first record in the
// PUBLIC (cleartext) section whose CLASS is secret (sysw.Class.IsSecret); every
// record of a plaintext payload is public. A sealed section is not scanned (it
// is encrypted; its secrets only warn, section 14f).
func syswFirstSecretRecord(p *sysw.Payload) (int, bool) {
	n := 0
	for _, r := range p.Public {
		n++
		if sysw.Classify(r).IsSecret() {
			return n, true
		}
	}
	return 0, false
}

// syswPlaintextSecretRefusal names the record by POSITION only, never by its
// contents.
func syswPlaintextSecretRefusal(position int) string {
	return fmt.Sprintf("Record %d of this payload is a secret, and it is not sealed. "+
		"This build takes secrets only in the Sealed Payload, so nothing was loaded. "+
		"Pack the payload again without it, or load it anyway on the next screen.", position)
}

// syswPlaintextSecretOverrideLead is the override screen's question and its
// cost: the systemwide session is the non-wiping class (sysw_session.go), and
// UNLOAD drops it without zeroing it.
const syswPlaintextSecretOverrideLead = "Load it anyway? Every program can then use its secret. " +
	"It stays unencrypted in flash until you wipe it from the host."
