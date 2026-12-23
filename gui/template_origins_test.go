package gui

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip32"
	"seedhammer.com/bip39"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// Public test words only.
const (
	originsUser  = "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about"
	originsLegal = "legal winner thank year wave sausage worth useful legal winner thank yellow"
	originsZoo   = "zoo zoo zoo zoo zoo zoo zoo zoo zoo zoo zoo wrong"
)

type originsCosigner struct {
	words, path, network string
}

// originsBuild runs the multisig build's own steps, without the screens: the
// held slots from one seed, the cosigner cards, the full policy.
type originsBuild struct {
	full    []string
	sources []slotSource
	reg     *seedRegistry
	script  md.MultisigScript
	cards   []mk.Card
}

func buildOrigins(t *testing.T, script md.MultisigScript, k int, selfSlots []int, cosigners []originsCosigner) originsBuild {
	t.Helper()
	net := &chaincfg.MainNetParams
	words, err := bip39.ParseMnemonic(originsUser)
	if err != nil {
		t.Fatal(err)
	}
	b := originsBuild{reg: &seedRegistry{}, script: script}
	var seedIDs, chosen []int
	for range selfSlots {
		id, err := b.reg.add("seed", append(bip39.Mnemonic(nil), words...), "", net)
		if err != nil {
			t.Fatal(err)
		}
		seedIDs = append(seedIDs, id)
	}
	for i, c := range cosigners {
		m, err := bip39.ParseMnemonic(c.words)
		if err != nil {
			t.Fatal(err)
		}
		p, err := bip32.ParsePath(c.path)
		if err != nil {
			t.Fatal(err)
		}
		cnet := net
		if c.network == "testnet" {
			cnet = &chaincfg.TestNet3Params
		}
		xpub, fp, err := deriveAccountXpub(m, "", cnet, p)
		if err != nil {
			t.Fatal(err)
		}
		enc, err := mk.Encode(mk.Card{Network: c.network, Path: c.path, Fingerprint: fmt.Sprintf("%08x", fp), Stubs: [][4]byte{{1, 2, 3, 4}}, Xpub: xpub})
		if err != nil {
			t.Fatalf("mk.Encode cosigner: %v", err)
		}
		card, err := mk.Decode(enc)
		if err != nil {
			t.Fatal(err)
		}
		b.cards = append(b.cards, card)
		chosen = append(chosen, i)
	}
	p := buildPolicyParams{Script: script, N: len(selfSlots) + len(cosigners), K: k, SelfSlots: selfSlots}
	b.sources = buildSlotSources(p, seedIDs, chosen, b.reg)
	self, err := buildSelfKeys(b.sources, script, b.reg, net)
	if err != nil {
		t.Fatal(err)
	}
	b.full, _, _, err = assembleBuildPolicy(p, self, b.cards)
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	return b
}

// originsRows reads md/testdata/template/origin_rule.tsv: name, policy,
// template.
func originsRows(t *testing.T) map[string][2][]string {
	t.Helper()
	raw, err := os.ReadFile("../md/testdata/template/origin_rule.tsv")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string][2][]string{}
	for _, l := range strings.Split(string(raw), "\n") {
		if cols := strings.Split(l, "\t"); len(cols) == 3 && !strings.HasPrefix(l, "#") {
			rows[cols[0]] = [2][]string{strings.Fields(cols[1]), strings.Fields(cols[2])}
		}
	}
	return rows
}

// The template the build engraves names every slot's own path, and its mk1
// cards are bound to it by the same stub as before the paths were kept.
//
// The device column is what the consent surface answers for the template with
// the engraved key cards and the cosigner cards, the latter re-minted on the
// template's stub: the first receive address, or the refusal.
func TestTemplateNamesTheRealOrigins(t *testing.T) {
	std := "m/48'/0'/0'/2'"
	const contested = "refused: Two different key cards claim the same slot, and this template can't tell them apart. It declares no fingerprints."
	rows := originsRows(t)
	for _, tc := range []struct {
		row       string
		script    md.MultisigScript
		selfSlots []int
		cosigners []originsCosigner
		// before is what the build engraved when every path was left off.
		before string
		device string
	}{
		{"wsh_2of3_account1", md.MultisigWsh, []int{0, 1}, []originsCosigner{{originsLegal, std, "mainnet"}},
			"md1pkzhtqqqyzpqqxppcgscqugqed5xu27qj2", contested},
		{"wsh_2of2_testnet_cosigner", md.MultisigWsh, []int{0}, []originsCosigner{{originsLegal, "m/48'/1'/0'/2'", "testnet"}},
			"md1pk73dsqqyppqqxppcg2wvsdx779tpnzy", ""},
		{"wsh_2of2_cosigner_account7", md.MultisigWsh, []int{0}, []originsCosigner{{originsLegal, "m/48'/0'/7'/2'", "mainnet"}},
			"md1pk73dsqqyppqqxppcg2wvsdx779tpnzy", ""},
		{"wsh_2of2_standard", md.MultisigWsh, []int{0}, []originsCosigner{{originsLegal, std, "mainnet"}},
			"md1pk73dsqqyppqqxppcg2wvsdx779tpnzy", contested},
		{"wsh_2of3_standard", md.MultisigWsh, []int{0}, []originsCosigner{{originsLegal, std, "mainnet"}, {originsZoo, std, "mainnet"}},
			"md1pkzhtqqqyzpqqxppcgscqugqed5xu27qj2", contested},
		{"shwsh_2of3_account1", md.MultisigShWsh, []int{0, 1}, []originsCosigner{{originsLegal, "m/48'/0'/0'/1'", "mainnet"}},
			"md1pngvdsqqyzpqqxpssuygvq3zylgxz88sgzp", contested},
	} {
		t.Run(tc.row, func(t *testing.T) {
			b := buildOrigins(t, tc.script, 2, tc.selfSlots, tc.cosigners)
			row, ok := rows[tc.row]
			if !ok {
				t.Fatal("no such row in origin_rule.tsv")
			}
			if strings.Join(b.full, " ") != strings.Join(row[0], " ") {
				t.Fatalf("the build's policy is not the table's:\n%v\n%v", b.full, row[0])
			}
			tmpl, err := md.StripToTemplate(b.full)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(tmpl, " ") != strings.Join(row[1], " ") {
				t.Errorf("template = %v, want %v", tmpl, row[1])
			}
			_, full, err := md.ExpandWalletPolicyChunks(b.full)
			if err != nil {
				t.Fatal(err)
			}
			_, keyless, err := md.ExpandWalletPolicyChunks(tmpl)
			if err != nil {
				t.Fatal(err)
			}
			for i := range full {
				if g, w := keyless[i].OriginPath.String(), full[i].OriginPath.String(); g != w {
					t.Errorf("@%d: template says %s, key lies at %s", i, g, w)
				}
			}

			stub, err := md.FormAwareStubChunks(tmpl)
			if err != nil {
				t.Fatal(err)
			}
			beforeStub, err := md.FormAwareStubChunks([]string{tc.before})
			if err != nil {
				t.Fatal(err)
			}
			if stub != beforeStub {
				t.Errorf("template stub %x, before %x", stub, beforeStub)
			}
			legs, _, plates, err := buildEngraveTail(b.sources, b.script, b.reg, &chaincfg.MainNetParams, b.cards, tmpl, true)
			if err != nil {
				t.Fatal(err)
			}
			var cards []mk.Card
			for _, l := range legs {
				c, err := mk.Decode(l.MK1)
				if err != nil {
					t.Fatal(err)
				}
				if len(c.Stubs) != 1 || c.Stubs[0] != beforeStub {
					t.Errorf("engraved key card stubs %x, want %x", c.Stubs, beforeStub)
				}
				cards = append(cards, c)
			}
			for _, c := range plates {
				if _, _, err := validateMdmkStrings(newPlatform(), c.strings, "", ""); err != nil {
					t.Errorf("%v does not fit a plate: %v", c.strings, err)
				}
			}

			for _, c := range b.cards {
				c.Stubs = [][4]byte{stub}
				cards = append(cards, c)
			}
			want := tc.device
			if want == "" {
				// The address of the full policy itself.
				lines, err := walletPolicyConsentLines(b.full, nil)
				if err != nil {
					t.Fatal(err)
				}
				want = firstReceiveLine(t, lines)
			}
			lines, err := walletPolicyConsentLines(tmpl, cards)
			got := ""
			if err != nil {
				got = "refused: " + err.Error()
			} else {
				got = firstReceiveLine(t, lines)
			}
			if got != want {
				t.Errorf("device answers %q, want %q", got, want)
			}
			t.Logf("before %s\nafter  %s\nstub %x\ndevice %s", tc.before, strings.Join(tmpl, " "), stub, got)
		})
	}
}

// firstReceiveLine is the consent line that shows receive address 0.
func firstReceiveLine(t *testing.T, lines []string) string {
	t.Helper()
	for i, l := range lines {
		if strings.HasPrefix(l, "Receive 0") {
			return strings.Join(lines[i:min(i+2, len(lines))], " ")
		}
	}
	t.Fatalf("no receive address in %v", lines)
	return ""
}

// A long template: five keys, the most the build offers, each on its own path,
// at the largest account numbers an md1 path holds (2^29-1). It still splits
// into strings that fit a plate.
func TestTemplateWithEveryPathFitsPlates(t *testing.T) {
	cos := []originsCosigner{
		{originsLegal, "m/48'/0'/536870911'/2'", "mainnet"},
		{originsZoo, "m/48'/0'/536870910'/2'", "mainnet"},
		{originsLegal, "m/48'/0'/536870909'/2'", "mainnet"},
		{originsZoo, "m/48'/0'/536870908'/2'", "mainnet"},
	}
	b := buildOrigins(t, md.MultisigWsh, 3, []int{0}, cos)
	tmpl, err := md.StripToTemplate(b.full)
	if err != nil {
		t.Fatal(err)
	}
	if len(tmpl) > len(b.full) {
		t.Errorf("template has %d strings, the full policy %d", len(tmpl), len(b.full))
	}
	if _, _, err := validateMdmkStrings(newPlatform(), tmpl, "", ""); err != nil {
		t.Errorf("template does not fit plates: %v", err)
	}
	t.Logf("template: %d strings %v; full policy: %d strings", len(tmpl), tmpl, len(b.full))
}
