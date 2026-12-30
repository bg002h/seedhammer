package gui

import (
	"seedhammer.com/bip380"
	"seedhammer.com/md"
)

// expandStatus is the outcome of projecting an expanded md1 wallet-policy onto a
// *bip380.Descriptor.
type expandStatus int

const (
	// expandOK: a *bip380.Descriptor was built and is safe to display + verify.
	expandOK expandStatus = iota
	// expandTemplateOnly: the md1 carries no xpubs (D3) — show the template
	// read-only; no descriptor, no address-verify.
	expandTemplateOnly
	// expandUnsupported: a faithfully-expressible bip380 descriptor cannot be
	// built (unsorted multi / multi_a / sortedmulti_a / taptree / complex, D2;
	// or a hardened wildcard / hardened multipath alt / exotic range, D5/R0-I2).
	// Display-only; NEVER build a descriptor or verify an address.
	expandUnsupported
)

// expandedToDescriptor projects a decoded md1 Template + its per-@N expansion
// onto a *bip380.Descriptor, applying the faithful-or-refuse policy (D2) and
// the locked decisions D1 (the network is walletNetwork's), D3 (no-pubkeys → template-only),
// D5/R0-I2 (hardened/exotic use-site → unsupported), R0-C2 (sh nesting
// discriminant). On expandTemplateOnly / expandUnsupported it returns a nil
// descriptor — the caller must NOT verify an address.
func expandedToDescriptor(tpl md.Template, keys []md.ExpandedKey) (*bip380.Descriptor, expandStatus) {
	// Map the renderable shape → (Script, MultisigType). A non-expressible
	// shape (unsorted multi, multi_a, sortedmulti_a, taptree, complex) refuses
	// here, BEFORE any xpub work (D2).
	script, msType, ok := scriptForTemplate(tpl)
	if !ok {
		return nil, expandUnsupported
	}

	// D3: no xpubs to expand → template-only (no descriptor / no verify).
	if len(keys) == 0 {
		return nil, expandTemplateOnly
	}
	for _, k := range keys {
		if !k.XpubPresent {
			return nil, expandTemplateOnly
		}
	}

	bkeys, kok := expandedKeysToBip380(keys)
	if !kok {
		return nil, expandUnsupported
	}

	// F-531: ONE KEY PER SEAT, OR REFUSE. bkeys holds one key per @N SLOT;
	// tpl.M counts the multisig's SEATS. They are equal for every policy this
	// projection can express faithfully, and where they differ the card seats
	// one slot more than once -- wsh(sortedmulti(1,@0,@0,@1)) is M=3 over N=2.
	//
	// THE OLD CODE BUILT THAT ANYWAY: a two-key sortedmulti carrying K=1, which
	// is a 1-of-2. A different script, a different hash, a different address --
	// shown under a screen labelled "P2WSH 1-of-3 multisig (sorted)". Measured
	// against Bitcoin Core 25.0.0, the projected address is Core's answer for
	// the two-seat descriptor, exactly; it was not approximately right.
	//
	// REFUSING IS THE FAITHFUL-OR-REFUSE CONTRACT (D2) this function opens with,
	// applied to the one case that had slipped through it. A *bip380.Descriptor
	// COULD carry the repeat -- Keys is a list, and repeating the entry derives
	// Core's address for the faithful script; that was measured too. It is
	// refused rather than repaired because the operator's standing ruling
	// (2026-08-30) is that md does not support BIP-388-forbidden wallets, and
	// because a second route that derives the same shape a second way is the
	// hazard expandedKeysToBip380's own comment was extracted to prevent.
	//
	// SCOPED TO THE MULTISIG ARM. Singlesig leaves tpl.M at 0 with exactly one
	// key, and a single key slot cannot repeat.
	if repeatsASeat(tpl, keys) {
		return nil, expandUnsupported
	}

	desc := &bip380.Descriptor{
		Script:    script,
		Type:      msType,
		Threshold: tpl.K, // 0 for singlesig (unused by address derivation).
		Keys:      bkeys,
	}
	return desc, expandOK
}

// repeatsASeat reports whether a multisig policy seats one key slot more than
// once -- wsh(sortedmulti(1,@0,@0,@1)) is M=3 seats over N=2 slots.
//
// IT COUNTS RATHER THAN WALKING, and it is exact because the decoder demands
// it: validatePlaceholderUsage (md/md.go:905-921) refuses a payload in which
// any @i is unreferenced, so for a TOP-LEVEL multi every slot appears at least
// once among the seats. Seats == slots therefore means each appears exactly
// once, and seats > slots means one of them repeats. There is no third case.
//
// md.DuplicateKeySlot answers the same question over the decoded TREE and is
// what the screens use. This one exists because the two callers here hold a
// Template and a key list and no chunks -- multisigRestoreLines is handed an
// already-decoded policy on purpose (t6b-M2, so the card is not re-expanded
// per screen) -- and re-decoding to ask a question arithmetic already answers
// would be the more fragile of the two.
func repeatsASeat(tpl md.Template, keys []md.ExpandedKey) bool {
	switch tpl.Policy {
	case md.PolicySortedMulti, md.PolicyMulti:
		return tpl.M != len(keys)
	}
	return false
}

// expandedKeysToBip380 translates the per-@N expansion into the `bip380.Key`s
// the address layer derives from, or reports !ok for a use-site this device
// will not derive.
//
// EXTRACTED so that the two address routes share ONE use-site translation. The
// flat-descriptor route (expandedToDescriptor, above) and the complex-policy
// route (complexAddressSource, policy_address.go) both need it, and package
// `address` documents the hazard exactly: "a use-site applied twice or not at
// all is a wrong address". A second copy of this loop is how that happens —
// silently, with a plausible address as the only symptom.
//
// The !ok cases are a hardened wildcard, a hardened multipath alternative, or
// an exotic range (D5, R0-I2). They are rejected HERE, before any derivation,
// so the shape fails display-only rather than late at verify against an address
// that is wrong.
func expandedKeysToBip380(keys []md.ExpandedKey) ([]bip380.Key, bool) {
	bkeys := make([]bip380.Key, 0, len(keys))
	network := keysNetwork(keys)
	for _, k := range keys {
		children, cok := useSiteToChildren(k.UseSite)
		if !cok {
			return nil, false
		}
		bkeys = append(bkeys, bip380.Key{
			Network:           network,
			MasterFingerprint: fpFromBytes(k.Fingerprint),
			ZeroOrigin:        k.FingerprintPresent && k.Fingerprint == [4]byte{},
			DerivationPath:    k.OriginPath, // bip32.Path, in-band hardening (R0-I2).
			Children:          children,
			KeyData:           append([]byte(nil), k.Xpub[32:65]...), // compressed pubkey.
			ChainCode:         append([]byte(nil), k.Xpub[0:32]...),  // 32-byte chain code.
			ParentFingerprint: fpFromBytes(k.ParentFingerprint),
		})
	}
	return bkeys, true
}

// scriptForTemplate maps the renderable Template shape to a bip380 Script +
// MultisigType, or reports !ok for a non-bip380-expressible shape (D2, R0-C2).
//
// THE ARGUMENT F-530 RESTS ON LIVES HERE (review of F-514), and F-531 changed
// it. The expandOK address route -- descriptorFlow -> DescriptorScreen.Confirm
// -> descriptorAddressFlow -- carries no duplicate-key warning. That used to be
// tolerable on the narrower ground that this function admits exactly two
// policies:
//
//	PolicySingle       one key slot, which cannot repeat
//	PolicySortedMulti  a top-level sortedmulti, so any repeat is
//	                   md.DuplicateFewerKeys, never DuplicateRefusedByCore
//
// It is now tolerable on a stronger one: expandedToDescriptor refuses a
// repeated seat outright (repeatsASeat), so an md1 reaching expandOK carries NO
// duplicate of any kind, and descriptorAddressFlow cannot be shown one.
//
// WHAT THAT LEAVES OF F-530, exactly: the caller that arrives with a SCANNED
// descriptor and no md1 behind it. No Template, so repeatsASeat never runs and
// the rule expressed over chunks cannot reach it either -- which is why F-530's
// remedy has to be the rule over a *bip380.Descriptor, and why closing the two
// md1-bearing callers instead would leave the one that matters silent under a
// suite that looks complete.
//
// THE DAY THIS GROWS AN ARM for plain multi, or for any miniscript shape, the
// duplicate question reopens for every md1 too. TestScriptForTemplateAdmitsOnlyTwo
// pins the admitted set so the change cannot pass unnoticed.
func scriptForTemplate(tpl md.Template) (bip380.Script, bip380.MultisigType, bool) {
	if !tpl.Renderable {
		return 0, 0, false
	}
	switch tpl.Policy {
	case md.PolicySingle:
		switch tpl.Root {
		case md.ScriptWpkh:
			return bip380.P2WPKH, bip380.Singlesig, true
		case md.ScriptPkh:
			return bip380.P2PKH, bip380.Singlesig, true
		case md.ScriptTr:
			return bip380.P2TR, bip380.Singlesig, true
		case md.ScriptSh:
			// sh(wpkh) — BIP-49 P2SH-P2WPKH single-sig. Keyed on the InnerWpkh
			// discriminant, symmetric with the InnerWsh sorted-multi sh arm below.
			// Disjoint from PolicySortedMulti, so it can never collide with the
			// P2SH_P2WSH / bare-P2SH multisig arms.
			if tpl.InnerWpkh {
				return bip380.P2SH_P2WPKH, bip380.Singlesig, true
			}
		}
	case md.PolicySortedMulti:
		switch tpl.Root {
		case md.ScriptWsh:
			return bip380.P2WSH, bip380.SortedMulti, true
		case md.ScriptSh:
			// R0-C2: the nesting discriminant decides. sh(wsh(sortedmulti)) is a
			// nested-segwit P2SH_P2WSH; a bare sh(sortedmulti) is a legacy P2SH.
			// They hash to DIFFERENT addresses — never collapse to one.
			if tpl.InnerWsh {
				return bip380.P2SH_P2WSH, bip380.SortedMulti, true
			}
			return bip380.P2SH, bip380.SortedMulti, true
		}
	}
	// Unsorted multi / multi_a / sortedmulti_a / taptree / any other shape:
	// not bip380-expressible (D2) — display-only, never verified.
	return 0, 0, false
}

// useSiteToChildren maps a resolved use-site to a []bip380.Derivation
// (mirroring to_miniscript.rs:116-131): <a;b>/* → [RangeDerivation{a,b},
// WildcardDerivation]; bare * → [WildcardDerivation]. Reports !ok for a
// hardened wildcard, a hardened multipath alt (D5), or a multipath whose range
// is not exactly <a;b> with b==a+1 (R0-I2 — address.derivePubKey supports only
// End==Index+1, address/address.go:196-198).
func useSiteToChildren(us md.UseSite) ([]bip380.Derivation, bool) {
	if us.WildcardHardened {
		return nil, false // D5: hardened trailing wildcard.
	}
	if !us.HasMultipath {
		// Bare * — a single trailing wildcard. address.derivePubKey defaults to
		// <0;1>/* only when Children is EMPTY, so be explicit here.
		return []bip380.Derivation{{Type: bip380.WildcardDerivation}}, true
	}
	// A standard <a;b>/* multipath: exactly two alts, neither hardened, b==a+1.
	if len(us.Multipath) != 2 {
		return nil, false // exotic alt-count (≠2) — not address-supported.
	}
	if us.Multipath[0].Hardened || us.Multipath[1].Hardened {
		return nil, false // D5: hardened multipath alt.
	}
	idx := us.Multipath[0].Value
	end := us.Multipath[1].Value
	if end != idx+1 {
		return nil, false // R0-I2: address.derivePubKey only supports End==Index+1.
	}
	return []bip380.Derivation{
		{Type: bip380.RangeDerivation, Index: idx, End: end},
		{Type: bip380.WildcardDerivation},
	}, true
}

// fpFromBytes packs a 4-byte big-endian master fingerprint into the uint32 that
// bip380.Key.MasterFingerprint expects.
func fpFromBytes(fp [4]byte) uint32 {
	return uint32(fp[0])<<24 | uint32(fp[1])<<16 | uint32(fp[2])<<8 | uint32(fp[3])
}
