package gui

import (
	"fmt"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"seedhammer.com/bip32"
	"seedhammer.com/mk"
)

// keyCardNetworkRefused reports whether card must not join a wallet whose slots
// declare slotPaths: a card with a test-network key version is accepted only
// when no slot has coin type 0'. A slot of a pathless md1 arrives here with its
// table path (md.ExpandWalletPolicyChunks fills it in). The device's own plate
// has the mainnet version at any coin type, so a mainnet version is never
// refused here.
func keyCardNetworkRefused(slotPaths []bip32.Path, card mk.Card) bool {
	if composerCardIsMainnet(card) {
		return false
	}
	for _, p := range slotPaths {
		if hasMainnetCoinType(p) {
			return true
		}
	}
	return false
}

// hasMainnetCoinType reports whether p is a path with a coin type (the BIP-44,
// 48, 49, 84, 86 and 87 forms, and a Refugium's 270028') and that coin type is
// 0'.
func hasMainnetCoinType(p bip32.Path) bool {
	const h = hdkeychain.HardenedKeyStart
	if len(p) < 2 || p[1] != h {
		return false
	}
	switch p[0] {
	case h + 44, h + 48, h + 49, h + 84, h + 86, h + 87, h + 270028:
		return true
	}
	return false
}

// testNetworkCardRefusal is the refusal's one sentence. who names the card.
func testNetworkCardRefusal(who string) string {
	return who + " is for a test network, and this wallet uses mainnet."
}

// errBuildTestNetworkCard is the build flow's refusal of a supplied key card.
type errBuildTestNetworkCard struct{ Slot int }

func (e errBuildTestNetworkCard) Error() string {
	return fmt.Sprintf("multisig build: slot @%d's card is for a test network", e.Slot)
}

// buildTestNetworkCardMessage is the operator-facing form, naming the slot the
// way the build flow's other refusals do.
func buildTestNetworkCardMessage(e errBuildTestNetworkCard, p buildPolicyParams, origins []cosignerOrigin) string {
	return testNetworkCardRefusal("The key card for " + buildSlotProvenance(e.Slot, p, origins))
}
