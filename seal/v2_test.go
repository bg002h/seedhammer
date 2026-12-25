package seal

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
)

// MNEMBLOB v2 (S1b §14), the Go port, pinned to the vendored
// testdata/seal_v2_vectors.json. The Rust side is normative; a disagreement
// between this file and the vectors is a Go bug.

type v2vector struct {
	Name            string    `json:"name"`
	Password        string    `json:"password"`
	PwForm          byte      `json:"pw_form"`
	Iterations      uint32    `json:"iterations"`
	SaltHex         string    `json:"salt_hex"`
	IVHex           string    `json:"iv_hex"`
	Public          []string  `json:"public"`
	Secret          []string  `json:"secret"`
	Titles          []string  `json:"titles"`
	Letters         []*string `json:"letters"`
	PubLen          uint32    `json:"pub_len"`
	CtLen           uint32    `json:"ct_len"`
	BlobHex         string    `json:"blob_hex"`
	BlobSHA256      string    `json:"blob_sha256"`
	HeaderHex       string    `json:"header_hex"`
	DerivedKeyHex   string    `json:"derived_key_hex"`
	TagHex          string    `json:"tag_hex"`
	PubhashSealed   *string   `json:"pubhash_sealed"`
	PubhashUnsealed *string   `json:"pubhash_unsealed"`
}

func (v v2vector) Blob(t *testing.T) []byte {
	t.Helper()
	return mustHex(t, v.BlobHex)
}

// wantV2Names pins the file's shape (S1b §14.9's order). A vendored file of 18
// (ME at a151841f) must fail here, not shrink the suite.
var wantV2Names = []string{
	"V2-A", "V2-B", "V2-C", "V2-D",
	"N-count", "N-letter", "N-hot-letter", "N-magic", "N-two", "N-not-last",
	"N-title-set", "N-no-final-lf", "N-empty", "N-public-titles",
	"N-floor-599999", "N-share", "N-not-hex", "N-mnemonic", "N-v1-text",
	"N-device-letter", "N-id",
}

const v2VectorsPath = "testdata/seal_v2_vectors.json"

func loadV2Vectors(t *testing.T) []v2vector {
	t.Helper()
	raw, err := os.ReadFile(v2VectorsPath)
	if err != nil {
		t.Fatalf("read v2 vectors: %v", err)
	}
	var f struct {
		Vectors []v2vector `json:"vectors"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("parse v2 vectors: %v", err)
	}
	if len(f.Vectors) != len(wantV2Names) {
		t.Fatalf("%s has %d vectors, want %d", v2VectorsPath, len(f.Vectors), len(wantV2Names))
	}
	for i, want := range wantV2Names {
		if f.Vectors[i].Name != want {
			t.Fatalf("v2 vector %d is %q, want %q", i, f.Vectors[i].Name, want)
		}
	}
	return f.Vectors
}

func v2Named(t *testing.T, name string) v2vector {
	t.Helper()
	for _, v := range loadV2Vectors(t) {
		if v.Name == name {
			return v
		}
	}
	t.Fatalf("no v2 vector %q", name)
	panic("unreachable")
}

// withByte returns a copy of b with b[off] = val.
func withByte(b []byte, off int, val byte) []byte {
	c := append([]byte(nil), b...)
	c[off] = val
	return c
}

func withIterations(b []byte, n uint32) []byte {
	c := append([]byte(nil), b...)
	binary.BigEndian.PutUint32(c[12:16], n)
	return c
}

// ---------------------------------------------------------------------------
// Header rows (S1b §14.2).

func TestV2HeaderRoundTripsEachPasswordForm(t *testing.T) {
	a := v2Named(t, "V2-A")
	h, err := ParseHeader(a.Blob(t))
	if err != nil {
		t.Fatalf("V2-A header: %v", err)
	}
	if h.Version != VersionV2 || h.PwForm != 6 || h.Iterations != 600000 || h.PubLen != 0 || h.CtLen != 242 {
		t.Errorf("V2-A header = %+v, want Version 2, PwForm 6, Iterations 600000, PubLen 0, CtLen 242", h)
	}
	for _, pw := range []byte{0, 6, 12} {
		in := h
		in.PwForm = pw
		enc := in.Encode()
		if enc[8] != VersionV2 || enc[11] != pw {
			t.Errorf("pw_form %d encodes version %#x, offset 11 = %#x", pw, enc[8], enc[11])
		}
		got, err := ParseHeader(enc[:])
		if err != nil {
			t.Fatalf("pw_form %d: %v", pw, err)
		}
		if got != in {
			t.Errorf("pw_form %d round trip:\n got %+v\nwant %+v", pw, got, in)
		}
	}
}

func TestV2RefusesPwFormOutside0And6To12(t *testing.T) {
	a := v2Named(t, "V2-A").Blob(t)
	for _, b := range []byte{1, 5, 13, 128, 255} {
		_, err := ParseHeader(withByte(a, 11, b))
		if !errors.Is(err, ErrPwForm) {
			t.Errorf("offset 11 = %d: got %v, want ErrPwForm", b, err)
			continue
		}
		want := "seal: password form byte must be 0 or 6 to 12, got " + strconv.Itoa(int(b))
		if err.Error() != want {
			t.Errorf("offset 11 = %d: text %q, want %q", b, err.Error(), want)
		}
	}
	for _, v := range []byte{0, 3} {
		if _, err := ParseHeader(withByte(a, 8, v)); !errors.Is(err, ErrUnknownVersion) {
			t.Errorf("offset 8 = %d: got %v, want ErrUnknownVersion", v, err)
		}
	}
	// The accepted ends.
	for _, b := range []byte{0, 6, 7, 11, 12} {
		if _, err := ParseHeader(withByte(a, 11, b)); err != nil {
			t.Errorf("offset 11 = %d refused: %v", b, err)
		}
	}
}

func TestV2RefusesNWordPayloadBelow600000Iterations(t *testing.T) {
	a := v2Named(t, "V2-A").Blob(t)
	floor := v2Named(t, "N-floor-599999").Blob(t)

	_, err := ParseHeader(floor)
	if !errors.Is(err, ErrIterations) {
		t.Fatalf("N-floor-599999 header: got %v, want ErrIterations", err)
	}
	const want = "seal: iteration count out of range: 599999 is below 600000 for a 6 to 12 word password"
	if err.Error() != want {
		t.Errorf("N-floor-599999 text %q, want %q", err.Error(), want)
	}
	// Through the pipeline: no KDF ran.
	o, kdf := openerWithCounter()
	if p, err := o.Open(floor, "beef beef beef beef beef beef"); p != nil || !errors.Is(err, ErrIterations) {
		t.Errorf("Open(N-floor-599999) = %v, %v", p, err)
	}
	if kdf.calls != 0 {
		t.Errorf("the KDF ran %d times for a below-floor header", kdf.calls)
	}

	// §14.9's floor edits on V2-A's header.
	if _, err := ParseHeader(withIterations(a, 599999)); !errors.Is(err, ErrIterations) || err.Error() != want {
		t.Errorf("599999: %v", err)
	}
	for _, n := range []uint32{600000, 2000000} {
		if _, err := ParseHeader(withIterations(a, n)); err != nil {
			t.Errorf("%d refused: %v", n, err)
		}
	}
	for _, n := range []uint32{2000001, 50000} {
		_, err := ParseHeader(withIterations(a, n))
		if !errors.Is(err, ErrIterations) {
			t.Errorf("%d: got %v, want ErrIterations", n, err)
			continue
		}
		if strings.Contains(err.Error(), "word password") {
			t.Errorf("%d: refused as the n-word floor, not the §6.2 range: %v", n, err)
		}
	}
	// pw_form is checked before the floor.
	if _, err := ParseHeader(withIterations(withByte(a, 11, 5), 599999)); !errors.Is(err, ErrPwForm) {
		t.Errorf("offset 11 = 5 with 599999: got %v, want ErrPwForm", err)
	}
	// The lower bound is unchanged for pw_form 0 (V2-C: 100,000) and V2-A opens.
	if _, err := ParseHeader(v2Named(t, "V2-C").Blob(t)); err != nil {
		t.Errorf("V2-C header refused: %v", err)
	}
	if _, err := ParseHeader(withIterations(withByte(a, 11, 0), 100000)); err != nil {
		t.Errorf("pw_form 0 at 100000 refused: %v", err)
	}
	// V1 keeps 100,000..2,000,000 whatever offset 11 would mean.
	v1 := withByte(withIterations(a, 100000), 8, Version)
	v1 = withByte(v1, 11, 0)
	if _, err := ParseHeader(v1); err != nil {
		t.Errorf("v1 at 100000 refused: %v", err)
	}
}

func TestV2PublicOnlyRefusesNonzeroPwForm(t *testing.T) {
	e := vectorNamed(t, "E").Blob(t)
	if _, err := ParseHeader(withByte(e, 8, VersionV2)); err != nil {
		t.Fatalf("a v2 public-only header with pw_form 0 is refused: %v", err)
	}
	_, err := ParseHeader(withByte(withByte(e, 8, VersionV2), 11, 6))
	if !errors.Is(err, ErrUnsealedFieldNotZero) {
		t.Fatalf("got %v, want ErrUnsealedFieldNotZero", err)
	}
	if !strings.HasSuffix(err.Error(), ": pw_form") {
		t.Errorf("text %q does not end with %q", err.Error(), ": pw_form")
	}
	// Order (S1b 14.2): a nonzero salt is refused before pw_form.
	_, err = ParseHeader(withByte(withByte(withByte(e, 8, VersionV2), 11, 6), 16, 1))
	if !errors.Is(err, ErrUnsealedFieldNotZero) || !strings.HasSuffix(err.Error(), ": salt") {
		t.Errorf("nonzero salt plus pw_form 6: got %v, want ErrUnsealedFieldNotZero ending %q", err, ": salt")
	}
}

func TestV1StillRefusesANonzeroReservedByte(t *testing.T) {
	a := v2Named(t, "V2-A").Blob(t)
	_, err := ParseHeader(withByte(a, 8, Version))
	if !errors.Is(err, ErrReservedNotZero) {
		t.Fatalf("got %v, want ErrReservedNotZero", err)
	}
	if want := "seal: reserved byte must be 0, got 6"; err.Error() != want {
		t.Errorf("text %q, want %q", err.Error(), want)
	}
}

// ---------------------------------------------------------------------------
// Vectors.

func TestV2VectorsMatchTheIndependentGenerator(t *testing.T) {
	raw, err := os.ReadFile(v2VectorsPath)
	if err != nil {
		t.Fatal(err)
	}
	// The provenance entry in testdata/README.md records this digest.
	const wantFile = "331f4eff6643d9eabc75d5b365e07a36756dd88a4bff5264c58088000c292e43"
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != wantFile {
		t.Fatalf("%s digest is %s, but testdata/README.md records %s", v2VectorsPath, got, wantFile)
	}
	readme, err := os.ReadFile("testdata/README.md")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(readme, []byte(wantFile)) || !bytes.Contains(readme, []byte("a6a546b030ab73595afb53757eda4c4eb7f32878")) {
		t.Error("testdata/README.md does not carry the digest and the source commit of the v2 vectors")
	}
	for _, v := range loadV2Vectors(t) {
		t.Run(v.Name, func(t *testing.T) {
			blob := v.Blob(t)
			if got := sha256.Sum256(blob); hex.EncodeToString(got[:]) != v.BlobSHA256 {
				t.Errorf("blob sha256 %x, vector says %s", got, v.BlobSHA256)
			}
			if got := hex.EncodeToString(blob[:HeaderLen]); got != v.HeaderHex {
				t.Errorf("header %s, vector says %s", got, v.HeaderHex)
			}
			// The header parses (the floor vector and none other is refused here).
			h, herr := ParseHeader(blob)
			if v.Name == "N-floor-599999" {
				if !errors.Is(herr, ErrIterations) {
					t.Fatalf("N-floor-599999 header: %v", herr)
				}
				h = Header{PubLen: v.PubLen, CtLen: v.CtLen, Iterations: v.Iterations}
			} else if herr != nil {
				t.Fatalf("header: %v", herr)
			}
			if h.PubLen != v.PubLen || h.CtLen != v.CtLen || h.Iterations != v.Iterations {
				t.Errorf("header lengths/iterations %+v, vector says %d/%d/%d", h, v.PubLen, v.CtLen, v.Iterations)
			}
			// Key and tag from the Go code.
			key := DeriveKey(NormalisePassphrase(v.Password), mustHex(t, v.SaltHex), int(v.Iterations))
			if got := hex.EncodeToString(key); got != v.DerivedKeyHex {
				t.Errorf("derived key %s, vector says %s", got, v.DerivedKeyHex)
			}
			split := HeaderLen + int(v.PubLen)
			end := split + int(v.CtLen) + TagLen
			if got := hex.EncodeToString(blob[end-TagLen : end]); got != v.TagHex {
				t.Errorf("tag %s, vector says %s", got, v.TagHex)
			}
			// AAD = header || public section: opening with the vector's own key
			// proves the Go AAD is the independent generator's.
			if _, err := Open(key, mustHex(t, v.IVHex), blob[:split], blob[split:end]); err != nil {
				t.Errorf("the vector's own key does not open it over header||public: %v", err)
			}
		})
	}
}

func TestV2OpenRoundTripsEachPositiveVector(t *testing.T) {
	for _, v := range loadV2Vectors(t)[:4] {
		t.Run(v.Name, func(t *testing.T) {
			o, _ := openerWithCounter()
			p, err := o.Open(v.Blob(t), v.Password)
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			if p.Header.Version != VersionV2 || p.Header.PwForm != v.PwForm {
				t.Errorf("header version/pw_form = %d/%d, want 2/%d", p.Header.Version, p.Header.PwForm, v.PwForm)
			}
			wantSecret := v.Secret
			if v.Titles != nil {
				wantSecret = v.Secret[:len(v.Secret)-1]
			}
			if len(p.Secret) != len(wantSecret) {
				t.Fatalf("%d secret records, want %d (the titles record is not one)", len(p.Secret), len(wantSecret))
			}
			for i, r := range p.Secret {
				if string(r.Record) != wantSecret[i] {
					t.Errorf("secret record %d = %q, want %q", i, r.Record, wantSecret[i])
				}
				if strings.HasPrefix(string(r.Record), "text:") {
					t.Errorf("secret record %d is the titles record", i)
				}
			}
			if v.Titles == nil {
				if p.Titles != nil {
					t.Errorf("Titles = %q, want nil", p.Titles)
				}
			} else if strings.Join(p.Titles, "|") != strings.Join(v.Titles, "|") || len(p.Titles) != len(v.Titles) {
				t.Errorf("Titles = %q, want %q", p.Titles, v.Titles)
			}
			if v.Name == "V2-C" {
				if !p.HasHash || hex.EncodeToString(p.Hash[:]) != "9debfeee4b3f57aa2c6f922f030d6af3" {
					t.Errorf("V2-C hash = %x (HasHash %v), want 9debfeee4b3f57aa2c6f922f030d6af3", p.Hash, p.HasHash)
				}
				if len(p.Public) != 5 {
					t.Errorf("V2-C has %d public records, want 5", len(p.Public))
				}
			}
		})
	}
	// V2-D's titles, by name.
	o, _ := openerWithCounter()
	d := v2Named(t, "V2-D")
	p, err := o.Open(d.Blob(t), d.Password)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(p.Titles, "|"); got != "ROOT 1: OFFLINE PC|SEED B: DEVICE|HOT SEED G" {
		t.Errorf("V2-D titles = %q", got)
	}

	// New leg: md1/mk1 records in the encrypted section are not seed records.
	c := v2Named(t, "V2-C")
	pRec := v2Named(t, "V2-A").Secret[1]
	bRec := v2Named(t, "V2-B").Secret[1]
	secret := append(append([]string(nil), c.Public...), pRec, bRec)
	blob := sealSpecForTest(t, sealSpec{
		Version: VersionV2, PwForm: 6, Secret: secret,
		Titles: []string{"ROOT 1: OFFLINE PC", "SEED B"},
		Words:  "beef beef beef beef beef beef",
		Salt:   bytes.Repeat([]byte{0xbe, 0xef}, 8), IV: bytes.Repeat([]byte{0xbe, 0xef}, 6),
		Iterations: 600000,
	})
	p, err = o.Open(blob, "beef beef beef beef beef beef")
	if err != nil {
		t.Fatalf("md1/mk1 leg: %v", err)
	}
	if got := strings.Join(p.Titles, "|"); got != "ROOT 1: OFFLINE PC|SEED B" {
		t.Errorf("md1/mk1 leg titles = %q", got)
	}
	if len(p.Secret) != 7 {
		t.Errorf("md1/mk1 leg: %d records in Secret, want 7", len(p.Secret))
	}
}

func TestV2PasswordNormalisesLikePlatesKey(t *testing.T) {
	a := v2Named(t, "V2-A")
	o, _ := openerWithCounter()
	p, err := o.Open(a.Blob(t), "  BEEF\tbeef beef  Beef beef\nbeef ")
	if err != nil {
		t.Fatalf("Open with an unnormalised password: %v", err)
	}
	if len(p.Secret) != 2 {
		t.Errorf("%d secret records, want 2", len(p.Secret))
	}
}

func TestV2WrongPasswordFailsAuthentication(t *testing.T) {
	a := v2Named(t, "V2-A")
	o := Opener{}
	blob := a.Blob(t)
	p, err := o.Inspect(blob)
	if err != nil {
		t.Fatal(err)
	}
	err = o.Unlock(blob, p, "beef beef beef beef beef bacon")
	if !errors.Is(err, ErrAuthentication) {
		t.Fatalf("got %v, want ErrAuthentication", err)
	}
	if len(p.Secret) != 0 || p.Titles != nil {
		t.Errorf("a failed unlock left %d secret records and titles %q", len(p.Secret), p.Titles)
	}
}

// ---------------------------------------------------------------------------
// The titles refusals (S1b §14.4, §14.9).

type titlesWant struct {
	check int
	text  string
}

const (
	textNonMs1 = "titles apply only to ms1 entr records; secret record 0 (records count from 0) is not one"
)

var titlesRefusalTable = []struct {
	name string
	want titlesWant
}{
	{"N-count", titlesWant{9, "the titles block names 1 plates but the encrypted section holds 2 seed records"}},
	{"N-letter", titlesWant{10, "secret record 0 (records count from 0) is titled SEED C but its seed letter is B"}},
	{"N-hot-letter", titlesWant{10, "secret record 0 (records count from 0) is titled HOT SEED F but its seed letter is G"}},
	{"N-magic", titlesWant{5, "the titles block must start with the line refugium-plates 2"}},
	{"N-two", titlesWant{1, "the encrypted section holds more than one titles record"}},
	{"N-not-last", titlesWant{2, "the titles record must be the last record of the encrypted section"}},
	{"N-title-set", titlesWant{6, "titles block line 2 is not one of the 59 plate titles"}},
	{"N-no-final-lf", titlesWant{4, "the titles block must end with a line feed"}},
	{"N-empty", titlesWant{7, "the titles block names no plate"}},
	{"N-share", titlesWant{8, textNonMs1}},
	{"N-not-hex", titlesWant{3, "the titles record is not text: followed by lower-case hex of UTF-8"}},
	{"N-mnemonic", titlesWant{8, textNonMs1}},
	{"N-device-letter", titlesWant{10, "secret record 0 (records count from 0) is titled SEED C: DEVICE but its seed letter is B"}},
	{"N-id", titlesWant{8, textNonMs1}},
}

// keepRefusalHook installs titlesRefusalHook for one call and returns a func
// reporting what it saw: how often it fired, the admitted slice ITSELF, and the
// total record bytes it held when called.
func keepRefusalHook(t *testing.T) (calls *int, kept *[]AdmittedRecord, held *int) {
	t.Helper()
	calls, kept, held = new(int), new([]AdmittedRecord), new(int)
	titlesRefusalHook = func(admitted []AdmittedRecord) {
		*calls++
		*kept = admitted
		for _, r := range admitted {
			*held += len(r.Record)
			if !allZero(r.Record) {
				t.Error("refusal hook ran before record wipe")
			}
		}
	}
	t.Cleanup(func() { titlesRefusalHook = nil })
	return
}

func assertSliceZero(t *testing.T, name string, recs []AdmittedRecord, held int) {
	t.Helper()
	if len(recs) == 0 || held == 0 {
		t.Errorf("%s: the hook saw %d records holding %d bytes; an empty slice proves nothing", name, len(recs), held)
	}
	for i, r := range recs {
		for j, b := range r.Record {
			if b != 0 {
				t.Errorf("%s: admitted record %d byte %d is %#x after the refusal", name, i, j, b)
				return
			}
		}
	}
}

func TestV2TitlesRefusals(t *testing.T) {
	for _, tc := range titlesRefusalTable {
		t.Run(tc.name, func(t *testing.T) {
			v := v2Named(t, tc.name)
			calls, kept, held := keepRefusalHook(t)
			o, _ := openerWithCounter()
			p, err := o.Open(v.Blob(t), v.Password)
			if p != nil {
				t.Errorf("Open returned a payload with %d secret records", len(p.Secret))
			}
			var te *TitlesError
			if !errors.As(err, &te) {
				t.Fatalf("got %v, want a *TitlesError", err)
			}
			if !errors.Is(err, ErrTitles) {
				t.Errorf("errors.Is(err, ErrTitles) is false for %v", err)
			}
			if te.Check != tc.want.check {
				t.Errorf("check %d, want %d (%v)", te.Check, tc.want.check, err)
			}
			if err.Error() != tc.want.text {
				t.Errorf("text %q, want %q", err.Error(), tc.want.text)
			}
			if *calls != 1 {
				t.Fatalf("titlesRefusalHook fired %d times, want 1", *calls)
			}
			assertSliceZero(t, tc.name, *kept, *held)
		})
	}

	// Operands of the Go-only readings.
	for _, c := range []struct {
		name string
		want TitlesError
	}{
		{"N-letter", TitlesError{Check: 10, Index: 0, Title: "SEED C", Letter: 'B'}},
		{"N-device-letter", TitlesError{Check: 10, Index: 0, Title: "SEED C: DEVICE", Letter: 'B'}},
		{"N-count", TitlesError{Check: 9, Titles: 1, Secrets: 2}},
		{"N-title-set", TitlesError{Check: 6, Line: 2}},
		{"N-share", TitlesError{Check: 8, Index: 0}},
		{"N-id", TitlesError{Check: 8, Index: 0}},
	} {
		v := v2Named(t, c.name)
		o, _ := openerWithCounter()
		_, err := o.Open(v.Blob(t), v.Password)
		var te *TitlesError
		if !errors.As(err, &te) || *te != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, te, c.want)
		}
	}

	// The extra leg: a payload with a public section (the five D_PUBLIC cards),
	// then `ms1 B` titled `SEED C`, through Inspect then UnlockWithKey.
	{
		calls, _, _ := keepRefusalHook(t)
		c := v2Named(t, "V2-C")
		blob := sealSpecForTest(t, sealSpec{
			Version: VersionV2, PwForm: 6, Public: c.Public,
			Secret: []string{v2Named(t, "V2-B").Secret[1]}, Titles: []string{"SEED C"},
			Words: "beef beef beef beef beef beef",
			Salt:  bytes.Repeat([]byte{0xbe, 0xef}, 8), IV: bytes.Repeat([]byte{0xbe, 0xef}, 6), Iterations: 600000,
		})
		o := Opener{}
		p, err := o.Inspect(blob)
		if err != nil {
			t.Fatal(err)
		}
		key := DeriveKey(NormalisePassphrase("beef beef beef beef beef beef"), p.Header.Salt[:], int(p.Header.Iterations))
		// Retain references to a prior successful unlock across the refusal.
		a := v2Named(t, "V2-A")
		prior, err := o.Open(a.Blob(t), a.Password)
		if err != nil {
			t.Fatal(err)
		}
		p.Secret, p.Titles = prior.Secret, prior.Titles
		old := p.Secret[0].Record
		if allZero(old) {
			t.Fatal("empty prior fixture")
		}
		err = o.UnlockWithKey(blob, p, key)
		var te *TitlesError
		if !errors.As(err, &te) || te.Check != 10 {
			t.Fatalf("got %v, want check 10", err)
		}
		if len(p.Public) != 5 {
			t.Fatalf("%d public records, want 5", len(p.Public))
		}
		for i, r := range p.Public {
			if len(r.Record) == 0 || !allZero(r.Record) {
				t.Errorf("public record %d is not zeroed after the refusal", i)
			}
		}
		if p.Secret != nil || p.Titles != nil || !allZero(old) {
			t.Errorf("prior unlock survived refusal (%d records)", len(p.Secret))
		}
		if *calls != 1 {
			t.Errorf("hook fired %d times", *calls)
		}
	}

	// N-public-titles: Inspect refuses it; the KDF is never called.
	{
		v := v2Named(t, "N-public-titles")
		o, kdf := openerWithCounter()
		p, err := o.Open(v.Blob(t), v.Password)
		var rn *RecordNotPermittedError
		if p != nil || !errors.As(err, &rn) {
			t.Fatalf("got %v, %v, want *RecordNotPermittedError", p, err)
		}
		if rn.Index != 0 || rn.Section != SectionPublic || rn.Class != ClassUnknown {
			t.Errorf("refusal = %+v, want index 0, public section, unknown format", rn)
		}
		if kdf.calls != 0 {
			t.Errorf("the KDF ran %d times", kdf.calls)
		}
	}
}

func TestV1OpenTreatsTextRecordsAsRecords(t *testing.T) {
	v := v2Named(t, "N-v1-text")
	o, _ := openerWithCounter()
	p, err := o.Open(v.Blob(t), v.Password)
	if p != nil {
		t.Errorf("Open returned a payload")
	}
	var rn *RecordNotPermittedError
	if !errors.Is(err, ErrRecordNotPermitted) || !errors.As(err, &rn) {
		t.Fatalf("got %v, want ErrRecordNotPermitted", err)
	}
	if rn.Index != 1 {
		t.Errorf("record index %d, want 1", rn.Index)
	}
}

// ---------------------------------------------------------------------------
// Record budget (D4 (b)) and bound read (D4 (c)).

func TestV2RecordBudget(t *testing.T) {
	a16 := v2Named(t, "V2-A").Secret[0]
	rep := func(s string, n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = s
		}
		return out
	}
	const pw = "beef beef beef beef beef beef"
	seal := func(n int, titles []string) []byte {
		return sealSpecForTest(t, sealSpec{
			Version: VersionV2, PwForm: 6, Secret: rep(a16, n), Titles: titles, Words: pw,
			Salt: bytes.Repeat([]byte{0xbe, 0xef}, 8), IV: bytes.Repeat([]byte{0xbe, 0xef}, 6), Iterations: 600000,
		})
	}
	o := Opener{}
	// 18 titles `SEED A`: 19 records, block 252 bytes, titles record 509.
	if got := len(titlesRecord(rep("SEED A", 18))); got != 509 {
		t.Fatalf("the 18-title record is %d bytes, want 509", got)
	}
	if p, err := o.Open(seal(18, rep("SEED A", 18)), pw); err != nil || len(p.Secret) != 18 || len(p.Titles) != 18 {
		t.Errorf("18 titled plates: %v", err)
	}
	// 19: record 535 > 512.
	if got := len(titlesRecord(rep("SEED A", 19))); got != 535 {
		t.Fatalf("the 19-title record is %d bytes, want 535", got)
	}
	if _, err := o.Open(seal(19, rep("SEED A", 19)), pw); !errors.Is(err, ErrRecordTooLong) {
		t.Errorf("19 titled plates: got %v, want ErrRecordTooLong", err)
	}
	// The mixed kit: ROOT 1 and ten `SEED A: DEVICE`: block 253, record 511.
	kit := append([]string{"ROOT 1: OFFLINE PC"}, rep("SEED A: DEVICE", 10)...)
	if got := len(titlesRecord(kit)); got != 511 {
		t.Fatalf("the mixed kit record is %d bytes, want 511", got)
	}
	if p, err := o.Open(seal(11, kit), pw); err != nil || len(p.Titles) != 11 {
		t.Errorf("mixed kit: %v", err)
	}
	// 12 `SEED A: DEVICE`: block 270.
	if _, err := o.Open(seal(12, rep("SEED A: DEVICE", 12)), pw); !errors.Is(err, ErrRecordTooLong) {
		t.Errorf("12 DEVICE plates: got %v, want ErrRecordTooLong", err)
	}
	// 25 records and no titles record: the cap is 1024, not 24.
	if p, err := o.Open(seal(25, nil), pw); err != nil || len(p.Secret) != 25 {
		t.Errorf("25 plates without titles: %v", err)
	}
}

func TestBoundBlobReadsV2(t *testing.T) {
	b := v2Named(t, "V2-B").Blob(t)
	region := make([]byte, RegionLen)
	for i := range region {
		region[i] = 0xff
	}
	copy(region, b)
	got, err := boundBlob(region)
	if err != nil || got != 831 {
		t.Fatalf("boundBlob(V2-B in 64 KiB) = %d, %v, want 831", got, err)
	}
	// The largest legal v2 blob: both sections at the cap.
	hdr := append([]byte(nil), b[:HeaderLen]...)
	binary.BigEndian.PutUint32(hdr[44:48], MaxSectionLen)
	binary.BigEndian.PutUint32(hdr[48:52], MaxSectionLen)
	big := make([]byte, RegionLen)
	copy(big, hdr)
	if got, err := boundBlob(big); err != nil || got != 16450 {
		t.Errorf("boundBlob(largest v2) = %d, %v, want 16450", got, err)
	}
	// Nothing on the success path allocates, so nothing is sized by RegionLen.
	if allocs := testing.AllocsPerRun(50, func() { _, _ = boundBlob(region) }); allocs != 0 {
		t.Errorf("boundBlob allocates %v times per call", allocs)
	}
}
