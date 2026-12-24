package md

import (
	"encoding/hex"
	"testing"
)

// A path that differs from the standard one only in hardening, or only in its
// last step, is not the standard path.
func TestStripToTemplateComparesTheWholePath(t *testing.T) {
	h := func(v uint32) PathComponent { return PathComponent{Hardened: true, Value: v} }
	for name, path := range map[string][]PathComponent{
		"unhardened account": {h(48), h(0), {Value: 0}, h(2)},
		"other script type":  {h(48), h(0), h(0), h(1)},
		"one step more":      {h(48), h(0), h(0), h(2), h(0)},
	} {
		t.Run(name, func(t *testing.T) {
			var cos []MultisigCosigner
			for _, key := range []string{ // the points G and 2G
				"0279be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798",
				"02c6047f9441ed7d6d3045406e95c07cd85c778e4b8cef3ca7abac09b95c709ee5",
			} {
				var c MultisigCosigner
				if _, err := hex.Decode(c.CompressedPubkey[:], []byte(key)); err != nil {
					t.Fatal(err)
				}
				cos = append(cos, c)
			}
			full, _, _, err := EncodeMultisig(EncodeMultisigRequest{Cosigners: cos, K: 2, Script: MultisigWsh, OriginMode: OriginShared, SharedOrigin: path})
			if err != nil {
				t.Fatal(err)
			}
			tmpl, err := StripToTemplate(full)
			if err != nil {
				t.Fatal(err)
			}
			_, want, err := ExpandWalletPolicyChunks(full)
			if err != nil {
				t.Fatal(err)
			}
			_, got, err := ExpandWalletPolicyChunks(tmpl)
			if err != nil {
				t.Fatal(err)
			}
			if g, w := got[0].OriginPath.String(), want[0].OriginPath.String(); g != w {
				t.Errorf("template says %s, the policy %s", g, w)
			}
		})
	}
}
