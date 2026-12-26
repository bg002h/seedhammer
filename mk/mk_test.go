package mk

import (
	"errors"
	"testing"
)

func TestParseHeader(t *testing.T) {
	// V1 chunk 0 (chunked, index 0 of 2) and chunk 1 (index 1 of 2).
	const c0 = "mk1ppzg69pqpcq3zg3ngj4thnxaq5zg3vs7zqsrqqdt4w46h2at4w46h2at4w46h2at4w46h2at4w46h2at4w46h2at4vp3k5dvuamw3zatjhuw"
	const c1 = "mk1ppzg69ppsnz4v7cjv3qfjhf76k4t5pt96u0psdrqfqvll8qh7h5athg83uwje5l4wv2xvcs55r3l5"
	h0, err := ParseHeader(c0)
	if err != nil {
		t.Fatalf("ParseHeader(c0): %v", err)
	}
	if !h0.Chunked || h0.TotalChunks != 2 || h0.ChunkIndex != 0 {
		t.Fatalf("c0 header = %+v; want chunked total=2 index=0", h0)
	}
	h1, err := ParseHeader(c1)
	if err != nil {
		t.Fatalf("ParseHeader(c1): %v", err)
	}
	// R0-C1 guard: chunk_index is 0-based verbatim (NOT value-1) — chunk 1 is index 1.
	if !h1.Chunked || h1.TotalChunks != 2 || h1.ChunkIndex != 1 {
		t.Fatalf("c1 header = %+v; want chunked total=2 index=1", h1)
	}
	// Both chunks share chunk_set_id.
	if h0.ChunkSetID != h1.ChunkSetID {
		t.Fatalf("chunk_set_id mismatch: %d vs %d", h0.ChunkSetID, h1.ChunkSetID)
	}
}

func TestFiveBitToBytes(t *testing.T) {
	// 8 zero symbols = 40 bits = 5 bytes, zero padding → ok.
	out, err := fiveBitToBytes([]byte{0, 0, 0, 0, 0, 0, 0, 0})
	if err != nil || len(out) != 5 {
		t.Fatalf("zero pad: out=%v err=%v", out, err)
	}
	// A symbol >= 32 → reject.
	if _, err := fiveBitToBytes([]byte{0, 32}); !errors.Is(err, errMalformedPadding) {
		t.Fatalf("symbol>=32: want errMalformedPadding, got %v", err)
	}
	// Non-zero trailing pad bits → reject (one symbol = 5 bits, all leftover, value 1).
	if _, err := fiveBitToBytes([]byte{1}); !errors.Is(err, errMalformedPadding) {
		t.Fatalf("nonzero pad: want errMalformedPadding, got %v", err)
	}
}

type vec struct {
	name    string
	strings []string
	network string
	path    string
	fp      string
	ties    []string
	xpub    string
}

var parityVectors = []vec{
	{
		name: "V1_bip48_mainnet_1_stub_with_fp",
		strings: []string{
			"mk1ppzg69pqpcq3zg3ngj4thnxaq5zg3vs7zqsrqqdt4w46h2at4w46h2at4w46h2at4w46h2at4w46h2at4w46h2at4vp3k5dvuamw3zatjhuw",
			"mk1ppzg69ppsnz4v7cjv3qfjhf76k4t5pt96u0psdrqfqvll8qh7h5athg83uwje5l4wv2xvcs55r3l5",
		},
		network: "mainnet", path: "m/48h/0h/0h/2h", fp: "aabbccdd", ties: []string{"11223344"},
		xpub: "xpub6Den8YwXbKQvkwukmx7Uukicw4qDgMEPuuUkhMp3Rn557YSN2uVQnCMQNSfgDtennU9nES3Wbbmz1LAPBydhNpED8NU4mf1SFF41hM7vFrc",
	},
	{
		name: "V2_bip84_mainnet_1_stub_with_fp",
		strings: []string{
			"mk1ppydzkpqpcqupllwqr02m0h0qvzg3vs7zqsrqq4g4z52329g4z52329g4z52329g4z52329g4z52329g4z52329g4qpy6f05dj3c8leuqckp",
			"mk1ppydzkppfdkdzdssxt9fh54wh8vsp2jdghv74kq2e9prxaxy2xnj2ng8vm7cwm3pegzaqwgw0dvaq",
		},
		network: "mainnet", path: "m/84h/0h/0h", fp: "deadbeef", ties: []string{"c0ffee00"},
		xpub: "xpub6BmeGmRo4LosAcU21HDaGcvtaQ7GrqQcY48nBkE22qM6KVwQUjRJ1BGzk84SFVHgLcd61Vcnhr8petHexjjn5WbQ9PriVrRhphw4oCp2z6a",
	},
	{
		name: "V3_bip48_testnet_1_stub_with_fp",
		strings: []string{
			"mk1ppx3t8pqpcqh0zye4ggzqvzqz5zrtp70zqsrqqaf4x56n2df4x56n2df4x56n2df4x56n2df4x56n2df4x56n2df4yp9x5e0p5wduh4wfmz2",
			"mk1ppx3t8pprlnqdqf52q7jwgcnxgnuseav37nvs0zn06dyfs79hk7uk8lrxarsja022ka5rp3wht2rv",
		},
		network: "testnet", path: "m/48h/1h/0h/2h", fp: "10203040", ties: []string{"778899aa"},
		xpub: "tpubDE2QenmnfFWFjr6TXWBdoZken4gKkeo3W3iCQjW64pqrtbVAP9DDmGhMRnnwwtgey511kwptHzGF5JKrrHzJJWB3ZAy4AYubz369CSz2dhS",
	},
	{
		name: "V4_bip84_mainnet_1_stub_no_fp",
		strings: []string{
			"mk1ppg4ncpqpgq6hn00qypsfz9jrcgzqvqy46h2at4w46h2at4w46h2at4w46h2at4w46h2at4w46h2at4w46hqx3380xk557wftnyp803xvm0v",
			"mk1ppg4ncpp45u4z3s5w5d8zzzl9ugwr3a9j0jwqv80kku8y889tv9nm4nxw5s82aftk2aaqgl",
		},
		network: "mainnet", path: "m/84h/0h/0h", fp: "", ties: []string{"abcdef01"},
		xpub: "xpub6BmeGmSNQzwjso6raQ8ea1aioo7PfaivP5sPryaBZT57AjX3eYRGTyc2T8stCLcQKnA4Pw3a5FA5iChz37gUuJbo5cwqvXdNebE5WBfWeHx",
	},
	{
		name: "V5_explicit_path_4_components_with_fp",
		strings: []string{
			"mk1pp2eufzqpcq42enh3qqsyqcylczgln5qsqyd9zvqsqyt3qyqsqyg0qyqsqyqfz9jrcgzqvq947h6lta047h6lta047h67567ugla7ujlyhf7",
			"mk1pp2eufzp47h6lta047h6lta047h6lta047h6ltcrvtq2q3k6en5xmhgrg0rd8378ns3q3wsdnjw0yjndq3kjr5sljrm46yxjfrprz4ka3n4l",
			"mk1pp2eufzzk62660zanrm9zsmus0",
		},
		network: "mainnet", path: "m/9999h/1234h/56h/7h", fp: "01020304", ties: []string{"55667788"},
		xpub: "xpub6Den8YxgJdggPygKKEv3wiQwQ6PSGUouW98xC4obAJAqvuWcBMHuxeuXHxyZtAJHLqE7U1JdEXrNwbNPNCn1F79n4ZuBTLnzF7mPbLR3ZvB",
	},
	{
		name: "V6_3_stubs_mainnet_with_fp",
		strings: []string{
			"mk1ppv7yspqpcpaatgqq8026qqzm6ksqqlsph90upgy3zepuypqxqr2et9v4jk2et9v4jk2et9v4jk2et9v4jk2et9v4jk2cmt4ehmz6kn3rxu6",
			"mk1ppv7yspp4jk2et9v4splqp4p34t9838d75u3lu36v8crl7paydlgsrhxzxrl48ehngpguzjufwyu6rv284dc0rlvwn",
		},
		network: "mainnet", path: "m/48h/0h/0h/2h", fp: "f00dcafe", ties: []string{"dead0001", "dead0002", "dead0003"},
		xpub: "xpub6Den8YxxyxkcXmP7ygCeb7Bf1Ptqw1aQNa9iaigk6EPeoZHkeHmequH8aYiT3mUALmPo7ThDTZJf5cu5eziSYeW4fsbfdFubwdBgRetAhFa",
	},
	{
		name: "V7_max_path_components_no_fp",
		strings: []string{
			"mk1pp0zgpzqpgqepyvjj0lq4qyqszqq3qvqszqq3q5qszqq3quqszqq3pyqszqq3pvqszqq3p5qszqq3puqszqq3zyqszqqstd20mf4mf42v3ct",
			"mk1pp0zgpzp3xqgpqqgqjyty8ssyqcq0tdd4kk6mtdd4kk6mtdd4kk6mtdd4kk6mtdd4kk6mtdd4kk6mtddq2vfczmkedtrjs6upjkmyxyh5mgx",
			"mk1pp0zgpzzw87un0hnrmqxcdtq7vjf6mhfuhvrc4mz2ktwqhm0mg5l25q6ndnmnf86ml9x",
		},
		network: "mainnet", path: "m/0h/1h/2h/3h/4h/5h/6h/7h/8h/9h", fp: "", ties: []string{"90919293"},
		xpub: "xpub6QwbHG5Nw7rYLo6utUHsXUqaaojc3YDdq84Ho7HV3mHuiJ1NNXB1GzUdBCMVph1HfRMMuRjW2VVVr8k5Fz7YGrKVGwVYPBcXr6dZKQenNqk",
	},
}

func TestDecodeParity(t *testing.T) {
	for _, v := range parityVectors {
		t.Run(v.name, func(t *testing.T) {
			card, err := Decode(v.strings)
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			if card.Network != v.network {
				t.Errorf("network = %q, want %q", card.Network, v.network)
			}
			if card.Path != v.path {
				t.Errorf("path = %q, want %q", card.Path, v.path)
			}
			if card.Fingerprint != v.fp {
				t.Errorf("fp = %q, want %q", card.Fingerprint, v.fp)
			}
			if card.Xpub != v.xpub {
				t.Errorf("xpub = %q, want %q", card.Xpub, v.xpub)
			}
			if len(card.WalletTies) != len(v.ties) {
				t.Fatalf("tie count = %d, want %d", len(card.WalletTies), len(v.ties))
			}
			for i, want := range v.ties {
				if got := hexTie(card.WalletTies[i]); got != want {
					t.Errorf("tie %d = %s, want %s", i, got, want)
				}
			}
		})
	}
}

func hexTie(b [4]byte) string {
	const hexdig = "0123456789abcdef"
	out := make([]byte, 8)
	for i, c := range b {
		out[i*2] = hexdig[c>>4]
		out[i*2+1] = hexdig[c&0xf]
	}
	return string(out)
}

func TestDecodeReassemblyOrderIndependent(t *testing.T) {
	v := parityVectors[0]
	rev := []string{v.strings[1], v.strings[0]} // reversed chunk order
	card, err := Decode(rev)
	if err != nil || card.Xpub != v.xpub {
		t.Fatalf("reversed-order Decode: xpub=%q err=%v", card.Xpub, err)
	}
}

func TestDecodeNegative(t *testing.T) {
	cases := []struct {
		name    string
		strings []string
	}{
		// The corpus's own refused cards are in TestMkCodecCorpus.
		{"empty_input", nil},
		{"count_below_total", []string{parityVectors[0].strings[0]}}, // 1 of 2
		{"duplicate_index", []string{parityVectors[0].strings[0], parityVectors[0].strings[0]}},
		{"mixed_chunk_sets", []string{parityVectors[0].strings[0], parityVectors[2].strings[1]}}, // V1 idx0 + V3 idx1
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			card, err := Decode(c.strings)
			if err == nil {
				t.Fatalf("Decode(%s): want error, got Card %+v", c.name, card)
			}
			// Card has a slice field ([][4]byte) → not comparable; check fields.
			if card.Network != "" || card.Path != "" || card.Fingerprint != "" || card.Xpub != "" || len(card.WalletTies) != 0 {
				t.Fatalf("Decode(%s): want zero Card on error, got %+v", c.name, card)
			}
		})
	}
}
