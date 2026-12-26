package sysw

import (
	"bufio"
	"cmp"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"seedhammer.com/address"
	"seedhammer.com/bip32"
	"seedhammer.com/bip380"
	"seedhammer.com/nonstandard"
)

// Wallet files as Coldcard, BlueWallet, Sparrow and Nunchuk write them, right
// and spoiled, with the addresses of each wallet from Bitcoin Core 31.1
// (scripts/gen-wallet-files.py). A right file is read and gives Core's
// addresses; a spoiled one is refused, or gives the same addresses.
//
// WALLET_FILES names another corpus of the same generator (the large run).
func TestWalletFilesAgainstCore(t *testing.T) {
	name := cmp.Or(os.Getenv("WALLET_FILES"), "testdata/wallet_files_core.tsv")
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	count := make(map[string]int)
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 1<<20)
	for n := 1; lines.Scan(); n++ {
		if strings.HasPrefix(lines.Text(), "#") {
			t.Log(lines.Text())
			continue
		}
		col := strings.Split(lines.Text(), "\t")
		if len(col) != 5 {
			t.Fatalf("line %d: %d columns", n, len(col))
		}
		kind, expect, file := col[0], col[1], strings.ReplaceAll(col[2], `\n`, "\n")
		origins, addrs := strings.Split(col[3], ","), strings.Fields(col[4])
		d, err := nonstandard.OutputDescriptor([]byte(file))
		read := err == nil && AdmitDescriptor(d) == Admitted
		switch expect {
		case "read":
			if !read {
				reason := any(err)
				if err == nil {
					reason = AdmitDescriptor(d)
				}
				t.Errorf("line %d (%s): refused: %v\n%s", n, kind, reason, file)
				count[kind+": REFUSED"]++
				continue
			}
			if got := firstAddresses(t, d); !slices.Equal(got, addrs) {
				t.Errorf("line %d (%s): addresses %v, Core has %v\n%s", n, kind, got, addrs, file)
				count[kind+": DIFFERENT"]++
				continue
			}
			if !sameOrigins(t, d, origins) {
				t.Errorf("line %d (%s): other origins than %v\n%s", n, kind, origins, file)
				count[kind+": OTHER ORIGINS"]++
				continue
			}
			count[kind+": read, Core's addresses and the origins"]++
			if PathsInDoubt(d) {
				count[kind+": read, and its paths shown first"]++
			}
		case "refused":
			if read {
				t.Errorf("line %d (%s): read\n%s", n, kind, file)
				count[kind+": READ"]++
				continue
			}
			count[kind+": refused"]++
		case "fault":
			switch {
			case !read:
				count[kind+": refused"]++
			case !slices.Equal(firstAddresses(t, d), addrs):
				t.Errorf("line %d (%s): read as another wallet\n%s", n, kind, file)
				count[kind+": ANOTHER WALLET"]++
			case !sameOrigins(t, d, origins) && PathsInDoubt(d):
				count[kind+": read, the same wallet, another origin on a plate, paths shown first"]++
			case !sameOrigins(t, d, origins):
				count[kind+": read, the same wallet, another origin on a plate, no paths screen"]++
			default:
				count[kind+": read, the same wallet and origins"]++
			}
		default:
			t.Fatalf("line %d: %q", n, expect)
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	if len(count) == 0 {
		t.Fatal("no files")
	}
	for _, k := range slices.Sorted(maps.Keys(count)) {
		t.Logf("%6d  %s", count[k], k)
	}
}

// firstAddresses is receive 0 and 1, then change 0 and 1.
func firstAddresses(t *testing.T, d *bip380.Descriptor) []string {
	var all []string
	for _, at := range []func(*bip380.Descriptor, uint32) (string, error){address.Receive, address.Change} {
		for i := range uint32(2) {
			a, err := at(d, i)
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, a)
		}
	}
	return all
}

// sameOrigins reports whether each key has the fingerprint and the path of its
// seat. The keys of d stand in the order of the file.
func sameOrigins(t *testing.T, d *bip380.Descriptor, origins []string) bool {
	if len(d.Keys) != len(origins) {
		return false
	}
	for i, k := range d.Keys {
		fp, path, _ := strings.Cut(origins[i], ":")
		want, err := bip32.ParsePath(path)
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%08x", k.MasterFingerprint) != fp || !slices.Equal(k.DerivationPath, want) {
			return false
		}
	}
	return true
}
