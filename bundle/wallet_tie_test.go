package bundle

import (
	"errors"
	"slices"
	"testing"

	"seedhammer.com/mk"
)

// The published example: key A of wallets 7cb27ebf (A, B, C) and 4bb3aabd
// (A, B, D).
var exampleUntied = []string{
	"mk1ppuvmvpqp3eutks2z5zrtp70htq5swgaf7ltmkt8uxhhznqfjlfclnm8pdwwn5cpcpzqh0xrk63qadmjrsp4dr4p7ds9zahurplhexyuxhvp",
	"mk1ppuvmvppj9hdrd5scw0p9288qcpm9q9axr8972ql9yv225mr4t3ndjh7fw7g5uljvvc08",
}

func exampleCard(t *testing.T, ties ...[4]byte) []string {
	t.Helper()
	card, err := mk.Decode(exampleUntied)
	if err != nil {
		t.Fatal(err)
	}
	strs, err := mk.Encode(mk.AddTies(card, ties...))
	if err != nil {
		t.Fatal(err)
	}
	return strs
}

// G6: the ties read back must be the ties cut, and an untied card is held to be
// untied.
func Test_device_readback_other_tie(t *testing.T) {
	one, two := [4]byte{0x7c, 0xb2, 0x7e, 0xbf}, [4]byte{0x4b, 0xb3, 0xaa, 0xbd}
	md1 := slices.Clone(wpkhMD1)
	for _, c := range []struct {
		name      string
		cut, read []string
		other     bool
	}{
		{"another wallet", exampleCard(t, one), exampleCard(t, two), true},
		{"one wallet more", exampleCard(t, one), exampleCard(t, one, two), true},
		{"tied, read untied", exampleCard(t, one), exampleUntied, true},
		{"untied, read tied", exampleUntied, exampleCard(t, one), true},
		{"the same wallet", exampleCard(t, one), exampleCard(t, one), false},
		{"untied both", exampleUntied, exampleUntied, false},
	} {
		err := Verify(Bundle{MK1: c.cut, MD1: md1}, Bundle{MK1: c.read, MD1: md1})
		if c.other != errors.Is(err, ErrOtherWallet) || !c.other && err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if got := ErrOtherWallet.Error(); got != "The key card names another wallet than the one just cut." {
		t.Errorf("text: %q", got)
	}
}
