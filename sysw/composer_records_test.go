package sysw

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"seedhammer.com/md"
)

const (
	recordClassVectors    = "testdata/record_class_vectors.json"
	recordClassProvenance = "testdata/record_class_vectors.provenance.json"
)

type recordClassRow struct {
	Name     string  `json:"name"`
	Record   string  `json:"record"`
	Class    string  `json:"class"`
	HostLine *string `json:"host_line"`
}

var recordClassByName = map[string]Class{
	"Key": ClassKey, "Hash": ClassHash, "Now": ClassNow, "Unknown": ClassUnknown,
	// H6: the fourth composer prefix. ClassPreimage is NOT here -- a preimage
	// plate carries no prefix and is placed by classifyConstellation, so it has
	// no CASES row in this corpus and is pinned by the seam corpus instead.
	"Phrase": ClassPhrase,
}

func loadRecordClassRows(t *testing.T) []recordClassRow {
	t.Helper()
	raw, err := os.ReadFile(recordClassVectors)
	if err != nil {
		t.Fatalf("INCONCLUSIVE: no vendored fixture at %s: %v", recordClassVectors, err)
	}
	pinRaw, err := os.ReadFile(recordClassProvenance)
	if err != nil {
		t.Fatalf("INCONCLUSIVE: no provenance pin at %s: %v", recordClassProvenance, err)
	}
	var pin struct {
		SHA256  string `json:"sha256"`
		Vectors int    `json:"vectors"`
		Commit  string `json:"commit"`
	}
	if err := json.Unmarshal(pinRaw, &pin); err != nil {
		t.Fatalf("parsing pin: %v", err)
	}
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != pin.SHA256 {
		t.Fatalf("fixture sha256 %x, pin says %s", sum, pin.SHA256)
	}
	if len(pin.Commit) != 40 {
		t.Fatalf("pin commit %q is not a full SHA", pin.Commit)
	}
	var rows []recordClassRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("parsing fixture: %v", err)
	}
	// 82 since the composer fable review r0 M-6 (lens 4) = lens 1 M-2 = lens 3
	// M-2: a testnet key (tpub) in a `key:` record was admitted as a MAINNET
	// key, silently, on host and device. The host half landed first (engrave
	// 1cbecbfd), which is the Rust-primary rule, and this re-vendor is the
	// convergence port. `key-testnet-tpub-valid` (class Key) is RETIRED and
	// converted in place to `key-testnet-tpub-refused-s1` -- the SAME record
	// bytes, now class Unknown -- and `key-testnet-tpub-refused` is new. 81 ->
	// 82. A zero in front of a now: time or height is refused since 2026-12-25: 83.
	//
	// (Before that, 81 since SPEC_hashlock_kinds phase 3 added the §6
	// `hash: [<kind>:] <hex>` grammar: 13 rows for the three new kinds.)
	//
	// THREE NUMBERS, CHECKED AGAINST EACH OTHER: the fixture's own length, the
	// provenance pin, and this literal. A re-vendor that updated two of the
	// three would otherwise pass.
	if len(rows) != pin.Vectors || len(rows) != 83 {
		t.Fatalf("fixture has %d rows, pin says %d, want 83", len(rows), pin.Vectors)
	}
	return rows
}

// SPEC §12 item 8: each key:, hash:, now: record (valid and each §6a
// malformation) classifies identically on the host and on the device. Rust's
// answer is the row; a disagreement is fixed in Go.
func TestComposerRecordsClassifyExactlyAsTheHost(t *testing.T) {
	rows := loadRecordClassRows(t)
	seen := map[string]int{}
	for _, row := range rows {
		want, ok := recordClassByName[row.Class]
		if !ok {
			t.Fatalf("%s: fixture class %q is not one this test knows", row.Name, row.Class)
		}
		seen[row.Class]++
		if got := Classify(row.Record); got != want {
			t.Errorf("%s: Classify(%.60q) = %v, want %v (host's answer)", row.Name, row.Record, got, want)
		}
		// A malformed composer record is Unknown on the device and carries the
		// host's line; a valid one has none. The two must agree row by row.
		if (row.HostLine != nil) != (want == ClassUnknown) {
			t.Errorf("%s: host_line present=%v but class %s", row.Name, row.HostLine != nil, row.Class)
		}
	}
	for _, cls := range []string{"Key", "Hash", "Now", "Phrase", "Unknown"} {
		if seen[cls] == 0 {
			t.Errorf("fixture exercises no %s row; the gate would prove nothing for that class", cls)
		}
	}
}

// The parsed values behind the classes, on the fixture's valid rows.
func TestComposerRecordParsersReturnTheHostsValues(t *testing.T) {
	rows := loadRecordClassRows(t)
	byName := map[string]recordClassRow{}
	for _, r := range rows {
		byName[r.Name] = r
	}
	k, err := ParseKeyRecord(byName["key-journey-cosigner-0"].Record)
	if err != nil {
		t.Fatalf("key-journey-cosigner-0: %v", err)
	}
	// bip32.Path.String renders hardening as `h` (bip32/bip32.go:20-35).
	if hex.EncodeToString(k.Fingerprint[:]) != "73c5da0a" || k.Origin.String() != "m/48h/0h/0h/2h" {
		t.Errorf("key = fp %x origin %s", k.Fingerprint, k.Origin.String())
	}
	if k.Xpub != "xpub6DkFAXWQ2dHxq2vatrt9qyA3bXYU4ToWQwCHbf5XB2mSTexcHZCeKS1VZYcPoBd5X8yVcbXFHJR9R8UCVpt82VX1VhR28mCyxUFL4r6KFrf" {
		t.Errorf("xpub = %s", k.Xpub)
	}
	if k.Text != "[73c5da0a/48'/0'/0'/2']"+k.Xpub {
		t.Errorf("text = %s", k.Text)
	}
	if _, err := ParseKeyRecord(byName["key-depth-3-valid"].Record); err != nil {
		t.Errorf("depth-3 key: %v", err)
	}
	// THE ROW THIS LOOKED UP WAS RETIRED, not renamed for tidiness: a testnet
	// key in a mainnet policy is refused now (fable review r0 M-6), so the
	// assertion INVERTS -- the same record bytes, under the name the host's
	// table gives them, must be refused by the parser AND classified Unknown.
	// Both tpub rows are driven, so a parser that checked the string prefix
	// rather than the VERSION BYTES would still have to answer for the second.
	for _, name := range []string{"key-testnet-tpub-refused-s1", "key-testnet-tpub-refused"} {
		row, ok := byName[name]
		if !ok {
			t.Fatalf("INCONCLUSIVE: the fixture has no row %q", name)
		}
		if _, err := ParseKeyRecord(row.Record); err == nil {
			t.Errorf("%s: ParseKeyRecord admitted a testnet key; §4f makes complex-policy "+
				"derivation mainnet-only by construction", name)
		}
		if got := Classify(row.Record); got != ClassUnknown {
			t.Errorf("%s: Classify = %v, want ClassUnknown -- the door must not count it "+
				"and seating must never offer it", name, got)
		}
	}
	h, err := ParseHashRecord(byName["hash-valid"].Record)
	if err != nil {
		t.Fatal(err)
	}
	// The BARE form is sha256 (SPEC_hashlock_kinds §6), and the kind is asserted
	// alongside the bytes because it is half of what the record means: the same
	// 32 bytes read as another kind compose a wallet nobody can spend.
	if h.Kind() != md.KindSha256 {
		t.Fatalf("hash-valid parsed as kind %s, want sha256", h.Kind().Token())
	}
	if len(h.Digest()) != 32 {
		t.Fatalf("digest is %d bytes, want 32", len(h.Digest()))
	}
	for i, b := range h.Digest() {
		if b != 0xa8 {
			t.Fatalf("digest[%d] = %x", i, b)
		}
	}
	n, err := ParseNowRecord(byName["now-seconds-and-height"].Record)
	if err != nil {
		t.Fatal(err)
	}
	if n.Seconds != 1_756_684_800 || !n.HasHeight || n.Height != 910_000 {
		t.Errorf("now = %+v", n)
	}
	n, err = ParseNowRecord(byName["now-max-both"].Record)
	if err != nil {
		t.Fatal(err)
	}
	if n.Seconds != 2_147_483_647 || n.Height != 499_999_999 {
		t.Errorf("now max = %+v", n)
	}
	n, err = ParseNowRecord(byName["now-seconds-only"].Record)
	if err != nil || n.HasHeight {
		t.Errorf("seconds-only = %+v, %v", n, err)
	}
}

// Classification ORDER: a composer prefix is matched before the constellation
// sniffers, so a record that happens to be BCH-valid or mnemonic-shaped after
// its prefix is never claimed by them; and the three classes are not secret.
func TestComposerClassesArePrefixMatchedAndNotSecret(t *testing.T) {
	for _, c := range []Class{ClassKey, ClassHash, ClassNow} {
		if c.IsSecret() {
			t.Errorf("%v reports secret; key:/hash:/now: are public (SPEC §6a)", c)
		}
	}
	for _, r := range []string{"key", "hash", "now", "Key:00", "KEY:00", "key :00", " key:00"} {
		if got := Classify(r); got == ClassKey || got == ClassHash || got == ClassNow {
			t.Errorf("%q classified as a composer record", r)
		}
		if IsComposerRecord(r) {
			t.Errorf("IsComposerRecord(%q) = true", r)
		}
	}
	if !IsComposerRecord("key:") || !IsComposerRecord("hash:zz") || !IsComposerRecord("now:") {
		t.Error("a prefixed record is ours even when malformed (it is refused, not passed on)")
	}
}

// §6a's digit-COUNT bound is independent of the range bound (composer-S2-plan-R0-r0-tests
// I-1): an in-range value padded with leading zeros past 10 (seconds) or 9 (height) digits
// refuses. The fixture rows now-seconds-eleven-digits / now-height-ten-digits are the
// lockstep leg; this is the unit leg, so a mutation of digitsInRange's length check fails
// here even if the fixture is re-pinned.
func TestNowRecordDigitCountIsBoundedIndependentlyOfRange(t *testing.T) {
	now := func(text string) string { return NowPrefix + hex.EncodeToString([]byte(text)) }
	for _, ok := range []string{"1756684800", "1", "1756684800,499999999", "1756684800,1"} {
		if _, err := ParseNowRecord(now(ok)); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"01756684800", "00000000001", "1756684800,0499999999", "1756684800,0000000001"} {
		if _, err := ParseNowRecord(now(bad)); err == nil {
			t.Errorf("%q accepted: the digit count is not bounded", bad)
		}
	}
	// One time has one spelling: no zeros in front.
	for _, bad := range []string{"0001756800", "01", "1756684800,000000001", "1756684800,0910000"} {
		if _, err := ParseNowRecord(now(bad)); err == nil {
			t.Errorf("%q accepted: it has a zero in front", bad)
		}
	}
}

// The path grammar the host accepts: ' and h harden; H, signs and blanks refuse.
func TestKeyRecordPathGrammarMatchesTheHost(t *testing.T) {
	const xpub = "xpub6DkFAXWQ2dHxq2vatrt9qyA3bXYU4ToWQwCHbf5XB2mSTexcHZCeKS1VZYcPoBd5X8yVcbXFHJR9R8UCVpt82VX1VhR28mCyxUFL4r6KFrf"
	rec := func(origin string) string { return KeyPrefix + hex.EncodeToString([]byte("["+origin+"]"+xpub)) }
	for _, ok := range []string{"73c5da0a/48'/0'/0'/2'", "73c5da0a/48h/0h/0h/2h", "73c5da0a/48'/0h/0'/2h"} {
		if _, err := ParseKeyRecord(rec(ok)); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"73c5da0a/48H/0H/0H/2H", "73c5da0a/+48'/0'/0'/2'", "73c5da0a/-48'/0'/0'/2'", "73c5da0a/48'/0'/0'/2'/",
		"73c5da0a/48'/0'//2'", "73c5da0a/ 48'/0'/0'/2'", "73c5da0a/48'/0'/0'/2147483648'", "73C5DA0A/48'/0'/0'/2'",
		"73c5da0/48'/0'/0'/2'", "73c5da0a", "73c5da0a/", "73c5da0a/48'/0'/0'/3'", "73c5da0a/48'/0'/2'",
		// An unhardened index of 2^31 would alias hardened 0 through bip32's in-band
		// hardening bit (composer-S2-exec-review-r0 C-1); 2^31-1 is the last legal one.
		"73c5da0a/2147483648/0'/0'/2'", "73c5da0a/48'/2147483648/0'/2'",
	} {
		if _, err := ParseKeyRecord(rec(bad)); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// H6 Task 7, ADDED BY THE IMPLEMENTER because the plan left the two new classes
// with no gate on this side (recorded as a deviation).
//
// The class corpus above pins ClassPhrase; NOTHING pinned ClassPreimage or the
// secrecy of either. sysw/codex32_seam_test.go asserts only
// `Classify(s) == ClassCodex32Secret`, which is false for a preimage plate
// BEFORE and AFTER this task -- so an isPreimagePlateRecord that returned false
// unconditionally, or an IsSecret that forgot the two classes, left `go test
// ./sysw/` green. Those are the mutations this pins.
//
// The strings are the seam corpus's own rows (testdata/codex32_seam_vectors.json),
// which is why the id partition is testable at all: the same kind-0x03 shape
// under `hash`, under `entr`, and under a plain BIP-93 id.
func TestPreimagePlateIsItsOwnClassAndOnlyUnderTheHashID(t *testing.T) {
	const (
		// kind 0x03, 33 bytes, unshared, id `hash`: the H6 admission shape.
		plate = "ms10hashsqw46h2at4w46h2at4w46h2at4w46h2at4w46h2at4w46h2at4w46kzv2ncy60u7z9c"
		// the same shape under `entr` -- the id/kind mismatch the host
		// diagnoses elsewhere; it must NOT reach a flow that engraves.
		entrID = "ms10entrsqv0qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqq5gz69g08wwtz9"
		// THE COLLISION: a plain BIP-93 33-byte secret whose payload begins
		// 0x03, under the id `test`. Roughly 1 in 256 of them look like this.
		collision = "ms10testsqvrsu9guyv4rzwplgex4gkmzd9c8wl593jfe4gdg47mtm3xt6tv7qh3pm4xrfdlvvp"
	)
	if got := Classify(plate); got != ClassPreimage {
		t.Errorf("Classify(preimage plate under `hash`) = %v, want ClassPreimage", got)
	}
	for _, r := range []string{entrID, collision} {
		if got := Classify(r); got != ClassUnknown {
			t.Errorf("Classify(%.20q...) = %v, want ClassUnknown -- only the id `hash` "+
				"reaches the flow that engraves (H6 §4.3)", r, got)
		}
	}
	// H0's inertness is UNCHANGED: no kind-0x03 string is a seed class.
	for _, r := range []string{plate, entrID, collision} {
		if got := Classify(r); got == ClassCodex32Secret {
			t.Errorf("Classify(%.20q...) = ClassCodex32Secret; isStrictMs1 must still refuse a preimage", r)
		}
	}
	// Both new classes are BEARER, so both are secret (H6 §3.4): this is what
	// makes an unsealed payload holding one raise F1 at load.
	if !ClassPreimage.IsSecret() || !ClassPhrase.IsSecret() {
		t.Errorf("IsSecret: preimage=%v phrase=%v, want both true -- whoever holds one "+
			"can spend any key-less hashlock path it unlocks",
			ClassPreimage.IsSecret(), ClassPhrase.IsSecret())
	}
}

// TestPhraseRecordWipe: the phrase is bytes the caller can zero, and Wipe
// zeroes the buffer the record handed out, not a copy of it.
func TestPhraseRecordWipe(t *testing.T) {
	rec, err := ParsePhraseRecord(PhraseRecordString(HashlockHardened, "correct horse battery staple"))
	if err != nil {
		t.Fatal(err)
	}
	if string(rec.Phrase) != "correct horse battery staple" {
		t.Fatalf("phrase = %q", rec.Phrase)
	}
	held := rec.Phrase
	rec.Wipe()
	if rec.Phrase != nil {
		t.Fatal("Wipe left the phrase attached")
	}
	for i, c := range held {
		if c != 0 {
			t.Fatalf("byte %d not wiped", i)
		}
	}
}
