package gui

import (
	"strings"
	"testing"
	"testing/synctest"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"seedhammer.com/bip380"
	"seedhammer.com/md"
)

// The NFC scan door runs the whole descriptor admission that the payload door
// runs (sysw.AdmitDescriptor), not the use-site conjunct alone
// (sh-scan-door-other-conjuncts-audit). The 16-key sh(sortedmulti) has a redeem
// script of 547 bytes, over the 520 that a script element may be.

// fixCi3Keys is n distinct public keys, comma separated.
func fixCi3Keys(t *testing.T, n int) string {
	t.Helper()
	root, err := hdkeychain.NewKeyFromString(f530XpubA)
	if err != nil {
		t.Fatal(err)
	}
	keys := make([]string, n)
	for i := range keys {
		c, err := root.Derive(uint32(i))
		if err != nil {
			t.Fatal(err)
		}
		keys[i] = c.String()
	}
	return strings.Join(keys, ",")
}

// fixCi3Scan runs the real scanner over the text and hands the descriptor to the
// engrave dispatch. It reports the first frame and whether the dispatch took it.
func fixCi3Scan(t *testing.T, text, until string) (frameText string, opened bool) {
	t.Helper()
	obj, err := scanOnce(t, text)
	desc, ok := obj.(*bip380.Descriptor)
	if !ok || err != nil {
		t.Fatalf("scan %.40s = %T %v, want *bip380.Descriptor", text, obj, err)
	}
	synctest.Test(t, func(t *testing.T) {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		done := false
		frame, quit := runUI(ctx, func() {
			opened = engraveObjectFlow(ctx, &descriptorTheme, desc)
			done = true
		})
		defer quit()
		if until != "" {
			c, ok := pumpUntil(frame, until, 24)
			if !ok {
				t.Errorf("%.40s: no %q on screen.\nLast frame: %q", text, until, c)
			}
			frameText = c
			return
		}
		// Refused without a screen: the flow returns before it draws one.
		c, _ := frame()
		if !done {
			t.Errorf("%.40s: a screen opened, want a refusal.\nFrame: %q", text, c)
		}
	})
	return frameText, opened
}

func TestFixCi3ShScanDoorRunsAdmission(t *testing.T) {
	two := fixCi3Keys(t, 2)
	tpub := fixShScanK
	for _, tc := range []struct{ name, text, want string }{
		{"16 keys in sh", "sh(sortedmulti(2," + fixCi3Keys(t, 16) + "))", "16 keys is too many"},
		{"21 keys in wsh", "wsh(sortedmulti(2," + fixCi3Keys(t, 21) + "))", "21 keys is too many"},
		{"one key twice", "wsh(sortedmulti(2," + f530XpubA + "," + f530XpubA + "," + f530XpubB + "))", "Keys 1 and 2 are one key"},
		{"21 keys in sh(wsh)", "sh(wsh(sortedmulti(2," + fixCi3Keys(t, 21) + ")))", "21 keys is too many"},
		{"two networks", "wsh(sortedmulti(2," + f530XpubA + "," + tpub + "))", "mixes mainnet and test-network keys"},
		{"fingerprint, no path", "Name: w\nPolicy: 1 of 2\nFormat: P2WSH\n\ndc567276: " + f530XpubA + "\nf245ae38: " + f530XpubB + "\n", "Key 1 has a fingerprint and no derivation path"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := fixCi3Scan(t, tc.text, "Wallet refused")
			if !uiContains(got, tc.want) {
				t.Errorf("want %q on the refusal.\nFrame: %q", tc.want, got)
			}
		})
	}
	// A threshold out of range, a bare wsh(KEY) or sh(KEY) and a multisig file
	// with no Format line stop at the parser, before the door.
	for _, text := range []string{
		"wsh(sortedmulti(0," + two + "))", "wsh(sortedmulti(3," + two + "))",
		"wsh(" + f530XpubA + ")", "sh(" + f530XpubA + ")",
		// A scanned descriptor cannot nest a multisig in a script.
		"wsh(and_v(v:multi(2," + two + "),older(1000)))",
		"Name: w\nPolicy: 1 of 2\nDerivation: m/48'/0'/0'/2'\n\ndc567276: " + f530XpubA + "\nf245ae38: " + f530XpubB + "\n",
	} {
		if obj, _ := scanOnce(t, text); obj != nil {
			t.Errorf("%.40s: scan = %T, want nothing", text, obj)
		}
	}
}

func TestFixCi3ShScanDoorAdmitsAtTheLimits(t *testing.T) {
	for _, text := range []string{
		"sh(sortedmulti(2," + fixCi3Keys(t, 15) + "))",
		"sh(wsh(sortedmulti(2," + fixCi3Keys(t, 16) + ")))",
		"wsh(sortedmulti(2," + fixCi3Keys(t, 20) + "))",
		"sh(wsh(sortedmulti(2," + fixCi3Keys(t, 20) + ")))",
	} {
		fixCi3Scan(t, text, "Script")
	}
}

// The md1 roads read the card through package md, which refuses the 16-key bare
// sh() multisig by name; the doors that engrave say that sentence.
func TestFixCi3ShMd1DoorsRefuseSixteenKeySh(t *testing.T) {
	// sh(sortedmulti(2,@0..@15)), key-less (md/fix_ci3_sh_bare_sh_keys_test.go).
	const card = "md1p5tsusqqy0fdsss3cqpsvwz7qfrg4ncn27dauqh5hwwlnguuvvp"
	if _, err := md.DecodeChunks([]string{card}); err == nil {
		t.Fatal("md reads the card")
	}
	if text, ok := unreadString(card); !ok || !strings.Contains(text, "at most 15") {
		t.Errorf("the one-string door says %q, want the 15-key sentence", text)
	}
	if _, err := walletPolicyConsentLines([]string{card}, nil); err == nil || !strings.Contains(err.Error(), "at most 15") {
		t.Errorf("Wallet Policy says %v, want the 15-key sentence", err)
	}
	g := &bundleGatherer{}
	if st := g.offer(mdmkText(card)); st != bundleUnread {
		t.Errorf("the bundle gather answers %v, want bundleUnread", st)
	}
	// wsh(sortedmulti(2,@0..@20)): 21 keys, one over OP_CHECKMULTISIG's 20.
	if text, ok := unreadString("md1p5c8nqqqy5fdsss3cqpsgwrgqzyxg2vwsj5kc6ulpr98gqq7tfaqsugrkp3"); !ok || !strings.Contains(text, "at most 20") {
		t.Errorf("the one-string door says %q, want the 20-key sentence", text)
	}
}

// The card of wshSortedmultiChunks with @1 given @0's fingerprint: two keys
// claim one fingerprint and path. The decoder reads it, so the built descriptor
// takes the whole admission like a scanned one.
func TestFixCi3ShGatheredDescriptorRunsAdmission(t *testing.T) {
	chunks := []string{
		"md1pu55y3gqyzfdsssj5qqcy8pzrqhesksgqn34dqsp8r5m4n2uqd08uqqqqqqrd7sr9mfc8yrq5tsyrynmdzf33",
		"md1pu55y3gxcx73cd9tl84rqhhecp4vsxckdxtej6sfqpdfk8qqaf899z7xj0n9sn5utf2my9gqwxafpktnjasep",
		"md1pu55y3gtmdhfh33ycuycu3qu3pkfnaws90ydqqqqqqzr3mlhkwekkmg35c9z9n9exphw5vzc2dzj6k9e9htcj",
		"md1pu55y3g0qsulr6sf6kfgq9w7xuupzcpzr94dcf0au95layh8qa5stygzyawjksxvnpmka24c92sqx0g7dyy4r",
		"md1pu55y3g39wp2scf4ay5qqqqqqftv6fzwfhlf03ccs9k5jmk477z5tkyhsytp44jklx3ecnvgy2uqwwzjvu07d",
		"md1pu55y3ghf7m3gzlde9ql7zphd6j2v3k97yhdrxzv9djw5gdee3w5pnhdp780rctfksprunrlc446ssc",
	}
	synctest.Test(t, func(t *testing.T) {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		frame, quit := runUI(ctx, func() { gatheredDescriptorFlow(ctx, &descriptorTheme, chunks) })
		defer quit()
		c, ok := pumpUntil(frame, "Wallet refused", 24)
		if !ok || !uiContains(c, "one fingerprint and path") {
			t.Errorf("the gathered card opened unchecked.\nFrame: %q", c)
		}
	})
}
