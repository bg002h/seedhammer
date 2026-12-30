package gui

import (
	"crypto/sha256"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"seedhammer.com/backup"
	"seedhammer.com/bip39"
	"seedhammer.com/bspline"
	"seedhammer.com/codex32"
	"seedhammer.com/engrave"
	"seedhammer.com/font/constant"
	"seedhammer.com/font/sh"
	"seedhammer.com/internal/sh2"
)

// An ms1 card of a wallet run is cut on the seed-string plate.

// ms1CardPlatform is a test platform with the machine's engraver parameters.
type ms1CardPlatform struct{ *testPlatform }

func (ms1CardPlatform) EngraverParams() engrave.Params { return sh2.Params() }

// ms1AwarePlatform also records the announced plate texts.
type ms1AwarePlatform struct{ *engravedAwarePlatform }

func (ms1AwarePlatform) EngraverParams() engrave.Params { return sh2.Params() }

// ms1TestEntropy is n bytes of entropy number i, made from fixed bytes.
func ms1TestEntropy(n, i int) []byte {
	h := sha256.Sum256([]byte{byte(i)})
	return h[:n]
}

func ms1TestString(t *testing.T, n, i int) string {
	t.Helper()
	s, err := codex32.EncodeMS1(ms1TestEntropy(n, i))
	if err != nil {
		t.Fatalf("EncodeMS1(%d bytes): %v", n, err)
	}
	return s
}

var ms1TestLengths = []int{16, 20, 24, 28, 32}

// ms1WantLabels are the variants an ms1 string of n entropy bytes is offered.
func ms1WantLabels(n int) []string {
	if refugiumProfile && n != 16 && n != 32 {
		return []string{"TEXT ONLY"}
	}
	return []string{"TEXT + QR", "TEXT ONLY"}
}

// T1
func TestMS1CardVariants(t *testing.T) {
	p := ms1CardPlatform{newPlatform()}
	check := func(what string, want, labels []string, plates []Plate, err error) {
		t.Helper()
		if err != nil {
			t.Errorf("%s: %v", what, err)
			return
		}
		if !slices.Equal(labels, want) || len(plates) != len(want) {
			t.Errorf("%s: offered %q (%d plates), want %q", what, labels, len(plates), want)
		}
		seen := map[uint64]bool{}
		for _, pl := range plates {
			if pl.id == 0 || seen[pl.id] {
				t.Errorf("%s: plate id %d is 0 or used twice", what, pl.id)
			}
			seen[pl.id] = true
		}
	}
	for _, n := range ms1TestLengths {
		lower := ms1TestString(t, n, n)
		for _, s := range []string{lower, strings.ToUpper(lower)} {
			labels, plates, err := validateMdmkStrings(p, []string{s}, "", "")
			check(s, ms1WantLabels(n), labels, plates, err)
			labels, plates, err = kitTextOnlyLayout(p, []string{s}, "", "")
			check("kit door "+s, []string{"TEXT ONLY"}, labels, plates, err)
		}
	}
	// A string that codex32.New refuses: the last character is changed.
	bad := []byte(ms1TestString(t, 16, 16))
	if last := len(bad) - 1; bad[last] == 'q' {
		bad[last] = 'p'
	} else {
		bad[last] = 'q'
	}
	if _, err := codex32.New(string(bad)); err == nil {
		t.Fatal("the changed string is still a codex32 string")
	}
	want := []string{"TEXT + QR", "TEXT ONLY"}
	if refugiumProfile {
		want = []string{"TEXT ONLY"}
	}
	labels, plates, err := validateMdmkStrings(p, []string{string(bad)}, "", "")
	check("changed "+string(bad), want, labels, plates, err)
}

// T2
func TestMS1CardPlatesAreSeedStringPlates(t *testing.T) {
	p := ms1CardPlatform{newPlatform()}
	params := p.EngraverParams()
	for _, n := range ms1TestLengths {
		s := ms1TestString(t, n, n)
		for _, title := range []string{"", "T"} {
			labels, plates, err := validateMdmkStrings(p, []string{s}, title, "")
			if err != nil {
				t.Fatalf("%d bytes, title %q: %v", n, title, err)
			}
			if !slices.Equal(labels, ms1WantLabels(n)) {
				t.Fatalf("%d bytes, title %q: offered %q, want %q", n, title, labels, ms1WantLabels(n))
			}
			seed := backup.SeedString{Title: title, Seed: s, Font: constant.Font}
			for i, label := range labels {
				var plan engrave.Engraving
				switch {
				case label == "TEXT ONLY":
					plan, err = backup.EngraveSeedStringTextOnly(params, seed)
				case refugiumProfile:
					c, cerr := codex32.New(s)
					if cerr != nil {
						t.Fatal(cerr)
					}
					plan, err = unlockCodex32SeedQRPlan(params, c, title)
				default:
					plan, err = engraveSeedStringPlate(params, seed)
				}
				if err != nil {
					t.Fatalf("%d bytes, %s: %v", n, label, err)
				}
				want, err := toPlate(plan, params)
				if err != nil {
					t.Fatalf("%d bytes, %s: %v", n, label, err)
				}
				if g, w := ftSpline(t, plates[i]), ftSpline(t, want); !slices.Equal(g, w) {
					t.Errorf("%d bytes, %s, title %q: not the seed-string plate (%d knots, want %d)",
						n, label, title, len(g), len(w))
				}
			}
		}
	}
}

// T3
func TestMS1CardPlansMatch(t *testing.T) {
	p := ms1CardPlatform{newPlatform()}
	params := p.EngraverParams()
	for _, n := range ms1TestLengths {
		var first []engrave.Profile
		for i := range 6 {
			s := ms1TestString(t, n, 10+i)
			labels, plates, err := validateMdmkStrings(p, []string{s}, "", "")
			if err != nil {
				t.Fatalf("%d bytes, seed %d: %v", n, i, err)
			}
			if !slices.Equal(labels, ms1WantLabels(n)) {
				t.Fatalf("%d bytes, seed %d: offered %q, want %q", n, i, labels, ms1WantLabels(n))
			}
			for j, pl := range plates {
				prof := engrave.ProfileSpline(pl.Spline)
				if i == 0 {
					first = append(first, prof)
				} else if !prof.Equal(first[j]) {
					t.Errorf("%d bytes, %s: the plan of seed %d differs from that of seed 0", n, labels[j], i)
				}
			}
		}
	}

	// Control: the comparison does tell two plans apart.
	var text []engrave.Profile
	for i := range 2 {
		plan, err := backup.EngraveText(params, backup.Text{
			Paragraphs: []backup.Paragraph{{Text: ms1TestString(t, 16, 10+i)}},
			Font:       sh.Font,
		})
		if err != nil {
			t.Fatal(err)
		}
		pl, err := toPlate(plan, params)
		if err != nil {
			t.Fatal(err)
		}
		text = append(text, engrave.ProfileSpline(pl.Spline))
	}
	if text[0].Equal(text[1]) {
		t.Fatal("control: two strings through EngraveText have equal plans, so the check above says nothing")
	}
}

// T4
func TestMS1CardStandsAlone(t *testing.T) {
	const md1 = "md1pqqgqpsqw3qj3kpgceney"
	p := ms1CardPlatform{newPlatform()}
	a, b := ms1TestString(t, 16, 1), ms1TestString(t, 16, 2)
	for _, tc := range []struct {
		what   string
		strs   []string
		footer string
	}{
		{"two ms1 strings", []string{a, b}, ""},
		{"ms1 and md1", []string{a, md1}, ""},
		{"md1 and ms1", []string{md1, a}, ""},
		{"ms1 with a footer", []string{a}, "X"},
	} {
		labels, plates, err := validateMdmkStrings(p, tc.strs, "", tc.footer)
		if !errors.Is(err, errMS1NotAlone) {
			t.Errorf("%s: error %v, want errMS1NotAlone", tc.what, err)
		}
		if len(labels) != 0 || len(plates) != 0 {
			t.Errorf("%s: offered %q, want no plates", tc.what, labels)
		}
	}
}

// T5
func TestMS1CardAnnouncesItsString(t *testing.T) {
	p := ms1AwarePlatform{newEngravedAwarePlatform()}
	s := ms1TestString(t, 16, 3)
	_, plates, err := validateMdmkStrings(p, []string{s}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.candidates) != len(plates) {
		t.Fatalf("announced %d ids for %d plates", len(p.candidates), len(plates))
	}
	for i, pl := range plates {
		if got := p.candidates[pl.id]; pl.id == 0 || got != s {
			t.Errorf("plate %d (id %d) announced as %q, want %q", i, pl.id, got, s)
		}
	}
}

// ms1CaptureEngraver records the plan of the curve it is given.
type ms1CaptureEngraver struct {
	*testEngraver
	plans chan engrave.Profile
}

func (e ms1CaptureEngraver) Plate(spline bspline.Curve, _ engrave.StepperConfig, _ bool) {
	e.plans <- engrave.ProfileSpline(spline)
}

type ms1CapturePlatform struct {
	ms1CardPlatform
	plans chan engrave.Profile
}

func (p ms1CapturePlatform) Engraver(bool) (Engraver, error) {
	return ms1CaptureEngraver{newEngraver(), p.plans}, nil
}

// ms1SingleSigPlans runs Engrave Single-Sig in Full mode with m and starts the
// ms1 card once on each row of the picker.
func ms1SingleSigPlans(t *testing.T, m bip39.Mnemonic) map[string]engrave.Profile {
	t.Helper()
	tp := newPlatform()
	tp.display = sh2DisplaySize
	p := ms1CapturePlatform{ms1CardPlatform{tp}, make(chan engrave.Profile, 1)}
	ctx := NewContext(p)
	frame, quit := runUI(ctx, func() { engraveSingleSigFlow(ctx, &descriptorTheme) })
	defer quit()
	until := func(want string) string {
		t.Helper()
		c, ok := pumpUntil(frame, want, 160)
		if !ok {
			t.Fatalf("did not reach %q; got %q", want, c)
		}
		return c
	}
	frame()
	click(&ctx.Router, Button3) // 12 WORDS
	frame()
	driveWords(&ctx.Router, m.String())
	until("Wallet Type")
	click(&ctx.Router, Button3) // BIP-84
	until("passphrase")
	click(&ctx.Router, Button3) // Skip
	until("Engrave Mode")
	click(&ctx.Router, Button3) // Full
	until("Engrave wallet policy")
	click(&ctx.Router, Button3) // Full policy md1
	until("Plates To Cut")
	readAndContinue(ctx, frame)
	picker := until("Card 1 of 3")
	if uiContains(picker, "QR ONLY") {
		t.Errorf("the ms1 card offers QR ONLY: %q", picker)
	}

	plans := map[string]engrave.Profile{}
	for row, label := range ms1WantLabels(16) {
		if !uiContains(picker, label) {
			t.Fatalf("the picker does not offer %q: %q", label, picker)
		}
		if row > 0 {
			click(&ctx.Router, Down)
			frame()
		}
		click(&ctx.Router, Button3)
		frame()
		press(&ctx.Router, Button3) // hold to start
		frame()
		time.Sleep(confirmDelay)
		frame()
		synctest.Wait()
		select {
		case prof := <-p.plans:
			plans[label] = prof
		default:
			t.Fatalf("%s: the engraver was given no plan", label)
		}
		// Back to the picker.
		click(&ctx.Router, Button1)
		c, ok := pumpUntil(frame, "Card 1 of 3", 8)
		if !ok {
			click(&ctx.Router, Button1)
			c = until("Card 1 of 3")
		}
		picker = c
	}
	return plans
}

// T6
func TestSingleSigSeedPlatePlansMatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := ms1SingleSigPlans(t, bip39.New(ms1TestEntropy(16, 21)))
		b := ms1SingleSigPlans(t, bip39.New(ms1TestEntropy(16, 22)))
		for label, prof := range a {
			if !prof.Equal(b[label]) {
				t.Errorf("%s: the two seeds have different plans", label)
			}
		}
	})
}
