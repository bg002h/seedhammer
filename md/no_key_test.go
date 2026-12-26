package md

import (
	"strings"
	"testing"
)

// TestNoKeyWarningIsMds: the cards are from md 0.27.0 (`md encode --experimental
// --force-chunked --path m/48h/0h/0h/2h`), and says is the whole line that its
// `md decode` prints for each, as `md address` does for a card with keys.
func TestNoKeyWarningIsMds(t *testing.T) {
	for _, tc := range []struct{ policy, card, says string }{
		{"wsh(or_i(pkh(@0),and_v(v:sha256(a9..),after(900000))))",
			"md1p6576qgqyqfdsssj5qqcye95e4m2df4x56n2df4x56n2df4y8fxaf5yz6xrqm md1p6576qgx56n2df4x56n2df4x56n2df4x56n2dfdsqrdm5qsf537ywm2xwh7",
			"warning: this card can be spent with NO key when: and(sha256(a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9),after(900000)). Whoever learns a preimage named there can spend that path without a key once any timelock beside it is met. If such a preimage is engraved, THE PLATE IS BEARER ACCESS. after(900000) is block height 900000, not 900000 blocks from now; md cannot see the chain, so if the chain is already past height 900000, that path is open today. It was minted with --experimental; the card carries no record of that, so this is derived from the policy itself."},
		{"tr(@0,{older(4194305),and_v(v:hash160(a9..),older(4194305))})",
			"md1pcm34qgqyqfdsssj5qqcz3tsqyqqqpfnt656n2df4qn9j3dys3hnull md1pcm34qg94x56n2df4x56n2df4x56n2dfwqqsqqqyeadjv8e065t89",
			"warning: this card can be spent with NO key when: or(older(4194305),and(hash160(a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9a9),older(4194305))). A path there needs no secret at all: once its timelock condition is met, anyone who has this policy and its public keys can spend it. Whoever learns a preimage named there can spend that path without a key once any timelock beside it is met. If such a preimage is engraved, THE PLATE IS BEARER ACCESS. older(4194305) is 512 seconds after each coin confirms. It was minted with --experimental; the card carries no record of that, so this is derived from the policy itself."},
		{"wsh(or_i(pkh(@0),1))",
			"md1ps8ujsqqyqfdsssj5qqcye9ccq6vesccwvwq7ry",
			"warning: this card can be spent with NO key, NO secret and NO timelock: anyone who has this policy and its public keys can spend it now. It was minted with --experimental; the card carries no record of that, so this is derived from the policy itself."},
		{"wpkh(@0)", "md1p65tgsqqyqpqqxqq53gxhz8hrtxe5", ""},
	} {
		want := strings.ReplaceAll(tc.says, "md cannot see the chain, so if", "if")
		// Another condition can stand beside a lock, so an open lock is no open path.
		want = strings.ReplaceAll(want, "that path is open", "this lock is open")
		want = strings.TrimSuffix(want, " It was minted with --experimental; the card carries no record of that, so this is derived from the policy itself.")
		got := strings.Join(NoKeyWarning(strings.Fields(tc.card)), " ")
		if got = strings.ReplaceAll(got, "), ", "),"); got != want {
			t.Errorf("%s:\n got %q\nwant %q", tc.policy, got, want)
		}
	}
}

// TestNoKeyOf: thresholds, and what never opens beside what always does.
func TestNoKeyOf(t *testing.T) {
	key := node{tag: tagPkK, body: keyArgBody{0}}
	older := func(v uint32) node { return node{tag: tagOlder, body: timelockBody(v)} }
	no, yes := node{tag: tagFalse, body: emptyBody{}}, node{tag: tagTrue, body: emptyBody{}}
	thresh := func(k uint8, c ...node) node { return node{tag: tagThresh, body: variableBody{k: k, children: c}} }
	of := func(tg tag, c ...node) node { return node{tag: tg, body: childrenBody{c}} }
	const never = "never"
	for _, tc := range []struct {
		tree node
		want string
	}{
		{thresh(2, key, older(1), older(2), older(3)), "thresh(2,older(1),older(2),older(3))"},
		{thresh(3, key, older(1), older(2), older(3)), "and(older(1),older(2),older(3))"},
		{thresh(2, yes, older(1), older(2)), "or(older(1),older(2))"},
		{thresh(2, key, key, older(1)), never},
		{of(tagAndOr, older(1), older(2), older(3)), "or(and(older(1),older(2)),older(3))"},
		{of(tagAndOr, key, older(2), older(3)), "older(3)"},
		{of(tagAndV, of(tagVerify, of(tagOrI, older(1), older(2))), older(3)), "and(or(older(1),older(2)),older(3))"},
		{of(tagAndV, older(1), of(tagAndB, older(2), older(3))), "and(older(1),older(2),older(3))"},
		{of(tagOrD, no, key), never},
		{of(tagOrC, older(1), yes), ""},
	} {
		p := noKeyOf(tc.tree, true)
		got := p.String()
		if p.k == 0 {
			got = ""
		} else if p.k > len(p.subs) {
			got = never
		}
		if got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.tree, got, tc.want)
		}
	}
}

// TestNoKeyWarningCountsAsBIP68: consensus counts the low 16 bits of older() and
// reads bit 22 for the unit. The card is read, whatever its other bits are.
func TestNoKeyWarningCountsAsBIP68(t *testing.T) {
	const blocks, seconds = " is 0 blocks after each coin confirms, so this lock is open at once.", " is 0 seconds after each coin confirms, so this lock is open at once."
	for _, tc := range []struct {
		older uint32
		says  string
	}{
		{1, "older(1) is 1 blocks after each coin confirms."},
		{65535, "older(65535) is 65535 blocks after each coin confirms."},
		{65536, "older(65536)" + blocks + " It has bits that BIP 68 does not count: 0x00010000."},
		{65537, "older(65537) is 1 blocks after each coin confirms. It has bits that BIP 68 does not count: 0x00010000."},
		{4194304, "older(4194304)" + seconds},
		{4194305, "older(4194305) is 512 seconds after each coin confirms."},
		{4194304 + 65536, "older(4259840)" + seconds + " It has bits that BIP 68 does not count: 0x00010000."},
		{1<<30 + 65535, "older(1073807359) is 65535 blocks after each coin confirms. It has bits that BIP 68 does not count: 0x40000000."},
	} {
		tree := tpWsh(tpPair(tagOrI, tpWrap(tagCheck, tpKey(tagPkK, 0)), tpLock(tagOlder, tc.older)))
		card, _ := depthCard(t, tree)
		got := NoKeyWarning(card)
		if len(got) != 3 || got[2] != tc.says {
			t.Errorf("older(%d):\n got %q\nwant %q", tc.older, got, tc.says)
		}
	}
}

// TestNoKeyWarningOfALockBesideAHash: the path needs the preimage too, so an
// open lock does not open it.
func TestNoKeyWarningOfALockBesideAHash(t *testing.T) {
	hash := node{tag: tagSha256, body: hash256Body{7}}
	for _, tc := range []struct {
		lock node
		says string
	}{
		{tpLock(tagOlder, 65536), "so this lock is open at once."},
		{tpLock(tagAfter, 1), "if the chain is already past height 1, this lock is open today."},
		{tpLock(tagAfter, 500_000_001), "once the chain's median time passes it, this lock is open."},
	} {
		both := tpPair(tagAndV, tpWrap(tagVerify, hash), tc.lock)
		card, _ := depthCard(t, tpWsh(tpPair(tagOrI, tpWrap(tagCheck, tpKey(tagPkK, 0)), both)))
		got := strings.Join(NoKeyWarning(card), " ")
		if !strings.Contains(got, tc.says) || strings.Contains(got, "path is open") {
			t.Errorf("got %q\nwant %q", got, tc.says)
		}
	}
}

// TestNoKeyWarningJudgesEveryCard: a path that nobody can spend, or a script over
// the limits, does not hide an open path beside it, and a card that the device
// cannot judge says so. No answer means that every path needs a signature.
func TestNoKeyWarningJudgesEveryCard(t *testing.T) {
	pk := tpWrap(tagCheck, tpKey(tagPkK, 0))
	v := func(n node) node { return tpWrap(tagVerify, n) }
	older := tpLock(tagOlder, 256)
	dead := tpPair(tagAndV, v(pk), tpEmpty(tagFalse))
	long := pk // over the 201 operations of a P2WSH script
	for i := range 110 {
		long = tpPair(tagAndV, v(tpLock(tagOlder, uint32(i+1))), long)
	}
	untyped := tpPair(tagAndV, pk, older) // no v: on the key
	leaves := func(a, b node) node { return tpTrLeaf(tpPair(tagTapTree, a, b)) }
	const open = "warning: this card can be spent with NO key when: older(256)."
	for _, tc := range []struct {
		name string
		tree node
		says string
	}{
		{"dead leaf first", leaves(dead, older), open},
		{"dead leaf last", leaves(older, dead), open},
		{"over the limits", tpWsh(tpPair(tagOrI, older, long)), open},
		{"dead alone", tpWsh(dead), nobodyCanSpend},
		{"untyped wsh", tpWsh(tpPair(tagOrI, older, untyped)), noKeyUnchecked},
		{"untyped leaf", leaves(older, untyped), noKeyUnchecked},
		{"untyped alone", tpWsh(untyped), noKeyUnchecked},
	} {
		card, _ := depthCard(t, tc.tree)
		got := NoKeyWarning(card)
		if tc.says == "" && got != nil || tc.says != "" && (len(got) == 0 || got[0] != tc.says) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.says)
		}
	}
	card, _ := depthCard(t, tpWsh(dead))
	for _, strs := range [][]string{nil, {"md1"}, card[:len(card)-1]} {
		if got := NoKeyWarning(strs); len(got) != 1 || got[0] != noKeyUnchecked {
			t.Errorf("%q: %q", strs, got)
		}
	}
}
