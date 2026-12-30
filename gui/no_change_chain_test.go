package gui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"seedhammer.com/address"
	"seedhammer.com/md"
)

// Bug hunt 2026-11-25 SH#6: a card whose keys have no multipath step (`@N/*`
// only) has no change chain. The Rust primary refuses chain 1 for it
// (md-codec 0.48.7 check_chain_in_range: `md address <card> --chain 1` ->
// "chain index 1 out of range; use-site multipath alt-count is 1"); this
// device derived the RECEIVE addresses again and titled them "Change
// addresses". Both routes now refuse with address.ErrNoChangeChain, and the
// receive chain still matches Rust.
//
// Cards minted with md encode (md 0.21.1, md-codec 0.48.7) from the keys of
// the corpus vectors keyed_wsh_or_b / keyed_tr_with_leaf; receive addresses
// are Rust's `md address <card> --count 2`.
func TestNoMultipathCardHasNoChangeChain(t *testing.T) {
	for _, tc := range []struct {
		name    string
		chunks  []string
		receive [2]string
	}{
		{"wsh(sortedmulti(1,@0/*,@1/*))", []string{
			"md1p7gm4pqq9pfdsssjjtvyyw2qgwqzshs3eutks2h83w6pg6u2gqqqqqqthgx8c3zv3p0m2v9r3q",
			"md1p7gm4pqy59s2su80aw2q4wgdpapgfl4pkhsdyytkwl5z8lphut2hvvpp5wl4cgvpa7hn87d7dh",
			"md1p7gm4pqthaeh6reknylagmwyjycf8044xtt9flsdlkvt6f6cthyl9xqqqqqqg8ajrhvlxh60ku",
			"md1p7gm4pqvevrz28llsnr4qya3jx00arhdt3p75feg52qpln6pv7sunhq8kxupqhchuac9wrw3ce",
			"md1p7gm4pqjfp99zcyrd98kjcu8vgdtu6gt04upy3z0n8ek4aj5kk9satjt7uvsylkyhls0mgnu",
		}, [2]string{
			"bc1qmj9hd2t99ps58taef3dhl8snj25j9khrlnsnxx65pjzryudtm8yqr3ezme",
			"bc1qzhc2al5ww40n2twz2nkaw2v6ar7qlsfl28pegj8ncr28jhmxx46qlm2dz6",
		}},
		{"wsh(or_b(pk(@0/*),s:pk(@1/*)))", []string{
			"md1puk693qq9pfdsssjjtvyyw2qfv2r32z7z883w6p2u79mg9rt3fqqqqqqpwaqcw7mkmq5jaep0k",
			"md1puk693qy0jskp2rsal4egz4ep5859p875x67p5s3wem7sgluxl3d2a3syx3mc9686ke5nn6e28",
			"md1puk693qtt7lhxlg0x6vnl4rdcjgnpya7k5edv487ph7e30f8tpwunu5cqqqqqjrv2wlhwzm5zs",
			"md1puk693qvqn9svfgll7zvw5qnkxgeal5wa4wy86389z3gq870g9n6rjwuq7cmscs02svk7en85r",
			"md1puk693qszfyy55tqsd5576trsa3p40nfpd7hsyjyf7vlx6hk2j6ckr4wf0m3sye3mveyp2d4gl",
		}, [2]string{
			"bc1qpqw27jvp5xnjrc7qff5dt34xw96ncxljenpesz6c5r5zplpjzxcq5u4rfq",
			"bc1q8hkrvlfhemm2tf9snven80t24hsy0x46g4wl8m7waw5k598f6wesr9hfyj",
		}},
		{"tr(@0/*,pk(@1/*))", []string{
			"md1p7t2ppqq9pfdsssjjtvyyw2qyj59uyw0za5z4eutks2xhzjqqqqqqza6p372q92a2329kpes5h",
			"md1p7t2ppq9vz58pmltjs9tjrg0g2z0agd4urfpzanhaq3lcdlz64mrqgdrha0mcqtenyp4z5fcqv",
			"md1p7t2ppqtwd7s7d5e8l2xm3y3xzfmadfj6e20ur0anz7jwkzae8efsqqqqqzvsdm80uqwlevgvg",
			"md1p7t2ppq0qcj3lluycagp8vv3nmlgam2ug04zw29zsq0u7st858yacpa3hqfysp93wa9zhs98ul",
			"md1p7t2ppqsffgkpqmffa5k8pmzr2lxjzma0qfygnue7d40v4943v82ujlhrqxvjap5uk8qjwm",
		}, [2]string{
			"bc1pw599hcpg5yuq6pzp4ty0tc67fcs0mdyldu3kxvm2jvj6lyxy565qc3q56t",
			"bc1pp9fw4pe0hektran993n0t67mg5x2j5ene33ju8zqu7605vu3qd2s4e6rws",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, at := routeFor(t, tc.chunks)
			if at == nil {
				t.Fatalf("no address route (%v)", r)
			}
			for i, want := range tc.receive {
				got, err := at(uint32(i), false)
				if err != nil || got != want {
					t.Fatalf("receive %d (%v route) = (%s, %v), want Rust's %s", i, r, got, err, want)
				}
			}
			for i := uint32(0); i < 2; i++ {
				got, err := at(i, true)
				if !errors.Is(err, address.ErrNoChangeChain) {
					t.Fatalf("change %d (%v route) = (%s, %v), want address.ErrNoChangeChain "+
						"(Rust refuses chain 1 for a card no key of which has a multipath)", i, r, got, err)
				}
			}
			// The restore document names the absence instead of failing, and
			// never repeats the first receive address as the first change.
			tpl, keys, err := md.ExpandWalletPolicyChunks(tc.chunks)
			if err != nil {
				t.Fatal(err)
			}
			lines, hasAddr, err := multisigRestoreLines(tc.chunks, tpl, keys)
			if err != nil || !hasAddr {
				t.Fatalf("restore doc: hasAddr=%v err=%v", hasAddr, err)
			}
			joined := strings.Join(lines, "\n")
			if !strings.Contains(joined, "First change:\nnone (no change chain)") {
				t.Fatalf("restore doc does not say there is no change chain:\n%s", joined)
			}
			if strings.Count(joined, tc.receive[0]) != 1 {
				t.Fatalf("restore doc shows the first receive address %d times:\n%s", strings.Count(joined, tc.receive[0]), joined)
			}
		})
	}
}

// Review r1 I-1: the Wallet Policy consent for a valid card with no change
// chain shows its receive addresses and says there is no change chain. Before
// the fold, the SH#6 refusal reached the consent's address loop as an error
// and the screen said "Do not engrave this card" about a card Rust accepts.
func TestWalletPolicyConsentNamesAMissingChangeChain(t *testing.T) {
	for _, tc := range []struct {
		name    string
		chunks  []string
		receive [2]string
	}{
		{"wsh(sortedmulti(1,@0/*,@1/*))", []string{
			"md1p7gm4pqq9pfdsssjjtvyyw2qgwqzshs3eutks2h83w6pg6u2gqqqqqqthgx8c3zv3p0m2v9r3q",
			"md1p7gm4pqy59s2su80aw2q4wgdpapgfl4pkhsdyytkwl5z8lphut2hvvpp5wl4cgvpa7hn87d7dh",
			"md1p7gm4pqthaeh6reknylagmwyjycf8044xtt9flsdlkvt6f6cthyl9xqqqqqqg8ajrhvlxh60ku",
			"md1p7gm4pqvevrz28llsnr4qya3jx00arhdt3p75feg52qpln6pv7sunhq8kxupqhchuac9wrw3ce",
			"md1p7gm4pqjfp99zcyrd98kjcu8vgdtu6gt04upy3z0n8ek4aj5kk9satjt7uvsylkyhls0mgnu",
		}, [2]string{
			"bc1qmj9hd2t99ps58taef3dhl8snj25j9khrlnsnxx65pjzryudtm8yqr3ezme",
			"bc1qzhc2al5ww40n2twz2nkaw2v6ar7qlsfl28pegj8ncr28jhmxx46qlm2dz6",
		}},
		{"wsh(or_b(pk(@0/*),s:pk(@1/*)))", []string{
			"md1puk693qq9pfdsssjjtvyyw2qfv2r32z7z883w6p2u79mg9rt3fqqqqqqpwaqcw7mkmq5jaep0k",
			"md1puk693qy0jskp2rsal4egz4ep5859p875x67p5s3wem7sgluxl3d2a3syx3mc9686ke5nn6e28",
			"md1puk693qtt7lhxlg0x6vnl4rdcjgnpya7k5edv487ph7e30f8tpwunu5cqqqqqjrv2wlhwzm5zs",
			"md1puk693qvqn9svfgll7zvw5qnkxgeal5wa4wy86389z3gq870g9n6rjwuq7cmscs02svk7en85r",
			"md1puk693qszfyy55tqsd5576trsa3p40nfpd7hsyjyf7vlx6hk2j6ckr4wf0m3sye3mveyp2d4gl",
		}, [2]string{
			"bc1qpqw27jvp5xnjrc7qff5dt34xw96ncxljenpesz6c5r5zplpjzxcq5u4rfq",
			"bc1q8hkrvlfhemm2tf9snven80t24hsy0x46g4wl8m7waw5k598f6wesr9hfyj",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines, err := walletPolicyConsentLines(tc.chunks, nil)
			if err != nil {
				t.Fatalf("walletPolicyConsentLines: %v", err)
			}
			joined := strings.Join(lines, "\n")
			if strings.Contains(joined, "Do not engrave") || strings.Contains(joined, "derivation failed") {
				t.Fatalf("consent calls a valid card bad:\n%s", joined)
			}
			for i, a := range tc.receive {
				if want := fmt.Sprintf("Receive %d:\n%s", i, a); !strings.Contains(joined, want) {
					t.Fatalf("consent lacks Rust's receive %d (%s):\n%s", i, a, joined)
				}
			}
			if !strings.Contains(joined, noChangeChainLine) || strings.Contains(joined, "Change 0:") {
				t.Fatalf("consent does not say there is no change chain:\n%s", joined)
			}
		})
	}
	// Any other change-chain error is still a failure, with the chain named.
	proof, err := addressProofLines(func(i uint32, change bool) (string, error) {
		if change {
			return "", errors.New("boom")
		}
		return "addr", nil
	})
	if err == nil || !strings.Contains(err.Error(), "Change 0") {
		t.Fatalf("addressProofLines on a real change error = (%q, %v), want a failure naming Change 0", proof, err)
	}
}
