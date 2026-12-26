package mk

// AddTies returns a copy of card that names the wallets of ties too: the card of
// a key that is used in a further wallet keeps the names it had
// (SPEC_mk1_optional_wallet_tie_v0_4 D3). The ties stand as Decode gives them,
// ascending and each once. The input is not changed.
func AddTies(card Card, ties ...[4]byte) Card {
	card.WalletTies = sortedTies(append(sortedTies(card.WalletTies), ties...))
	return card
}
