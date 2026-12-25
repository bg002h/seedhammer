package gui

import (
	"strings"
	"testing"
	"testing/synctest"

	"seedhammer.com/address"
	"seedhammer.com/bip380"
)

// hunt-w-me F2 on the device: a descriptor whose key names no path is shown with
// the addresses of /<0;1>/*, and the plate was cut without that path. Bitcoin
// Core reads such a plate as another wallet. The plate says the path now.

const fixHuntPathAdded = "the plate says /<0;1>/* there"

// fixHuntCut scans text, cuts its first plate, and returns the screen and what
// reached the engraver.
func fixHuntCut(t *testing.T, text string) (screen string, words int, digest uint64) {
	t.Helper()
	obj, err := scanOnce(t, text)
	desc, ok := obj.(*bip380.Descriptor)
	if !ok || err != nil {
		t.Fatalf("scan %.40s = %T %v", text, obj, err)
	}
	synctest.Test(t, func(t *testing.T) {
		p, e := kitRunPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		frame, quit := runUI(ctx, func() { engraveObjectFlow(ctx, &descriptorTheme, desc) })
		defer quit()
		c, ok := pumpUntil(frame, "Script", 24)
		if !ok {
			t.Fatalf("%.40s did not open: %q", text, c)
		}
		screen = c
		click(&ctx.Router, Button3)
		if c, ok := pumpUntil(frame, "Choose engraving", 24); !ok {
			t.Fatalf("no plate is offered: %q", c)
		}
		click(&ctx.Router, Button3)
		frame()
		composerEngraveOnePlate(t, ctx, frame, e)
		e.mu.Lock()
		words, digest = e.nwords, e.digest
		e.mu.Unlock()
	})
	return screen, words, digest
}

func TestFixHuntShPlateSaysThePathOfTheAddresses(t *testing.T) {
	const path = "/<0;1>/*"
	for _, tc := range []struct{ name, bare, full string }{
		{"one key", "wpkh(" + f530XpubA + ")", "wpkh(" + f530XpubA + path + ")"},
		{"one key of two", "wsh(sortedmulti(2," + f530XpubA + "/0/*," + f530XpubB + "))",
			"wsh(sortedmulti(2," + f530XpubA + "/0/*," + f530XpubB + path + "))"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The premise: both texts show the same addresses.
			b, f := loadTestDesc(t, tc.bare), loadTestDesc(t, tc.full)
			for name, derive := range map[string]func(*bip380.Descriptor, uint32) (string, error){
				"receive": address.Receive, "change": address.Change,
			} {
				x, err1 := derive(b, 0)
				y, err2 := derive(f, 0)
				if err1 != nil || err2 != nil || x != y {
					t.Fatalf("%s: %q %v, %q %v", name, x, err1, y, err2)
				}
			}
			screen, words, digest := fixHuntCut(t, tc.bare)
			fullScreen, fullWords, fullDigest := fixHuntCut(t, tc.full)
			if words == 0 || words != fullWords || digest != fullDigest {
				t.Errorf("the plate is not that of %s: %d words %x, want %d words %x", tc.full, words, digest, fullWords, fullDigest)
			}
			if !uiContains(screen, fixHuntPathAdded) {
				t.Errorf("the screen does not say that the path was added: %q", screen)
			}
			if uiContains(fullScreen, "Path added") {
				t.Errorf("the screen says that a path was added to a text that has one: %q", fullScreen)
			}
		})
	}
}

// The screen does not scroll: the line stays on it under the longest title.
func TestFixHuntShPathAddedIsDrawn(t *testing.T) {
	for _, title := range []string{"", wideWords(maxTitleDrawn), wideWords(400)} {
		drawn := drawDescriptorScreen(t, descDistinctKeys, title)
		for _, want := range []string{"Path added", fixHuntPathAdded, "Script", "Segwit (P2WSH)"} {
			if !uiContains(drawn, want) {
				t.Errorf("title of %d letters: no %q on %q", len(title), want, drawn)
			}
		}
	}
}

// A wallet that fit only without the path is refused before a cut.
func TestFixHuntShPathAddedThatDoesNotFitIsTooLarge(t *testing.T) {
	keys := strings.Split(fixCi3Keys(t, 5), ",")
	for i := range 2 {
		keys[i] = "[73c5da0a/48h/0h/0h/2h]" + keys[i]
	}
	desc := loadTestDesc(t, "wsh(sortedmulti(2,"+strings.Join(keys, ",")+"))")
	if labels, _, err := validateDescriptor(newPlatform().EngraverParams(), desc); err != nil {
		t.Fatalf("premise: the text without the path is offered %q, %v", labels, err)
	}
	synctest.Test(t, func(t *testing.T) {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		frame, quit := runUI(ctx, func() { descriptorFlow(ctx, &descriptorTheme, desc) })
		defer quit()
		if c, ok := pumpUntil(frame, "Script", 24); !ok {
			t.Fatalf("not opened: %q", c)
		}
		click(&ctx.Router, Button3)
		if c, ok := pumpUntil(frame, "Too Large", 24); !ok {
			t.Errorf("not refused as too large: %q", c)
		}
	})
}
