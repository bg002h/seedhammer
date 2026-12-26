package gui

import (
	"strings"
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

// The single-sig consent is about one key: no cosigner card, no search over
// the order of keys.
func TestSingleSigTemplateConsentNamesNoCosigner(t *testing.T) {
	text := strings.Join(templateWarningLines(), " ")
	for _, bad := range []string{"cosigner", "key search", "Recovery search", "sortedmulti", "N!", "mnemonic-toolkit"} {
		if strings.Contains(text, bad) {
			t.Errorf("the single-sig consent says %q: %s", bad, text)
		}
	}
}

// The multisig consent still says them.
func TestMultisigTemplateConsentNamesTheCosignerCards(t *testing.T) {
	text := strings.Join(templateConsentLines(md.Template{}, "template id starts: deadbeef", 0, md.PolicyShape{}), " ")
	for _, want := range []string{"cosigner key cards (mk1)", "key search", "Recovery search", "sortedmulti", "N!"} {
		if !strings.Contains(text, want) {
			t.Errorf("the multisig consent lost %q: %s", want, text)
		}
	}
}

// No plate count: a full 2-of-2 is one plate, so "~2-3" was not true of it.
func TestTemplateConsentGivesNoPlateCount(t *testing.T) {
	for name, lines := range map[string][]string{
		"single-sig": templateWarningLines(),
		"multisig":   templateConsentLines(md.Template{}, "template id starts: deadbeef", 0, md.PolicyShape{}),
	} {
		text := strings.Join(lines, " ")
		if strings.Contains(text, "~1 plate") || strings.Contains(text, "~2-3") {
			t.Errorf("%s counts plates: %s", name, text)
		}
		if !strings.Contains(text, "Omits keys.") {
			t.Errorf("%s does not say the md1 omits the keys: %s", name, text)
		}
	}
}
