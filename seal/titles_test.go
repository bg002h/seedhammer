package seal

import (
	"bytes"
	"fmt"
	"testing"

	"seedhammer.com/codex32"
)

func all59Titles() []string {
	var out []string
	for l := 'A'; l <= 'P'; l++ {
		out = append(out, fmt.Sprintf("SEED %c", l), fmt.Sprintf("HOT SEED %c", l), fmt.Sprintf("SEED %c: DEVICE", l))
	}
	for n := 1; n <= 9; n++ {
		out = append(out, fmt.Sprintf("ROOT %d: OFFLINE PC", n))
	}
	return append(out, "ROOT: OFFLINE PC", "KEEP; DO NOT LOAD")
}

func TestV2TitleSetIsExactlyThe59(t *testing.T) {
	all := all59Titles()
	if len(all) != 59 {
		t.Fatalf("the test's own list has %d titles, want 59", len(all))
	}
	lettered := 0
	for _, title := range all {
		if !IsTitle(title) {
			t.Errorf("IsTitle(%q) is false", title)
		}
		_, ok := TitleLetter(title)
		isLettered := title[0] == 'S' || title[0] == 'H' // SEED..., HOT SEED...
		if ok != isLettered {
			t.Errorf("TitleLetter(%q) ok = %v, want %v", title, ok, isLettered)
		}
		if ok {
			lettered++
		}
	}
	if lettered != 48 {
		t.Errorf("%d lettered titles, want 48", lettered)
	}
	// The letters themselves.
	for _, c := range []struct {
		title string
		want  rune
	}{
		{"SEED A", 'A'}, {"SEED P", 'P'}, {"HOT SEED G", 'G'}, {"HOT SEED P", 'P'},
		{"SEED B: DEVICE", 'B'}, {"SEED P: DEVICE", 'P'},
	} {
		if l, ok := TitleLetter(c.title); !ok || l != c.want {
			t.Errorf("TitleLetter(%q) = %q, %v, want %q", c.title, l, ok, c.want)
		}
	}
	for _, bad := range []string{
		"SEED Q", "SEED a", "HOT SEED A: DEVICE", "SEED A:DEVICE", "SEED A: DEVICE ",
		"ROOT 0: OFFLINE PC", "ROOT 10: OFFLINE PC", "ROOT 1: OFFLINE", "ROOT: OFFLINE PC ",
		"KEEP; DO NOT LOAD ", "", "ROOT",
	} {
		if IsTitle(bad) {
			t.Errorf("IsTitle(%q) is true", bad)
		}
		if _, ok := TitleLetter(bad); ok {
			t.Errorf("TitleLetter(%q) is ok", bad)
		}
	}
}

func TestMS1LetterIsTheTopNibbleOfTheEntropy(t *testing.T) {
	a := v2Named(t, "V2-A")
	b := v2Named(t, "V2-B")
	const nonZero02 = "ms10entrsqgqpzyg3zyg3zyg3zyg3zyg3zyg3zzkvk8nkwsv6rl"
	// A 0x02 payload (ms-codec's mnem kind) of 16 zero bytes, language 0.
	zero02, err := codex32.NewSeed("ms", 0, "entr", 's', append([]byte{0x02, 0x00}, make([]byte, 16)...))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ent, err := codex32.DecodeMS1(mustNew(t, nonZero02)); err != nil || !bytes.Equal(ent, bytes.Repeat([]byte{0x11}, 16)) {
		t.Fatalf("the non-zero 0x02 string is not 16 x 0x11: %v %x", err, ent)
	}

	type tc struct {
		name    string
		rec     string
		letter  rune
		ok      bool
		hookLen int  // 0: the hook must never fire
		entByte byte // every byte of the entropy the hook saw
	}
	cases := []tc{
		{"A16", a.Secret[0], 'A', true, 16, 0x00},
		{"A", b.Secret[0], 'A', true, 32, 0x00},
		{"B", b.Secret[1], 'B', true, 32, 0x11},
		{"C", b.Secret[2], 'C', true, 32, 0x22},
		{"D", b.Secret[3], 'D', true, 32, 0x33},
		{"E", b.Secret[4], 'E', true, 32, 0x44},
		{"F", b.Secret[5], 'F', true, 32, 0x55},
		{"G", b.Secret[6], 'G', true, 32, 0x66},
		{"P", a.Secret[1], 'P', true, 32, 0xff},
		{"0x02 payload", zero02.String(), 0, false, 16, 0x00},
		{"0x02 non-zero", nonZero02, 0, false, 16, 0x11},
		{"N-share string", v2Named(t, "N-share").Secret[0], 0, false, 0, 0},
		{"N-id string", "ms10testsqqqqqqqqqqqqqqqqqqqqqqqqqqqqpep4hndkvqa6p", 0, false, 0, 0},
		{"2-of-n share", "ms12entraqqqqqqqqqqqqqqqqqqqqqqqqqqqqmzgn0vnkuflf8", 0, false, 0, 0},
		{"plain BIP-93 seed", "ms10testsxxxxxxxxxxxxxxxxxxxxxxxxxx4nzvca9cmczlw", 0, false, 0, 0},
		{"a non-ms1 (mk1)", v2Named(t, "V2-C").Public[0], 0, false, 0, 0},
		{"a mnemonic", "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about", 0, false, 0, 0},
		{"empty", "", 0, false, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var calls int
			var kept []byte
			var inside []byte
			ms1LetterEntropyHook = func(e []byte) {
				calls++
				kept = e
				inside = bytes.Clone(e)
			}
			t.Cleanup(func() { ms1LetterEntropyHook = nil })
			l, ok := ms1Letter([]byte(c.rec))
			if l != c.letter || ok != c.ok {
				t.Errorf("ms1Letter = %q, %v, want %q, %v", l, ok, c.letter, c.ok)
			}
			wantCalls := 0
			if c.hookLen > 0 {
				wantCalls = 1
			}
			if calls != wantCalls {
				t.Fatalf("the hook fired %d times, want %d", calls, wantCalls)
			}
			if wantCalls == 0 {
				return
			}
			if len(inside) != c.hookLen || !bytes.Equal(inside, bytes.Repeat([]byte{c.entByte}, c.hookLen)) {
				t.Errorf("the entropy inside the hook is %x, want %d x %#x", inside, c.hookLen, c.entByte)
			}
			if len(kept) == 0 || !bytes.Equal(kept, make([]byte, len(kept))) {
				t.Errorf("the kept entropy slice is %x after ms1Letter returned, want all zero", kept)
			}
		})
	}
}

func mustNew(t *testing.T, s string) codex32.String {
	t.Helper()
	c, err := codex32.New(s)
	if err != nil {
		t.Fatalf("codex32.New(%q): %v", s, err)
	}
	return c
}

func TestTitleRejectsOtherHRP(t *testing.T) {
	for _, hrp := range []string{"xx", "ms"} {
		s, err := codex32.NewSeed(hrp, 0, "entr", 's', make([]byte, 17))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := codex32.New(s.String()); err != nil {
			t.Fatal(err)
		}
		if _, ok := ms1Letter([]byte(s.String())); ok != (hrp == "ms") {
			t.Errorf("unexpected title eligibility for %s", hrp)
		}
	}
}
