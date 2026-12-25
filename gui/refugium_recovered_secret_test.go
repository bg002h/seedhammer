//go:build refugium

package gui

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"seedhammer.com/bip39"
	"seedhammer.com/codex32"
	"seedhammer.com/seedqr"
)

// A secret recovered from a k-of-n set (share index S, threshold 2 to 9) is the
// whole secret, so it is judged like an unshared card: a plain English 12 or 24
// word seed gets the SeedQR of its words. The share pairs are `ms split`
// (0.24.0) 2-of-2 of published SeedQR test words.

// recoverOnDevice drives engraveCodex32 from the first share through Recover and
// the typed second share to the recovered secret's confirm screen. The shares
// are uppercased, as the keypad types them.
func recoverOnDevice(t *testing.T, first, second string) (*Context, func() (string, bool), func()) {
	t.Helper()
	ctx := NewContext(sh2Platform())
	s := mustCodex32(t, strings.ToUpper(first))
	frame, quit := runUI(ctx, func() { engraveCodex32(ctx, &descriptorTheme, s) })
	if c, ok := pumpUntil(frame, "Confirm Codex32", 8); !ok {
		quit()
		t.Fatalf("no confirm screen: %q", c)
	}
	click(&ctx.Router, Button2) // Recover
	if c, ok := pumpUntil(frame, "Share 2 of 2", 8); !ok {
		quit()
		t.Fatalf("no second share screen: %q", c)
	}
	runes(&ctx.Router, strings.ToUpper(second))
	frame()
	click(&ctx.Router, Button3)
	if c, ok := pumpUntil(frame, "Unshared secret", 16); !ok {
		quit()
		t.Fatalf("not recovered: %q", c)
	}
	return ctx, frame, quit
}

func TestRefugiumRecoveredSecretQRHoldsTheShownWords(t *testing.T) {
	for _, row := range []struct {
		name, first, second, words string
		dim                        int
	}{
		{"12 words",
			"ms12k3y3q4sct0edzlpdkdjdn76skj5gqdj3fqylzanysq79s9",
			"ms12k3y3pg892yrzswytphu0jhda23xd9mtr2d93altafwu7xh",
			"forum undo fragile fade shy sign arrest garment culture tube off merit", 25},
		{"24 words",
			"ms12kt5vql6l86n7z69h02g5ahd4stlcc0f3lv5v0dy9l7enalx2h2duwnmx0muterpaz7q2pa9",
			"ms12kt5vpn228gfq324sfcas2rz6qf7k2t2qucrr0vetfj0pkpsmkv08kvkhrkkzgl48y3anaye",
			"attack pizza motion avocado network gather crop fresh patrol unusual wild holiday candy pony ranch winter theme error hybrid van cereal salon goddess expire", 29},
	} {
		t.Run(row.name, func(t *testing.T) {
			m, err := bip39.ParseMnemonic(row.words)
			if err != nil {
				t.Fatal(err)
			}
			want := string(seedqr.QR(m))
			plans := captureSeedPlan(t)
			ctx, frame, quit := recoverOnDevice(t, row.first, row.second)
			defer quit()

			click(&ctx.Router, Button2) // Show secret
			words := strings.Fields(strings.ToUpper(row.words))
			for i := 0; i < len(words); {
				want := strconv.Itoa(i+1) + words[i]
				c, ok := pumpUntil(frame, want, 8)
				if !ok {
					t.Fatalf("missing displayed word %d", i+1)
				}
				for i < len(words) {
					_, after, found := strings.Cut(c, strconv.Itoa(i+1)+words[i])
					if !found {
						break
					}
					c = after
					i++
				}
				if i < len(words) {
					click(&ctx.Router, Button3)
				}
			}
			click(&ctx.Router, Button1)
			if c, ok := pumpUntil(frame, "Unshared secret", 8); !ok {
				t.Fatalf("Back from Show secret: %q", c)
			}
			click(&ctx.Router, Button3) // Engrave
			if c, ok := pumpUntil(frame, recoveredQRHolds, 8); !ok {
				t.Fatalf("no SeedQR offered: %q", c)
			}
			click(&ctx.Router, Button3) // TEXT + QR
			frame()
			if len(*plans) != 1 {
				t.Fatalf("%d plates planned", len(*plans))
			}
			if got := plateQRDigits(t, (*plans)[0], row.dim); got != want {
				t.Fatalf("plate QR = %q, want %q", got, want)
			}
		})
	}
}

const recoveredQRHolds = "If this is a raw BIP-32 seed, take TEXT ONLY."

// A 17-byte raw BIP-32 seed that begins 0x00 (here 0x00 and the seed of BIP-32
// test vector 1), split 2-of-n, reads like an ms1 payload. No test tells them
// apart, so the question says for whom the QR is wrong, and TEXT ONLY cuts the
// string alone.
func TestRefugiumRecoveredRawSeedIsTold(t *testing.T) {
	plans := captureSeedPlan(t)
	ctx, frame, quit := recoverOnDevice(t,
		"ms12testaqqqsyqcyq5rqwzqfpg9scrgwpadq6zkscnqfwpc99",
		"ms12testcqqqpdqy6q653fjd7p69pdr57pyk32l7y9292uqetj")
	defer quit()
	click(&ctx.Router, Button3) // Engrave
	if c, ok := pumpUntil(frame, recoveredQRHolds, 8); !ok {
		t.Fatalf("the holder is not told: %q", c)
	}
	click(&ctx.Router, Down) // TEXT ONLY
	frame()
	click(&ctx.Router, Button3)
	frame()
	s := mustCodex32(t, strings.ToUpper("ms12testsqqqqzqsrqszsvpcgpy9qkrqdpc8seerdrkd4zjtpy"))
	id, _, _ := s.Split()
	if len(*plans) != 1 || !bytes.Equal(planBytes(t, (*plans)[0]), textOnlyWant(t, s, id)) {
		t.Fatal("did not plan the text-only plate")
	}
}

// The other producers judge a recovered secret the same way: a bundle or
// composer card.
func TestRefugiumRecoveredSecretCardQRHoldsTheWords(t *testing.T) {
	shares := []codex32.String{
		mustCodex32(t, "ms12k3y3q4sct0edzlpdkdjdn76skj5gqdj3fqylzanysq79s9"),
		mustCodex32(t, "ms12k3y3pg892yrzswytphu0jhda23xd9mtr2d93altafwu7xh"),
	}
	secret, err := codex32.Interpolate(shares, 'S')
	if err != nil {
		t.Fatal(err)
	}
	m, err := bip39.ParseMnemonic("forum undo fragile fade shy sign arrest garment culture tube off merit")
	if err != nil {
		t.Fatal(err)
	}
	plans := captureSeedPlan(t)
	names, _, err := validateMdmkStrings(newPlatform(), []string{secret.String()}, "", "")
	if err != nil || len(names) != 2 || names[0] != "TEXT + QR" {
		t.Fatalf("the card offers %v, %v", names, err)
	}
	if len(*plans) != 1 {
		t.Fatalf("%d SeedQR plates planned", len(*plans))
	}
	if got, want := plateQRDigits(t, (*plans)[0], 25), string(seedqr.QR(m)); got != want {
		t.Fatalf("plate QR = %q, want %q", got, want)
	}
}

// A recovered secret with no SeedQR is text only, with the reason that is true
// for it.
func TestRefugiumRecoveredSecretTextOnlyReasons(t *testing.T) {
	ofSet := func(payload []byte) string {
		s, err := codex32.NewSeed("ms", 3, "cash", 's', payload)
		if err != nil {
			t.Fatal(err)
		}
		return s.String()
	}
	for _, tc := range []struct{ name, ms1, why string }{
		// BIP-93 test vector 2's secret: a raw master seed.
		{"BIP-93 vector 2", "MS12NAMES6XQGUZTTXKEQNJSJZV4JV3NZ5K3KWGSPHUH6EVW", "Text only: this is not a BIP-39 seed."},
		{"japanese", ofSet(append([]byte{0x02, 0x01}, bytes.Repeat([]byte{0x11}, 16)...)), "Text only: the seed's words are not English."},
		{"20 bytes", ofSet(append([]byte{0x00}, bytes.Repeat([]byte{0x11}, 20)...)), "Text only: a SeedQR holds 12 or 24 words."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := mustCodex32(t, tc.ms1)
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
	// The mnem form with the English language byte is a plain English seed.
	t.Run("english mnem", func(t *testing.T) {
		s := mustCodex32(t, ofSet(append([]byte{0x02, 0x00}, bytes.Repeat([]byte{0x11}, 16)...)))
		if why := ms1SeedQRReason(s); why != "" {
			t.Fatalf("no SeedQR: %q", why)
		}
	})
}

func TestUnsharedOtherIDNoQR(t *testing.T) {
	if got := ms1SeedQRReason(mustCodex32(t, msTest)); got != "Text only: this unshared string lacks the entr seed identifier." {
		t.Fatalf("wrong ID reason: %s", got)
	}
}
