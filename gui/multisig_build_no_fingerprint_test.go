package gui

import (
	"errors"
	"testing"
	"testing/synctest"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// TestBuildNamesTheCardWithoutAFingerprint: "Yes (include)" with a key card
// that has no fingerprint is refused by the slot's name; "No (omit)" builds.
func TestBuildNamesTheCardWithoutAFingerprint(t *testing.T) {
	_, keys, err := md.ExpandWalletPolicyChunks(suppliedMultisigMd1(t))
	if err != nil {
		t.Fatal(err)
	}
	origin := multisigSharedOrigin()
	xpub, master, err := deriveAccountXpub(abandonAboutMnemonic(), "", &chaincfg.MainNetParams, origin)
	if err != nil {
		t.Fatal(err)
	}
	card := mk.Card{Xpub: xpubFromExpandedKey(t, keys[0]), Path: origin.String()}
	p := buildPolicyParams{Script: md.MultisigWsh, N: 2, K: 2, SelfSlots: []int{0}, IncludeFp: true}
	self := []heldSlotKey{{Slot: 0, Xpub: xpub, MasterFP: master, Origin: origin}}
	_, _, err = assembleBuildPolicy(p, self, []mk.Card{card})
	var missing errBuildNoFingerprint
	if !errors.As(err, &missing) || missing.slot != 1 {
		t.Fatalf("got %v, want slot @1 named", err)
	}
	p.IncludeFp = false
	if _, _, err := assembleBuildPolicy(p, self, []mk.Card{card}); err != nil {
		t.Fatalf("without fingerprints: %v", err)
	}
	synctest.Test(t, func(t *testing.T) {
		assertModalBodyFits(t, "a card without a fingerprint", errorScreenBody, errBuildNoFingerprint{slot: 1}.Error())
	})
}
