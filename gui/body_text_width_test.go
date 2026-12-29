package gui

import (
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"seedhammer.com/gui/op"
)

// The addresses of the address list stay clear of the buttons at the right.
func TestAddressListTextStaysClearOfTheButtons(t *testing.T) {
	const buttons = 427 // where their column begins on the 480 pixel wide screen
	draw := func(addr string) *image.RGBA {
		t.Helper()
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		var dst *image.RGBA
		ctx.FrameCallback = func(o op.Op) {
			r := image.Rectangle{Max: ctx.Platform.DisplaySize()}
			dst = image.NewRGBA(r)
			new(op.Drawer).Draw(dst, image.NewRGBA(r), o)
			ctx.Reset()
			ctx.Done = true
		}
		addressListFlow(ctx, &descriptorTheme, func(uint32, bool) (string, error) { return addr, nil })
		if dst == nil {
			t.Fatal("the screen drew no frame")
		}
		return dst
	}
	long := draw("bc1p5cyxnuxmeuwuvkwfem96lqzszd02n6xdcjrs20cac6yqjjwudpxqkedrcr")
	empty := draw(" ")
	differ := 0
	for y := 0; y < sh2DisplaySize.Y; y++ {
		for x := buttons; x < sh2DisplaySize.X; x++ {
			if long.RGBAAt(x, y) != empty.RGBAAt(x, y) {
				differ++
			}
		}
	}
	if differ > 0 {
		t.Errorf("the addresses change %d pixels in the column of the buttons", differ)
	}
	if countInk(long) < countInk(empty)+bodyInkMargin {
		t.Error("the addresses drew no ink")
	}
}

// Every screen with buttons takes the width of its body text from bodyTextWidth.
// The three left are the lead under the buttons and two screens without any.
func TestBodyTextWidthIsUsedByEveryScreen(t *testing.T) {
	wide := regexp.MustCompile(`Styles\.body, dims\.X ?- ?2\*8|lineWidth := dims\.X`)
	allowed := map[string]int{"nfc_fault.go": 1, "slip39_polish.go": 1}
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) < 100 {
		t.Fatalf("%d files, %v", len(files), err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(wide.FindAll(b, -1)); got != allowed[f] {
			t.Errorf("%s: %d body texts are as wide as the screen, want %d", f, got, allowed[f])
		}
	}
	if got := bodyTextWidth(sh2DisplaySize); got != 374 {
		t.Errorf("the width is %d on the SeedHammer II, want 374", got)
	}
}
