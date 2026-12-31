package gui

import (
	"strings"
	"testing"

	"seedhammer.com/md"
)

// Three questions of the composer and of the inspect screen that an answer was
// missing for: which account a seed gets beside a record of its own key, what a
// wallet of two coin types says, and what a card says whose slots hold one key.

const seedAccount0 = "m/48'/0'/0'/2'"

// TestASeedTakesAnAccountThatNoOtherSlotHolds: a key: record of one's own seed at
// account 0 and the same seed typed for another slot are two keys, whichever slot is
// filled first, and an account that a lower slot gave back is used again.
func TestASeedTakesAnAccountThatNoOtherSlotHolds(t *testing.T) {
	good := func(name string, st *composerState, accounts ...uint32) {
		t.Helper()
		if composerInvariantViolation(st) {
			t.Errorf("%s: two slots declare one origin", name)
		}
		if a, b, dup := composerDuplicateXpub(st); dup {
			t.Errorf("%s: slots @%d and @%d hold one key", name, a, b)
		}
		for i, want := range accounts {
			if got := st.assigned[i].origin[2].Value; got != want {
				t.Errorf("%s: slot @%d is at account %d, want %d", name, i, got, want)
			}
		}
	}
	record := composerKeyRecordAt(t, originsUser, seedAccount0)
	good("the record first", composerSeated(t, record, "seed"), 0, 1)
	good("a record between two seats of the seed", composerSeated(t, "seed", composerKeyRecordAt(t, originsUser, "m/48'/0'/1'/2'"), "seed"), 0, 1, 2)
	good("a record of another person", composerSeated(t, composerKeyRecordAt(t, originsLegal, seedAccount0), "seed"), 0, 0)
	good("a record of another script", composerSeated(t, composerKeyRecordAt(t, originsUser, "m/48'/0'/0'/1'"), "seed"), 0, 0)

	// The seed first: the record cannot move, so the seed does.
	st := composerSeated(t, "seed", record)
	st.assigned[1] = composerAssignment{src: -1}
	if err := composerSeatSource(st, 1, 1); err != nil {
		t.Fatal(err)
	}
	good("the seed first", st, 1, 0)
	if !st.sources[1].used || st.sources[0].used {
		t.Error("a record is used once, and a seed is never used up")
	}

	// Slot @0 left open, @1 filled, and @0 filled later with the same seed.
	st = composerSeated(t, "seed", "seed")
	st.assigned[0] = composerAssignment{src: -1}
	st.assigned[1] = composerAssignment{src: -1}
	for _, slot := range []int{1, 0} {
		if err := composerSeatSource(st, slot, 0); err != nil {
			t.Fatal(err)
		}
	}
	good("the higher slot first", st)
}

// TestAWalletOfTwoCoinTypesSaysSo: such a card gives mainnet addresses, and a
// signer that looks only at mainnet paths does not find what is paid to them.
func TestAWalletOfTwoCoinTypesSaysSo(t *testing.T) {
	const says = "warning: @0's path m/48h/1h/0h/2h is a test-network path, and this wallet is for mainnet. " +
		"A signer or recovery tool that looks only at mainnet paths will not find coins sent here."
	mixed := composerSeated(t, composerKeyRecordAt(t, originsLegal, "m/48'/1'/0'/2'"), "seed")
	one := composerSeated(t, composerKeyRecordAt(t, originsLegal, seedAccount0), "seed")
	test := composerSeated(t, composerKeyRecordAt(t, originsLegal, "m/48'/1'/0'/2'"), composerKeyRecordAt(t, originsUser, "m/48'/1'/0'/2'"))
	for _, tc := range []struct {
		name string
		st   *composerState
		want bool
	}{{"mixed", mixed, true}, {"mainnet", one, false}, {"test network", test, false}} {
		_, keyed, err := composerArtifactsFor(tc.st)
		if err != nil {
			t.Fatal(err)
		}
		composed, err := composerConsentLinesFor(keyed, nil, 0, false)
		if err != nil {
			t.Fatal(err)
		}
		loaded, err := walletPolicyConsentLines(keyed, nil)
		if err != nil {
			t.Fatal(err)
		}
		for screen, lines := range map[string][]string{"composer": composed, "wallet policy": loaded} {
			all := strings.Join(lines, "\n")
			if strings.Contains(all, says) != tc.want || strings.Contains(all, "test-network path") != tc.want {
				t.Errorf("%s, %s: want the warning: %v:\n%s", tc.name, screen, tc.want, all)
			}
			if at := strings.Index(all, "bc1q"); tc.want && at < strings.Index(all, says) {
				t.Errorf("%s, %s: the warning is not above the addresses:\n%s", tc.name, screen, all)
			}
		}
	}
}

// TestInspectAsksWhetherTwoSlotsHoldOneKey: the inspect road refuses the addresses
// of such a card in the words that Engrave Wallet Policy refuses it with.
func TestInspectAsksWhetherTwoSlotsHoldOneKey(t *testing.T) {
	// wsh(or_i(pk(@0),and_v(v:pk(@1),older(144)))) with one key at @0 and @1. No
	// encoder writes such a card, so package md's own split made it.
	keyed := strings.Fields("md1p698q3qqypfdsssj5qqcyexz3xdxz4cqqqqzgqhsn02m0h0lam06ec6u2gqqqq0cvrmm793rxq7 " +
		"md1p698q3qyqqyq3zgf3g9gkzuvpjxsmrsw3u8eqyy3zxfp9ycnjs2f29vkz6t30qcknq8m0mts66a " +
		"md1p698q3qf6jw229udylxtp8fckj4kg2s8kmwn0rzf3cf3ezpezrvn86aq27guqq4yqkdlc3k20g5 " +
		"md1p698q3qvqqqqgpzysnzs23v9ccrydpk8qarc0jqgfzyvjz2f389q5j52ev95hz6yv5zwtrk78j0 " +
		"md1p698q3qncr4yu55tc6f7vkzwn3d9tvs4q0dkax7xynrsnrjyrjyxex046q4u3set68tkptfepgd")
	_, keys, err := md.ExpandWalletPolicyChunks(keyed)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := complexAddressSource(keyed, keys); !ok {
		t.Fatal("premise: the device derives addresses of this shape")
	}
	ctx := NewContext(newPlatform())
	frame, quit := runUI(ctx, func() { gatheredDescriptorFlow(ctx, &descriptorTheme, keyed) })
	defer quit()
	if got, ok := pumpUntil(frame, "Slots @0 and @1 hold the same key.", 16); !ok {
		t.Fatalf("the inspect road does not say it: %q", got)
	}
	for range 24 {
		click(&ctx.Router, Button3)
		got, ok := frame()
		if !ok {
			break
		}
		if uiContains(got, "bc1q") {
			t.Fatalf("an address of a card whose slots hold one key: %q", got)
		}
	}
}
