package md

import "testing"

// A TapTree branch belongs only to the script tree of a tr(). Under wsh, sh or
// a miniscript operator it is not a descriptor; md-codec refuses it
// (validate_tap_tree_placement) and so does the port. Every string has a right
// checksum; the first two came from one changed symbol of a real card (stress test of
// 2026-12-23, lens 1). Keyless templates, no key material.
func TestTapTreeOutsideTrIsRefused(t *testing.T) {
	const want = "md: tap-tree branch outside a tr script tree"
	for _, s := range []string{
		"md1pqjtvyyy4qqxpp2v62rvqq7sjqrqskvzjjteynhpvvv",
		"md1pg3l40veppq0atmxgggel40vepp9gqpsfs2r9xd99cqqqqzgyg548qqqqqjqx2z9r7cfrkzjv",
		// Made with encodeMD1String, both below a tr script tree: a branch
		// under and_v in a leaf, and a branch under thresh.
		"md1pgfl40veprs874anyyw8qqxq6nxnpg9xz5c2shsn6z9ddu5k7wedyychpem65vjs56",
		"md1pgfl40veprs874anyyw8qqxq66qqznpgv9gtcfapzkk72t08vkj4j30hsenm08wu",
	} {
		_, err := Decode(s)
		if err == nil {
			t.Errorf("%s: read, want %q", s, want)
			continue
		}
		if err.Error() != want {
			t.Errorf("%s: %q, want %q", s, err.Error(), want)
		}
	}
}

// Control: a tr() whose script tree has a branch is still read.
func TestTapTreeInsideTrIsStillRead(t *testing.T) {
	const s = "md1pgfl40veprs874anyyw8qqxq699zv62hqqqrx4qz7z0gg44hjjmem95swp2mkj2hr43tx"
	if _, err := Decode(s); err != nil {
		t.Fatalf("%s: %v", s, err)
	}
}
