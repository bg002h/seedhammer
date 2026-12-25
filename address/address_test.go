package address

import (
	"errors"
	"testing"

	"seedhammer.com/bip380"
	"seedhammer.com/nonstandard"
)

// PROVENANCE OF THE FIXTURES BELOW — read before adding to them.
//
// Where they came from: upstream `seedhammer`, commit 309ad2b (2023-05-31),
// the commit that created this package. Unchanged since, apart from f5889ea
// removing the unsorted multi() variant and 5f63161 adding networks. They have
// shipped on every SeedHammer II since.
//
// What they are NOT: published. No BIP publishes an address for most of these
// shapes, so these expected values were produced by this implementation and
// then frozen. Left unlabelled, that is self-agreement wearing the costume of a
// test — the whole reason S0 exists.
//
// What they therefore prove, and it is worth having: a REGRESSION LOCK. This
// code still derives what it derived in 2023, on hardware in the field. That is
// a real property and a different one from standard conformance.
//
// Where conformance lives: bip_vectors_test.go, against vendored published
// vectors (testdata/bips/README.md). Coverage of the shapes below, measured
// rather than assumed:
//
//	pkh(...)                  NO published anchor — BIP-44 publishes no vectors
//	wpkh(...)                 anchored, BIP-84 (address, quoted)
//	sh(wpkh(...))             NO published anchor — BIP-49's are testnet upub,
//	                          which ParseExtendedKey rejects; needs a SLIP-132
//	                          rewrite, deliberately not invented in a test
//	tr(...)                   anchored, BIP-86 (address + scriptPubKey, quoted)
//	wsh(sortedmulti(...))     script anchored, BIP-383; the wsh wrap is composed
//	sh(wsh(sortedmulti(...))) nesting anchored, BIP-143 + BIP-383
//	sh(sortedmulti(...))      order + script + address anchored, BIP-67
//
// So two rows have no external anchor at all. Do not read the green suite as
// saying otherwise, and do not add a new fixture here without asking which row
// it lands in.
//
// xpubs is package-level so Find tests can reference the same fixtures.
var xpubs = []string{
	"xpub6DiYrfRwNnjeX4vHsWMajJVFKrbEEnu8gAW9vDuQzgTWEsEHE16sGWeXXUV1LBWQE1yCTmeprSNcqZ3W74hqVdgDbtYHUv3eM4W2TEUhpan",
	"xpub6DjrnfAyuonMaboEb3ZQZzhQ2ZEgaKV2r64BFmqymZqJqviLTe1JzMr2X2RfQF892RH7MyYUbcy77R7pPu1P71xoj8cDUMNhAMGYzKR4noZ",
	"xpub6DnT4E1fT8VxuAZW29avMjr5i99aYTHBp9d7fiLnpL5t4JEprQqPMbTw7k7rh5tZZ2F5g8PJpssqrZoebzBChaiJrmEvWwUTEMAbHsY39Ge",
}

func TestAddresses(t *testing.T) {
	tests := []struct {
		desc     string
		receives []string
		changes  []string
	}{
		{
			"pkh(" + xpubs[0] + ")",
			[]string{"1M88vKcJFc4KPAe5RHXsuJqWcg3muStyK4", "1DyJom6LUg98zbcff7Y3vnh6kYpERcMys3", "1HPR4dJ2W4i9Q4FnkyYGs41d1CczxQuwiA"},
			[]string{"12fk5WJ9AtzQzRWFtCabn8Wh45zmjmcpFR", "1A6QmCc5cqhtyzmgMmEKFWc7eP8mvyUcFJ", "18vo9Lf4vaGUzgji8bGQ1LQ5zxU5yh2DDB"},
		},
		{
			"wpkh(" + xpubs[0] + ")",
			[]string{"bc1qmj7qns4exnh8p6a9xndvz34msj72arnxl3sapx", "bc1q3er64jwge5sfezr6ymkt6d9l79zcvs8z20n5xz", "bc1qkwl5qpx6k93cqmnygn6kgucgka8q3z4kur2nm8"},
			[]string{"bc1qzf97gj5h2ryu2f8lpx8940dkn4vk8g6xx3gwlg", "bc1qvwlscfgdmtkna074wylrvqly4w6nlpklsmyx7x", "bc1q2m6hyqsnxwqp6f0mlcp6yh896rsmqw3ugj26hr"},
		},
		{
			"sh(wpkh(" + xpubs[0] + "))",
			[]string{"354hXbgwGRqHXywh9ZESRXWW4zxrpeScXQ", "37cG1ZYNKcQYikRkdmJKKKfXxiVbk6ywiJ", "3KwWvmB9DsRJLGt11ozWLPsdbw5GfbAqjb"},
			[]string{"35c95EWSNQJCyh7uNVZ4rp2hf41GUsgdLn", "3GWo6g2n5iBwtadHgJqYyL1UMEvAwSTUg7", "3Ho1jfnTtDaW5isJfgjMY3v3rQMwDDyVQt"},
		},
		{
			"tr(" + xpubs[0] + ")",
			[]string{"bc1ppeya86zv0hnpzrvh7czgqxkn5zjxxymxd6nqplhhx7fejxvhk0ysp7zekg", "bc1pqhh2d3sdktkfvneee95mlv99t0cddcy3vpk5fglz78jm3e55zydqj5wycf", "bc1px4k4y20vusff4v0xvpgwslda2s2fuajmn8eypt28ae4r73jlut7s8y5tq6"},
			[]string{"bc1px5xqncrjm3823nervn3epj2al0adt79aaa56jvxpvzy29stvjn2q2jruge", "bc1p5u5rrr4lczraxkq3xwdjxh98fkl4sjuswwxgwj2uw3rdfwjp8uusp2ymfr", "bc1pvhsgwwmthv864r4kt2g65323jau4ge0y4k4qufqjzvfzsk4d60fq7pe6xx"},
		},
		{
			"wsh(sortedmulti(1," + xpubs[0] + "))",
			[]string{"bc1qm78sug9d6g4jwlk9qulgtcp9ghepn2xjfz8xdhpa8g3q3hzcl8nsfez8at", "bc1q6uk7f77v7lspm803kjgvfpmreumdnjgaksfq3mvuhzc0zwvcy83qedrjvj", "bc1qntv6z9lyzxedfp63qgr7pm2gk9uzfjjzhhzm5j8599u6m89h2q6q3fzhu6"},
			[]string{"bc1qe3x073dtr0vy8xd342ctnsdzfz5ule53ul933jutx5yesxj3032qzmp8pj", "bc1q4yx84f5t2zgk24dcn87azhhvuxwr2psduhy4pl8vzrjv28zvazfs82u368", "bc1qxx0tjkg3qce48nvjyrnqssc9evqh25guursx7uk7uvkx6njj92vs40pp2u"},
		},
		{
			"wsh(sortedmulti(1," + xpubs[0] + "/1234/<5;6>/*))",
			[]string{"bc1qt77623mmw4lnsewlmt9cs60yvxpwks540ygtzkakdf8xaa4ahsvqcma0k0", "bc1qz6qz4m3uj40cpqt6s4nmg9jew66qzmthrun95mxy5662u3ldwdaqj8edge"},
			[]string{"bc1qc8gz4sw524pje9lwz5ujjrxvha774e8w6a2xul4jt8eed7h7hcvsc6cm4y", "bc1qwh9lhlgx9an4kz3s9qtrfm3xyvms84lkjy4paflg408vswjq4zcqx2xzlp"},
		},
		{
			"sh(wsh(sortedmulti(2," + xpubs[0] + "," + xpubs[1] + "," + xpubs[2] + ")))",
			[]string{"3EECinK7zYPwa4bR53mbGiuLrbU2V9waHg", "34EqecNrmzM2v2Qx7MvaU49FEsdpxjsRw3"},
			[]string{"3L7AnrmQiSuAPNTX73d8zdfu5o2hUe3V6C", "3Hp5QsDqFGpDoYfiBV1uPctKE5MYaxfqNK"},
		},
		{
			"sh(sortedmulti(2," + xpubs[0] + "," + xpubs[1] + "," + xpubs[2] + "))",
			[]string{"3DwWNBMDdsP5Tf9wYyGT7qMkCEe5mTC3U3", "334QzbkBDRWfBWuE8Qhj5dXigYZpt7tpcT"},
			[]string{"39DByP7DcYyQHLhwYewbnN92e2T9Nz4n81", "3DwUtJerhAjkm2UALCkQkNFnrPgFmMZ9hT"},
		},
	}
	for _, test := range tests {
		desc, err := nonstandard.OutputDescriptor([]byte(test.desc))
		if err != nil {
			t.Fatalf("%s: %v", test.desc, err)
		}
		for i, want := range test.receives {
			got, err := Receive(desc, uint32(i))
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("descriptor %s: got address %d:%s, want %s", test.desc, i, got, want)
			}
		}
		for i, want := range test.changes {
			got, err := Change(desc, uint32(i))
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("descriptor %s: got change address %d:%s, want %s", test.desc, i, got, want)
			}
		}
	}
}

func TestFind(t *testing.T) {
	wpkh, err := nonstandard.OutputDescriptor([]byte("wpkh(" + xpubs[0] + ")"))
	if err != nil {
		t.Fatal(err)
	}
	multi, err := nonstandard.OutputDescriptor([]byte("wsh(sortedmulti(1," + xpubs[0] + "/1234/<5;6>/*))"))
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name      string
		desc      string // built below
		cand      string
		wantChain int
		wantIndex uint32
		wantFound bool
		wantErrIs error // nil = no error
	}{
		{"wpkh receive[2]", "wpkh", "bc1qkwl5qpx6k93cqmnygn6kgucgka8q3z4kur2nm8", 0, 2, true, nil},
		{"wpkh change[1]", "wpkh", "bc1qvwlscfgdmtkna074wylrvqly4w6nlpklsmyx7x", 1, 1, true, nil},
		{"wpkh foreign", "wpkh", "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4", 0, 0, false, nil},
		{"multi receive[0]", "multi", "bc1qt77623mmw4lnsewlmt9cs60yvxpwks540ygtzkakdf8xaa4ahsvqcma0k0", 0, 0, true, nil},
		{"multi change[1]", "multi", "bc1qwh9lhlgx9an4kz3s9qtrfm3xyvms84lkjy4paflg408vswjq4zcqx2xzlp", 1, 1, true, nil},
		{"unparseable", "wpkh", "not-an-address", 0, 0, false, ErrAddrUnparseable},
		{"wrong network (testnet bech32)", "wpkh", "tb1qw508d6qejxtdg4y5r3zarvary0c5xw7kxpjzsx", 0, 0, false, ErrAddrWrongNetwork},
	}
	pick := func(n string) *bip380.Descriptor {
		if n == "multi" {
			return multi
		}
		return wpkh
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ch, idx, found, err := Find(pick(c.desc), c.cand, 20)
			if c.wantErrIs != nil {
				if !errors.Is(err, c.wantErrIs) {
					t.Fatalf("err=%v want %v", err, c.wantErrIs)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if found != c.wantFound || (found && (ch != c.wantChain || idx != c.wantIndex)) {
				t.Fatalf("got (chain=%d idx=%d found=%v) want (%d %d %v)", ch, idx, found, c.wantChain, c.wantIndex, c.wantFound)
			}
		})
	}
}

func TestFindKeylessNoPanic(t *testing.T) { // R0-I1: must error, never panic
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Find panicked on keyless descriptor: %v", r)
		}
	}()
	keyless := &bip380.Descriptor{Type: bip380.Singlesig, Script: bip380.P2WPKH} // no Keys
	_, _, found, err := Find(keyless, "bc1qkwl5qpx6k93cqmnygn6kgucgka8q3z4kur2nm8", 20)
	if found || !errors.Is(err, ErrUnsupported) {
		t.Fatalf("keyless: found=%v err=%v want ErrUnsupported", found, err)
	}
}

func TestFindPropagatesDerivationError(t *testing.T) { // R0-I2/§2.1b: don't swallow as a non-match
	// A range element where End != Index+1 makes derivePubKey return
	// "unsupported range path element"; Find must propagate it, not silently
	// compare "" == want and report not-found.
	desc, err := nonstandard.OutputDescriptor([]byte("wpkh(" + xpubs[0] + "/1234/<5;7>/*)"))
	if err != nil {
		t.Fatal(err)
	}
	_, _, found, ferr := Find(desc, "bc1qkwl5qpx6k93cqmnygn6kgucgka8q3z4kur2nm8", 20)
	if found || ferr == nil {
		t.Fatalf("want propagated derivation error, got found=%v err=%v", found, ferr)
	}
}

// Bug hunt 2026-11-25 SH#6: with no key holding a multipath step there is no
// change chain (Rust md-codec 0.48.7 refuses chain 1); Change refused to
// re-derive the receive chain under that name, and Find scans receive only.
func TestNoMultipathHasNoChangeChain(t *testing.T) {
	bare, err := nonstandard.OutputDescriptor([]byte("wpkh(" + xpubs[0] + "/*)"))
	if err != nil {
		t.Fatal(err)
	}
	if HasChangeChain(bare.Keys) {
		t.Fatal("HasChangeChain(@0/*) = true")
	}
	recv0, err := Receive(bare, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Change(bare, 0); !errors.Is(err, ErrNoChangeChain) {
		t.Fatalf("Change(@0/*) = (%s, %v), want ErrNoChangeChain; receive 0 is %s", got, err, recv0)
	}
	if chain, idx, found, err := Find(bare, recv0, 20); err != nil || !found || chain != 0 || idx != 0 {
		t.Fatalf("Find(receive 0) = (%d, %d, %v, %v)", chain, idx, found, err)
	}
	if _, _, found, err := Find(bare, "bc1qkwl5qpx6k93cqmnygn6kgucgka8q3z4kur2nm8", 20); found || err != nil {
		t.Fatalf("Find(non-member) = found %v err %v, want a clean miss", found, err)
	}
	for _, s := range []string{"wpkh(" + xpubs[0] + "/<0;1>/*)", "wpkh(" + xpubs[0] + ")"} {
		d, err := nonstandard.OutputDescriptor([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		if !HasChangeChain(d.Keys) {
			t.Fatalf("HasChangeChain(%s) = false", s)
		}
		if _, err := Change(d, 0); err != nil {
			t.Fatalf("Change(%s): %v", s, err)
		}
	}
}

func TestEmptyAddressDescriptor(t *testing.T) {
	d := &bip380.Descriptor{Type: bip380.Singlesig, Script: bip380.P2WPKH}
	if _, err := Change(d, 0); !errors.Is(err, ErrUnsupported) {
		t.Errorf("empty change: %v", err)
	}
	if _, err := Receive(d, 0); !errors.Is(err, ErrUnsupported) {
		t.Errorf("empty receive: %v", err)
	}
	if Supported(d) {
		t.Error("empty descriptor supported")
	}
}
func TestAddressPathShape(t *testing.T) {
	for _, path := range []string{"/*/*", "/<0;1>/<0;1>/*", "/*/0", "/0/*", "/<0;1>/*", "/*"} {
		d, err := nonstandard.OutputDescriptor([]byte("wpkh(" + xpubs[0] + path + ")"))
		if err != nil {
			t.Fatal(path, err)
		}
		want := path == "/0/*" || path == "/<0;1>/*" || path == "/*"
		if Supported(d) != want {
			t.Errorf("path %s want supported=%v", path, want)
		}
	}
}
