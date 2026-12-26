package gui

import (
	"fmt"
	"testing"
)

// readAndContinue pages a review screen past its last page, as a person must,
// and then presses the check mark. The gate opens once and stays open, so it
// does not matter on which page the pages end.
func readAndContinue(ctx *Context, frame func() (string, bool)) {
	for range 8 {
		click(&ctx.Router, Button2)
		frame()
	}
	click(&ctx.Router, Button3)
}

// TestReviewScreensWaitForTheirLastPage: the check mark of a paged screen counts
// only once the last page was drawn, whatever was pressed before.
func TestReviewScreensWaitForTheirLastPage(t *testing.T) {
	var long []string
	for i := range 40 {
		long = append(long, fmt.Sprintf("line %02d end", i))
	}
	for name, screen := range map[string]func(*Context, *Colors, string, []string) bool{
		"confirmReviewScreen": confirmReviewScreen,
		"composerReadScreen":  composerReadScreen,
	} {
		open := func(lines []string) (*Context, func() (string, bool), func() bool) {
			ctx := NewContext(newPlatform())
			ended, result := false, false
			frame, quit := runUI(ctx, func() {
				result = screen(ctx, &descriptorTheme, "Review", lines)
				ended = true
			})
			t.Cleanup(quit)
			frame()
			return ctx, frame, func() bool { return ended && result }
		}

		ctx, frame, confirmed := open(long)
		for range 3 {
			click(&ctx.Router, Button3)
			frame()
		}
		if confirmed() {
			t.Errorf("%s: confirmed on page one of several", name)
			continue
		}
		pages := 0
		for ; pages < 40; pages++ {
			click(&ctx.Router, Button2)
			if c, _ := frame(); uiContains(c, "line 39 end") {
				break
			}
			click(&ctx.Router, Button3)
			frame()
			if confirmed() {
				t.Fatalf("%s: confirmed before the last page", name)
			}
		}
		if pages == 40 {
			t.Fatalf("%s: never reached the last page", name)
		}
		click(&ctx.Router, Button3)
		frame()
		if !confirmed() {
			t.Errorf("%s: the check mark does nothing on the last page", name)
		}

		// Two presses of the pager at once pass over the last page without drawing
		// it, so they do not open the gate.
		ctx, frame, confirmed = open(long)
		for range pages {
			click(&ctx.Router, Button2)
			frame()
		}
		click(&ctx.Router, Button2, Button2)
		frame()
		click(&ctx.Router, Button3)
		frame()
		if confirmed() {
			t.Errorf("%s: confirmed though the last page was never drawn", name)
		}

		ctx, frame, confirmed = open([]string{"one page"})
		click(&ctx.Router, Button3)
		frame()
		if !confirmed() {
			t.Errorf("%s: a screen of one page takes the check mark at once", name)
		}
	}
}
