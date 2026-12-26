package md

import (
	"errors"
	"fmt"
)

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

// ScriptSizeError refuses a bare sh() wallet whose whole script is over Max bytes,
// so that nobody can spend from it (sh-bare-sh-script-over-520-read). `md encode`
// refuses the same cards. The size itself is not known: the script is not built
// past the limit.
type ScriptSizeError struct{ Max int }

func (e *ScriptSizeError) Error() string {
	return fmt.Sprintf("This md1 is a script of more than %d bytes, so money sent to it can never be spent. Do not use it.", e.Max)
}

// bareShScript is the tree of the script that sh() holds itself, or !ok for any
// other root and for sh(wsh()) and sh(wpkh()), whose sh() holds a short program.
func bareShScript(root node) (node, bool) {
	b, ok := root.body.(childrenBody)
	if !ok || root.tag != tagSh || len(b.children) != 1 {
		return node{}, false
	}
	inner := b.children[0]
	return inner, inner.tag != tagWsh && inner.tag != tagWpkh
}

// validateBareShScriptSize builds the script on keys of the right length, up to the
// limit. A tree that has no script is not judged here: it has no address either.
func validateBareShScriptSize(root node, n uint8) error {
	inner, ok := bareShScript(root)
	if !ok {
		return nil
	}
	env := emitEnv{keys: make(map[uint8][]byte, n), max: msMaxScriptElementSize}
	key := make([]byte, 33)
	for i := range n {
		env.keys[i] = key
	}
	var script []byte
	if err := emitFragment(inner, env, &script); errors.Is(err, errScriptOverMax) {
		return &ScriptSizeError{Max: msMaxScriptElementSize}
	}
	return nil
}

// validateMultisigKeyCount applies the limit to every multi in the tree.
// multi_a and sortedmulti_a are tapscript, which has no such limit.
func validateMultisigKeyCount(root node) error {
	limit := maxMultisigKeys
	if _, ok := bareShScript(root); ok {
		limit = maxBareShKeys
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
