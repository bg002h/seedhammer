//go:build refugium

package gui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"github.com/seedhammer/kortschak-qr/coding"
	"seedhammer.com/backup"
	"seedhammer.com/bezier"
	"seedhammer.com/bip32"
	"seedhammer.com/bip39"
	"seedhammer.com/codex32"
	"seedhammer.com/engrave"
	"seedhammer.com/seedqr"
)

// The Refugium build's ms1 seed plates carry a QR of the seed's BIP-39 words
// (Standard SeedQR), never of the string (ruling of 2026-12-23). The vectors
// are SeedSigner's published SeedQR test vectors, as recorded with their source
// in backup/testdata/ms1_seedqr_vectors.provenance.json.

type ms1QRVector struct {
	Name     string `json:"name"`
	Words    string `json:"words"`
	MS1      string `json:"ms1"`
	SeedQR   string `json:"seedqr"`
	QRWidthM int    `json:"qr_width_m"`
}

func ms1QRVectorByName(t *testing.T, name string) ms1QRVector {
	t.Helper()
	raw, err := os.ReadFile("../backup/testdata/ms1_seedqr_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Vectors []ms1QRVector `json:"vectors"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	for _, v := range f.Vectors {
		if v.Name == name {
			return v
		}
	}
	t.Fatalf("no vector %q", name)
	return ms1QRVector{}
}

// plateQRDigits reads the QR back off an ms1 seed plate's engraving: the QR is
// centred at x = 60 mm and centred vertically, its modules three stroke widths
// wide. Level M, numeric mode, one error-correction block.
func plateQRDigits(t *testing.T, e engrave.Engraving, dim int) string {
	t.Helper()
	sw := engraverParams.StrokeWidth
	pitch := sw * 3
	qrsz := dim * pitch
	lo := bezier.Pt(engraverParams.I(60)-qrsz/2, (engraverParams.I(85)-qrsz)/2)
	g := make([][]bool, dim)
	for i := range g {
		g[i] = make([]bool, dim)
	}
	first := lo.X + sw + sw/2
	firstY := lo.Y + sw + sw/2
	n := 0
	for c := range e {
		k, ok := c.AsKnot()
		if !ok || !k.Engrave {
			continue
		}
		p := k.Knot
		if p.X < lo.X || p.X > lo.X+qrsz || p.Y < lo.Y || p.Y > lo.Y+qrsz {
			continue
		}
		x := (p.X - first + pitch/2) / pitch
		y := (p.Y - firstY + pitch/2) / pitch
		if x < 0 || x >= dim || y < 0 || y >= dim {
			t.Fatalf("knot %v is not on a module", p)
		}
		g[y][x] = true
		n++
	}
	if n == 0 {
		t.Fatal("nothing engraved inside the QR box")
	}
	v := coding.Version((dim - 17) / 4)
	for m := coding.Mask(0); m <= 7; m++ {
		plan, err := coding.NewPlan(v, coding.M, m)
		if err != nil {
			t.Fatal(err)
		}
		match := true
		raw := make([]byte, plan.DataBytes+plan.CheckBytes)
		for y, row := range plan.Pixel {
			for x, pix := range row {
				black := pix&coding.Black != 0
				switch pix.Role() {
				case coding.Data, coding.Check:
					if g[y][x] != black {
						o := pix.Offset()
						raw[o/8] |= 1 << (7 - o%8)
					}
				default:
					match = match && black == g[y][x]
				}
			}
		}
		if !match {
			continue
		}
		if plan.Blocks != 1 {
			t.Fatalf("%d error-correction blocks", plan.Blocks)
		}
		pos := 0
		read := func(n int) (v int) {
			for range n {
				v = v<<1 | int(raw[pos/8]>>(7-pos%8)&1)
				pos++
			}
			return v
		}
		if mode := read(4); mode != 1 {
			t.Fatalf("QR mode %d, want numeric", mode)
		}
		var out strings.Builder
		c := read(10)
		for ; c >= 3; c -= 3 {
			fmt.Fprintf(&out, "%03d", read(10))
		}
		switch c {
		case 2:
			fmt.Fprintf(&out, "%02d", read(7))
		case 1:
			fmt.Fprintf(&out, "%d", read(4))
		}
		return out.String()
	}
	t.Fatal("no mask reproduces the QR's function patterns")
	return ""
}

// wantSameSeed: the digits are v's SeedQR, and their words have the fingerprint
// of the words inside the ms1 string.
func wantSameSeed(t *testing.T, e engrave.Engraving, v ms1QRVector) {
	t.Helper()
	got := plateQRDigits(t, e, v.QRWidthM)
	if got != v.SeedQR {
		t.Fatalf("plate QR = %q, want %q", got, v.SeedQR)
	}
	m, ok := seedqr.Parse([]byte(got))
	if !ok {
		t.Fatalf("plate QR %q is not a SeedQR", got)
	}
	_, _, entropy, err := codex32.DecodeMS1(mustCodex32(t, v.MS1))
	if err != nil {
		t.Fatal(err)
	}
	a, err := bip32.MnemonicFingerprint(m, &chaincfg.MainNetParams, "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := bip32.MnemonicFingerprint(bip39.New(entropy), &chaincfg.MainNetParams, "")
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatalf("fingerprint of the QR %08x, of the string %08x", a, b)
	}
}

const seedQRHolds = "The QR holds the seed's words, no passphrase."

var ms1QRRows = []string{"seedsigner-tv4", "seedsigner-tv1"} // 12 and 24 words

func captureSeedPlan(t *testing.T) *[]engrave.Engraving {
	t.Helper()
	var got []engrave.Engraving
	seedStringPlanHook = func(e engrave.Engraving) { got = append(got, e) }
	t.Cleanup(func() { seedStringPlanHook = nil })
	return &got
}

// codex32Choice drives engraveCodex32 to the screen after its confirm.
// sh2Platform is the test platform at the device's screen size.
func sh2Platform() *testPlatform {
	p := newPlatform()
	p.display = sh2DisplaySize
	return p
}

func codex32Choice(t *testing.T, s codex32.String, needle string) (*Context, func() (string, bool), func()) {
	t.Helper()
	ctx := NewContext(sh2Platform())
	frame, quit := runUI(ctx, func() { engraveCodex32(ctx, &descriptorTheme, s) })
	if c, ok := pumpUntil(frame, "Confirm Codex32", 8); !ok {
		quit()
		t.Fatalf("no confirm screen: %q", c)
	}
	click(&ctx.Router, Button3)
	if c, ok := pumpUntil(frame, needle, 8); !ok {
		quit()
		t.Fatalf("%q not shown after confirm: %q", needle, c)
	}
	return ctx, frame, quit
}

func TestRefugiumCodex32PlateQRHoldsTheWords(t *testing.T) {
	for _, row := range ms1QRRows {
		t.Run(row, func(t *testing.T) {
			v := ms1QRVectorByName(t, row)
			plans := captureSeedPlan(t)
			ctx, frame, quit := codex32Choice(t, mustCodex32(t, v.MS1), seedQRHolds)
			defer quit()
			click(&ctx.Router, Button3) // TEXT + QR, the default
			frame()
			if len(*plans) != 1 {
				t.Fatalf("%d plates planned", len(*plans))
			}
			wantSameSeed(t, (*plans)[0], v)
		})
	}
}

func TestRefugiumCodex32PlateTextOnlyPick(t *testing.T) {
	v := ms1QRVectorByName(t, "seedsigner-tv4")
	s := mustCodex32(t, v.MS1)
	plans := captureSeedPlan(t)
	ctx, frame, quit := codex32Choice(t, s, seedQRHolds)
	defer quit()
	click(&ctx.Router, Down) // TEXT ONLY
	frame()
	click(&ctx.Router, Button3)
	frame()
	if len(*plans) != 1 || !bytes.Equal(planBytes(t, (*plans)[0]), textOnlyWant(t, s, "entr")) {
		t.Fatal("TEXT ONLY did not plan the text-only plate")
	}
}

func TestRefugiumMS1PlateChoiceBackStepsBack(t *testing.T) {
	v := ms1QRVectorByName(t, "seedsigner-tv4")
	plans := captureSeedPlan(t)
	ctx, frame, quit := codex32Choice(t, mustCodex32(t, v.MS1), seedQRHolds)
	defer quit()
	click(&ctx.Router, Button1)
	if c, ok := pumpUntil(frame, "Confirm Codex32", 8); !ok {
		t.Fatalf("Back did not return to the confirm screen: %q", c)
	}
	if len(*plans) != 0 {
		t.Fatal("Back planned a plate")
	}
}

func TestRefugiumBundleMS1CardQRHoldsTheWords(t *testing.T) {
	for _, row := range ms1QRRows {
		t.Run(row, func(t *testing.T) {
			v := ms1QRVectorByName(t, row)
			plans := captureSeedPlan(t)
			ctx := NewContext(sh2Platform())
			cards := []bundleCard{{kind: cardMS1, strings: []string{v.MS1}}}
			frame, quit := runUI(ctx, func() { bundleEngrave(ctx, &descriptorTheme, "Bundle", cards, "", "") })
			defer quit()
			c, ok := pumpUntil(frame, "Choose engraving", 16)
			if !ok || !uiContains(c, seedQRHolds) || !uiContains(c, "TEXT + QR") {
				t.Fatalf("the card's choice: %q", c)
			}
			if len(*plans) != 1 {
				t.Fatalf("%d SeedQR plates planned", len(*plans))
			}
			wantSameSeed(t, (*plans)[0], v)
		})
	}
}

func TestRefugiumSealedMS1PickerQRHoldsTheWords(t *testing.T) {
	for _, row := range ms1QRRows {
		t.Run(row, func(t *testing.T) {
			v := ms1QRVectorByName(t, row)
			var got engrave.Engraving
			unlockPlanHook = func(e engrave.Engraving) { got = e }
			t.Cleanup(func() { unlockPlanHook = nil })
			ctx := NewContext(newPlatform())
			frame, quit := runUI(ctx, func() { unlockEngraveCodex32(ctx, &descriptorTheme, []byte(v.MS1), "") })
			defer quit()
			if c, ok := pumpUntil(frame, seedQRHolds, 8); !ok {
				t.Fatalf("no choice: %q", c)
			}
			click(&ctx.Router, Button3)
			frame()
			if got == nil {
				t.Fatal("no plate planned")
			}
			wantSameSeed(t, got, v)
		})
	}
}

// A string in the `mnem` form with the English language byte is a plain English
// seed too: codex32/mspayload_test.go's mnem-english16 vector.
func TestRefugiumMnemEnglishCardQRHoldsTheWords(t *testing.T) {
	const ms1 = "ms10entrsqgqqc83yukgh23xkvmp59xf2eldpk4cdrq2y4h82yz"
	_, _, entropy, err := codex32.DecodeMS1(mustCodex32(t, ms1))
	if err != nil {
		t.Fatal(err)
	}
	plans := captureSeedPlan(t)
	names, _, err := validateMdmkStrings(newPlatform(), []string{ms1}, "", "")
	if err != nil || len(names) != 2 || names[0] != "TEXT + QR" || names[1] != "TEXT ONLY" {
		t.Fatalf("offers %v, %v", names, err)
	}
	if len(*plans) != 1 {
		t.Fatalf("%d SeedQR plates planned", len(*plans))
	}
	got := plateQRDigits(t, (*plans)[0], 25)
	if want := string(seedqr.QR(bip39.New(entropy))); got != want {
		t.Fatalf("plate QR = %q, want %q", got, want)
	}
}

// Every kind of ms1 card with no SeedQR offers text only, and says why.
func TestRefugiumMS1TextOnlyKinds(t *testing.T) {
	for _, tc := range []struct{ name, ms1, why string }{
		{"share", msShare, "Text only: a codex32 share has no seed words."},
		{"2-of-n share", "MS12NAMEA320ZYXWVUTSRQPNMLKJHGFEDCAXRPP870HKKQRM", "Text only: a codex32 share has no seed words."},
		{"another identifier", msTest, "Text only: this unshared string lacks the entr seed identifier."},
		{"japanese", "ms10entrsqgqsc83yukgh23xkvmp59xf2eldpkpefrcjje3drdq", "Text only: the seed's words are not English."},
		{"20 bytes", msA20, "Text only: a SeedQR holds 12 or 24 words."},
		{"24 bytes", ms24Bytes, "Text only: a SeedQR holds 12 or 24 words."},
		{"padding bits set", msA16Pad, "Text only: this string is not the plain encoding of its words."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := mustCodex32(t, tc.ms1)
			names, _, err := validateMdmkStrings(newPlatform(), []string{tc.ms1}, "", "")
			if err != nil || len(names) != 1 || names[0] != "TEXT ONLY" {
				t.Fatalf("the card offers %v, %v", names, err)
			}
			plans := captureSeedPlan(t)
			ctx, frame, quit := codex32Choice(t, s, tc.why)
			defer quit()
			c, _ := frame()
			if uiContains(c, "TEXT + QR") {
				t.Fatalf("offers a QR: %q", c)
			}
			click(&ctx.Router, Button3)
			frame()
			id, _, _ := s.Split()
			if len(*plans) != 1 || !bytes.Equal(planBytes(t, (*plans)[0]), textOnlyWant(t, s, id)) {
				t.Fatal("did not plan the text-only plate")
			}
		})
	}
}

// The longest strings that get a SeedQR (24 words) fit a plate both ways.
func TestRefugiumWidestMS1SeedQRPlateFits(t *testing.T) {
	v := ms1QRVectorByName(t, "seedsigner-tv1")
	entropy := bytes.Repeat([]byte{0xff}, 32)
	mnem, err := codex32.NewSeed("ms", 0, "entr", 's', append([]byte{0x02, 0x00}, entropy...))
	if err != nil {
		t.Fatal(err)
	}
	for _, ms1 := range []string{v.MS1, mnem.String()} {
		names, plates, err := validateMdmkStrings(newPlatform(), []string{ms1}, "", "")
		if err != nil || len(plates) != 2 || names[0] != "TEXT + QR" {
			t.Fatalf("%d chars: offers %v, %v", len(ms1), names, err)
		}
	}
}

// A SeedQR that would not give back the string's seed is refused: nothing is
// engraved and no text-only plate is cut in its place.
func TestRefugiumMS1SeedQRMismatchRefuses(t *testing.T) {
	seedQRPlate = func(engrave.Params, backup.SeedString, bip39.Mnemonic) (engrave.Engraving, error) {
		return nil, backup.ErrSeedQRMismatch
	}
	t.Cleanup(func() { seedQRPlate = backup.EngraveSeedStringSeedQR })
	v := ms1QRVectorByName(t, "seedsigner-tv4")
	plans := captureSeedPlan(t)
	ctx, frame, quit := codex32Choice(t, mustCodex32(t, v.MS1), seedQRHolds)
	defer quit()
	click(&ctx.Router, Button3)
	if c, ok := pumpUntil(frame, "would not give back this seed", 8); !ok {
		t.Fatalf("no refusal: %q", c)
	}
	if len(*plans) != 0 {
		t.Fatal("a plate was planned")
	}
	if _, _, err := validateMdmkStrings(newPlatform(), []string{v.MS1}, "", ""); !errors.Is(err, backup.ErrSeedQRMismatch) {
		t.Fatalf("a bundle card: %v", err)
	}
}
