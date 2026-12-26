package bip380

import "testing"

// TestAnOriginWithAZeroFingerprintIsKept: 00000000 stands in a descriptor whose
// writer did not know the master, and the path beside it is still needed to sign. A
// key without an origin gets none.
func TestAnOriginWithAZeroFingerprintIsKept(t *testing.T) {
	const xpub = "xpub6CatWdiZiodmUeTDp8LT5or8nmbKNcuyvz7WyksVFkKB4RHwCD3XyuvPEbvqAQY3rAPshWcMLoP2fMFMKHPJ4ZeZXYVUhLv1VMrjPC7PW6V"
	for _, desc := range []string{
		"wpkh([00000000/84h/0h/0h]" + xpub + "/<0;1>/*)",
		"wpkh([73c5da0a/84h/0h/0h]" + xpub + "/<0;1>/*)",
		"wpkh(" + xpub + "/<0;1>/*)",
	} {
		d, err := Parse(desc)
		if err != nil {
			t.Fatal(err)
		}
		if got := d.EncodeNoChecksum(); got != desc {
			t.Errorf("%s\nis written as\n%s", desc, got)
		}
	}
}
