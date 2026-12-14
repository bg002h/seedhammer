package main

import "testing"

// FIX-sh-bip32-unhardened (bh-sh-M6): `derive -path` refuses out-of-range
// elements and quotes the exact input, including a hardening marker if present.
func TestFixShBip32UnhardenedBiptoolPath(t *testing.T) {
	for _, in := range []string{"2147483648", "2147483648h", "2147483648'"} {
		code, stdout, stderr := fixArgsRun(t, []byte(fixArgsXprv), "derive -path m/83696968h/32h/"+in+" xprv")
		want := "biptool: bip32: path element out of range: \"" + in + "\"\n"
		if code != 2 || stdout != "" || stderr != want {
			t.Errorf("exit %d stdout %q stderr %q; want exit 2, no stdout, stderr %q", code, stdout, stderr, want)
		}
	}
}
