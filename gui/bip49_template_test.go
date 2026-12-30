package gui

import (
	"testing"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// What the singlesig program engraves as "Template-only md1" for the public test
// mnemonic. BIP-49 keeps its path on the card; the others are pathless.
func TestSingleSigTemplateEngravedStrings(t *testing.T) {
	for _, c := range []struct {
		name    string
		purpose int
		script  md.ScriptKind
		want    string
	}{
		{"pkh", 44, md.ScriptPkh, "md1pacdqsqqyqpqqxzqg8ss909wsafx7"},
		{"sh-wpkh", 49, md.ScriptShWpkh, "md1pu3hssqqyq8d3sssqrqcqqu3k7nkx2qktgv"},
		{"wpkh", 84, md.ScriptWpkh, "md1p65tgsqqyqpqqxqq53gxhz8hrtxe5"},
		{"tr", 86, md.ScriptTr, "md1pcdqaqqqyqpqqxqstu53thaa6mh9a"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, _, _, _, err := deriveSingleSigBundle(abandonAboutMnemonic(), "", &chaincfg.MainNetParams, singleSigPath(c.purpose), c.script)
			if err != nil {
				t.Fatalf("derive: %v", err)
			}
			tb, err := templateizeBundle(b)
			if err != nil {
				t.Fatalf("templateize: %v", err)
			}
			if len(tb.MD1) != 1 || tb.MD1[0] != c.want {
				t.Errorf("engraved md1 = %v, want %s", tb.MD1, c.want)
			}
		})
	}
}

// The verify flow rebuilds the template and compares the md1 STRING, so a plate
// cut with the path reads back only against a rebuild that also has the path.
func TestShWpkhTemplateReadbackComparesTheEngravedString(t *testing.T) {
	b, _, _, _, err := deriveSingleSigBundle(abandonAboutMnemonic(), "", &chaincfg.MainNetParams, singleSigPath(49), md.ScriptShWpkh)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	tb, err := templateizeBundle(b)
	if err != nil {
		t.Fatalf("templateize: %v", err)
	}
	if err := verifySingleSig(tb, "", tb.MK1, []string{"md1pu3hssqqyq8d3sssqrqcqqu3k7nkx2qktgv"}); err != nil {
		t.Errorf("the engraved string does not verify: %v", err)
	}
	// md's pathless card of the same wallet: a different string, so a FAIL.
	err = verifySingleSig(tb, "", tb.MK1, []string{"md1p72umqqqyqpqqxpsqqp0rf3r2ggg9vk"})
	if err == nil || err.Error() != "verify: md1 string mismatch" {
		t.Errorf("pathless readback: err = %v, want the md1 string mismatch", err)
	}
}

// md address for the same cards and keys (md-cli 0.25.0, mainnet but where the
// row says otherwise).
func TestShWpkhFirstAddressEqualsMd(t *testing.T) {
	b, _, _, _, err := deriveSingleSigBundle(abandonAboutMnemonic(), "", &chaincfg.MainNetParams, singleSigPath(49), md.ScriptShWpkh)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	tb, err := templateizeBundle(b)
	if err != nil {
		t.Fatalf("templateize: %v", err)
	}
	card, err := mk.Decode(tb.MK1)
	if err != nil {
		t.Fatalf("mk1: %v", err)
	}
	for _, c := range []struct {
		name string
		md1  []string
		want string
		keys []mk.Card
	}{
		{"pathless template and mk1", []string{"md1p72umqqqyqpqqxpsqqp0rf3r2ggg9vk"}, "37VucYSaXLCAsxYyAPfbSi9eh4iEcbShgf", []mk.Card{card}},
		{"keyed", []string{
			"md1plfwcssqyq8d3sssqrqcq95peutks2x4zsqqqqqqxa2hrvkhquzs246snlxvysynpz7",
			"md1plfwcss9cgvjule7dwmpmjzgrt7yfulflrwz84xs8jlktqtclx3ufr2nds2tje8yuax",
			"md1plfwcssfjpa6k36hrajvxn7lmv772kme4svn0zrkvgg6kh42e88gqtee3wew524y32",
		}, "37VucYSaXLCAsxYyAPfbSi9eh4iEcbShgf", nil},
		{"keyed at m/49'/1'/1'", []string{
			"md1p68n3qsqyq8d33cuqqcxqpdqw0za5z34g5qqqqqqzs9j45rupfra7wqsmfhkzdrfsym",
			"md1p68n3qsxfwxtplvz2uahrsqcq9cl6sek5p7ddlgym5xkgsrdck38qvyrppdlchl84tt",
			"md1p68n3qsgkejvdggftsenf3j4e7zswrdq4ewq8ymvrddfvx399tvsqh0386gvkhkehg",
		}, "2N3QbAwmmFko9xpTp9hsXiLQ8xSXNhUEoF3", nil}, // --network testnet
	} {
		t.Run(c.name, func(t *testing.T) {
			tpl, keys, err := md.ExpandWalletPolicyChunks(c.md1)
			if err != nil {
				t.Fatalf("expand: %v", err)
			}
			if c.keys != nil {
				if keys, err = seatKeyCards(c.md1, c.keys); err != nil {
					t.Fatalf("seat: %v", err)
				}
			}
			at, ok := policyAddressAt(c.md1, tpl, keys)
			if !ok {
				t.Fatal("no address derived")
			}
			got, err := at(0, false)
			if err != nil {
				t.Fatalf("address: %v", err)
			}
			if got != c.want {
				t.Errorf("first address = %s, md says %s", got, c.want)
			}
		})
	}
}
