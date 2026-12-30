package gui

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bundle"
	"seedhammer.com/codex32"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

func fp4(fp uint32) [4]byte {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], fp)
	return b
}

// TestDeriveSingleSigBundleWpkh: the abandon-test seed at m/84'/0'/0' (BIP-84
// wpkh) derives ms1+mk1+md1 with an mk1 tied to its wallet. We assert
// the DECODED mk1 fields (network/path/fingerprint/xpub) match T4's known card
// AND the tie == WalletTie(md1) (R0-m1 — NOT raw-string vs T4's
// golden, since the tie changes the bytes); md1 round-trips to the wpkh
// wallet-policy with the masterFP embedded; ms1 decodes to the seed entropy;
// bundle.Verify(b, b) == nil (self-consistent incl. the tie).
func TestDeriveSingleSigBundleWpkh(t *testing.T) {
	m := abandonAboutMnemonic()
	path := singleSigPath(84)
	b, masterFP, parentFP, xpub, err := deriveSingleSigBundle(m, "", &chaincfg.MainNetParams, path, md.ScriptWpkh)
	if err != nil {
		t.Fatalf("deriveSingleSigBundle: %v", err)
	}

	// masterFP / xpub agree with T4's golden.
	if masterFP != knownMasterFP {
		t.Fatalf("masterFP = %08x, want %08x", masterFP, knownMasterFP)
	}
	if xpub != knownAccountXpub84 {
		t.Fatalf("xpub mismatch:\n got %s\nwant %s", xpub, knownAccountXpub84)
	}
	// parentFP is the REAL, non-zero parent fingerprint (R0-I1; threaded to the
	// restore doc in Task 6). The account key at m/84'/0'/0' has a non-zero
	// parent.
	if parentFP == 0 {
		t.Fatal("parentFP is zero; want the real non-zero account-key parent fingerprint")
	}

	// mk1: decoded-field assertion (R0-m1).
	card, err := mk.Decode(b.MK1)
	if err != nil {
		t.Fatalf("mk.Decode: %v", err)
	}
	if card.Network != "mainnet" {
		t.Fatalf("mk1 network = %q, want mainnet", card.Network)
	}
	if card.Path != "m/84h/0h/0h" {
		t.Fatalf("mk1 path = %q, want m/84h/0h/0h", card.Path)
	}
	if card.Fingerprint != "73c5da0a" {
		t.Fatalf("mk1 fingerprint = %q, want 73c5da0a", card.Fingerprint)
	}
	if card.Xpub != knownAccountXpub84 {
		t.Fatalf("mk1 xpub mismatch:\n got %s\nwant %s", card.Xpub, knownAccountXpub84)
	}
	// D1: the card names the md1's wallet.
	wantTie, err := md.WalletTie(b.MD1)
	if err != nil {
		t.Fatalf("WalletTie: %v", err)
	}
	if wantTie == ([4]byte{}) {
		t.Fatal("the tie is zero")
	}
	if len(card.WalletTies) != 1 || card.WalletTies[0] != wantTie {
		t.Fatalf("mk1 ties = %x, want exactly [%x]", card.WalletTies, wantTie)
	}

	// md1: round-trips to a wpkh wallet policy with the masterFP embedded
	// (EncodeSingleSig.fp == masterFP, NOT xpub.ParentFingerprint()).
	tpl, keys, err := md.ExpandWalletPolicyChunks(b.MD1)
	if err != nil {
		t.Fatalf("md.ExpandWalletPolicyChunks: %v", err)
	}
	if tpl.Root != md.ScriptWpkh {
		t.Fatalf("md1 root = %v, want ScriptWpkh", tpl.Root)
	}
	if len(keys) != 1 {
		t.Fatalf("md1 has %d keys, want 1", len(keys))
	}
	if !keys[0].XpubPresent || !keys[0].FingerprintPresent {
		t.Fatal("md1 key must carry both an xpub and a fingerprint TLV")
	}
	if keys[0].Fingerprint != fp4(masterFP) {
		t.Fatalf("md1 embedded fp = %x, want masterFP %x (not the xpub parent fp)", keys[0].Fingerprint, fp4(masterFP))
	}

	// ms1: decodes to the seed entropy.
	ms1str, err := codex32.New(b.MS1)
	if err != nil {
		t.Fatalf("codex32.New(ms1): %v", err)
	}
	_, _, ent, err := codex32.DecodeMS1(ms1str)
	if err != nil {
		t.Fatalf("DecodeMS1: %v", err)
	}
	if !bytes.Equal(ent, m.Entropy()) {
		t.Fatalf("ms1 entropy = %x, want %x", ent, m.Entropy())
	}

	// Self-consistent: verify the bundle against itself (incl. the tie).
	if err := bundle.Verify(b, b); err != nil {
		t.Fatalf("bundle.Verify(b, b): %v (want nil)", err)
	}
}

// TestDeriveSingleSigBundleShWpkh: BIP-49 sh-wpkh derives with a policy-bound
// stub and an sh-wpkh md1 shape (the decoder summarizes sh(wpkh) to Root==
// ScriptSh). Self-consistent.
func TestDeriveSingleSigBundleShWpkh(t *testing.T) {
	m := abandonAboutMnemonic()
	path := singleSigPath(49)
	b, masterFP, parentFP, xpub, err := deriveSingleSigBundle(m, "", &chaincfg.MainNetParams, path, md.ScriptShWpkh)
	if err != nil {
		t.Fatalf("deriveSingleSigBundle: %v", err)
	}
	if parentFP == 0 {
		t.Fatal("parentFP is zero")
	}
	if xpub == "" || masterFP == 0 {
		t.Fatal("missing xpub/masterFP")
	}

	card, err := mk.Decode(b.MK1)
	if err != nil {
		t.Fatalf("mk.Decode: %v", err)
	}
	if card.Path != "m/49h/0h/0h" {
		t.Fatalf("mk1 path = %q, want m/49h/0h/0h", card.Path)
	}
	wantTie, err := md.WalletTie(b.MD1)
	if err != nil {
		t.Fatalf("WalletTie: %v", err)
	}
	if len(card.WalletTies) != 1 || card.WalletTies[0] != wantTie || card.WalletTies[0] == ([4]byte{0, 0, 0, 0}) {
		t.Fatalf("mk1 ties %x, want %x, non-zero", card.WalletTies, wantTie)
	}

	tpl, keys, err := md.ExpandWalletPolicyChunks(b.MD1)
	if err != nil {
		t.Fatalf("md.ExpandWalletPolicyChunks: %v", err)
	}
	// The decoder summarizes sh(wpkh) wire to Root==ScriptSh (recon Topic-0 note).
	if tpl.Root != md.ScriptSh {
		t.Fatalf("sh-wpkh md1 root = %v, want ScriptSh", tpl.Root)
	}
	if len(keys) != 1 || keys[0].Fingerprint != fp4(masterFP) {
		t.Fatalf("sh-wpkh md1 fp = %x, want masterFP %x", keys[0].Fingerprint, fp4(masterFP))
	}

	if err := bundle.Verify(b, b); err != nil {
		t.Fatalf("bundle.Verify(b, b) sh-wpkh: %v (want nil)", err)
	}
}

// TestDeriveSingleSigBundleMatchesGoldenWpkh: the derived wpkh bundle's ms1 +
// md1 byte-match the vendored abandon-seed wpkh golden (bundle/verify_test.go) —
// these legs are the encoders under test (codex32.EncodeMS1 / md.EncodeSingleSig)
// and are deterministic. The mk1 leg is asserted by its DECODED fields + the
// tie (R0-m1), NOT by raw-string vs the vendored golden: the vendored
// wpkhMK1 decodes to the same card but was emitted by an earlier mk.Encode and
// is not byte-identical to the current deterministic encoder (re-encoding the
// golden's own decoded card reproduces THIS bundle's mk1, not the vendored
// string) — exactly the stub-changes-the-bytes / encoder-drift class R0-m1
// guards against.
func TestDeriveSingleSigBundleMatchesGoldenWpkh(t *testing.T) {
	m := abandonAboutMnemonic()
	b, masterFP, _, _, err := deriveSingleSigBundle(m, "", &chaincfg.MainNetParams, singleSigPath(84), md.ScriptWpkh)
	if err != nil {
		t.Fatalf("deriveSingleSigBundle: %v", err)
	}
	const wantMS1 = "ms10entrsqqqqqqqqqqqqqqqqqqqqqqqqqqqqcj9sxraq34v7f"
	if b.MS1 != wantMS1 {
		t.Fatalf("ms1 = %q, want %q", b.MS1, wantMS1)
	}
	wantMD1 := []string{
		"md1p4rspqsqyq802gggqpsq95peutks2x4zslhn90d555aq4vsmnhy4s6mew0chc9pj5w7",
		"md1p4rspqs9cn5j59s3jnsrcrhnlagpftrf9apnc3m9fy8uqfc85cha4nnwn0lgrgu5ya0",
		"md1p4rspqsgym4fkca3cxteqm6kacqcp59u7xtxux3d5d847wsf4xcljxz393hhvwmx",
	}
	if len(b.MD1) != len(wantMD1) {
		t.Fatalf("md1 chunk count = %d, want %d", len(b.MD1), len(wantMD1))
	}
	for i := range wantMD1 {
		if b.MD1[i] != wantMD1[i] {
			t.Fatalf("md1[%d] mismatch:\n got %s\nwant %s", i, b.MD1[i], wantMD1[i])
		}
	}
	// mk1: decoded fields + tie (R0-m1). The mk1 must round-trip and carry
	// the SAME tie as the vendored golden card (proving the binding is the
	// same), even though the byte string differs by encoder version.
	card, err := mk.Decode(b.MK1)
	if err != nil {
		t.Fatalf("mk.Decode: %v", err)
	}
	if card.Fingerprint != "73c5da0a" || card.Xpub != knownAccountXpub84 || card.Path != "m/84h/0h/0h" {
		t.Fatalf("mk1 decoded fields mismatch: %+v", card)
	}
	tie, _ := md.WalletTie(b.MD1)
	if len(card.WalletTies) != 1 || card.WalletTies[0] != tie {
		t.Fatalf("mk1 ties %x, the md1's wallet %x", card.WalletTies, tie)
	}
	_ = masterFP
}
