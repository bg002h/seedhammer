package md

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The rule for the paths on a template card: they are left off only when every
// key slot's declared path is the shape's standard one (canonicalOrigin), and
// sh(wpkh) keeps its path always. Otherwise every declared path stays.
//
// testdata/template/origin_rule.tsv holds both strings of each case, so that
// another implementation of the rule (mnemonic-toolkit) can be compared with
// the same rows. The template strings are md-cli 0.25.0's, not this package's.
func TestStripToTemplateKeepsNonStandardPaths(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "template", "origin_rule.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	rows := 0
	for _, line := range strings.Split(string(raw), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) != 3 {
			t.Fatalf("row has %d columns: %q", len(cols), line)
		}
		rows++
		t.Run(cols[0], func(t *testing.T) {
			policy, want := strings.Fields(cols[1]), strings.Fields(cols[2])
			got, err := StripToTemplate(policy)
			if err != nil {
				t.Fatalf("StripToTemplate: %v", err)
			}
			if strings.Join(got, " ") != strings.Join(want, " ") {
				t.Errorf("template = %v, want %v", got, want)
			}
			// The template names each key's own path, and a standard set
			// still reads as the standard paths.
			_, full, err := ExpandWalletPolicyChunks(policy)
			if err != nil {
				t.Fatalf("expand policy: %v", err)
			}
			_, keyless, err := ExpandWalletPolicyChunks(got)
			if err != nil {
				t.Fatalf("expand template: %v", err)
			}
			if len(keyless) != len(full) {
				t.Fatalf("template has %d slots, policy %d", len(keyless), len(full))
			}
			for i := range full {
				if g, w := keyless[i].OriginPath.String(), full[i].OriginPath.String(); g != w {
					t.Errorf("@%d: template says %s, key lies at %s", i, g, w)
				}
			}
			// Paths are not part of the template id: the binding of the key
			// cards is the same as for the card with the paths left off.
			d, err := Reassemble(got)
			if err != nil {
				t.Fatal(err)
			}
			stub, err := FormAwareStubChunks(got)
			if err != nil {
				t.Fatal(err)
			}
			empty := originPath{}
			d.pathDecl.shared, d.pathDecl.divergent = &empty, nil
			bare, err := split(d)
			if err != nil {
				t.Fatal(err)
			}
			bareStub, err := FormAwareStubChunks(bare)
			if err != nil {
				t.Fatal(err)
			}
			if stub != bareStub {
				t.Errorf("stub %x, with the paths left off %x", stub, bareStub)
			}
		})
	}
	if rows != 11 {
		t.Errorf("read %d rows, want 11", rows)
	}
}
