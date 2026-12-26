package sysw

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip32"
	"seedhammer.com/nonstandard"
)

// walletFileKeyAt is the fingerprint and the testnet xpub at path of one of a few
// fixed test persons.
func walletFileKeyAt(t *testing.T, person byte, path string) (fp, xpub string) {
	t.Helper()
	seed := sha256.Sum256([]byte{'k', 'e', 'y', 's', person})
	k, err := hdkeychain.NewMaster(seed[:], &chaincfg.TestNet3Params)
	if err != nil {
		t.Fatal(err)
	}
	p, err := bip32.ParsePath(path)
	if err != nil {
		t.Fatal(err)
	}
	var master uint32
	for i, c := range p {
		if k, err = k.Derive(c); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			// The parent fingerprint of a first child is the master's.
			master = k.ParentFingerprint()
		}
	}
	pub, err := k.Neuter()
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%08x", master), pub.String()
}

// TestWalletFileKeyIdentity: one person may hold both keys of a wallet, one key
// may not hold two seats.
func TestWalletFileKeyIdentity(t *testing.T) {
	const (
		account0 = "m/48'/1'/0'/2'"
		account1 = "m/48'/1'/1'/2'"
	)
	fp, x0 := walletFileKeyAt(t, 1, account0)
	_, x1 := walletFileKeyAt(t, 1, account1)
	other, y := walletFileKeyAt(t, 2, account0)
	two := func(lines ...string) string {
		return strings.Join(append([]string{"Name: w", "Policy: 2 of 2", "Format: P2WSH"}, lines...), "\n") + "\n"
	}
	at := func(path string) string { return "Derivation: " + path }
	key := func(fp, xpub string) string { return fp + ": " + xpub }
	for _, tc := range []struct {
		name string
		file string
		want Refusal
	}{
		{"one person, two accounts", two(at(account0), key(fp, x0), at(account1), key(fp, x1)), Admitted},
		// One fingerprint and one path are one key, so the file is wrong.
		{"one person, two keys under one path line", two(at(account0), key(fp, x0), key(fp, x1)), RefusedKeyIdentity},
		{"the same key twice", two(at(account0), key(fp, x0), key(fp, x0)), RefusedKeyIdentity},
		{"the same key twice, each after its path", two(at(account0), key(fp, x0), at(account0), key(fp, x0)), RefusedKeyIdentity},
		{"the same key at two paths", two(at(account0), key(fp, x0), at(account1), key(fp, x0)), RefusedKeyIdentity},
		{"the same key under two fingerprints", two(at(account0), key(fp, x0), key(other, x0)), RefusedKeyIdentity},
		{"two persons", two(at(account0), key(fp, x0), key(other, y)), Admitted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := nonstandard.OutputDescriptor([]byte(tc.file))
			if err != nil {
				t.Fatalf("%v\n%s", err, tc.file)
			}
			if got := AdmitDescriptor(d); got != tc.want {
				t.Errorf("AdmitDescriptor = %v, want %v\n%s", got, tc.want, tc.file)
			}
		})
	}
}

// TestWalletFileWithoutAPathIsRefusedByName: keys with a fingerprint and no
// Derivation line before them are read, so that the scan door can say what the
// file lacks.
func TestWalletFileWithoutAPathIsRefusedByName(t *testing.T) {
	fp, x := walletFileKeyAt(t, 1, "m/48'/1'/0'/2'")
	other, y := walletFileKeyAt(t, 2, "m/48'/1'/0'/2'")
	file := "Name: w\nPolicy: 2 of 2\nFormat: P2WSH\n" + fp + ": " + x + "\n" + other + ": " + y + "\n"
	d, err := nonstandard.OutputDescriptor([]byte(file))
	if err != nil {
		t.Fatal(err)
	}
	if got := AdmitDescriptor(d); got != RefusedOrigin {
		t.Errorf("AdmitDescriptor = %v, want %v", got, RefusedOrigin)
	}
}
