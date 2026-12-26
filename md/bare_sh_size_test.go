package md

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
)

// bareShCard is the key-less card of
// sh(or_i(multi(2,<keys>),and_v(v:<lock>,...,<hash>))).
func bareShCard(t *testing.T, keys int, locks []string, hash string) []string {
	t.Helper()
	leaf := map[string]node{
		"sha256":    {tag: tagSha256, body: hash256Body{}},
		"hash256":   {tag: tagHash256, body: hash256Body{}},
		"hash160":   {tag: tagHash160, body: hash160Body{}},
		"ripemd160": {tag: tagRipemd160, body: hash160Body{}},
	}
	spend, ok := leaf[hash]
	if !ok {
		t.Fatalf("hash %q", hash)
	}
	for i := len(locks) - 1; i >= 0; i-- {
		name, number, _ := strings.Cut(strings.TrimSuffix(locks[i], ")"), "(")
		n, err := strconv.ParseUint(number, 10, 32)
		if err != nil {
			t.Fatal(err)
		}
		lock := node{tag: tagOlder, body: timelockBody(n)}
		if name == "after" {
			lock.tag = tagAfter
		}
		spend = over(tagAndV, over(tagVerify, lock), spend)
	}
	return keyLessCard(t, keys, over(tagSh, over(tagOrI, multiNode(tagMulti, keys), spend)))
}

// TestBareShScriptOver520BytesAsCoreSays: a card is refused exactly when Bitcoin
// Core refuses the spend of its script (scripts/gen-bare-sh-size.py).
func TestBareShScriptOver520BytesAsCoreSays(t *testing.T) {
	raw, err := os.ReadFile("testdata/bare_sh_520.tsv")
	if err != nil {
		t.Fatal(err)
	}
	spent, refused, atEdge := 0, 0, map[string]int{}
	for n, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		keys, err := strconv.Atoi(f[0])
		if err != nil {
			t.Fatal(err)
		}
		var locks []string
		if f[1] != "-" {
			locks = strings.Fields(f[1])
		}
		_, err = DecodeChunks(bareShCard(t, keys, locks, f[2]))
		atEdge[f[3]]++
		if f[4] == "spent" {
			spent++
			if err != nil {
				t.Errorf("line %d, %s bytes: %v, but Core spends it", n+1, f[3], err)
			}
			continue
		}
		refused++
		var size *ScriptSizeError
		if !errors.As(err, &size) {
			t.Errorf("line %d, %s bytes: %v, but Core says %s", n+1, f[3], err, f[4])
		}
	}
	if spent < 20 || refused < 20 || atEdge["520"] == 0 || atEdge["521"] == 0 {
		t.Errorf("%d spent, %d refused, %v: the file does not hold both sides of the edge", spent, refused, atEdge)
	}
}

func TestScriptSizeOfOtherCards(t *testing.T) {
	const tooLong = "This md1 is a script of more than 520 bytes, so money sent to it can never be spent. Do not use it."
	pair := func(tg tag) node { return over(tg, multiNode(tagMulti, 10), multiNode(tagMulti, 10)) }
	pk := node{tag: tagPkK, body: keyArgBody{index: 0}}
	rawPkh := node{tag: tagRawPkH, body: hash160Body{1}}
	// or_i 3, multi of 14 keys 479, the key hash 25, and the locks. `md` wrapped the key
	// hash in c:, which adds no byte.
	locked := func(blocks ...uint32) node {
		x := over(tagCheck, rawPkh)
		for _, n := range blocks {
			x = over(tagAndV, over(tagVerify, node{tag: tagOlder, body: timelockBody(n)}), x)
		}
		return over(tagSh, over(tagOrI, multiNode(tagMulti, 14), x))
	}
	for _, tc := range []struct {
		name string
		keys int
		top  node
		want string // "" when the card is read
	}{
		{"sh(or_d(multi 10,multi 10)), 689 bytes", 10, over(tagSh, pair(tagOrD)), tooLong},
		{"sh(and_v(v:multi 15,pk)), 548 bytes", 15, over(tagSh, over(tagAndV, over(tagVerify, multiNode(tagMulti, 15)), pk)), tooLong},
		// 513 and 25 bytes, and 3 of or_i. This device derives nothing for a raw
		// key hash, but the wallet has a script.
		{"sh(or_i(multi 15,raw pkh)), 541 bytes", 15, over(tagSh, over(tagOrI, multiNode(tagMulti, 15), rawPkh)), tooLong},
		{"sh(or_i(multi 14,locks and c:raw pkh)), 520 bytes", 14, locked(144, 100, 100), ""},
		{"sh(or_i(multi 14,locks and c:raw pkh)), 521 bytes", 14, locked(144, 144, 100), tooLong},
		{"sh(or_i(multi 16,pk)): the keys are named first", 16, over(tagSh, over(tagOrI, multiNode(tagMulti, 16), pk)),
			(&MultisigKeyCountError{Keys: 16, Max: 15}).Error()},
		{"sh(sortedmulti 15), 513 bytes", 15, over(tagSh, multiNode(tagSortedMulti, 15)), ""},
		{"sh(wsh(or_d(multi 10,multi 10)))", 10, over(tagSh, over(tagWsh, pair(tagOrD))), ""},
		{"wsh(or_d(multi 10,multi 10))", 10, over(tagWsh, pair(tagOrD)), ""},
	} {
		got := ""
		if _, err := DecodeChunks(keyLessCard(t, tc.keys, tc.top)); err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestBareShFixturesMatchTheirGenerator: the cards gui/bare_sh_size_test.go takes
// down every road. MD_REGEN_BARE_SH=1 rewrites them.
func TestBareShFixturesMatchTheirGenerator(t *testing.T) {
	twice := over(tagOrD, multiNode(tagMulti, 10), multiNode(tagMulti, 10))
	for name, card := range map[string][]string{
		"bare_sh_520":     bareShCard(t, 14, []string{"older(100)", "older(100)", "older(16)"}, "hash160"),
		"bare_sh_521":     bareShCard(t, 14, []string{"older(144)", "older(100)", "older(16)"}, "hash160"),
		"bare_sh_689":     keyLessCard(t, 10, over(tagSh, twice)),
		"bare_sh_16_keys": keyLessCard(t, 16, over(tagSh, multiNode(tagSortedMulti, 16))),
	} {
		want := strings.Join(card, "\n") + "\n"
		if os.Getenv("MD_REGEN_BARE_SH") == "1" {
			if err := os.WriteFile(dupSeatPath(name), []byte(want), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := os.ReadFile(dupSeatPath(name)); err != nil || string(got) != want {
			t.Errorf("%s is not what its generator makes (%v)", name, err)
		}
	}
}
