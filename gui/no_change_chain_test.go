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
			"md1pn9hvqcq9pfdsssjjtvyyw2qgwqzshs3eutks2h83w6pg2uzfwaqcl9pvz58pmltjs9tjrt3hcg6qlku7qs",
			"md1pn9hvqc9papgfl4pkhsdyytkwl5z8lphut2hvvpp5wl4l0mn058ndxfl63kufyfsjwlt2vusrcawyc8mjkn",
			"md1pn9hvqc26e20ur0anz7jwkzae8efejcxy50llpx82qfmryv7l68w6hzragnj3g5qrl85ze4ev3vm7pap4wk",
			"md1pn9hvqc058yacpa3hqfysjj3vzpkjnmfvwrkyx47dy9h67qjg38enum27e2ttzcw4e9lwxruftlp0f3cjmx",
		}, [2]string{
			"bc1qmj9hd2t99ps58taef3dhl8snj25j9khrlnsnxx65pjzryudtm8yqr3ezme",
			"bc1qzhc2al5ww40n2twz2nkaw2v6ar7qlsfl28pegj8ncr28jhmxx46qlm2dz6",
		}},
		{"wsh(or_b(pk(@0/*),s:pk(@1/*)))", []string{
			"md1pkwsvscq9pfdsssjjtvyyw2qfv2r32z7z883w6p2u79mg9ptsf9m5rru59s2su80aw2q4wgvn4jsxpv03dkx3",
			"md1pkwsvsc9papgfl4pkhsdyytkwl5z8lphut2hvvpp5wl4l0mn058ndxfl63kufyfsjwlt2vk57axclhqzl8cgk",
			"md1pkwsvsc22nlqmlvch5n4shwf72wvkp39rllcf36szwcer8h73mk4csl2yu529qqleaqk0gwgphkumu5w2s2vu",
			"md1pkwsvscdmsrmrwqjfp99zcyrd98kjcu8vgdtu6gt04upy3z0n8ek4aj5kk9satjt7uvuqdhuwg2tj5gw",
		}, [2]string{
			"bc1qpqw27jvp5xnjrc7qff5dt34xw96ncxljenpesz6c5r5zplpjzxcq5u4rfq",
			"bc1q8hkrvlfhemm2tf9snven80t24hsy0x46g4wl8m7waw5k598f6wesr9hfyj",
		}},
		{"tr(@0/*,pk(@1/*))", []string{
			"md1pjqu5scq9pfdsssjjtvyyw2qyj59uyw0za5z4eutks2zhqjthgx8egtq4pcwl6u5p2us6r2kr34gvat2xvf",
			"md1pjqu5sc8g2z0agd4urfpzanhaq3lcdlz64mrqgdrha0m7umapumfj075dhzfzvynh66n94yqcpzyjw0h38k",
			"md1pjqu5sc22nlqmlvch5n4shwf72wvkp39rllcf36szwcer8h73mk4csl2yu529qqleaqk0ggrrzzhsp09uxm",
			"md1pjqu5scde8wq0vdczfyy55tqsd5576trsa3p40nfpd7hsyjyf7vlx6hk2j6ckr4wf0m3spac4qge0crr4e",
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
			"md1pn9hvqcq9pfdsssjjtvyyw2qgwqzshs3eutks2h83w6pg2uzfwaqcl9pvz58pmltjs9tjrt3hcg6qlku7qs",
			"md1pn9hvqc9papgfl4pkhsdyytkwl5z8lphut2hvvpp5wl4l0mn058ndxfl63kufyfsjwlt2vusrcawyc8mjkn",
			"md1pn9hvqc26e20ur0anz7jwkzae8efejcxy50llpx82qfmryv7l68w6hzragnj3g5qrl85ze4ev3vm7pap4wk",
			"md1pn9hvqc058yacpa3hqfysjj3vzpkjnmfvwrkyx47dy9h67qjg38enum27e2ttzcw4e9lwxruftlp0f3cjmx",
		}, [2]string{
			"bc1qmj9hd2t99ps58taef3dhl8snj25j9khrlnsnxx65pjzryudtm8yqr3ezme",
			"bc1qzhc2al5ww40n2twz2nkaw2v6ar7qlsfl28pegj8ncr28jhmxx46qlm2dz6",
		}},
		{"wsh(or_b(pk(@0/*),s:pk(@1/*)))", []string{
			"md1pkwsvscq9pfdsssjjtvyyw2qfv2r32z7z883w6p2u79mg9ptsf9m5rru59s2su80aw2q4wgvn4jsxpv03dkx3",
			"md1pkwsvsc9papgfl4pkhsdyytkwl5z8lphut2hvvpp5wl4l0mn058ndxfl63kufyfsjwlt2vk57axclhqzl8cgk",
			"md1pkwsvsc22nlqmlvch5n4shwf72wvkp39rllcf36szwcer8h73mk4csl2yu529qqleaqk0gwgphkumu5w2s2vu",
			"md1pkwsvscdmsrmrwqjfp99zcyrd98kjcu8vgdtu6gt04upy3z0n8ek4aj5kk9satjt7uvuqdhuwg2tj5gw",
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
