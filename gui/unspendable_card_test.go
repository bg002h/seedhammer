package gui

import (
	"slices"
	"strings"
	"testing"

	"seedhammer.com/md"
)

// Cards of valid types that no signature can ever spend. `md address` 0.27.0
// refuses the first three ("funds sent to it may be unspendable") and gives an
// address for the last three, whose one path asks for a block and a time of the
// same lock. Made with this repository's encoder, as `md encode` refuses the
// policies.
var unspendableCards = []struct{ policy, card string }{
	{"wsh(and_v(v:pk(@0),0))", "md1pug4pqsqyqfdsssj5qqcynxj5g95zuxskxcz4q3nvn6ry620lhnvclflj0ngvgh0zex md1pug4pqsykvx3us2v244anqeuk6k7vk3rtxv3x32nwjn5prhsmsh0ncfu6sf9earlya3 md1pug4pqsfglmx665wpsc450pnq9p2zllr5p5ryvzaukay8e7sqrqn4wqy0queja2j"},
	{"wsh(and_v(v:0,pk(@0)))", "md1p3vapqsqyqfdss3e2qqvzfnvg5z6p753am4p2sgjqykuh2h37h8v74l397k706962c8 md1p3vapqs96zaqrsys5wuj8e9c0zlftr5r6cvyuk94c3kwquc0zeu8ya5mxugtgngp4d7 md1p3vapqst4qr6rggys957fw4ywu04zw8gs2cdvzx2qzgx4qpufnsmsedcm726fctr"},
	{"tr(NUMS,and_v(v:pk(@0),0))", "md1pmxm4ssqyqfdss3e2qqvp4xd9gstgxxmc4hy92ppmamjn68s9dd28xjfha47vvvpgfy md1pmxm4ss8dtqg4cyh9w8sge5g9gdgcheqcdtrrxn7vhzqqzlf7yeecqjrfkwql4afe7x md1pmxm4ssfncd3hfedqq0azd34edrydchkf6wywa4tgequ6y0e3k7mvv9hsl4xz6eg"},
	{"wsh(and_v(v:pk(@0),and_v(v:older(256),older(4194305))))", "md1p6vmpssqyqfdsssj5qqcynxnpfxdwqqqqpqpcqzqqqqsks883w6pg25z9m5r5avxh79kvhq8 md1p6vmpssyx8egtq4pcwl6u5p2us6r6zsnl2rd0q6gghvalgy07r0ck4wcczznc6hghkzvf7ep md1p6vmpss23m7halwd7s7d5e8l2xm3y3xzfmadfj6e20ur0anz7jwkzae8efqlcqny2dzeyfxg"},
	{"wsh(and_v(v:pk(@0),and_v(v:after(900000),after(1800000000))))", "md1pact5qsqyqfdsssj5qqcynxnpfxddsqrdm5pk66f6gqqks883w6pg25z9m54xk6hpfa3almn md1pact5qsyx8egtq4pcwl6u5p2us6r6zsnl2rd0q6gghvalgy07r0ck4wcczzvqk5ghp74q0gr md1pact5qs23m7halwd7s7d5e8l2xm3y3xzfmadfj6e20ur0anz7jwkzae8efqqqvsy267qdch2"},
	{"tr(NUMS,and_v(v:pk(@0),and_v(v:older(256),older(4194305))))", "md1p3z7aqsqyqfdsssj5qqcr2v6v9ye4cqqqqyq8qqgqqqzz6qu79mg9p2sghwm5nuzm2x3lzxw md1p3z7aqs9qcl9pvz58pmltjs9tjrg0g2z0agd4urfpzanhaq3lcdlz64mrqg3gpgdkg9zc5wv md1p3z7aqsg6806lhaeh6reknylagmwyjycf8044xtt9flsdlkvt6f6cthyl9ywywfqqfpm4tvu"},
}

const nobodySentence = "NOBODY can ever spend from this card"

// TestUnspendableCardIsWarnedOnEveryRoad: no road leads to a plate or past an
// address screen of such a card without a word.
func TestUnspendableCardIsWarnedOnEveryRoad(t *testing.T) {
	for _, c := range unspendableCards {
		for _, r := range exampleHashRoads(t) {
			t.Run(r.name+"/"+c.policy, func(t *testing.T) {
				if r.name == "inspect" { // the device derives no address of these
					r.next = "Complex policy - display only."
				}
				if !walkRoadTo(t, r, strings.Fields(c.card), nobodySentence) {
					t.Errorf("no warning before %q", r.next)
				}
			})
		}
	}
}

// TestDeadBranchIsNotCalledOpen: a path that nobody can ever spend is not named
// as one that is open without a key.
func TestDeadBranchIsNotCalledOpen(t *testing.T) {
	// wsh(or_i(pk(@0),and_v(v:older(256),older(4194305))))
	const card = "md1pka5pqsqyqfdsssj5qqcyexzjv6uqqqqzqrsqyqqqppdqw0za5zs4gythgxy79pz87pr5dtj md1pka5pqsy0jskp2rsal4egz4ep5859p875x67p5s3wem7sgluxl3d2a3syxs9vjupykwfc5nd md1pka5pqstha0m7umapumfj075dhzfzvynh66n94j5lcxlmx9ayav9mj0jjqne7emvccyp37t"
	for _, r := range exampleHashRoads(t) {
		t.Run(r.name, func(t *testing.T) {
			if walkRoadTo(t, r, strings.Fields(card), "can be spent with NO key") {
				t.Error("the card is said to be open without a key")
			}
		})
	}
}

// TestUnspendableCardHasNoAddress: the device gives no address to pay to for a
// wallet that can never pay out.
func TestUnspendableCardHasNoAddress(t *testing.T) {
	for _, c := range unspendableCards {
		chunks := strings.Fields(c.card)
		tpl, keys, err := md.ExpandWalletPolicyChunks(chunks)
		if err != nil {
			t.Fatalf("%s: %v", c.policy, err)
		}
		if _, ok := policyAddressAt(chunks, tpl, keys); ok {
			t.Errorf("%s: the device derives addresses", c.policy)
		}
		lines, err := walletPolicyConsentLines(chunks, nil)
		if err != nil {
			t.Fatalf("%s: %v", c.policy, err)
		}
		if !slices.Contains(lines, "This device can't derive") {
			t.Errorf("%s: the consent reads\n%s", c.policy, strings.Join(lines, "\n"))
		}
	}
}
