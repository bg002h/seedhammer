package nonstandard

import (
	"strings"
	"testing"
)

// TestAWalletFileWithAZeroFingerprintIsWrittenSoThatItIsRead: the fingerprint
// 00000000 keeps the path that the file names, and without a path no origin is
// written: `[00000000]xpub...` is a text this device does not read (sysw conjunct 6).
func TestAWalletFileWithAZeroFingerprintIsWrittenSoThatItIsRead(t *testing.T) {
	const xpub = "xpub6CatWdiZiodmUeTDp8LT5or8nmbKNcuyvz7WyksVFkKB4RHwCD3XyuvPEbvqAQY3rAPshWcMLoP2fMFMKHPJ4ZeZXYVUhLv1VMrjPC7PW6V"
	for _, tc := range []struct{ path, want string }{
		{"", "(1," + xpub},
		{"Derivation: m/84'/0'/0'\n", "(1,[00000000/84h/0h/0h]" + xpub},
	} {
		d, err := OutputDescriptor([]byte("Name: w\nPolicy: 1 of 1\nFormat: P2WSH\n" + tc.path + "\n00000000: " + xpub + "\n"))
		if err != nil {
			t.Fatal(err)
		}
		text := d.Encode()
		if !strings.Contains(text, tc.want) {
			t.Errorf("%q: %s does not hold %s", tc.path, text, tc.want)
		}
		if _, err := OutputDescriptor([]byte(text)); err != nil {
			t.Errorf("%s\nis not read back: %v", text, err)
		}
	}
}
