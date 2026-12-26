package nonstandard

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip32"
	"seedhammer.com/bip380"
)

// Wallet files whose keys stand at their own paths. Coldcard's reader applies a
// Derivation line to the keys after it (firmware shared/multisig.py, from_simple_text);
// BlueWallet writes the path of one key as a `# derivation:` comment before it
// (class/wallets/multisig-hd-wallet.ts, getSecret).

// pathKey is the line `fingerprint: xpub` of the test person at path.
func pathKey(t *testing.T, person byte, path string) string {
	t.Helper()
	fp, xpub := pathXpub(t, person, path)
	return fmt.Sprintf("%08x: %s", fp, xpub)
}

func pathXpub(t *testing.T, person byte, path string) (uint32, string) {
	t.Helper()
	seed := sha256.Sum256([]byte{'w', 'a', 'l', 'l', 'e', 't', person})
	k, err := hdkeychain.NewMaster(seed[:], &chaincfg.TestNet3Params)
	if err != nil {
		t.Fatal(err)
	}
	p, err := bip32.ParsePath(path)
	if err != nil {
		t.Fatal(err)
	}
	var fp uint32
	for i, c := range p {
		if k, err = k.Derive(c); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			// The first child's parent fingerprint is the master's.
			fp = k.ParentFingerprint()
		}
	}
	pub, err := k.Neuter()
	if err != nil {
		t.Fatal(err)
	}
	return fp, pub.String()
}

const (
	pathA = "m/48'/1'/0'/2'"
	pathB = "m/48'/1'/1'/2'"
	pathC = "m/48'/1'/7'/2'"
)

func walletFile(lines ...string) string {
	return strings.Join(lines, "\n") + "\n"
}

// originsOf is what stands in front of each key: its path.
func originsOf(d *bip380.Descriptor) []string {
	var out []string
	for _, k := range d.Keys {
		out = append(out, "m"+k.DerivationPath.Encode())
	}
	return out
}

func hPaths(paths ...string) []string {
	for i := range paths {
		paths[i] = strings.ReplaceAll(paths[i], "'", "h")
	}
	return paths
}

func TestWalletFileKeysAtTheirOwnPaths(t *testing.T) {
	head := []string{"Name: w", "Policy: 2 of 3", "Format: P2WSH"}
	with := func(lines ...string) string { return walletFile(append(slices.Clone(head), lines...)...) }
	a := pathKey(t, 1, pathA)
	b := pathKey(t, 2, pathB)
	c := pathKey(t, 3, pathC)
	a2 := pathKey(t, 1, pathB) // the person of a, another account
	for _, tc := range []struct {
		name  string
		file  string
		paths []string
	}{
		{"a Derivation line before each key", with("Derivation: "+pathA, a, "Derivation: "+pathB, b, "Derivation: "+pathC, c),
			hPaths(pathA, pathB, pathC)},
		{"a Derivation line counts until the next one", with("Derivation: "+pathB, a2, b, "Derivation: "+pathC, c),
			hPaths(pathB, pathB, pathC)},
		{"one fingerprint on two xpubs", with("Derivation: "+pathA, a, "Derivation: "+pathB, a2, "Derivation: "+pathC, c),
			hPaths(pathA, pathB, pathC)},
		{"a derivation comment before each key", with("# derivation: "+pathA, a, "# derivation: "+pathB, b, "# derivation: "+pathC, c),
			hPaths(pathA, pathB, pathC)},
		{"a derivation comment after the keys of the header", with("Derivation: "+pathA, a, "# derivation: "+pathB, b, "# derivation: "+pathC, c),
			hPaths(pathA, pathB, pathC)},
		{"a derivation comment that says what the header says", with("Derivation: "+pathA, "# derivation: "+pathA, a, pathKey(t, 2, pathA), pathKey(t, 3, pathA)),
			hPaths(pathA, pathA, pathA)},
		{"another comment is no path", with("Derivation: "+pathA, "# Derivation: "+pathB, a, pathKey(t, 2, pathA), pathKey(t, 3, pathA)),
			hPaths(pathA, pathA, pathA)},
	} {
		d, err := OutputDescriptor([]byte(tc.file))
		if err != nil {
			t.Errorf("%s: refused: %v", tc.name, err)
			continue
		}
		if got := originsOf(d); !slices.Equal(got, tc.paths) {
			t.Errorf("%s: paths %v, want %v", tc.name, got, tc.paths)
		}
	}
}

func TestWalletFileDoubtIsRefused(t *testing.T) {
	a := pathKey(t, 1, pathA)
	b := pathKey(t, 2, pathA)
	c := pathKey(t, 3, pathA)
	bAtB := pathKey(t, 2, pathB)
	head := []string{"Name: w", "Policy: 2 of 3", "Format: P2WSH"}
	with := func(lines ...string) string { return walletFile(append(slices.Clone(head), lines...)...) }
	// One key of depth 1, as BIP 45 has it.
	fp1, x1 := pathXpub(t, 1, "m/45'")
	depth1 := func(fp uint32, path string) string {
		return walletFile("Name: w", "Policy: 1 of 1", "Format: P2SH", "Derivation: "+path, fmt.Sprintf("%08x: %s", fp, x1))
	}
	_, xa := pathXpub(t, 1, pathA)
	for _, tc := range []struct{ name, file string }{
		{"a path of another depth than the xpub", with("Derivation: m/48'/1'/0'", a, b, c)},
		{"one key of another depth", with("Derivation: "+pathA, a, b, "Derivation: m/48'/1'/0'/2'/0", c)},
		{"a zero fingerprint before any Derivation line", with("00000000: "+xa, "Derivation: "+pathA, b, c)},
		{"a zero fingerprint and no Derivation line", with("00000000: "+xa, b, c)},
		{"depth 1 with another fingerprint", depth1(fp1^1, "m/45'")},
		{"depth 1 with another child number", depth1(fp1, "m/46'")},
		{"a derivation comment, then a key without one", with("Derivation: "+pathA, "# derivation: "+pathB, bAtB, a, c)},
		{"two derivation comments before one key", with("# derivation: "+pathA, "# derivation: "+pathB, bAtB, "# derivation: "+pathA, a, "# derivation: "+pathA, c)},
		{"a Derivation line between a comment and its key", with("# derivation: "+pathB, "Derivation: "+pathA, bAtB, a, c)},
		{"a derivation comment that is no path", with("Derivation: "+pathA, "# derivation: see below", a, b, c)},
		{"two Policy lines that differ", with("Derivation: "+pathA, "Policy: 3 of 3", a, b, c)},
		{"two Format lines that differ", with("Derivation: "+pathA, "Format: P2SH", a, b, c)},
		{"too few keys", with("Derivation: "+pathA, a, b)},
		{"too many keys", with("Derivation: "+pathA, a, b, c, pathKey(t, 4, pathA))},
		{"a key line written twice", with("Derivation: "+pathA, a, a, b, c)},
	} {
		if d, err := OutputDescriptor([]byte(tc.file)); err == nil {
			t.Errorf("%s: read, paths %v", tc.name, originsOf(d))
		}
	}
	for _, tc := range []struct {
		name string
		fp   uint32
	}{{"depth 1 with its own fingerprint", fp1}, {"depth 1 with no fingerprint", 0}} {
		if _, err := OutputDescriptor([]byte(depth1(tc.fp, "m/45'"))); err != nil {
			t.Errorf("%s: refused: %v", tc.name, err)
		}
	}
}

// Coldcard (shared/multisig.py, FORMAT_NAMES) and BlueWallet (getSecret) write
// wrapped segwit as P2SH-P2WSH; Sparrow and Nunchuk write P2WSH-P2SH.
func TestWalletFileBothSpellingsOfWrappedSegwit(t *testing.T) {
	for _, format := range []string{"P2SH-P2WSH", "P2WSH-P2SH"} {
		file := walletFile("Name: w", "Policy: 1 of 1", "Format: "+format, "Derivation: m/48'/1'/0'/1'", pathKey(t, 1, "m/48'/1'/0'/1'"))
		d, err := OutputDescriptor([]byte(file))
		if err != nil {
			t.Errorf("%s: refused: %v", format, err)
		} else if d.Script != bip380.P2SH_P2WSH {
			t.Errorf("%s: read as %v", format, d.Script)
		}
	}
}

// Coldcard writes no Format line for P2SH (shared/multisig.py, render_export) and
// reads a file without one as P2SH. Such a file is read only when it says it is
// Coldcard's and every path is BIP 45's, so that a file that has lost its line is
// not read as another wallet.
func TestWalletFileColdcardP2SHHasNoFormatLine(t *testing.T) {
	file := func(comment string, paths ...string) string {
		lines := []string{comment, "#", "Name: w", "Policy: 2 of 2"}
		for i, p := range paths {
			lines = append(lines, "", "Derivation: "+p, "", pathKey(t, byte(i+1), p))
		}
		return walletFile(lines...)
	}
	const coldcard = "# Coldcard Multisig setup file (exported from 0F056943)"
	for _, paths := range [][]string{{"m/45'", "m/45'"}, {"m/45'", "m/45'/1"}} {
		d, err := OutputDescriptor([]byte(file(coldcard, paths...)))
		if err != nil {
			t.Errorf("%v: refused: %v", paths, err)
			continue
		}
		if d.Script != bip380.P2SH {
			t.Errorf("%v: read as %v", paths, d.Script)
		}
	}
	for _, tc := range []struct{ name, file string }{
		{"not said to be Coldcard's", file("# Exported from Nunchuk", "m/45'", "m/45'")},
		{"one path is not BIP 45's", file(coldcard, "m/45'", pathA)},
		{"paths of P2WSH", file(coldcard, pathA, pathB)},
	} {
		if d, err := OutputDescriptor([]byte(tc.file)); err == nil {
			t.Errorf("%s: read as %v", tc.name, d.Script)
		}
	}
}
