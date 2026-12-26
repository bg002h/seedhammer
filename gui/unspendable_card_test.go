package gui

import (
	"slices"
	"strings"
	"testing"

	"seedhammer.com/md"
)

// Cards of valid types that no signature can ever spend. `md address` 0.27.0
// refuses each of them ("funds sent to it may be unspendable"). Made with this
// repository's encoder, as `md encode` refuses the policies.
var unspendableCards = []struct{ policy, card string }{
	{"wsh(and_v(v:pk(@0),0))", "md1pug4pqsqyqfdsssj5qqcynxj5g95zuxskxcz4q3nvn6ry620lhnvclflj0ngvgh0zex md1pug4pqsykvx3us2v244anqeuk6k7vk3rtxv3x32nwjn5prhsmsh0ncfu6sf9earlya3 md1pug4pqsfglmx665wpsc450pnq9p2zllr5p5ryvzaukay8e7sqrqn4wqy0queja2j"},
	{"wsh(and_v(v:0,pk(@0)))", "md1p3vapqsqyqfdss3e2qqvzfnvg5z6p753am4p2sgjqykuh2h37h8v74l397k706962c8 md1p3vapqs96zaqrsys5wuj8e9c0zlftr5r6cvyuk94c3kwquc0zeu8ya5mxugtgngp4d7 md1p3vapqst4qr6rggys957fw4ywu04zw8gs2cdvzx2qzgx4qpufnsmsedcm726fctr"},
	{"tr(NUMS,and_v(v:pk(@0),0))", "md1pmxm4ssqyqfdss3e2qqvp4xd9gstgxxmc4hy92ppmamjn68s9dd28xjfha47vvvpgfy md1pmxm4ss8dtqg4cyh9w8sge5g9gdgcheqcdtrrxn7vhzqqzlf7yeecqjrfkwql4afe7x md1pmxm4ssfncd3hfedqq0azd34edrydchkf6wywa4tgequ6y0e3k7mvv9hsl4xz6eg"},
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
