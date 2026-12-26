package md

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ─── F-529: the two taproot key-reuse vectors, pinned fork-side ──────────────
//
// `keyed_tr_multi_a` and `keyed_tr_sortedmulti_a` are two of the three
// key-reuse vectors F-529 records a re-vendor from the primary would DELETE.
// They are the whole evidence for F-533's refusal — tr(@0, multi_a(2,@0,@1)):
// one slot at the taproot internal key and again inside a leaf — so a re-vendor
// would take the predicate's only vendored witnesses with it and leave a
// refusal nobody can reproduce.
//
// So a fork-side copy of each md1 chunk set lives in md/testdata/forkbuilt/,
// beside the F-531 repeated-seat fixtures, and the loaders below read the PIN
// in preference to the vendored file. Nothing here waits on F-529 in either
// direction: if the re-vendor lands the tests keep their fixtures, and until it
// does the gate below proves the pin is still byte-for-byte what the primary
// ships.
//
// THE PIN IS NOT A GENERATOR, and that is the difference from
// dup_seat_fixture_test.go. That fixture's shape cannot be produced by any
// shipped encoder, so its anti-decay gate rebuilds it from the tree. These two
// CAN be produced by the primary and were; the drift that matters is the pin
// silently diverging from the vendored corpus, which is what this compares.

// pinnedKeyReuseVectors are the TAPROOT internal-key reuse pins.
var pinnedKeyReuseVectors = []string{
	"keyed_tr_multi_a",
	"keyed_tr_sortedmulti_a",
}

// pinnedDuplicateVectors are the MINISCRIPT duplicate pins: one slot at two use
// sites inside a single wsh expression, which is the shape Core itself refuses
// ("... is not sane: contains duplicate public keys").
//
// A SEPARATE LIST because it is a different shape with a different authority,
// and TestPinnedKeyReuseVectorsAreTheShapeTheyClaim cannot cover it: that test
// asserts a taproot internal key that is a placeholder and repeats inside the
// taptree, and this policy is not a taproot policy at all. Folding the name
// into pinnedKeyReuseVectors would make that test fail on the trBody assertion;
// leaving it in no list at all is how a pin ends up measured by nothing.
var pinnedDuplicateVectors = []string{
	"keyed_wsh_timelock_hashlock",
}

// allPinnedVectors is every name carrying a fork-side card pin, and is what the
// anti-drift check below runs over.
func allPinnedVectors() []string {
	return append(append([]string(nil), pinnedKeyReuseVectors...), pinnedDuplicateVectors...)
}

// primaryMovedTo records, per pinned name, the EXACT wallet_descriptor_template_id
// of the policy descriptor-mnemonic b2c5d693 replaced the pinned one with.
//
// F-529's premise was that a re-vendor DELETES these three vectors. Measured,
// it does not: b2c5d693 still ships all three, CHANGED -- reuse-bearing
// policies replaced by reuse-free ones. So the anti-drift check's "the vendored
// file is gone" skip never fires, and without this table the check simply fails
// on a divergence that is expected and understood.
//
// The full 32-hex id, not an 8-char prefix: this is the one thing standing
// between "the primary moved to the policy we know about" and "the primary
// moved somewhere else entirely", and a prefix is a materially weaker pin than
// "an exact shape" promises. Any THIRD policy under these names fails here.
var primaryMovedTo = map[string]string{
	"keyed_tr_multi_a":            "8c1c05666abdf6b29df9c2056c0cb49e",
	"keyed_tr_sortedmulti_a":      "09903620dbcf4e059300f23391079052",
	"keyed_wsh_timelock_hashlock": "71ff3b7424b35d410c16b6d992aa437e",
}

// pinnedChunks reads a fork-side pin, or !ok when the name has none.
func pinnedChunks(name string) ([]string, bool) {
	raw, err := os.ReadFile(filepath.Join("testdata", "forkbuilt", name+".md1.txt"))
	if err != nil {
		return nil, false
	}
	return md1Lines(string(raw)), true
}

// md1Lines pulls the md1 strings out of a phrase or pin file, dropping the
// `chunk-set-id:` header the vendored form carries and the spaces a phrase is
// grouped with.
func md1Lines(raw string) []string {
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.ReplaceAll(strings.TrimSpace(line), " ", "")
		if strings.HasPrefix(line, "md1") {
			out = append(out, line)
		}
	}
	return out
}

// TestPinnedVectorsAgreeWithTheVendoredCorpusOrWithARecordedMove is the
// anti-drift half, reworked for what the re-vendor actually did (F-630 D6).
//
// IT USED TO SKIP when the vendored file was GONE, on F-529's premise that a
// re-vendor would delete these three vectors. Measured at descriptor-mnemonic
// b2c5d693: all three are still shipped, CHANGED -- the reuse-BEARING policies
// were replaced by reuse-FREE ones. So the skip never fires and the old test
// fails instead, on a divergence that is expected. Worse, its failure message
// prescribed the destructive remedy ("re-copy the vendored phrase"), which
// would overwrite F-533's and F-514's only witnesses with policies that no
// longer carry the reuse under test.
//
// The check is therefore: the pin is byte-identical to the vendored card, OR
// the vendored record is EXACTLY the policy we recorded the primary moving to.
// A pinned gap with an exact shape -- a third policy under these names fails.
//
// THIS FILE DELIBERATELY READS BOTH TIERS, and is the one exception to the
// pairing rule in md/vector_fixtures_test.go: comparing them IS the job. It
// reads the vendored record through os.ReadFile rather than vectorRecordFor for
// exactly that reason -- vectorRecordFor would hand back the pin and the
// comparison would be with itself.
//
// MUTATION: change one character of a pinned md1 string and the matching
// subtest fails, because the pin then matches neither the vendored card nor
// (through it) the recorded move.
func TestPinnedVectorsAgreeWithTheVendoredCorpusOrWithARecordedMove(t *testing.T) {
	for _, name := range allPinnedVectors() {
		t.Run(name, func(t *testing.T) {
			pin, ok := pinnedChunks(name)
			if !ok {
				t.Fatalf("no pin at testdata/forkbuilt/%s.md1.txt; the fork-side witness "+
					"for this policy is gone", name)
			}
			if len(pin) == 0 {
				t.Fatalf("the pin for %s carries no md1 strings", name)
			}
			raw, err := os.ReadFile(filepath.Join("testdata", "vectors", name+".phrase.txt"))
			if err != nil {
				t.Skipf("the vendored %s is gone (%v); the pin is now the only copy, "+
					"which is exactly what it is for", name, err)
			}
			if vendored := md1Lines(string(raw)); slices.Equal(pin, vendored) {
				return // still the same policy on both sides
			}

			// They differ. That is ALLOWED only where we recorded which policy
			// the primary moved to, and only for that exact policy.
			want, recorded := primaryMovedTo[name]
			if !recorded {
				t.Fatalf("the pin and the vendored %s have diverged and no move is recorded "+
					"for this name. Find out WHY the primary changed it before touching "+
					"either copy: the pin is a witness for a refusal, and overwriting it "+
					"with the vendored card destroys the evidence", name)
			}
			recRaw, err := os.ReadFile(filepath.Join("testdata", "vectors", name+".conformance.json"))
			if err != nil {
				t.Fatalf("the pin and the vendored %s have diverged, and the vendored "+
					"record that would identify the new policy is unreadable: %v", name, err)
			}
			var rec struct {
				TemplateID string `json:"wallet_descriptor_template_id"`
			}
			if err := json.Unmarshal(recRaw, &rec); err != nil {
				t.Fatalf("parse vendored %s.conformance.json: %v", name, err)
			}
			if rec.TemplateID != want {
				t.Fatalf("the pin and the vendored %s have diverged, and the vendored policy "+
					"is not the one we recorded the primary moving to:\n"+
					"  vendored wallet_descriptor_template_id %s\n"+
					"  recorded move                          %s\n"+
					"A THIRD policy under this name means the primary moved again. Record the "+
					"new id here only after establishing that the pinned witness is still the "+
					"shape its tests claim", name, rec.TemplateID, want)
			}
		})
	}
}

// TestPinnedDuplicateVectorsAreTheShapeTheyClaim measures the MINISCRIPT pin,
// the same way TestPinnedKeyReuseVectorsAreTheShapeTheyClaim measures the
// taproot ones: a slot at two use sites inside one wsh expression.
//
// Without it keyed_wsh_timelock_hashlock's pin is the only one whose shape
// nothing asserts -- the taproot shape test cannot cover it (it is not a
// taproot policy) and a pin of anything else would leave F-514's duplicate
// warning untested while looking covered.
func TestPinnedDuplicateVectorsAreTheShapeTheyClaim(t *testing.T) {
	for _, name := range pinnedDuplicateVectors {
		t.Run(name, func(t *testing.T) {
			chunks, ok := pinnedChunks(name)
			if !ok {
				t.Fatalf("no pin for %s", name)
			}
			d, err := Reassemble(chunks)
			if err != nil {
				t.Fatalf("Reassemble: %v", err)
			}
			if _, isTr := d.tree.body.(trBody); isTr {
				t.Fatal("the pin is a TAPROOT policy; a taproot internal key sits OUTSIDE " +
					"the miniscript, so it is the other shape and the other test's subject")
			}
			if d.tree.tag != tagWsh {
				t.Fatalf("the pin's outer script is %v, not wsh; Core's duplicate refusal is "+
					"about one slot repeating inside one WSH/SH miniscript", d.tree.tag)
			}
			var counts [256]int
			countKeySlots(d.tree, &counts)
			var repeated []int
			for slot, n := range counts {
				if n > 1 {
					repeated = append(repeated, slot)
				}
			}
			if len(repeated) == 0 {
				t.Fatalf("no slot appears twice anywhere under the wsh; this pin does not "+
					"carry the duplicate it exists to preserve (slots seen: %d)",
					countNonZero(counts))
			}
			t.Logf("slots at two or more use sites under one wsh miniscript: @%v", repeated)
		})
	}
}

func countNonZero(counts [256]int) int {
	n := 0
	for _, c := range counts {
		if c > 0 {
			n++
		}
	}
	return n
}

// TestPinnedKeyReuseVectorsAreTheShapeTheyClaim measures the pin rather than
// trusting its name: a taproot internal key that is a PLACEHOLDER (not NUMS)
// and appears again inside the taptree. That is the shape F-533 refuses, and a
// pin of anything else would leave the refusal untested while looking covered.
func TestPinnedKeyReuseVectorsAreTheShapeTheyClaim(t *testing.T) {
	for _, name := range pinnedKeyReuseVectors {
		t.Run(name, func(t *testing.T) {
			chunks, ok := pinnedChunks(name)
			if !ok {
				t.Fatalf("no pin for %s", name)
			}
			d, err := Reassemble(chunks)
			if err != nil {
				t.Fatalf("Reassemble: %v", err)
			}
			b, isTr := d.tree.body.(trBody)
			if !isTr {
				t.Fatalf("the pin is not a taproot policy (%T); F-533 is a taproot rule",
					d.tree.body)
			}
			if b.isNums() {
				t.Fatal("the pin's internal key is the NUMS H-point, so there is no " +
					"placeholder to reuse and the shape is not the one F-533 refuses")
			}
			if b.tree == nil {
				t.Fatal("the pin has no taptree, so the internal key cannot repeat in one")
			}
			var counts [256]int
			countKeySlots(*b.tree, &counts)
			if counts[b.keyIndex] == 0 {
				t.Fatalf("slot @%d is the internal key and appears nowhere in the taptree; "+
					"this pin does not carry the reuse", b.keyIndex)
			}
		})
	}
}

// ─── The forkbuilt directory is a CLOSED, HASHED set ────────────────────────
//
// Two gaps the whole-diff review reproduced, both the same shape: a pin with
// no integrity check is a fixture anyone can edit into something else.
//
//  1. NOTHING HASHED forkbuilt/*.conformance.json. Editing a pinned record's
//     `template` and `descriptor` together turns it into a DIFFERENT POLICY
//     and every gate stays green -- D1' compares the two to each other, so a
//     consistent edit satisfies it. The identical edit to a VENDORED record
//     reds immediately, because the provenance pin hashes that tier. The
//     pinned tier had no such backstop.
//  2. THE CARD TIER'S MEMBERSHIP WAS INFERRED FROM A FILE EXISTING -- exactly
//     what D5g forbids for records, and for the same reason. A smuggled
//     forkbuilt/<name>.md1.txt was accepted in silence by both packages.
//
// So: this set is exhaustive and hashed. Changing a pin is a deliberate,
// visible edit to this table, which is what makes `git diff` mean something
// for fixtures nobody upstream will ever correct.
//
// TO RE-PIN (only when the change is intended and explained in the commit):
//
//	for f in md/testdata/forkbuilt/*; do echo "$(basename $f) $(sha256sum $f | cut -d' ' -f1)"; done
var forkbuiltPinnedFiles = map[string]string{
	"dup_seat_wsh_sortedmulti_k1.md1.txt":          "2ad008852272f53939010f20d8b89987d00f9bffef13fdd800c5c59ea0375447",
	"dup_seat_wsh_sortedmulti_k1_keyless.md1.txt":  "6028ea6e0a8d4b61e1a58f577be621cb9685a26c2a9ce2cb01178df3f73d972b",
	"dup_seat_wsh_sortedmulti_k2.md1.txt":          "7df86076a7e7af401127ac9279b7ca561cfa213648fe6e8f226a253c278f792a",
	"gap_wsh_raw_pkh.md1.txt":                      "0d9dacb4ec8cab2de1ffd2a0825f2f375886fe6914747aa0b3278e0b2231877c",
	"keyed_tr_multi_a.conformance.json":            "a6cfa0c2af8b36e39511fd27284c25d9e3a4fbf57f31371d29a8b9634a83feae",
	"keyed_tr_multi_a.md1.txt":                     "f1e800e6e8f15fe2d4f28deb12fb81a38bc19499708e2df2c8029693d4915fcb",
	"keyed_tr_sortedmulti_a.conformance.json":      "64ca513bbd5a795f33ae13596b72257d90c56d9df03bb412e8c5ae045132f2ec",
	"keyed_tr_sortedmulti_a.md1.txt":               "a9f828455fd451f9c03bc4e6e49eeb026822cbe073e69a7bfe1363d5d124b2f7",
	"keyed_wsh_timelock_hashlock.conformance.json": "c89313aaae751e572a1acc0bca72c71da55f062f1291f732a9d5d55a789756c5",
	"keyed_wsh_timelock_hashlock.md1.txt":          "bccb4b74215fd27ba6ea72232fd0eb10b0b0ba615315196ae46b1fa83e588e81",
	// md/bare_sh_size_test.go
	"bare_sh_16_keys.md1.txt": "9ed50c8cde62890fe84039a9ae9b224840ce1e9b3c0705835fb8be063e196358",
	"bare_sh_520.md1.txt":     "d35357e5959d26e3ad7fc2a024c5749aad241b288c98f15de89dc9740cc960d5",
	"bare_sh_521.md1.txt":     "cc000969da84d91fc56172c1e9f3d95005f479ff9daf1d3dcc0b22ff9228a0a7",
	"bare_sh_689.md1.txt":     "87ec9a8e3051e9d4f2b985c892c0ec6be5f967901acfad9bb95d4acbc8e25e11",
	// md/same_key_fixture_test.go
	"same_key_change.md1.txt":        "ca945aead16288a5ca47f74ea0e6a81b737018d5754f8b3415355db1e42f86e7",
	"same_key_depth.md1.txt":         "e377974b1dcfefb5a195c7c20e8ee686fcc0e5ce7a56c005561917371bad6090",
	"same_key_depth_keyless.md1.txt": "56f482c7c2f492ae268625d4d9cd32c6f790935b8d846cde7f31b1974d43039c",
	"same_key_hardened.md1.txt":      "c43ef8e09f8733cedc15c76173ac6571a6640f614208bf92e406a4449a26a87a",
	"same_key_multi_0_2.md1.txt":     "036018803b0fdf854c94cddf1fb456ee4a8d5e1532161186d3fda8a2b3dca985",
	"same_key_sorted_0_2.md1.txt":    "4b62a92cc3867064fa45dbe62c1ba8ba6fac0ff472baed70cf190f72d7a11c35",
	"same_key_taproot_0_2.md1.txt":   "34080258acf21df4fb0b307650be1d44e600c48ac9f1a98dd88f8aa101f11467",
	"same_key_three.md1.txt":         "44681a80087c208b3b11bc7da7aa1a93f49764fabe76329a0bdd5a8c5584e718",
	"two_keys_accounts_0_2.md1.txt":  "d0d484c724adfc298cbbbc5657acb782216617b0a9769333d5f7220d686a70ab",
	"two_keys_swapped.md1.txt":       "859ea85dba2cc22e1df49fff2e8b3e0b12d73d5067076399aa69e87c2f6bc807",
}

func TestForkbuiltPinsAreAClosedHashedSet(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join("testdata", "forkbuilt"))
	if err != nil {
		t.Fatalf("read forkbuilt: %v", err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		seen[name] = true
		want, listed := forkbuiltPinnedFiles[name]
		if !listed {
			t.Errorf("testdata/forkbuilt/%s is on disk but not in forkbuiltPinnedFiles. A "+
				"fork-side pin is a fixture with no upstream custodian, so an unlisted one "+
				"is either a smuggled fixture or a pin somebody forgot to record", name)
			continue
		}
		body, err := os.ReadFile(filepath.Join("testdata", "forkbuilt", name))
		if err != nil {
			t.Errorf("read %s: %v", name, err)
			continue
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(body)); got != want {
			t.Errorf("testdata/forkbuilt/%s has CHANGED\n  on disk %s\n  pinned  %s\n"+
				"Nothing upstream will ever correct this file, so an unexplained edit to it "+
				"is indistinguishable from a fixture quietly becoming a different policy", name, got, want)
		}
	}
	for name := range forkbuiltPinnedFiles {
		if !seen[name] {
			t.Errorf("forkbuiltPinnedFiles names testdata/forkbuilt/%s, which is GONE", name)
		}
	}
	if len(forkbuiltPinnedFiles) == 0 {
		t.Fatal("INCONCLUSIVE: the pin table is empty, so this gate asserts nothing")
	}
}
