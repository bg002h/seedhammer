package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// vectorChunks reads the md1 strings out of a vendored corpus vector.
func vectorChunks(t *testing.T, name string) []string {
	t.Helper()
	path := filepath.Join("..", "..", "md", "testdata", "vectors", name+".phrase.txt")
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.ReplaceAll(strings.TrimSpace(sc.Text()), " ", "")
		if strings.HasPrefix(line, "md1") {
			out = append(out, line)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if len(out) == 0 {
		t.Fatalf("%s carries no md1 strings", path)
	}
	return out
}

// TestSingleStringCardIsNotACodecFailure pins the second repair the corpus smoke
// test forced.
//
// md.Reassemble took only a CHUNK SET. Handed one md1 string it read the first
// four bits as a wire version, found something else, and reported "md: wire
// version mismatch" -- a true statement about a header the card never had, and a
// thoroughly false impression of the card, which the device reads without
// complaint. Thirteen of the 67 vendored vectors are single-string cards, and
// every one was being counted as a CODEC failure by a harness whose entire
// purpose is to report what the device does.
//
// The distinction this test protects is between "the device cannot read this
// card" and "the device reads this card and has nothing to derive from it".
// Collapsing those two is how a harness invents a decoder bug.
//
// MUTATION: delete the one-unchunked-string case in md.Reassemble and the first
// subtest fails with stage "expand".
func TestSingleStringCardIsNotACodecFailure(t *testing.T) {
	t.Run("keyless single-string card is a source refusal", func(t *testing.T) {
		chunks := vectorChunks(t, "pkh_basic")
		if len(chunks) != 1 {
			t.Fatalf("pkh_basic is no longer a single-string card (%d chunks): pick another fixture", len(chunks))
		}
		res := probe(caseIn{ID: "t", Chunks: chunks, Indices: []uint32{0}})
		if res.OK {
			t.Fatal("a keyless template claimed derived addresses")
		}
		if res.Stage != stageSource {
			t.Fatalf("stage = %q, want %q (error: %s)", res.Stage, stageSource, res.Error)
		}
		if strings.Contains(res.Error, "wire version") {
			t.Fatalf("a readable card reported as a codec failure: %s", res.Error)
		}
		if res.Keys == nil || *res.Keys != 1 {
			t.Fatalf("keys = %v, want 1 (the template's one slot, with no xpub)", res.Keys)
		}
	})

	t.Run("an unreadable single-string card keeps its own error", func(t *testing.T) {
		// md-cli 0.25.0's `wsh(pk(@0/<0;1>/*))` with no path: the shape has no
		// canonical origin, so md.Decode refuses it as errMissingExplicitOrigin.
		// The chunk-set error must not stand in for it, or a reader goes hunting
		// for a codec bug.
		res := probe(caseIn{ID: "t", Chunks: []string{"md1pqqgqpsg56ushg04wzrym9"}, Indices: []uint32{0}})
		if res.OK {
			t.Fatal("wsh(pk) derived addresses: fixture no longer refused")
		}
		if res.Stage != stageExpand {
			t.Fatalf("stage = %q, want %q", res.Stage, stageExpand)
		}
		if !strings.Contains(res.Error, "explicit origin") {
			t.Fatalf("error = %q, want the origin refusal, not the chunk-set one", res.Error)
		}
	})

	t.Run("a broken chunk SET keeps the chunk-set error", func(t *testing.T) {
		// The fallback must never re-label a genuine multi-chunk failure: "the
		// operator is missing a card" is the finding, not a single-card error
		// about whichever chunk happened to be first.
		full := vectorChunks(t, "keyed_compose_wsh_timelock_hashlock")
		if len(full) < 3 {
			t.Fatalf("fixture has %d chunks, need a real set", len(full))
		}
		res := probe(caseIn{ID: "t", Chunks: full[:2], Indices: []uint32{0}})
		if res.OK {
			t.Fatal("a truncated chunk set derived addresses")
		}
		if res.Stage != stageExpand {
			t.Fatalf("stage = %q, want %q (error: %s)", res.Stage, stageExpand, res.Error)
		}
		t.Logf("truncated set: %s", res.Error)
	})
}

// Public receive-only vector from gui/no_change_chain_test.go.
func TestReceiveOnlyProbe(t *testing.T) {
	got := probe(caseIn{Chunks: []string{"md1p7gm4pqq9pfdsssjjtvyyw2qgwqzshs3eutks2h83w6pg6u2gqqqqqqthgx8c3zv3p0m2v9r3q", "md1p7gm4pqy59s2su80aw2q4wgdpapgfl4pkhsdyytkwl5z8lphut2hvvpp5wl4cgvpa7hn87d7dh", "md1p7gm4pqthaeh6reknylagmwyjycf8044xtt9flsdlkvt6f6cthyl9xqqqqqqg8ajrhvlxh60ku", "md1p7gm4pqvevrz28llsnr4qya3jx00arhdt3p75feg52qpln6pv7sunhq8kxupqhchuac9wrw3ce", "md1p7gm4pqjfp99zcyrd98kjcu8vgdtu6gt04upy3z0n8ek4aj5kk9satjt7uvsylkyhls0mgnu"}, Indices: []uint32{0, 1}})
	if !got.OK || len(got.Change) != 0 || len(got.Receive) != 2 || got.Receive[0] != "bc1qmj9hd2t99ps58taef3dhl8snj25j9khrlnsnxx65pjzryudtm8yqr3ezme" || got.Receive[1] != "bc1qzhc2al5ww40n2twz2nkaw2v6ar7qlsfl28pegj8ncr28jhmxx46qlm2dz6" {
		t.Errorf("receive-only probe lost chain: %s", got.Error)
	}
}
