package md

import (
	"encoding/hex"
	"slices"
	"testing"
)

// parentCard is a keyed 2-of-3 with master fingerprints, as md and mnemonic
// make it from three published test phrases at m/48'/1'/0'/2'.
var parentCard = []string{
	"md1pukqd3gqyzfds3cf2qqvzrs3pstucw0za5znwrg3hcclkxknrxhn796c9yrj820h67ajelp5avc57670n4ugw",
	"md1pukqd3g9ac5czvh6w8u7ecttn5axqwqgs9mesak5g8twusuqdtgag0nvpgezmk3k6gv88sj5s064dwvzv0r3p",
	"md1pukqd3gfrnsvqajsz7npnjl9q0jjx992d365k0kzhdknu9qjj4flxl5puadal5n2whp75s5vh6u6jpu5cdppt",
	"md1pukqd3gdyl2y4a667n6mt70rfefgf2qu3dnlz3ernec66754la7d7dd8sg9jyglu2mx3hg2yyz6enhrrk7wqn",
	"md1pukqd3gsruvktrj0d6je28wt2qf495r0n6q7qw99uv9n5zjhnweg7yju4d3k6k2t2ft0pyusnzy6cztvz43cv",
	"md1pukqd3g55jy9gp8tam8lfvjkktcc6t38nsw9s4rs4qwunumhpjm40ndg4pflhc4ycqq6j0xxsn7fm58m",
}

// parentCardOld is the same wallet in the form that held no parent fingerprint
// (field 0x02).
var parentCardOld = []string{
	"md1pehqupgqyzfds3cf2qqvzrs3pstucw0za5znwrg3hcclkxknrzhs7qaf7ltmkt8uxhhzsmqmjh8fm3a9v4",
	"md1pehqupg9sye05u0eanskh8f6vquq3qthnpmdgswkaepcq6k36slxcz3j9hdrd5scw0p9gvfcexjmuc7kq5",
	"md1pehqupgfrnsvqajsz7npnjl9q0jjx992d36560s5z2248um7s8n4hh7jdf6u86jz35nag747t05eg523nc",
	"md1pehqupgvftm44a84khu7xnjjsj5pezm879rj88n344aftlmumu660qstyg3lc4kdrws5g4aqzk9cnah5cn",
	"md1pehqupgsruvktrj0d6jpx5ksd70grcpc5h3skws227dm9rcjtj4kxm2efdf9duynjzjgs6xts9xxtunh6x",
	"md1pehqupg52szwhmk07je9dvh335hz08qutp28p2qae8ehwr9h2lx632znl032fsqqk24gknhf6mrs3",
}

// TestKeyedCardHoldsTheParentFingerprints: they are read, and written back
// character for character.
func TestKeyedCardHoldsTheParentFingerprints(t *testing.T) {
	_, keys, err := ExpandWalletPolicyChunks(parentCard)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	req := EncodeMultisigRequest{
		K:            2,
		Script:       MultisigWsh,
		OriginMode:   OriginShared,
		SharedOrigin: []PathComponent{{true, 48}, {true, 1}, {true, 0}, {true, 2}},
	}
	for _, k := range keys {
		got = append(got, hex.EncodeToString(k.ParentFingerprint[:]))
		c := MultisigCosigner{ParentFingerprint: k.ParentFingerprint, Fingerprint: k.Fingerprint, FpPresent: true}
		copy(c.ChainCode[:], k.Xpub[:32])
		copy(c.CompressedPubkey[:], k.Xpub[32:])
		req.Cosigners = append(req.Cosigners, c)
	}
	if want := []string{"bac14839", "67d8576d", "ca8ee5a8"}; !slices.Equal(got, want) {
		t.Errorf("parent fingerprints %v, want %v", got, want)
	}
	out, _, err := EncodeMultisig(req)
	if err != nil || !slices.Equal(out, parentCard) {
		t.Errorf("made again: %v, %v", out, err)
	}
}

// TestOldKeyedCardIsRefusedByField: such a card is named, never read.
func TestOldKeyedCardIsRefusedByField(t *testing.T) {
	_, _, err := ExpandWalletPolicyChunks(parentCardOld)
	if err == nil || err.Error() != "md1 field 0x02 is not one this release reads" {
		t.Errorf("got %v", err)
	}
}

// TestStripToTemplateWithFingerprints: the template keeps them only when asked.
func TestStripToTemplateWithFingerprints(t *testing.T) {
	for _, c := range []struct {
		strip func([]string) ([]string, error)
		want  []string
	}{
		{StripToTemplate, []string{"md1p5299qqqyzfds3cf2qqvzrs3psqw2vmfk49xum7y"}},
		{StripToTemplateWithFingerprints, []string{"md1p7cjdqqqyzfds3cf2qqvzrs3pstucw0za5znwrg3hcclkxknrq2m0rjkeltgfnm"}},
	} {
		got, err := c.strip(parentCard)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("got %v, %v; want %v", got, err, c.want)
		}
	}
}
