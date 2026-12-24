package gui

import (
	"fmt"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip32"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// keyCardNetworkRefused reports whether card must not join a wallet whose slots
// declare slotPaths: a card with a test-network key version is accepted only
// when no slot has coin type 0'. A slot of a pathless md1 arrives here with its
// table path (md.ExpandWalletPolicyChunks fills it in). A mainnet version is
// never refused here: plates this device cut before walletNetwork existed have
// it at any coin type.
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

// hasMainnetCoinType reports whether p is a path with a coin type and that coin
// type is 0'.
func hasMainnetCoinType(p bip32.Path) bool {
	coin, ok := pathCoinType(p)
	return ok && coin == 0
}

// pathCoinType is the hardened second step of a path that has a coin type there
// (the BIP-44, 48, 49, 84, 86 and 87 forms, and a Refugium's 270028').
func pathCoinType(p bip32.Path) (uint32, bool) {
	const h = hdkeychain.HardenedKeyStart
	if len(p) < 2 || p[1] < h {
		return 0, false
	}
	switch p[0] {
	case h + 44, h + 48, h + 49, h + 84, h + 86, h + 87, h + 270028:
		return p[1] - h, true
	}
	return 0, false
}

// walletNetwork is the network of a wallet by its slots' paths: a test network
// when at least one slot has coin type 1' and none has 0', else mainnet. An md1
// card does not record its network, so the paths are all there is to go by.
func walletNetwork(slotPaths []bip32.Path) *chaincfg.Params {
	test := false
	for _, p := range slotPaths {
		switch coin, ok := pathCoinType(p); {
		case !ok:
		case coin == 0:
			return &chaincfg.MainNetParams
		case coin == 1:
			test = true
		}
	}
	if test {
		return &chaincfg.TestNet3Params
	}
	return &chaincfg.MainNetParams
}

// keysNetwork is walletNetwork of an expanded policy's slots.
func keysNetwork(keys []md.ExpandedKey) *chaincfg.Params {
	paths := make([]bip32.Path, len(keys))
	for i, k := range keys {
		paths[i] = k.OriginPath
	}
	return walletNetwork(paths)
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
