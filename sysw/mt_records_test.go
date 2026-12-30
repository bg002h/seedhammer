package sysw

import (
	"reflect"
	"strings"
	"testing"
)

// Fixtures shared with package mt's tests: the pinned "even" vector (a real
// signed 222-byte tx, set 0xd5717), the smuggled-entropy string and the
// foreign-set-id set, all produced by the independent Python encoder. The
// expectations here are the RUST primary's answers (me-cli sysw::mt tests).
var mtEven = []string{
	"mt1p64chqq9qqqqgqqqqqqqyqherdfykhhpey6z2cvafak8804qd7g0dl6v8ex9wr2cvky023sdu3a3jt9kk9kf",
	"mt1p64chqq9qqphgdqqqqqqqq0mllllupyqj6vqqqqqqqqzcqpfsw7ph2rt5w54kt768636clsuspvzvuar3fcw",
	"mt1p64chqq9qqzj8yqpnzw4vl2rwffqyqqqqqkqq282yyhc2vavd20hvk94pz39hts3u5s9a0qk4x2af8xrd8hm",
	"mt1p64chqq9qqrqfrnq3qzyp77h37cnxzvwutegzmzy5zrrrfvrpykdfsckvk03dcq6rcjtvlsj20mpprffz3kd",
	"mt1p64chqq9qqylgpzqmhcwhuupdvnrc82rncvzzdahpgjsdwgu52jd7vmxsve9x3w5ujeqyss872ftn0072q8k",
	"mt1p64chqq9qq9qdcc7h75twfxyf340c4sgqzhfdq6xtgt7zhxngpwa049l0z59l6jqcqqqqqq0ynq8mcm0lj0x",
}

const mtSmuggled = "mt1pm6kmqqqqqq4w46h2at4w46h2at4w46h2at4w46h2at4w46h2at4w46h2at4w4sqxxtg7uwrnug7"

// The pair of mt/testdata/anchor_parent_v1.json.
const anchorParent = "parent:03000000011e5a0c472d4b278c7e1855e4ee6145a703ec7ce793971772c11d04d5e03c41bf0000000000fdffffff0200f2052a0100000016001473ff93c90eade0c71d8a225933cf1a7e55be6aca00000000000000000451024e7300000000"

var anchorPayment = []string{
	"mt1pt62xqq9qqqqvqqqqqqqyp06dzm6fqu0ywy42d9wnq9zcrwzk4vcc8u0354g5lpq04aamaagrsym3m94vm9ldql",
	"mt1pt62xqq9qqpqyqqqqqqlhllllue5d33tef9rdt8nhtymakm28n93e85jfz3vwmt8rav7nmutsgzryudlttatnyc",
	"mt1pt62xqq9qqz3t9sqqqqqqq0mlllluqlpjs99gqsqqqqzcqpf9el59w505aj2pmy2smqgzadf2cvtja28ntaluk3",
	"mt1pt62xqq9qqr6zvpj3qqqfrnq3qzyqgrgjf9jk7us06v9jnj7jwlu0hjceq4l8nelrppajkzdycpt5tgrpfnwysw",
	"mt1pt62xqq9qqy29ctrtgzyqtxqjeppsg9mrq5fqnn0h5sh2zkwc26ljrydx6q88ml6pznul28vqg6ly5nr9nmyvs2",
	"mt1pt62xqq9qq9yypmswynrswzhdmwf6md9clna593w88xpkk8yhmvup3khx9gn8n0cjsqqqqqquf2xpwhq7rkl2",
}

const evenTxRecord = "tx:020000000001017c8da925af70e49a12b0cea7b639df5037c87b7fa61f262b86ac32c47aa3ba1a0000000000fdffffff02404b4c0000000000160014c1de0dd435d1d4ad97ed1f51d63f91c800cc4eab3ea1b92901000000160014751097c299d6354fbb2c5a84512dd708f2902f5e0247304402207debc7d89984c7717940b622504318d2c184966a618b32cf8b700d0f125b3ffa02206ef875f9c0b5931e0ea1cf0c109bdb8512835c8e51526f99b3419929a2ea7259012103718f5fd45b926226357e2b0400574b41a32d0bf0ae69a02eebea5fbc542ff52060000000"

func TestClassifyMtAndTxRecordsMatchesTheRustPrimary(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  Class
	}{
		{"mt1 plain", mtEven[0], ClassMt},
		{"mt1 leading space", " " + mtEven[0], ClassMt},
		{"mt1 damaged (no correction)", mtEven[0][:len(mtEven[0])-1] + "y", ClassUnknown},
		{"mt1 mixed case", "M" + mtEven[0][1:], ClassUnknown},
		{"tx: real transaction", evenTxRecord, ClassTx},
		{"tx: hex, not a transaction", "tx:abab", ClassUnknown},
		{"tx: not hex", "tx:zz", ClassUnknown},
		{"tx: uppercase hex refused", "tx:ABAB", ClassUnknown},
		{"parent: without witnesses", anchorParent, ClassParent},
		{"parent: with witnesses", "parent:" + evenTxRecord[len("tx:"):], ClassUnknown},
		{"parent: hex, not a transaction", "parent:abab", ClassUnknown},
		{"parent: not hex", "parent:zz", ClassUnknown},
		{"parent: uppercase hex refused", "parent:" + strings.ToUpper(anchorParent[len("parent:"):]), ClassUnknown},
		{"parent: empty", "parent:", ClassUnknown},
	}
	for _, c := range cases {
		if got := Classify(c.input); got != c.want {
			t.Errorf("%s: Classify = %v, want %v (Rust's answer)", c.name, got, c.want)
		}
	}
	if ClassMt.IsSecret() || ClassTx.IsSecret() || ClassParent.IsSecret() {
		t.Error("mt records are engraved in cleartext; the class must not claim secrecy")
	}
}

func TestMTUnconfirmedMatchesTheRustPrimary(t *testing.T) {
	seed := "abandon abandon abandon abandon abandon abandon " +
		"abandon abandon abandon abandon abandon about"
	cases := []struct {
		name    string
		records []string
		want    []int
	}{
		{"complete set confirms", mtEven, nil},
		{"one chunk missing marks every member", mtEven[:5], []int{0, 1, 2, 3, 4}},
		{"a single chunk alone", mtEven[:1], []int{0}},
		// The semantic arm: complete, BCH-valid, reassembles -- and is 32
		// bytes of entropy, not a transaction.
		{"smuggled entropy", []string{mtSmuggled}, []int{0}},
		// Indices are into the CALLER'S slice, whatever else it holds.
		{"caller indices", []string{seed, mtEven[0]}, []int{1}},
		// Other classes are never reported; the tx: record needs no walk.
		{"other classes untouched", []string{seed, evenTxRecord}, nil},
	}
	for _, c := range cases {
		got := MTUnconfirmed(c.records)
		if len(got) == 0 && len(c.want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: MTUnconfirmed = %v, want %v", c.name, got, c.want)
		}
	}
	// A payment that spends a pay-to-anchor output confirms beside its parent alone.
	if got := MTUnconfirmed(anchorPayment); !reflect.DeepEqual(got, []int{0, 1, 2, 3, 4, 5, 6}[:len(anchorPayment)]) {
		t.Errorf("anchor without its parent: got %v", got)
	}
	if got := MTUnconfirmed(append([]string{anchorParent}, anchorPayment...)); len(got) != 0 {
		t.Errorf("anchor beside its parent: got %v", got)
	}
	// Two sets grouped apart: the complete one confirms beside a stranger.
	mixed := append(append([]string{}, mtEven...), mtSmuggled)
	if got := MTUnconfirmed(mixed); !reflect.DeepEqual(got, []int{6}) {
		t.Errorf("grouping: got %v, want [6]", got)
	}
}
