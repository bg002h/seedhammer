package gui

import (
	"strings"
	"testing"
	"testing/synctest"

	"seedhammer.com/backup"
	"seedhammer.com/hashlock"
	"seedhammer.com/md"
)

// The preimage plate of a test-network composer run says TEST NETWORK (network
// rule spec 4.4), and a mainnet one does not.

// composerHashlockWallet is a 2-of-2 of key: records at coin type coin with a
// hashlock path whose preimage the composer holds.
func composerHashlockWallet(t *testing.T, coin string) (st *composerState, template, keyed []string) {
	t.Helper()
	st = composerSeated(t,
		composerKeyRecordAt(t, originsUser, "m/48h/"+coin+"h/0h/2h"),
		composerKeyRecordAt(t, originsLegal, "m/48h/"+coin+"h/0h/2h"))
	h, m := composerH6Material("anchor a", true)
	st.list.Paths = append(st.list.Paths, md.SpendPath{Hash: h})
	composerHoldHashlockMaterial(st, h, m)
	template, keyed, err := composerArtifactsFor(st)
	if err != nil {
		t.Fatal(err)
	}
	return st, template, keyed
}

var preimageNetworks = []struct {
	coin string
	want bool
}{{"1", true}, {"0", false}}

func TestComposerPreimagePlateOfATestRunIsMarked(t *testing.T) {
	for _, tc := range preimageNetworks {
		synctest.Test(t, func(t *testing.T) {
			st, template, keyed := composerHashlockWallet(t, tc.coin)
			var got []backup.Hashlock
			composerHashlockPlateBuiltHook = func(d backup.Hashlock) { got = append(got, d) }
			t.Cleanup(func() { composerHashlockPlateBuiltHook = nil })
			p := composerPreimagePlates(st)[0]
			p.choice = hashlockPlateString
			if _, err := composerHashlockPlateFor(newPlatform(), p,
				composerHashlockLocator(p, template, keyed), composerTestNetwork(template)); err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || got[0].TestNetwork != tc.want {
				t.Errorf("coin type %s: preimage plate marked %v, want %v", tc.coin, got, tc.want)
			}
		})
	}
}

// The composer's Done step hands the mark to the plate it cuts.
func TestComposerEngraveStepMarksThePreimagePlate(t *testing.T) {
	for _, tc := range preimageNetworks {
		synctest.Test(t, func(t *testing.T) {
			st, template, keyed := composerHashlockWallet(t, tc.coin)
			var got []backup.Hashlock
			composerHashlockPlateBuiltHook = func(d backup.Hashlock) { got = append(got, d) }
			t.Cleanup(func() { composerHashlockPlateBuiltHook = nil })

			p := newEngravedAwarePlatform()
			p.engraver = newEngraver()
			p.display = sh2DisplaySize
			ctx := NewContext(p)
			frame, drawer, quit := runUITouch(ctx, func() {
				composerEngraveStep(ctx, &descriptorTheme, st, template, keyed)
			})
			defer quit()
			reach := func(want string) {
				t.Helper()
				if s, ok := pumpUntil(frame, want, 32); !ok {
					t.Fatalf("coin type %s: never reached %q: %q", tc.coin, want, s)
				}
			}
			reach("Which form?")
			click(&ctx.Router, Button3) // the first form
			reach("do not cut this preimage")
			pts := plateHitPoints(ctx, drawer())
			tap(&ctx.Router, drawer(), pts[0]) // preimage string
			frame()
			click(&ctx.Router, Button3)
			reach("Plates To Cut")
			composerPageToEnd(t, ctx, frame)
			if tc.want {
				reach("TEST NETWORK")
				if len(got) != 0 {
					t.Fatal("plate built before warning")
				}
				fableHold(ctx, frame)
			}
			reach("Engrave Plate")
			if len(got) != 1 || got[0].TestNetwork != tc.want {
				t.Errorf("coin type %s: preimage plate marked %v, want %v", tc.coin, got, tc.want)
			}
		})
	}
}

// The worst-case preimage plates still fit with the mark, in all three forms.
func TestComposerMarkedPreimagePlateFits(t *testing.T) {
	var marked bool
	composerHashlockPlateBuiltHook = func(d backup.Hashlock) { marked = d.TestNetwork }
	t.Cleanup(func() { composerHashlockPlateBuiltHook = nil })
	st := composerH6PlateState(t, strings.Repeat("a", hashlock.PhraseMaxChars))
	template, err := composerTemplateChunksFor(st)
	if err != nil {
		t.Fatal(err)
	}
	p := composerPreimagePlates(st)[0]
	loc := composerHashlockLocator(p, template, nil)
	for _, c := range []hashlockPlateChoice{hashlockPlateString, hashlockPlatePhrase, hashlockPlatePhraseQR} {
		p.choice = c
		marked = false
		if _, err := composerHashlockPlateFor(newPlatform(), p, loc, true); err != nil {
			t.Errorf("the marked %v plate does not fit: %v", c, err)
		}
		if !marked {
			t.Errorf("missing network mark for %v", c)
		}
	}
}
