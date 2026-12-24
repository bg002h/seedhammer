package gui

import "testing"

// F-580: `md encode` writes a short key-less template as ONE unchunked string
// (this 2-of-3, fingerprints given), and `me bundle` tells the holder to push
// it and engrave. Engrave Multisig must say the card has no keys, and Wallet
// Policy, which it names, must take the card alone and with its key cards.
func TestFixShMultisigKeylessSingleString(t *testing.T) {
	const tmpl = "md1pqjtvyyyhqqxppcgsc97v883w6pfqqqqqqvqqqqqpql7k2e6rxrd8s4"
	keys := []string{
		"mk1qp5lhtzqqsqmq26yqdeutks2lcztpqyqsqygpqyqsqygpqyqsqyg8qyqsqyqfz9jrcqqqqqqy7mptmv27r09awfl80jf6zktzqgy9uq6t8fq",
		"mk1qp5lhtzphj7a2d84fj3g3ujkhe3tcgzlc0pnr7qrjcc4xdakk203mevvcydc5rz5nle3sm3q9l4jn0zjvyy3he8envs6w0y9wv4tge7rwudp",
		"mk1qp5lhtzza6um6ld98ha4mh5mfg",
		"mk1qpgx3xzqqsqmq26yqvqqqqqplcztpqyqsqygpqyqsqygpqyqsqyg8qyqsqyqfz9jrcqqqqqq6lsfkntz9ggrcvyqq3yzgzhlmz0v3kwaf6cq",
		"mk1qpgx3xzp223dftdmemgsjhngm2cv5x5dka7wxkczuqk2fq75xg9wkhtgxamnarwuxw9lrwvkf8kwhdddjgzp56thkxuyz239uepq82ujtjc6",
		"mk1qpgx3xzz5fhjjpss849ln0s6ld",
		"mk1qpzfklzqqsqmq26yqvqqqqqzlcztpqyqsqygpqyqsqygpqyqsqyg8qyqsqyqfz9jrcqqqqqqy2qyjndq5m68s648lvhmcpxhxqdw0544qdma",
		"mk1qpzfklzpd2x9rrkyphe36dv8japh43lktf5c0csz8x0ue7yug4fmduwyznj2ccfvkv95rgs8szw4e6crs076v4jr23dpyhvgrjvysw050gdy",
		"mk1qpzfklzzdha5qnd0g9mdvprhcx",
	}
	for _, tc := range []struct {
		name    string
		records []string
		proof   bool // Wallet Policy shows addresses
	}{
		{"alone", []string{tmpl}, false},
		{"with key cards", append([]string{tmpl}, keys...), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pl := newPlatform()
			pl.display = sh2DisplaySize
			ctx := NewContext(pl)
			ctx.syswBundleSeeds = append([]string(nil), tc.records...)
			frame, quit := runUI(ctx, func() { supplyMultisigPolicyFlow(ctx, &descriptorTheme) })
			defer quit()
			if c, ok := pumpUntil(frame, "md1 descriptors: 1", 64); !ok {
				t.Fatalf("md1 never reached the gatherer: %q", c)
			}
			click(&ctx.Router, Button3)
			if c, ok := pumpUntil(frame, "This policy card has no keys", 64); !ok {
				t.Errorf("Engrave Multisig: %q", c)
			}

			g := &bundleGatherer{}
			for _, s := range tc.records {
				g.offer(mdmkText(s))
			}
			md1, ok := walletPolicyMd1(g.cards)
			if !ok {
				t.Fatalf("Wallet Policy does not take %d cards", len(g.cards))
			}
			keyCards, err := walletPolicyKeyCards(g.cards)
			if err != nil {
				t.Fatalf("key cards: %v", err)
			}
			lines, err := walletPolicyConsentLines(md1, keyCards)
			if err != nil {
				t.Fatalf("Wallet Policy refuses the set: %v", err)
			}
			if got := uiContains(lines[len(lines)-1], "bc1q"); got != tc.proof {
				t.Errorf("address proof = %v, want %v: %q", got, tc.proof, lines)
			}
		})
	}
}
