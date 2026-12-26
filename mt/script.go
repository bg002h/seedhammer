package mt

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"

	"golang.org/x/crypto/ripemd160"
)

// scriptHolds runs the script an input spends on the items beside it, as Bitcoin
// Core does (EvalScript), and reports whether it ends with true. The number of
// signatures a script needs, and in which branch, is so read from the script
// itself: `thresh`, a choice between multisigs and taproot's `multi_a` are no
// special cases.
//
// Two things stay open, for the transaction does not show them. An item with the
// shape of a signature counts as a good one, where one is asked for: no signature is
// verified. A timelock counts as met: that is no question of signatures.
//
// Whatever this does not know counts as not finished: an opcode that is disabled,
// unknown or left for later (OP_SUCCESS), and a script cut short. Core's standard
// rules for a multisig's dummy (empty), a failed check (its items are empty), the
// choice of a branch in a witness (empty or 01) hold here as well, so an input that
// breaks one is not finished either.
//
// The rule leads here and `me` and `mt` take it over; the vectors are
// testdata/signed_by_script_v1.json.
func scriptHolds(script []byte, items [][]byte, rules scriptRules) bool {
	r := scriptRun{stack: append(make([][]byte, 0, len(items)+8), items...), rules: rules}
	for rest := script; len(rest) > 0; {
		var op byte
		var data []byte
		var ok bool
		if op, data, rest, ok = nextOp(rest); !ok {
			return false
		}
		if !r.step(op, data) || len(r.stack)+len(r.alt) > maxStack {
			return false
		}
	}
	// Only in a witness is one item the whole of it (BIP-141); in P2SH that is no
	// rule of a block.
	n := len(r.stack)
	return len(r.branches) == 0 && n > 0 && truth(r.stack[n-1]) && (n == 1 || rules == legacy)
}

// scriptRules are the rules a script is run by, which go by where it stands.
type scriptRules int

const (
	legacy    scriptRules = iota // P2SH
	witnessV0                    // P2WSH (BIP-143)
	tapscript                    // a taproot leaf (BIP-342)
)

// maxStack is the most items a script may have (MAX_STACK_SIZE).
const maxStack = 1000

// nextOp cuts one opcode, with the data of a push, off a script.
func nextOp(s []byte) (op byte, data, rest []byte, ok bool) {
	op, s = s[0], s[1:]
	if op > 0x4e {
		return op, nil, s, true
	}
	n := int(op)
	if op >= 0x4c {
		size := 1 << (op - 0x4c)
		if len(s) < size {
			return op, nil, nil, false
		}
		n = 0
		for i := size - 1; i >= 0; i-- {
			// A length that does not fit the script is refused below; capped, it
			// cannot pass the range of an int of 32 bits.
			n = min(n<<8|int(s[i]), 1<<22)
		}
		s = s[size:]
	}
	if n > len(s) {
		return op, nil, nil, false
	}
	return op, s[:n], s[n:], true
}

// checksSignature reports whether item is a whole script with an opcode that checks
// a signature. The last item of a scriptSig is P2SH's script only then.
func checksSignature(item []byte) bool {
	found := false
	for rest := item; len(rest) > 0; {
		op, _, next, ok := nextOp(rest)
		if !ok {
			return false
		}
		found = found || 0xac <= op && op <= 0xaf
		rest = next
	}
	return found
}

type scriptRun struct {
	stack, alt [][]byte
	// branches says of each open OP_IF whether its present branch is run.
	branches []bool
	rules    scriptRules
}

var scriptTrue = []byte{1}

func boolItem(b bool) []byte {
	if b {
		return scriptTrue
	}
	return nil
}

// truth is an item as a yes or no: zero in any length, and negative zero, is no.
func truth(b []byte) bool {
	for i, c := range b {
		if c != 0 {
			return i != len(b)-1 || c != 0x80
		}
	}
	return false
}

func (r *scriptRun) push(items ...[]byte) bool {
	r.stack = append(r.stack, items...)
	return true
}

// pop takes n items off the stack, the deepest first.
func (r *scriptRun) pop(n int) ([][]byte, bool) {
	if n > len(r.stack) {
		return nil, false
	}
	at := len(r.stack) - n
	taken := append([][]byte(nil), r.stack[at:]...)
	r.stack = r.stack[:at]
	return taken, true
}

// numbers takes n numbers of up to 4 bytes off the stack, the deepest first.
func (r *scriptRun) numbers(n int) ([]int64, bool) {
	items, ok := r.pop(n)
	if !ok {
		return nil, false
	}
	out := make([]int64, n)
	for i, b := range items {
		if len(b) > 4 {
			return nil, false
		}
		var v int64
		for j, c := range b {
			v |= int64(c) << (8 * j)
		}
		if n := len(b); n > 0 && b[n-1]&0x80 != 0 {
			v = -(v &^ (0x80 << (8 * (n - 1))))
		}
		out[i] = v
	}
	return out, true
}

func numberItem(v int64) []byte {
	neg := v < 0
	if neg {
		v = -v
	}
	var b []byte
	for ; v > 0; v >>= 8 {
		b = append(b, byte(v))
	}
	if n := len(b); n > 0 && b[n-1]&0x80 != 0 {
		b = append(b, 0)
	}
	if neg {
		b[len(b)-1] |= 0x80
	}
	return b
}

// moves are the opcodes that only move items: how many they take, and what they
// put back, each digit an item by its place from the top.
var moves = map[byte]struct {
	take int
	put  string
}{
	0x6d: {2, ""},       // OP_2DROP
	0x6e: {2, "1010"},   // OP_2DUP
	0x6f: {3, "210210"}, // OP_3DUP
	0x70: {4, "321032"}, // OP_2OVER
	0x71: {6, "321054"}, // OP_2ROT
	0x72: {4, "1032"},   // OP_2SWAP
	0x75: {1, ""},       // OP_DROP
	0x76: {1, "00"},     // OP_DUP
	0x77: {2, "0"},      // OP_NIP
	0x78: {2, "101"},    // OP_OVER
	0x7b: {3, "102"},    // OP_ROT
	0x7c: {2, "01"},     // OP_SWAP
	0x7d: {2, "010"},    // OP_TUCK
}

func (r *scriptRun) step(op byte, data []byte) bool {
	run := true
	for _, b := range r.branches {
		run = run && b
	}
	switch op {
	case 0x63, 0x64: // OP_IF, OP_NOTIF
		taken := false
		if run {
			c, ok := r.pop(1)
			if !ok || r.rules != legacy && len(c[0]) > 0 && !bytes.Equal(c[0], scriptTrue) {
				return false
			}
			taken = truth(c[0]) == (op == 0x63)
		}
		r.branches = append(r.branches, taken)
		return true
	case 0x67: // OP_ELSE
		if len(r.branches) == 0 {
			return false
		}
		r.branches[len(r.branches)-1] = !r.branches[len(r.branches)-1]
		return true
	case 0x68: // OP_ENDIF
		if len(r.branches) == 0 {
			return false
		}
		r.branches = r.branches[:len(r.branches)-1]
		return true
	}
	if !run {
		return true
	}
	if op <= 0x4e {
		return r.push(data)
	}
	if m, ok := moves[op]; ok {
		items, ok := r.pop(m.take)
		if !ok {
			return false
		}
		for _, c := range m.put {
			r.push(items[m.take-1-int(c-'0')])
		}
		return true
	}
	switch {
	case op == 0x4f || 0x51 <= op && op <= 0x60: // OP_1NEGATE, OP_1 to OP_16
		return r.push(numberItem(int64(op) - 0x50))
	case op == 0x61 || op == 0xab: // OP_NOP, OP_CODESEPARATOR
		return true
	case op == 0xb1 || op == 0xb2: // OP_CHECKLOCKTIMEVERIFY, OP_CHECKSEQUENCEVERIFY
		return len(r.stack) > 0
	case op == 0x74: // OP_DEPTH
		return r.push(numberItem(int64(len(r.stack))))
	case op == 0x6c: // OP_FROMALTSTACK
		if len(r.alt) == 0 {
			return false
		}
		r.push(r.alt[len(r.alt)-1])
		r.alt = r.alt[:len(r.alt)-1]
		return true
	case 0x8b <= op && op <= 0xa5:
		return r.arithmetic(op)
	case 0xac <= op && op <= 0xaf || op == 0xba:
		return r.signature(op)
	case op == 0x79 || op == 0x7a: // OP_PICK, OP_ROLL
		n, ok := r.numbers(1)
		if !ok || n[0] < 0 || n[0] >= int64(len(r.stack)) {
			return false
		}
		at := len(r.stack) - 1 - int(n[0])
		item := r.stack[at]
		if op == 0x7a {
			r.stack = append(r.stack[:at], r.stack[at+1:]...)
		}
		return r.push(item)
	case op == 0x87 || op == 0x88: // OP_EQUAL, OP_EQUALVERIFY
		two, ok := r.pop(2)
		return ok && r.answer(bytes.Equal(two[0], two[1]), op == 0x88)
	}
	// The rest take one item.
	one, ok := r.pop(1)
	if !ok {
		return false
	}
	top := one[0]
	switch op {
	case 0x69: // OP_VERIFY
		return truth(top)
	case 0x6b: // OP_TOALTSTACK
		r.alt = append(r.alt, top)
		return true
	case 0x73: // OP_IFDUP
		if truth(top) {
			r.push(top)
		}
		return r.push(top)
	case 0x82: // OP_SIZE
		return r.push(top, numberItem(int64(len(top))))
	case 0xa6: // OP_RIPEMD160
		return r.push(ripemd(top))
	case 0xa7: // OP_SHA1
		h := sha1.Sum(top)
		return r.push(h[:])
	case 0xa8: // OP_SHA256
		h := sha256.Sum256(top)
		return r.push(h[:])
	case 0xa9: // OP_HASH160
		h := sha256.Sum256(top)
		return r.push(ripemd(h[:]))
	case 0xaa: // OP_HASH256
		h := sha256.Sum256(top)
		h = sha256.Sum256(h[:])
		return r.push(h[:])
	}
	return false
}

func ripemd(b []byte) []byte {
	h := ripemd160.New()
	h.Write(b)
	return h.Sum(nil)
}

// answer pushes the result of a check, or for its VERIFY form asks that it be true.
func (r *scriptRun) answer(yes, verify bool) bool {
	if verify {
		return yes
	}
	return r.push(boolItem(yes))
}

func (r *scriptRun) arithmetic(op byte) bool {
	take := 2
	switch {
	case op <= 0x92:
		take = 1
	case op == 0xa5:
		take = 3
	}
	n, ok := r.numbers(take)
	if !ok {
		return false
	}
	a, b := n[0], n[take-1]
	var v int64
	var yes bool
	switch op {
	case 0x8b: // OP_1ADD
		return r.push(numberItem(a + 1))
	case 0x8c: // OP_1SUB
		return r.push(numberItem(a - 1))
	case 0x8f: // OP_NEGATE
		return r.push(numberItem(-a))
	case 0x90: // OP_ABS
		return r.push(numberItem(max(a, -a)))
	case 0x93: // OP_ADD
		return r.push(numberItem(a + b))
	case 0x94: // OP_SUB
		return r.push(numberItem(a - b))
	case 0xa3: // OP_MIN
		return r.push(numberItem(min(a, b)))
	case 0xa4: // OP_MAX
		return r.push(numberItem(max(a, b)))
	case 0x91: // OP_NOT
		yes = a == 0
	case 0x92: // OP_0NOTEQUAL
		yes = a != 0
	case 0x9a: // OP_BOOLAND
		yes = a != 0 && b != 0
	case 0x9b: // OP_BOOLOR
		yes = a != 0 || b != 0
	case 0x9c, 0x9d: // OP_NUMEQUAL, OP_NUMEQUALVERIFY
		return r.answer(a == b, op == 0x9d)
	case 0x9e: // OP_NUMNOTEQUAL
		yes = a != b
	case 0x9f: // OP_LESSTHAN
		yes = a < b
	case 0xa0: // OP_GREATERTHAN
		yes = a > b
	case 0xa1: // OP_LESSTHANOREQUAL
		yes = a <= b
	case 0xa2: // OP_GREATERTHANOREQUAL
		yes = a >= b
	case 0xa5: // OP_WITHIN
		yes = n[1] <= a && a < b
	default: // disabled
		return false
	}
	if yes {
		v = 1
	}
	return r.push(numberItem(v))
}

// signed judges one item where a script asks for a signature: a good one, none (an
// empty item), or something else, which ends the script (BIP-146, BIP-342).
func (r *scriptRun) signed(item []byte) (yes, ok bool) {
	if len(item) == 0 {
		return false, true
	}
	if r.rules == tapscript {
		return true, isTaprootSignature(item)
	}
	return true, isSignature(item)
}

func (r *scriptRun) signature(op byte) bool {
	switch op {
	case 0xac, 0xad: // OP_CHECKSIG, OP_CHECKSIGVERIFY: signature, key
		two, ok := r.pop(2)
		if !ok || len(two[1]) == 0 {
			return false
		}
		yes, ok := r.signed(two[0])
		return ok && r.answer(yes, op == 0xad)
	case 0xba: // OP_CHECKSIGADD (BIP-342): signature, number, key
		if r.rules != tapscript {
			return false
		}
		key, ok := r.pop(1)
		if !ok || len(key[0]) == 0 {
			return false
		}
		n, ok := r.numbers(1)
		if !ok {
			return false
		}
		sig, ok := r.pop(1)
		if !ok {
			return false
		}
		yes, ok := r.signed(sig[0])
		if yes {
			n[0]++
		}
		return ok && r.push(numberItem(n[0]))
	}
	// OP_CHECKMULTISIG, OP_CHECKMULTISIGVERIFY: an empty item, k signatures, k, n
	// keys, n.
	if r.rules == tapscript {
		return false
	}
	n, ok := r.numbers(1)
	if !ok || n[0] < 0 || n[0] > 20 {
		return false
	}
	if _, ok = r.pop(int(n[0])); !ok {
		return false
	}
	k, ok := r.numbers(1)
	if !ok || k[0] < 0 || k[0] > n[0] {
		return false
	}
	sigs, ok := r.pop(int(k[0]))
	if !ok {
		return false
	}
	dummy, ok := r.pop(1)
	if !ok || len(dummy[0]) != 0 {
		return false
	}
	held := 0
	for _, s := range sigs {
		yes, ok := r.signed(s)
		if !ok {
			return false
		}
		if yes {
			held++
		}
	}
	// All of them, or all empty: anything between fails whole (BIP-146).
	return (held == len(sigs) || held == 0) && r.answer(held == len(sigs), op == 0xaf)
}
