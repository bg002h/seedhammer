package gui

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip39"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// composerKeyRecordAt is a key: record as the composer admits it: an xpub, at any
// path.
func composerKeyRecordAt(t *testing.T, words, path string) string {
	t.Helper()
	c := netCard(t, words, path, "mainnet")
	return composerRecord("key:", fmt.Sprintf("[%s/%s]%s", c.Fingerprint, strings.TrimPrefix(path, "m/"), c.Xpub))
}

// The composer cuts the key cards of a wallet at coin type 1', and the device
// reads the plates back: the same wallet, on a test network everywhere (network
// rule spec, amendment 2, B2).
func TestComposerTestNetworkCardsReadBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngraver()
		p := newEngravedAwarePlatform()
		p.display = sh2DisplaySize
		p.engraver = e
		ctx := NewContext(p)
		ctx.sysw = composerSessionWith([]string{
			composerKeyRecordAt(t, originsUser, "m/48'/1'/0'/2'"),
			composerKeyRecordAt(t, originsLegal, "m/48'/1'/0'/2'"),
		}, nil)
		captured := fableCaptureConsent(t)
		frame, _, _, quit := runUITouchRaster(ctx, func() { composerFlow(ctx, &descriptorTheme) })
		defer quit()
		reach := func(want string) string {
			t.Helper()
			s, ok := pumpUntil(frame, want, 48)
			if !ok {
				t.Fatalf("never reached %q: %q", want, s)
			}
			return s
		}

		fableStartWsh(t, ctx, frame)
		fableAddKeyedPath(t, ctx, frame, 0, 2, 2)
		fableDone(t, ctx, frame, 1)
		reach("Sorted keys, or your order?")
		click(&ctx.Router, Button3)
		reach("Wallet tie: needs every key")
		composerPageToEnd(t, ctx, frame)
		reach("Slot @0")
		click(&ctx.Router, Button3)
		reach("Slot @1")
		click(&ctx.Router, Button3)
		reach("Key mapping")
		composerPageToEnd(t, ctx, frame)
		reach("Wallet tie: ")
		if s, ok := composerPageUntil(t, ctx, frame, "mk encode --xpub <tpub>", 6); !ok {
			t.Errorf("the printed mk encode command does not ask for a tpub: %q", s)
		}
		composerPageToEnd(t, ctx, frame)
		reach("Script:")
		if s, ok := composerPageUntil(t, ctx, frame, "tb1q", 12); !ok {
			t.Errorf("no tb1 address on the review: %q", s)
		}
		composerPageToEnd(t, ctx, frame)
		reach("Nothing outside this device")
		fableHold(ctx, frame)
		reach("Which form?")
		click(&ctx.Router, Down, Button3) // Template plus key cards
		reach("Plates To Cut")
		composerPageToEnd(t, ctx, frame)
		kitPastWarning(t, ctx, frame)
		for range 3 {
			reach("Choose engraving")
			click(&ctx.Router, Button3)
			frame()
			engraveOnePlate(t, ctx, frame, e)
		}

		// The plates, read back.
		var md1, mk1 []string
		for _, l := range strings.Split(strings.Join(p.engraved, "\n"), "\n") {
			if strings.HasPrefix(l, "mk1") {
				mk1 = append(mk1, l)
			} else {
				md1 = append(md1, l)
			}
		}
		cards := fableDecodeCards(t, mk1)
		if len(cards) != 2 {
			t.Fatalf("%d key cards cut, want 2", len(cards))
		}
		for i, words := range []string{originsUser, originsLegal} {
			want := netCard(t, words, "m/48'/1'/0'/2'", "testnet")
			if c := cards[i]; c.Xpub != want.Xpub || c.Network != "testnet" || c.Path != want.Path || c.Fingerprint != want.Fingerprint {
				t.Errorf("card %d is %+v, want the key of %+v", i, c, want)
			}
		}
		lines, err := walletPolicyConsentLines(md1, cards)
		if err != nil {
			t.Fatalf("the device refuses the plates it cut: %v", err)
		}
		_, keys, err := md.ExpandWalletPolicyChunks(*captured)
		if err != nil {
			t.Fatal(err)
		}
		tpl, _, err := md.ExpandWalletPolicyChunks(md1)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range walletPolicyAddressLines(*captured, tpl, keys) {
			if strings.HasPrefix(l, "tb1") && !strings.Contains(strings.Join(lines, "\n"), l) {
				t.Errorf("the read-back lacks %q:\n%s", l, strings.Join(lines, "\n"))
			}
		}
		if got := addressKind(strings.Join(lines, "\n")); got != "tb1" {
			t.Errorf("read-back addresses are %s, want tb1", got)
		}
	})
}

// The composer's cards and addresses for a test wallet are those of mk 0.20.0 and
// md 0.25.0:
//
//	mk encode --xpub tpub... --origin-fingerprint <fp> --origin-path "m/48'/1'/0'/2'" \
//	  --from-md1 <each md1 string>
//	md address --network testnet [--change] <the md1 template> --from-mk1 <the four mk1 strings>
func TestComposerTestNetworkCardsAgreeWithTheTools(t *testing.T) {
	_, out := composerOutput(t, composerSeated(t,
		composerKeyRecordAt(t, originsUser, "m/48'/1'/0'/2'"), composerKeyRecordAt(t, originsLegal, "m/48'/1'/0'/2'")))
	for _, want := range []string{
		"mk1pplmc9pqpcqsxgtyuaeutks2z5zrtp70htq5swgaf7ltmkt8uxhhznqfjlfclnm8pdwwn5cpcpzqh0xrk63qadmjrsp4vslpntqrtsqkttm3\n" +
			"mk1pplmc9pp36slxcz3j9hdrd5scw0p9288qcpm9q9axr8972ql9yv225mr4tl0qkkfcedr68qazvzys\n" +
			"mk1ppqvdupqpcqsxgtyu7ux3r03z5zrtp70vlv9wmd8c2p992n7dlgre6mmlfx5awrafpg6f75ftm44a84khu7xnjjsj5pezqxw9xulkntur3s6\n" +
			"mk1ppqvduppdnlz3ernec66754la7d7dd8sg9jyglu2mx3hg2yruvktrj0d6sp3h3eaywh848t5slen6\n",
		"First receive:\ntb1q8ehr5wd4f8v24vhrcvhsrmc9wrgm05ts2ux5l26ec4vg9lrhnc2sevm3ye\n" +
			"First change:\ntb1qp8twrey5p9jw9fz009g4jt6m5e0fqatnlt3en4tmxjndfsgdazwqe5a0fm",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks\n%s\nin\n%s", want, out)
		}
	}
	if strings.Contains(out, "xpub") {
		t.Errorf("the output of a test wallet has an xpub:\n%s", out)
	}
}

// composerSeated is a sorted k-of-n under wsh, seated in order from what each
// source text says: an mk1 card's strings, a key: record, "seed" for the words
// held by the composer, or "" for a slot left without a key.
func composerSeated(t *testing.T, sources ...any) *composerState {
	t.Helper()
	n := uint8(len(sources))
	st := &composerState{reg: &seedRegistry{}, list: md.PathList{Wrapper: md.ComposeWsh, Paths: []md.SpendPath{
		{Keys: &md.KeySet{K: n, N: n, Sorted: true}},
	}}}
	composerSizeAssignments(st)
	for i, source := range sources {
		ctx := NewContext(newPlatform())
		switch s := source.(type) {
		case []string:
			ctx.sysw = composerSessionWith(s, nil)
			st.sources = append(st.sources, composerCardSources(ctx)...)
		case string:
			switch s {
			case "":
				st.sources = append(st.sources, composerSource{})
				continue
			case "seed":
				m, err := bip39.ParseMnemonic(originsUser)
				if err != nil {
					t.Fatal(err)
				}
				id, err := st.reg.add("seed 1", m, "", &chaincfg.MainNetParams)
				if err != nil {
					t.Fatal(err)
				}
				seed, _ := st.reg.at(id)
				src := composerSource{kind: composerSourceSeed, seedID: id, fpPresent: true}
				binary.BigEndian.PutUint32(src.fingerprint[:], seed.MasterFP)
				st.sources = append(st.sources, src)
				if st.assigned[i], err = composerSeedDerive(st, uint8(i), i); err != nil {
					t.Fatal(err)
				}
				continue
			}
			ctx.sysw = composerSessionWith([]string{s}, nil)
			st.sources = append(st.sources, composerKeySources(ctx)...)
		}
		if len(st.sources) != i+1 {
			t.Fatalf("set-up: source %d is not one the composer takes", i)
		}
		src := st.sources[i]
		st.assigned[i] = composerAssignment{src: i, origin: src.origin, fingerprint: src.fingerprint, fpPresent: src.fpPresent, xpub: src.xpub}
	}
	return st
}

// composerOutput is what leaves the composer for a wallet: the md1 strings, the
// key cards, and the restore document's descriptor and addresses.
func composerOutput(t *testing.T, st *composerState) (cards []mk.Card, out string) {
	t.Helper()
	template, keyed, err := composerArtifactsFor(st)
	if err != nil {
		t.Fatal(err)
	}
	minted, err := composerMintCards(st, template, tiesOf(t, keyed), false)
	if err != nil {
		t.Fatal(err)
	}
	lines := append(append([]string(nil), template...), keyed...)
	for _, m := range minted {
		c, err := mk.Decode(m.strings)
		if err != nil {
			t.Fatal(err)
		}
		cards = append(cards, c)
		lines = append(lines, m.strings...)
	}
	if len(keyed) > 0 {
		tpl, keys, err := md.ExpandWalletPolicyChunks(keyed)
		if err != nil {
			t.Fatal(err)
		}
		doc, _, err := multisigRestoreLines(keyed, tpl, keys)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, doc...)
	}
	return cards, strings.Join(lines, "\n")
}

// Everything the composer writes for a wallet that is not on a test network is
// what it was before the test-network cards. The digests of 14837489 changed once,
// with the wallet ties: only the mk1 strings became others. They changed again
// when the keyed md1 took each key's parent fingerprint: only the keyed md1
// strings became others.
func TestComposerMainnetOutputUnchanged(t *testing.T) {
	user, legal := composerKeyRecordAt(t, originsUser, "m/48'/0'/0'/2'"), composerKeyRecordAt(t, originsLegal, "m/48'/0'/0'/2'")
	legalCard, err := mk.Encode(netCard(t, originsLegal, "m/48'/0'/0'/2'", "mainnet"))
	if err != nil {
		t.Fatal(err)
	}
	legalTest := composerKeyRecordAt(t, originsLegal, "m/48'/1'/0'/2'")
	for _, c := range []struct {
		name    string
		sources []any
		want    string
	}{
		{"key records", []any{user, legal},
			"ce917656acb957eea9a618296b79c495bf69b485cb33c08c48d1b8e80ee31aec"},
		{"seed and key record", []any{"seed", legal},
			"ce917656acb957eea9a618296b79c495bf69b485cb33c08c48d1b8e80ee31aec"},
		{"seed at two slots", []any{"seed", "seed"},
			"50dd8dd4a4d4cde76960a7f8549aa5c74c60283299dec7f7c12b0a39d2569e4e"},
		{"key card", []any{user, legalCard},
			"ce917656acb957eea9a618296b79c495bf69b485cb33c08c48d1b8e80ee31aec"},
		{"seed, and a key at coin type 1", []any{"seed", legalTest},
			"ba37fd876f5c59e4da7aa60ed906ad870e332ac743b6a6dfe6d636471c37232c"},
		{"a key at coin type 1 and an open slot", []any{legalTest, ""},
			"d52f684af4f5eb9e127533cef3feb3141a69e891f2f8c763dec5f4aeddc922d4"},
		{"no coin type", []any{composerKeyRecordAt(t, originsUser, "m/48'/2'/0'/2'"), composerKeyRecordAt(t, originsLegal, "m/48'/2'/0'/2'")},
			"7761897b1834bcf22c118543e8d09b9168490679bad7af5509fd77d18794fac4"},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := composerSeated(t, c.sources...)
			cards, out := composerOutput(t, st)
			for i, card := range cards {
				if card.Network != "mainnet" {
					t.Errorf("card %d is for %s", i, card.Network)
				}
			}
			if got := fmt.Sprintf("%x", sha256.Sum256([]byte(out))); got != c.want {
				t.Errorf("the output has digest %s, want %s:\n%s", got, c.want, out)
			}
			template, keyed, err := composerArtifactsFor(st)
			if err != nil {
				t.Fatal(err)
			}
			lines, err := composerTieLines(template, keyed, composerTieUnchanged)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(lines, "\n"), "\nmk encode --xpub <xpub> --origin-fingerprint <fp>\n") {
				t.Errorf("the mk encode command changed:\n%s", strings.Join(lines, "\n"))
			}
		})
	}
}
