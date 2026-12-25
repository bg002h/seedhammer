//go:build refugium

package gui

import (
	"bytes"
	"strings"
	"testing"

	"seedhammer.com/backup"
	"seedhammer.com/bip39"
	"seedhammer.com/codex32"
	"seedhammer.com/font/constant"
)

// SH-4, Refugium build (S1b 14.6): every sealed ms1 seed record is a Standard
// SeedQR plate of the words of its entropy, or, when it cannot be, a text-only
// plate. These rows run only under -tags refugium.

const (
	msA16     = "ms10entrsqqqqqqqqqqqqqqqqqqqqqqqqqqqqcj9sxraq34v7f"
	msA20     = "ms10entrsqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqke34pjrgn5p6k"
	msShare   = "ms12entraqqqqqqqqqqqqqqqqqqqqqqqqqqqqmzgn0vnkuflf8"
	msTest    = "ms10testsqqqqqqqqqqqqqqqqqqqqqqqqqqqqpep4hndkvqa6p"
	msA16Pad  = "ms10entrsqqqqqqqqqqqqqqqqqqqqqqqqqqqppf5cx6yeww5we"
	msP       = "ms10entrsqrllllllllllllllllllllllllllllllllllllllllllllllllll7ydtcvhdp9ycqe"
	msPPad    = "ms10entrsqrlllllllllllllllllllllllllllllllllllllllllllllllllllak6svw5c6lqsf"
	ms24Bytes = "ms10entrsqqqsyqcyq5rqwzqfpg9scrgwpugpzysnzs23v9ccruln67vrlr6dg"
)

func mustCodex32(t *testing.T, s string) codex32.String {
	t.Helper()
	c, err := codex32.New(s)
	if err != nil {
		t.Fatalf("codex32.New(%q): %v", s, err)
	}
	return c
}

func entropyMnemonic(t *testing.T, entropy []byte) bip39.Mnemonic {
	t.Helper()
	return bip39.New(append([]byte(nil), entropy...))
}

func seedQRWant(t *testing.T, s codex32.String, title string, entropy []byte) []byte {
	t.Helper()
	e, err := backup.EngraveSeedStringSeedQR(engraverParams,
		backup.SeedString{Title: title, Seed: s.String(), Font: constant.Font},
		entropyMnemonic(t, entropy))
	if err != nil {
		t.Fatalf("EngraveSeedStringSeedQR(%s): %v", title, err)
	}
	return planBytes(t, e)
}

func textOnlyWant(t *testing.T, s codex32.String, title string) []byte {
	t.Helper()
	e, err := backup.EngraveSeedStringTextOnly(engraverParams,
		backup.SeedString{Title: title, Seed: s.String(), Font: constant.Font})
	if err != nil {
		t.Fatalf("EngraveSeedStringTextOnly(%s): %v", title, err)
	}
	return planBytes(t, e)
}

func TestRefugiumSealedMS1SeedQR(t *testing.T) {
	a, d := v2Vector(t, "V2-A"), v2Vector(t, "V2-D")
	zero16 := make([]byte, 16)
	ff32 := bytes.Repeat([]byte{0xff}, 32)

	// V2-A plates 1 and 2 through the real session.
	for i, tc := range []struct {
		title   string
		entropy []byte
		rec     string
	}{
		{"SEED A", zero16, a.Secret[0]},
		{"KEEP; DO NOT LOAD", ff32, a.Secret[1]},
	} {
		got := planBytes(t, cutPlan(t, unlockedV2(t, a.blob(t), a.Password), i))
		if !bytes.Equal(got, seedQRWant(t, mustCodex32(t, tc.rec), tc.title, tc.entropy)) {
			t.Errorf("V2-A plate %d is not the SeedQR plate titled %q", i+1, tc.title)
		}
		if bytes.Equal(got, textOnlyWant(t, mustCodex32(t, tc.rec), tc.title)) {
			t.Errorf("V2-A plate %d is still the text-only plate", i+1)
		}
	}
	// V2-D plate 1 (P).
	got := planBytes(t, cutPlan(t, unlockedV2(t, d.blob(t), d.Password), 0))
	if !bytes.Equal(got, seedQRWant(t, mustCodex32(t, d.Secret[0]), "ROOT 1: OFFLINE PC", ff32)) {
		t.Errorf("V2-D plate 1 is not the 24-word SeedQR titled ROOT 1: OFFLINE PC")
	}
	// A v1 payload's ms1 (vector C): the SeedQR titled with its id.
	c := unlockedPayload(t, "C")
	rec := string(c.Secret[0].Record)
	cs := mustCodex32(t, rec)
	id, _, _ := cs.Split()
	_, _, ent, err := codex32.DecodeMS1(cs)
	if err != nil {
		t.Fatalf("vector C ms1: %v", err)
	}
	got = planBytes(t, cutPlan(t, c, 0))
	if !bytes.Equal(got, seedQRWant(t, cs, id, ent)) {
		t.Errorf("v1 vector C's ms1 is not the SeedQR plate titled %q", id)
	}
	// The upper-case A16: the id compare is case-insensitive (S1b 5).
	up := mustCodex32(t, strings.ToUpper(msA16))
	plan, err := unlockCodex32Plan(engraverParams, up, "SEED A")
	if err != nil {
		t.Fatalf("upper-case A16: %v", err)
	}
	if !bytes.Equal(planBytes(t, plan), seedQRWant(t, up, "SEED A", zero16)) {
		t.Errorf("upper-case A16 is not the SeedQR plate")
	}
}

func TestRefugiumSealedMS1TextOnlyFallback(t *testing.T) {
	for _, tc := range []struct{ name, s, title string }{
		{"N-share string", msShare, ""},
		{"BIP-93 plain seed", refugiumMS1Vec, ""},
		{"A20 titled", msA20, "SEED A"},
		{"2-of-n share", msShare, "ENTR"},
		{"test id", msTest, "TEST"},
		{"A16 padding bit", msA16Pad, "ENTR"},
		{"A16 padding bit titled", msA16Pad, "SEED A"},
		{"A16 padding bit upper", strings.ToUpper(msA16Pad), "ENTR"},
		{"24-byte entr", ms24Bytes, "ENTR"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := mustCodex32(t, tc.s)
			title := tc.title
			if title == "" {
				title, _, _ = s.Split()
			}
			plan, err := unlockCodex32Plan(engraverParams, s, tc.title)
			if err != nil {
				t.Fatalf("the plan failed (%v); the fallback must never reach \"does not fit\"", err)
			}
			if !bytes.Equal(planBytes(t, plan), textOnlyWant(t, s, title)) {
				t.Errorf("not the text-only plate titled %q", title)
			}
		})
	}
}

func TestRefugiumSealedMS1WipePoints(t *testing.T) {
	type call struct {
		ent, entCopy []byte
		m            bip39.Mnemonic
		mCopy        bip39.Mnemonic
	}
	run := func(t *testing.T, s string, title string) []call {
		t.Helper()
		var calls []call
		unlockSeedQREntropyHook = func(e []byte) {
			calls = append(calls, call{ent: e, entCopy: append([]byte(nil), e...)})
		}
		unlockSeedQRWordsHook = func(m bip39.Mnemonic) {
			if len(calls) == 0 {
				t.Fatal("the words hook fired before the entropy hook")
			}
			c := &calls[len(calls)-1]
			c.m, c.mCopy = m, append(bip39.Mnemonic(nil), m...)
		}
		t.Cleanup(func() { unlockSeedQREntropyHook, unlockSeedQRWordsHook = nil, nil })
		if _, err := unlockCodex32SeedQRPlan(engraverParams, mustCodex32(t, s), title); err != nil {
			t.Fatalf("plan: %v", err)
		}
		return calls
	}
	words := func(w string, n int, last string) bip39.Mnemonic {
		ws := append(strings.Fields(strings.Repeat(w+" ", n-1)), last)
		return wordsMnemonic(t, ws)
	}
	zero16 := make([]byte, 16)
	ff32 := bytes.Repeat([]byte{0xff}, 32)
	m12 := words("abandon", 12, "about")
	m24 := words("zoo", 24, "vote")
	for _, tc := range []struct {
		name  string
		s     string
		ent   []byte
		words bip39.Mnemonic
	}{
		{"A16", msA16, zero16, m12},
		{"P", msP, ff32, m24},
		{"A16 padding bit (refused)", msA16Pad, zero16, m12},
		{"P padding bit (refused)", msPPad, ff32, m24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := run(t, tc.s, "T")
			if len(calls) != 1 {
				t.Fatalf("the entropy hook fired %d times, want exactly 1", len(calls))
			}
			c := calls[0]
			if c.m == nil {
				t.Fatal("the words hook did not fire")
			}
			if !bytes.Equal(c.entCopy, tc.ent) {
				t.Errorf("entropy at the hook = %x, want %x", c.entCopy, tc.ent)
			}
			if len(c.mCopy) != len(tc.words) {
				t.Fatalf("mnemonic at the hook has %d words, want %d", len(c.mCopy), len(tc.words))
			}
			for i := range tc.words {
				if c.mCopy[i] != tc.words[i] {
					t.Fatalf("mnemonic word %d at the hook = %d, want %d", i, c.mCopy[i], tc.words[i])
				}
			}
			if !allZeroBytes(c.ent) {
				t.Errorf("the entropy slice SURVIVED the call: %x", c.ent)
			}
			if !allZeroWords(c.m) {
				t.Errorf("the mnemonic SURVIVED the call: %v", c.m)
			}
		})
	}
	// V2-A through the real session: each hook fires twice (A16, then P).
	a := v2Vector(t, "V2-A")
	var sizes []int
	unlockSeedQREntropyHook = func(ent []byte) { sizes = append(sizes, len(ent)) }
	unlockSeedQRWordsHook = func(m bip39.Mnemonic) { sizes = append(sizes, len(m)) }
	t.Cleanup(func() { unlockSeedQREntropyHook, unlockSeedQRWordsHook = nil, nil })
	for i := 0; i < 2; i++ {
		cutPlan(t, unlockedV2(t, a.blob(t), a.Password), i)
	}
	if len(sizes) != 4 || sizes[0] != 16 || sizes[1] != 12 || sizes[2] != 32 || sizes[3] != 24 {
		t.Errorf("entropy/word lengths %v, want 16 12 32 24", sizes)
	}

}

// SH-4 fold r1 (review s1 M2, secret): the eligibility pre-check decodes the
// entropy a second time; its copy is zeroed before the function returns, for an
// eligible string and for an ineligible length alike.
func TestRefugiumSealedMS1EligibilityEntropyWiped(t *testing.T) {
	for _, tc := range []struct {
		name, s string
		want    bool
	}{
		{"P (32 bytes)", msP, true},
		{"24-byte entr", ms24Bytes, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var kept []byte
			var live bool
			unlockEligibleEntropyHook = func(e []byte) { kept, live = e, !allZeroBytes(e) }
			t.Cleanup(func() { unlockEligibleEntropyHook = nil })
			if got := unlockSeedQRPlateEligible(mustCodex32(t, tc.s)); got != tc.want {
				t.Fatalf("eligible = %v, want %v", got, tc.want)
			}
			if kept == nil || !live {
				t.Fatalf("premise broken: the hook saw no live entropy (%x)", kept)
			}
			if !allZeroBytes(kept) {
				t.Errorf("the eligibility entropy SURVIVED the call: %x", kept)
			}
		})
	}
}
