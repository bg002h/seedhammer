package bip32

import "testing"

// TestFixShBip32UnhardenedPathElementOutOfRangeText pins the refusal text of an
// element of 2^31 or more to `bip32: path element out of range: %q` on every
// word size. With strconv.ParseInt bitSize 0 the 32-bit device (and GOARCH=386)
// gave `bip32: invalid path element` instead (r1b M1).
func TestFixShBip32UnhardenedPathElementOutOfRangeText(t *testing.T) {
	for _, in := range []string{"2147483648", "4294967295", "4294967296", "2147483648h", "2147483648'"} {
		_, err := ParsePathElement(in)
		want := `bip32: path element out of range: "` + in + `"`
		if err == nil || err.Error() != want {
			t.Errorf("ParsePathElement(%q) error = %v, want %q", in, err, want)
		}
	}
}

func TestInvalidPathElementKeepsHardenedMarker(t *testing.T) {
	for _, in := range []string{"xh", "x'", "h", "'"} {
		_, err := ParsePathElement(in)
		want := `bip32: invalid path element: "` + in + `"`
		if err == nil || err.Error() != want {
			t.Errorf("ParsePathElement(%q) error = %v, want %q", in, err, want)
		}
	}
}

func TestPathElementUnsignedDigits(t *testing.T) {
	for _, in := range []string{"-0", "+1", "-0h", "+1'"} {
		if _, err := ParsePathElement(in); err == nil {
			t.Errorf("accepted signed step %q", in)
		}
	}
	for in, want := range map[string]uint32{"0": 0, "1": 1, "0h": 1 << 31, "1'": 1<<31 + 1, "007": 7} {
		if got, err := ParsePathElement(in); err != nil || got != want {
			t.Errorf("step %q got %d, %v", in, got, err)
		}
	}
}
