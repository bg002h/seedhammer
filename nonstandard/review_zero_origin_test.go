package nonstandard

import (
	"strings"
	"testing"
)

// TestAWalletFileWithAZeroFingerprintIsWrittenSoThatItIsRead: the fingerprint
// 00000000 keeps the path that the file names. Without a path the key names
// nothing, and the file is refused: a key before any Derivation line.
func TestAWalletFileWithAZeroFingerprintIsWrittenSoThatItIsRead(t *testing.T) {
	const xpub = "xpub6CatWdiZiodmUeTDp8LT5or8nmbKNcuyvz7WyksVFkKB4RHwCD3XyuvPEbvqAQY3rAPshWcMLoP2fMFMKHPJ4ZeZXYVUhLv1VMrjPC7PW6V"
	file := func(path string) []byte {
		return []byte("Name: w\nPolicy: 1 of 1\nFormat: P2WSH\n" + path + "\n00000000: " + xpub + "\n")
	}
	if _, err := OutputDescriptor(file("")); err == nil {
		t.Error("a zero fingerprint and no path: read")
	}
	d, err := OutputDescriptor(file("Derivation: m/84'/0'/0'\n"))
	if err != nil {
		t.Fatal(err)
	}
	text := d.Encode()
	if want := "(1,[00000000/84h/0h/0h]" + xpub; !strings.Contains(text, want) {
		t.Errorf("%s does not hold %s", text, want)
	}
	if _, err := OutputDescriptor([]byte(text)); err != nil {
		t.Errorf("%s\nis not read back: %v", text, err)
	}
}
