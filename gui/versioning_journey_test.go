package gui

import (
	"os"
	"slices"
	"strings"
	"testing"

	"seedhammer.com/sysw"
)

// TestVersioningJourneyRegion loads the payload region in VERSIONING_REGION,
// takes the kit door, cuts the whole kit and writes every string it engraved,
// one a line, to VERSIONING_OUT. The journey reads the strings back from there.
func TestVersioningJourneyRegion(t *testing.T) {
	region, out := os.Getenv("VERSIONING_REGION"), os.Getenv("VERSIONING_OUT")
	if region == "" {
		t.Skip("VERSIONING_REGION is not set")
	}
	if out == "" {
		t.Fatal("VERSIONING_OUT is not set")
	}

	var cut []string
	origLayout := kitPlateLayout
	kitPlateLayout = func(pl Platform, strs []string, title, footer string) ([]string, []Plate, error) {
		cut = append(cut, strs...)
		return origLayout(pl, strs, title, footer)
	}
	t.Cleanup(func() { kitPlateLayout = origLayout })

	p, e := kitRunPlatform()
	p.sysw = sysw.FileReader{Path: region}
	ctx := NewContext(p)
	frame, drawer, quit := runUITouch(ctx, func() {
		if syswLoadFlow(ctx, &descriptorTheme, ctx.Platform.SyswReader(), false) {
			syswPayloadMenu(ctx, &descriptorTheme)
		}
	})
	defer quit()
	if c, ok := pumpUntil(frame, "Compare this against", 32); !ok {
		t.Fatalf("no digest; got %q", c)
	}
	tapNavSlot(t, ctx, drawer(), Button3)
	if c, ok := pumpUntil(frame, "ENGRAVE KIT", 64); !ok {
		t.Fatalf("no kit door; got %q", c)
	}
	click(&ctx.Router, Button3) // ENGRAVE KIT
	if c, ok := pumpUntil(frame, "Start at:", 32); !ok {
		t.Fatalf("no kit list; got %q", c)
	}
	kitSelectCard(t, ctx, frame, drawer, 1)
	click(&ctx.Router, Button3)
	for done := false; !done; {
		var content string
		for i := 0; ; i++ {
			c, ok := frame()
			if !ok || i == 64 {
				t.Fatalf("the kit run stopped; got %q", content)
			}
			content = c
			if uiContains(c, "Choose engraving") {
				kitCut(t, ctx, frame, e)
				break
			}
			if uiContains(c, "of this kit") {
				done = true
				break
			}
		}
	}

	// The device engraves the strings it was given, all of them and no other.
	given := ctx.sysw
	var want []string
	for _, r := range given.records {
		if r.class == sysw.ClassMr || r.class == sysw.ClassMDMK {
			want = append(want, strings.TrimSpace(r.body))
		}
	}
	got := slices.Clone(cut)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("engraved strings differ from the payload's:\ngot  %q\nwant %q", got, want)
	}
	if err := os.WriteFile(out, []byte(strings.Join(cut, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}
