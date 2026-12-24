package gui

import (
	"testing"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// A single-sig template plus the key card the device cuts with it reads back,
// for every wallet type of the program: why its consent does not say the set
// may not read back.
func TestSingleSigTemplateSetReadsBack(t *testing.T) {
	for _, c := range []struct {
		name    string
		purpose int
		script  md.ScriptKind
	}{
		{"pkh", 44, md.ScriptPkh},
		{"sh-wpkh", 49, md.ScriptShWpkh},
		{"wpkh", 84, md.ScriptWpkh},
		{"tr", 86, md.ScriptTr},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, _, _, _, err := deriveSingleSigBundle(abandonAboutMnemonic(), "", &chaincfg.MainNetParams, singleSigPath(c.purpose), c.script)
			if err != nil {
				t.Fatal(err)
			}
			tb, err := templateizeBundle(b)
			if err != nil {
				t.Fatal(err)
			}
			card, err := mk.Decode(tb.MK1)
			if err != nil {
				t.Fatal(err)
			}
			lines, err := walletPolicyConsentLines(tb.MD1, []mk.Card{card})
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			t.Log(firstReceiveLine(t, lines))
		})
	}
}
