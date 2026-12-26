package gui

import (
	"crypto/sha256"
	"fmt"
	"testing"
	"testing/synctest"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip32"
	"seedhammer.com/bip380"
	"seedhammer.com/nonstandard"
)

// walletFileKey is the fingerprint of a test person and the xpub at path.
func walletFileKey(t *testing.T, person byte, path string) (uint32, string) {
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
			fp = k.ParentFingerprint()
		}
	}
	pub, err := k.Neuter()
	if err != nil {
		t.Fatal(err)
	}
	return fp, pub.String()
}

// walletFileOf is a 2-of-2 file that names path[i] for the key made at at[i].
func walletFileOf(t *testing.T, path, at [2]string) (*bip380.Descriptor, [2]uint32) {
	t.Helper()
	file := "Name: w\nPolicy: 2 of 2\nFormat: P2WSH\n"
	var fps [2]uint32
	for i := range 2 {
		fp, xpub := walletFileKey(t, byte(i+1), at[i])
		fps[i] = fp
		file += fmt.Sprintf("Derivation: %s\n%08x: %s\n", path[i], fp, xpub)
	}
	d, err := nonstandard.OutputDescriptor([]byte(file))
	if err != nil {
		t.Fatal(err)
	}
	return d, fps
}

// A wallet file whose keys stand at different paths, or that names another last
// step than an xpub holds, shows the paths as they will be cut before the wallet
// opens. A file with one path for all does not.
func TestWalletFilePathsAreShownBeforeThePlate(t *testing.T) {
	const a, b = "m/48'/1'/0'/2'", "m/48'/1'/7'/2'"
	for _, tc := range []struct {
		name     string
		path, at [2]string
		lines    []string // of the paths screen; nil: none
	}{
		{"one path", [2]string{a, a}, [2]string{a, a}, nil},
		{"two paths", [2]string{a, b}, [2]string{a, b}, []string{"/48h/1h/0h/2h]", "/48h/1h/7h/2h]"}},
		{"not the xpub's last step", [2]string{a, a}, [2]string{a, "m/48'/1'/0'/1'"}, []string{"/48h/1h/0h/2h]", "/48h/1h/0h/2h]"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, fps := walletFileOf(t, tc.path, tc.at)
			synctest.Test(t, func(t *testing.T) {
				p := newPlatform()
				p.display = sh2DisplaySize
				ctx := NewContext(p)
				frame, quit := runUI(ctx, func() { descriptorScanFlow(ctx, &descriptorTheme, d) })
				defer quit()
				c, ok := frame()
				if !ok {
					t.Fatal("no frame")
				}
				if tc.lines == nil {
					if uiContains(c, "Paths on the plate") || !uiContains(c, "Script") {
						t.Errorf("first screen %q", c)
					}
					return
				}
				want := []string{"Paths on the plate", "Check each path before you engrave."}
				for i, path := range tc.lines {
					want = append(want, fmt.Sprintf("Key %d: [%08x%s", i+1, fps[i], path))
				}
				for _, w := range want {
					if !uiContains(c, w) {
						t.Errorf("no %q on %q", w, c)
					}
				}
				click(&ctx.Router, Button3)
				if c, ok := pumpUntil(frame, "Script", 24); !ok {
					t.Errorf("the wallet does not open: %q", c)
				}
			})
		})
	}
}

// Back on the paths screen leaves the wallet unopened.
func TestWalletFilePathsScreenBack(t *testing.T) {
	d, _ := walletFileOf(t, [2]string{"m/48'/1'/0'/2'", "m/48'/1'/7'/2'"}, [2]string{"m/48'/1'/0'/2'", "m/48'/1'/7'/2'"})
	synctest.Test(t, func(t *testing.T) {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		returned := false
		frame, quit := runUI(ctx, func() {
			descriptorScanFlow(ctx, &descriptorTheme, d)
			returned = true
		})
		defer quit()
		if c, ok := frame(); !ok || !uiContains(c, "Paths on the plate") {
			t.Fatalf("no paths screen: %q", c)
		}
		click(&ctx.Router, Button1)
		for range 8 {
			if c, ok := frame(); !ok {
				break
			} else if uiContains(c, "Script") {
				t.Fatalf("the wallet opened: %q", c)
			}
		}
		if !returned {
			t.Error("Back did not leave the flow")
		}
	})
}
