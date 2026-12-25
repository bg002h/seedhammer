package gui

import (
	"seedhammer.com/bundle"
	"testing"
)

func TestEngraveTemplateNamed(t *testing.T) {
	tmpl, _, _ := seatFixture(t)
	for index, chunks := range [][]string{tmpl, loadVectorChunks(t, seatVector)} {
		want := "wallet policy template (keys separate)"
		if index == 1 {
			want = "wallet policy descriptor"
		}
		for _, cards := range [][]bundleCard{singleSigEngraveCards(bundle.Bundle{MD1: chunks}, false), multisigEngraveCardsMulti(nil, nil, chunks)} {
			if got := cards[len(cards)-1].summary; got != want {
				t.Errorf("inventory %q, want %q", got, want)
			}
		}
	}
}
