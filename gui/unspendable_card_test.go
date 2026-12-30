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
	{"wsh(and_v(v:pk(@0),0))", "md1pnqgussqyqfdsssj5qqcynxj5g95zuxskxcx4zsqqqqqqvmy7sexjnlu740fupz9gww29 md1pnqguss9umx8evcdreq5c4ttmxpned4duedzxkvezdz4xa98gz80phpvgva2ue3jerdhx md1pnqguss2l8s50andd28qcv268seszs4p0l36q6pjxpw7twjrulgqpstdc4kxsf53y45"},
	{"wsh(and_v(v:0,pk(@0)))", "md1pu7yfqsqyqfdss3e2qqvzfnvg5z6p753am4r23gqqqqqqysp9h964u056a9vwn25vfa9g md1pu7yfqs9em84t596q8qfpgaey0jts797jk8g84scfevtt3rvupes79ncnxtx4fhk997dj md1pu7yfqsgwfm6spap5yzgz60yh2j8w8638r5g9vxkpr9qpyr2sq7yecnacrqqhvjzym9"},
	{"tr(NUMS,and_v(v:pk(@0),0))", "md1pajpsssqyqfdss3e2qqvp4xd9gstgxxmc4hyd29qqqqqqqwlwu573upg6pdgp7gyx6xen md1pajpsss8t23ek6kq3tsfw2u0q3ngs2s6330jps6kxxd8uewyqq97nufsvpn5z8uz5nwtl md1pajpssstnsqeuxcm5uksq873xc6uk3jxutmya8z8w645vswdz8ucm0czvdarlu74qra"},
	{"wsh(and_v(v:pk(@0),and_v(v:older(256),older(4194305))))", "md1pnwptqsqyqfdsssj5qqcynxnpfxdwqqqqpqpcqzqqqqsks883w6pg652qqqqqq7a368ulzr2m7d md1pnwptqsy9m5rru59s2su80aw2q4wgdpapgfl4pkhsdyytkwl5z8lphut2hvvpp0d6thrrxn2jxe md1pnwptqs23m7halwd7s7d5e8l2xm3y3xzfmadfj6e20ur0anz7jwkzae8efqfxwuafdnkj6y4"},
	{"wsh(and_v(v:pk(@0),and_v(v:after(900000),after(1800000000))))", "md1p6xxassqyqfdsssj5qqcynxnpfxddsqrdm5pk66f6gqqks883w6pg652qqqqqq0y5c2pqqwtlmy md1p6xxassy9m5rru59s2su80aw2q4wgdpapgfl4pkhsdyytkwl5z8lphut2hvvpph7kw0w4ervzrz md1p6xxass23m7halwd7s7d5e8l2xm3y3xzfmadfj6e20ur0anz7jwkzae8efqhgzyyh95qf9cx"},
	{"tr(NUMS,and_v(v:pk(@0),and_v(v:older(256),older(4194305))))", "md1p627hqsqyqfdsssj5qqcr2v6v9ye4cqqqqyq8qqgqqqzz6qu79mg9r23gqqqqqpjemz7c8z4ty3 md1p627hqsyqhwsv0jskp2rsal4egz4ep5859p875x67p5s3wem7sgluxl3d2a3syh5s9xhndkum6w md1p627hqsg6806lhaeh6reknylagmwyjycf8044xtt9flsdlkvt6f6cthyl9yaye2ush62062c"},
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
	const card = "md1pmqdnqsqyqfdsssj5qqcyexzjv6uqqqqzqrsqyqqqppdqw0za5z34g5qqqqqqmqn6g0kwpfxvf md1pmqdnqsypwaqcl9pvz58pmltjs9tjrg0g2z0agd4urfpzanhaq3lcdlz64mrqzd9zkzaxzap2j md1pmqdnqsgyx3m7halwd7s7d5e8l2xm3y3xzfmadfj6e20ur0anz7jwkzae8efqdwhj4qgpmyhdr"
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
