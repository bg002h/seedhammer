package md

import "fmt"

// The most keys an OP_CHECKMULTISIG multisig can spend with. 20 is consensus.
// Directly under sh() the whole script is the redeem script, one element of at
// most 520 bytes, and 16 compressed keys need 547.
const (
	maxMultisigKeys = 20
	maxBareShKeys   = 15
)

// MultisigKeyCountError refuses a multisig that nobody can spend
// (sh-scan-door-other-conjuncts-audit). `md encode` refuses the same shapes.
type MultisigKeyCountError struct{ Keys, Max int }

func (e *MultisigKeyCountError) Error() string {
	return fmt.Sprintf("This md1 is a multisig of %d keys, so money sent to it can never be spent (at most %d in this script). Do not use it.", e.Keys, e.Max)
}

// validateMultisigKeyCount applies the limit to every multi in the tree.
// multi_a and sortedmulti_a are tapscript, which has no such limit.
func validateMultisigKeyCount(root node) error {
	limit := maxMultisigKeys
	if b, ok := root.body.(childrenBody); ok && root.tag == tagSh && len(b.children) == 1 {
		if inner := b.children[0].tag; inner != tagWsh && inner != tagWpkh {
			limit = maxBareShKeys
		}
	}
	return multisigWithin(root, limit)
}

// The walk keeps its own stack: a card at the depth cap must fit the device's
// (TestMaxDepthCardsFitTheStack).
func multisigWithin(root node, limit int) error {
	pending := []node{root}
	for len(pending) > 0 {
		n := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		switch b := n.body.(type) {
		case multiKeysBody:
			if (n.tag == tagMulti || n.tag == tagSortedMulti) && len(b.indices) > limit {
				return &MultisigKeyCountError{Keys: len(b.indices), Max: limit}
			}
		case childrenBody:
			pending = append(pending, b.children...)
		case variableBody:
			pending = append(pending, b.children...)
		case trBody:
			if b.tree != nil {
				pending = append(pending, *b.tree)
			}
		}
	}
	return nil
}
