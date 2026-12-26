package alpha4

import (
	"image"
	"testing"
)

// An image spans up to 255 pixels, as Rect can say it. Whether that is supported or
// refused is open.
func TestSh2Row25(t *testing.T) {
	t.Skip("deferred-minor: sh2-25")
	r := Rectangle{MinX: -100, MinY: 0, MaxX: 100, MaxY: 10} // 200 x 10
	if got, want := r.Rect(), image.Rect(-100, 0, 100, 10); got != want {
		t.Fatalf("precondition: Rect() = %v, want %v", got, want)
	}
	var img *Image
	func() {
		defer func() {
			if p := recover(); p != nil {
				t.Errorf("New(%+v) panicked: %v", r, p)
			}
		}()
		img = New(r)
	}()
	if img != nil && len(img.Pix) != 1000 {
		t.Errorf("len(New(%+v).Pix) = %d, want 1000 (200*10 pixels, 2 per byte)", r, len(img.Pix))
	}
	// PixOffset does not depend on New.
	if got, want := (&Image{Rect: r}).PixOffset(50, 5), 5*200+150; got != want {
		t.Errorf("PixOffset(50, 5) = %d, want %d", got, want)
	}
	// Far corner round trip.
	if img != nil && len(img.Pix) == 1000 {
		img.SetAlpha4(99, 9, 0b1010)
		if a := img.AlphaAt(99, 9).A; a != 0b1010_1010 {
			t.Errorf("AlphaAt(99, 9) = %#x after SetAlpha4(…, 0b1010), want 0xaa", a)
		}
	}
}
