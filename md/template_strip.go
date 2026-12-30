package md

import "slices"

// ─── StripToTemplate (port of synthesize_template_descriptor, synthesize.rs:
// 1180-1212) ─────────────────────────────────────────────────────────────────
//
// StripToTemplate converts a DEVICE-BUILT full keyed wallet-policy md1 into the
// keyless template md1 by applying the toolkit's mutations IN PLACE on the
// freshly-decoded descriptor (M1: Reassemble returns a NEW descriptor per call,
// so the mutation is local — the caller passed wire strings, not a descriptor)
// and re-emitting via split().
//
// ITS OUTPUT AND THE TOOLKIT'S. `toolkit bundle --md1-form=template` is meant to
// write the same bytes. The released toolkit still leaves the paths off whatever
// they say; branch fix/restore-bip49-template of mnemonic-toolkit takes the rule
// below. testdata/template/origin_rule.tsv holds the cases both must agree on.
//
// Mutations (synthesize.rs:1182-1198):
//  1. tlv.pubkeys     = None  → pubkeys = nil, pubPresent = false
//  2. tlv.fingerprints = None → fingerprints = nil, fpPresent = false (C1: BOTH
//     the slice and the present-flag must clear, else writeTLVSection trips
//     errEmptyTLVEncode on a present-but-empty section, encode.go:271-273)
//  3. CONDITIONAL origin elision: the path-decl becomes a shared-empty path only
//     when canonicalOrigin(tree) is present AND every slot's declared path
//     equals it (a reader puts that path back). Otherwise KEEP every source
//     origin verbatim: a slot at another account, another network or another
//     purpose (BIP-87) would be read at the table's path, which is not its key's.
//     A non-canonical wrapper (general policy) needs them on the wire or decode
//     rejects with errMissingExplicitOrigin (the C1 regression). The header
//     divergent bit is recomputed on re-emit from the path-decl shape.
//     sh(wpkh) keeps its origins always, although its path is canonical (below).
//
// The supply path engraves a supplied template VERBATIM and does NOT call this
// — StripToTemplate is the DEVICE-BUILT leg only.
func StripToTemplate(md1Chunks []string) ([]string, error) {
	return stripToTemplate(md1Chunks, false)
}

// StripToTemplateWithFingerprints is StripToTemplate without mutation 2: the
// card still says which seed goes with which key. For one wallet, never for a
// template that is passed on.
func StripToTemplateWithFingerprints(md1Chunks []string) ([]string, error) {
	return stripToTemplate(md1Chunks, true)
}

func stripToTemplate(md1Chunks []string, keepFingerprints bool) ([]string, error) {
	d, err := Reassemble(md1Chunks)
	if err != nil {
		return nil, err
	}

	// Mutation 1 — null the pubkeys (keyless).
	d.tlv.pubkeys = nil
	d.tlv.pubPresent = false

	// Mutation 2 — null the fingerprints (C1: clear the present-flag too).
	if !keepFingerprints {
		d.tlv.fingerprints = nil
		d.tlv.fpPresent = false
	}

	// Mutation 3 — conditional origin elision: all slots or none.
	//
	// sh(wpkh) is the exception: its path is canonical and the device reads a
	// card without it, but keeps it on the card it writes. A path on steel can
	// be read by someone who does not have the table.
	standard, err := everyOriginIsCanonical(d)
	if err != nil {
		return nil, err
	}
	if standard && !isShWpkh(d.tree) {
		empty := originPath{}
		d.pathDecl.shared = &empty
		d.pathDecl.divergent = nil // header divergent bit recomputes on re-emit
	}
	// else: keep d.pathDecl as the source origins.

	// Re-emit the keyless template via the shape-general split() (encodePayload-
	// backed) — the same chunker the encoders use.
	return split(d)
}

// everyOriginIsCanonical reports whether the wrapper has a canonical origin and
// every slot declares exactly that path.
func everyOriginIsCanonical(d *descriptor) (bool, error) {
	canon, ok := canonicalOrigin(d.tree)
	if !ok {
		return false, nil
	}
	for idx := uint8(0); idx < d.n; idx++ {
		declared, err := resolveOriginRaw(d, idx)
		if err != nil {
			return false, err
		}
		if !slices.Equal(declared.components, canon.components) {
			return false, nil
		}
	}
	return true, nil
}

// TapTreeDepthChunks reports the taproot script-tree branch DEPTH of a (chunked)
// md1, counting nested TapTree branch nodes along the deepest path:
//   - 0 = not taproot, a key-path-only tr (no tree), OR a single-leaf tree
//   - 1 = a single {A,B} branch (one branch level)
//   - ≥2 = a NESTED taptree (e.g. {{A,B},C}) — the DD6 EXPERIMENTAL gate
//
// The fork's wire codec encodes any depth (no taptree-depth refusal); the
// experimental framing is about off-device recovery via shipped rust-miniscript
// (PR #953), not the on-device encode.
func TapTreeDepthChunks(strs []string) (int, error) {
	d, err := Reassemble(strs)
	if err != nil {
		return 0, err
	}
	if d.tree.tag != tagTr {
		return 0, nil
	}
	b, ok := d.tree.body.(trBody)
	if !ok || b.tree == nil {
		return 0, nil // key-path-only taproot
	}
	return tapBranchDepth(*b.tree), nil
}

// tapBranchDepth returns the nesting depth of tagTapTree BRANCH nodes: a script
// leaf = 0, a single {A,B} branch = 1, a nested {{A,B},C} = 2. The tr root that
// has any script tree is at least depth 1 (a bare-leaf tree).
func tapBranchDepth(root node) int {
	// An explicit stack (review r3 I-P1): the depth of n's deepest TapTree
	// chain is its branch nesting, counted from 1 at root. A child that is
	// not a TapTree (a leaf) or a TapTree whose body is not childrenBody adds
	// no level of its own, as in the recursion.
	type item struct {
		n     node
		level int // TapTree nodes above n, n's own not counted
	}
	deepest := 0
	work := []item{{root, 0}}
	for len(work) > 0 {
		it := work[len(work)-1]
		work = work[:len(work)-1]
		if it.n.tag != tagTapTree {
			continue
		}
		cb, ok := it.n.body.(childrenBody)
		if !ok {
			continue
		}
		if it.level+1 > deepest {
			deepest = it.level + 1
		}
		for _, c := range cb.children {
			work = append(work, item{c, it.level + 1})
		}
	}
	return deepest
}
