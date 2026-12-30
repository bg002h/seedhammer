package gui

import (
	"image"
	"strings"
	"testing"

	"seedhammer.com/gui/op"
)

// The text of a restore document stays clear of the buttons at the right: a long
// line leaves their column as an empty line does.
func TestRestoreDocTextStaysClearOfTheButtons(t *testing.T) {
	// The column of the buttons begins here on the 480 pixel wide screen.
	const buttons = 427
	draw := func(line string) *image.RGBA {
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
		restoreDocScreen(ctx, &descriptorTheme, []string{line})
		if dst == nil {
			t.Fatal("the screen drew no frame")
		}
		return dst
	}
	long := draw(strings.Repeat("your seed for @2 ", 30))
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
		t.Errorf("the text changes %d pixels in the column of the buttons", differ)
	}
	if got, least := countInk(long), countInk(empty)+bodyInkMargin; got < least {
		t.Errorf("the long line drew %d pixels of ink, at least %d are expected", got, least)
	}
}
