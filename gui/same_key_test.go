package gui

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"seedhammer.com/address"
	"seedhammer.com/bip380"
	"seedhammer.com/md"
	"seedhammer.com/mk"
	"seedhammer.com/sysw"
)

// useSiteOf reads the steps of a wallet card's key: "/<0;2h>/*", "/*", "/*h".
func useSiteOf(t *testing.T, text string) md.UseSite {
	t.Helper()
	var us md.UseSite
	steps, wildcard, ok := strings.Cut(text, "*")
	us.WildcardHardened = wildcard == "h"
	if steps = strings.Trim(steps, "/"); steps != "" {
		us.HasMultipath = true
		for _, alt := range strings.Split(strings.Trim(steps, "<>"), ";") {
			number, hardened := strings.CutSuffix(alt, "h")
			v, err := strconv.ParseUint(number, 10, 32)
			ok = ok && err == nil
			us.Multipath = append(us.Multipath, md.UseSiteAlt{Hardened: hardened, Value: uint32(v)})
		}
	}
	if !ok {
		t.Fatalf("steps %q", text)
	}
	return us
}

// TestSeatsWithOneKeyAsCoreSays reads random wallets whose seats Bitcoin Core
// compared by the public key at each chain and address index
// (scripts/gen-same-key.py). A wallet is refused exactly when two seats give one
// key. SAME_KEY_CORPUS names a larger file of the same kind.
func TestSeatsWithOneKeyAsCoreSays(t *testing.T) {
	name := "testdata/same_key_core.tsv"
	if more := os.Getenv("SAME_KEY_CORPUS"); more != "" {
		name = more
	}
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	faults := 0
	for n, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		kind, want, hidden, seats := f[0], f[1], f[2], f[3:]
		got := "-"
		switch kind {
		case "card":
			var keys []md.ExpandedKey
			for i, s := range seats {
				xpub, steps, _ := strings.Cut(s, "/")
				cc, pk, _, err := decodeXpubBytes(xpub)
				if err != nil {
					t.Fatal(err)
				}
				k := md.ExpandedKey{Index: uint8(i), XpubPresent: true, UseSite: useSiteOf(t, "/"+steps)}
				copy(k.Xpub[:32], cc[:])
				copy(k.Xpub[32:], pk[:])
				keys = append(keys, k)
			}
			if text := suppliedWalletRefusal(md.Template{N: len(keys)}, keys); text != "" {
				var a, b int
				if _, err := fmt.Sscanf(text, "Slots @%d and @%d hold the same key.", &a, &b); err != nil {
					t.Fatalf("line %d: %q", n+1, text)
				}
				got = fmt.Sprintf("%d,%d", a, b)
			}
		case "descriptor":
			d, err := bip380.Parse("wsh(sortedmulti(1," + strings.Join(seats, ",") + "))")
			if err != nil {
				t.Fatalf("line %d: %v", n+1, err)
			}
			if a, b, ok := descriptorRepeatsAKey(d); ok {
				got = fmt.Sprintf("%d,%d", a, b)
				if sysw.AdmitDescriptor(d) == sysw.Admitted {
					t.Errorf("line %d: admitted, though seats %s share a key", n+1, got)
				}
			}
		default:
			t.Fatalf("line %d: kind %q", n+1, kind)
		}
		if got != want {
			if faults++; faults <= 10 {
				t.Errorf("line %d, %s: one key in seats %s, Core says %s\n%s", n+1, kind, got, want, strings.Join(seats, "\n"))
			}
		}
		switch {
		case want != "-":
			kind += ", one key"
		case hidden != "-":
			kind += ", one key behind a hardened step"
		default:
			kind += ", all keys differ"
		}
		counts[kind]++
	}
	t.Logf("%v, %d wrong", counts, faults)
	for _, k := range []string{"card, one key", "card, all keys differ", "descriptor, one key", "descriptor, all keys differ"} {
		if counts[k] < 40 {
			t.Errorf("only %d of %q", counts[k], k)
		}
	}
}

// TestCardWithOneKeyAtOtherStepsOnEveryRoad: a card made by hand whose slots meet
// at one alternative of their steps is refused on every road; one whose slots do
// not meet is not.
func TestCardWithOneKeyAtOtherStepsOnEveryRoad(t *testing.T) {
	const says = "Slots @0 and @1 hold the same key."
	for _, tc := range []struct {
		card string
		one  bool
	}{
		{"same_key_multi_0_2", true},
		{"same_key_sorted_0_2", true},
		{"same_key_taproot_0_2", true},
		{"same_key_change", true},
		{"same_key_three", true},
		{"same_key_depth", true},
		{"same_key_hardened", true},
		{"two_keys_swapped", false},
		{"two_keys_accounts_0_2", false},
	} {
		t.Run(tc.card, func(t *testing.T) {
			card := forkBuiltChunks(t, tc.card)
			tpl, keys, err := md.ExpandWalletPolicyChunks(card)
			if err != nil {
				t.Fatal(err)
			}
			check := func(road, text string) {
				if got := uiContains(strings.ReplaceAll(text, " ", ""), says); got != tc.one {
					t.Errorf("%s: refused as one key = %v, want %v: %q", road, got, tc.one, text)
				}
			}
			consent := func(md1 []string, cards []mk.Card) string {
				lines, err := walletPolicyConsentLines(md1, cards)
				if err != nil {
					return err.Error()
				}
				return strings.Join(lines, "\n")
			}
			check("Engrave Wallet Policy", consent(card, nil))
			check("a supplied wallet", suppliedWalletRefusal(tpl, keys))
			check("a run of plates", checkRun([]bundleCard{{kind: cardMD1, strings: card}}).refusal)

			ctx := NewContext(newPlatform())
			frame, quit := runUI(ctx, func() { gatheredDescriptorFlow(ctx, &descriptorTheme, card) })
			defer quit()
			seen, _ := pumpUntil(frame, says, 16)
			check("Inspect", seen)
		})
	}
}

// TestRunCheckSaysTheKeyBeforeTheWallet: two key cards that hold one key and name
// another wallet. The key on two cards is why the wallet is another one, so the
// run says the key.
func TestRunCheckSaysTheKeyBeforeTheWallet(t *testing.T) {
	const says = "Slots @0 and @1 hold the same key."
	_, keys, err := md.ExpandWalletPolicyChunks(forkBuiltChunks(t, "same_key_depth"))
	if err != nil {
		t.Fatal(err)
	}
	run := []bundleCard{{kind: cardMD1, strings: forkBuiltChunks(t, "same_key_depth_keyless")}}
	for i, path := range []string{"m/84'/0'/0'", "m/84'/0'/0'/5"} {
		at, _ := slotAtChain(keys[i], 0)
		at.DerivationPath = keys[i].OriginPath
		s, err := mk.Encode(mk.Card{Network: "mainnet", Path: path, Fingerprint: "73c5da0a",
			Xpub: at.String(), WalletTies: [][4]byte{{1, 2, 3, 4}}})
		if err != nil {
			t.Fatal(err)
		}
		run = append(run, bundleCard{kind: cardMK1, strings: s})
	}
	if got := checkRun(run).refusal; !strings.HasPrefix(got, says) {
		t.Errorf("cut together: %q", got)
	}
}

// TestTemplateAndKeyCardsWithOneKeyAtOtherSteps is the card of same_key_depth
// without its keys, which come from two key cards.
func TestTemplateAndKeyCardsWithOneKeyAtOtherSteps(t *testing.T) {
	const says = "Slots @0 and @1 hold the same key."
	_, keys, err := md.ExpandWalletPolicyChunks(forkBuiltChunks(t, "same_key_depth"))
	if err != nil {
		t.Fatal(err)
	}
	template := forkBuiltChunks(t, "same_key_depth_keyless")
	run := []bundleCard{{kind: cardMD1, strings: template}}
	var cards []mk.Card
	for i, path := range []string{"m/84'/0'/0'", "m/84'/0'/0'/5"} {
		at, _ := slotAtChain(keys[i], 0)
		at.DerivationPath = keys[i].OriginPath
		c := mk.Card{Network: "mainnet", Path: path, Fingerprint: "73c5da0a", Xpub: at.String()}
		s, err := mk.Encode(c)
		if err != nil {
			t.Fatal(err)
		}
		cards = append(cards, c)
		run = append(run, bundleCard{kind: cardMK1, strings: s})
	}
	if got := checkRun(run).refusal; !strings.HasPrefix(got, says) {
		t.Errorf("cut together: %q", got)
	}
	if lines, err := walletPolicyConsentLines(template, cards); err == nil || !strings.HasPrefix(err.Error(), says) {
		t.Errorf("Engrave Wallet Policy: %v\n%s", err, strings.Join(lines, "\n"))
	}
}

// TestOneKeyAtStepsAsWritten: one xpub in both slots, at the steps of each row.
func TestOneKeyAtStepsAsWritten(t *testing.T) {
	_, keys, err := md.ExpandWalletPolicyChunks(forkBuiltChunks(t, "same_key_multi_0_2"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		a, b string
		one  bool
	}{
		{"/<0;1>/*", "/<0;1>/*", true},
		{"/<0;1>/*", "/<2;3>/*", false},
		{"/<0;1>/*", "/<1;0>/*", false},
		{"/<0;1>/*", "/*", false},
		{"/<0;1;2;3;4;5;6;7;8>/*", "/<9;10;11;12;13;14;15;16;8>/*", true},
		{"/<0h;1>/*", "/<0h;2>/*", true},
		{"/<0h;1>/*", "/<0;2>/*", false},
		{"/<2147483648;1>/*", "/<0h;2>/*", true}, // 2^31 is how 0h is counted
		{"/<2147483648;1>/*", "/<0;2>/*", false},
		{"/*h", "/*h", true},
		{"/*h", "/*", false},
		{"/<0;1>/*h", "/<0;2>/*", false},
	} {
		keys[0].UseSite, keys[1].UseSite = useSiteOf(t, tc.a), useSiteOf(t, tc.b)
		if _, _, dup := sameKeySlots(keys); dup != tc.one {
			t.Errorf("%s and %s: one key = %v, want %v", tc.a, tc.b, dup, tc.one)
		}
	}
}

// TestSlotWithoutAKeyIsNoSeat: an open slot has no key to compare.
func TestSlotWithoutAKeyIsNoSeat(t *testing.T) {
	_, keys, err := md.ExpandWalletPolicyChunks(forkBuiltChunks(t, "same_key_multi_0_2"))
	if err != nil {
		t.Fatal(err)
	}
	keys[1].XpubPresent = false
	if a, b, dup := sameKeySlots(keys); dup {
		t.Errorf("slots @%d and @%d", a, b)
	}
}

// TestSlotsWithOneKeyKeepTheirAddressRule: useSiteToChildren gives the address
// layer the same steps the same-key rule compares.
func TestSlotsWithOneKeyKeepTheirAddressRule(t *testing.T) {
	_, keys, err := md.ExpandWalletPolicyChunks(forkBuiltChunks(t, "two_keys_swapped"))
	if err != nil {
		t.Fatal(err)
	}
	keys[1].UseSite = useSiteOf(t, "/<1;2>/*")
	keys[0].UseSite = useSiteOf(t, "/<0;1>/*")
	bkeys, ok := expandedKeysToBip380(keys)
	if !ok {
		t.Fatal("no address keys")
	}
	for chain, change := range []bool{false, true} {
		for i, k := range keys {
			at, ok := slotAtChain(k, chain)
			if !ok {
				t.Fatalf("slot %d has no chain %d", i, chain)
			}
			for _, index := range []uint32{0, 5} {
				a, err := address.DeriveChild(bkeys[i], index, change)
				if err != nil {
					t.Fatal(err)
				}
				b, err := address.DeriveChild(at, index, false)
				if err != nil {
					t.Fatal(err)
				}
				if !a.IsEqual(b) {
					t.Errorf("slot %d, chain %d, index %d: the compared steps are not the address's", i, chain, index)
				}
			}
		}
	}
}
