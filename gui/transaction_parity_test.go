package gui

import (
	"runtime"
	"testing"

	"seedhammer.com/mt"
)

// G-P3.9 — ONE CONDITION, ONE BEHAVIOUR, WHICHEVER DOOR IT CAME IN.
//
// A complete mt1 set that does not confirm reaches the device as a payload and
// off tags. Both roads refuse it with the same words (ruling 2026-12-27).

// The SMUGGLED set: 32 bytes of entropy as a complete, BCH-valid 1-chunk mt1
// set. It reassembles and is not a transaction -- the C3 channel.
const mtSmuggled = "mt1pm6kmqqqqqq4w46h2at4w46h2at4w46h2at4w46h2at4w46h2at4w46h2at4w4sqxxtg7uwrnug7"

// The 113-byte signature-stripped "even" transaction as a complete 3-chunk
// set. It reassembles, PARSES, and BINDS to its set id -- and cannot be
// broadcast. Only the signature predicate can tell.
var mtStrippedSet = []string{
	"mt1p9h8jqqzqqqqgqqqqqp0jx6jfd0wrjf5y4se6nmvwwl2qmus7ml5c0jv2ux4sevg74rhgdqqhgq73ru3s5kep",
	"mt1p9h8jqqzqqpqqqqqq8allll7qjqfdxqqqqqqqqpvqq5c80qm4p46822m9ldragav0u3eqqvcwzfhcyyza74xq",
	"mt1p9h8jqqzqqzf64nagde9yqsqqqqzcqpgagsjlpfn434f7ajck5y2ykawz8jjqh4ucqqqqqq774jy98z3xll2",
}

// gatherCandidateFor feeds a set to the NFC gather's OWN decision function --
// txGather.offer, the code a scanned string runs through -- one string at a
// time, in the order they came off the tag.
func gatherCandidateFor(t *testing.T, set []string) txCandidate {
	t.Helper()
	g := newTxGather()
	for i, s := range set {
		c, done := g.offer(s)
		if done {
			if i != len(set)-1 {
				t.Fatalf("the gather decided at string %d of %d", i+1, len(set))
			}
			return c
		}
	}
	t.Fatalf("the gather never decided after %d strings: %q", len(set), g.msg)
	return txCandidate{}
}

func payloadCandidateFor(t *testing.T, set []string) txCandidate {
	t.Helper()
	ctx := NewContext(newPlatform())
	ctx.sysw = sessionWith(set...)
	cands, _ := payloadTransactions(ctx)
	if len(cands) != 1 {
		t.Fatalf("payload path produced %d candidates for a %d-string set", len(cands), len(set))
	}
	return cands[0]
}

// THE PARITY ASSERTION. For each of the three ways a set fails, the two
// delivery paths must produce the same verdict, the same words and the same
// strings -- differing only in `src`, which is what F3 exists to name.
func TestBothDeliveryPathsTreatABrokenSetTheSameWay(t *testing.T) {
	// COMPLETE sets only, and that scoping is itself a finding rather than a
	// convenience. An INCOMPLETE set is not a divergence: the payload is
	// finite, so the payload path knows the set will never grow, while the
	// gather's operator can always present another tag -- "String 3 of 6.
	// 3 to go." is the right answer there, not a refusal.
	cases := []struct {
		name string
		set  []string
	}{
		{"does not decode", []string{mtSmuggled}},
		{"unsigned inputs", mtStrippedSet},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Premise: the set really is complete/incomplete as claimed, and
			// mt.Decode really refuses it. A parity test over a set that
			// CONFIRMS proves nothing.
			if _, err := mt.Decode(tc.set); err == nil {
				t.Fatalf("premise broken: this set confirms, so there is no divergence to test")
			}
			payload := payloadCandidateFor(t, tc.set)
			nfc := gatherCandidateFor(t, tc.set)

			if payload.confirmed != nfc.confirmed {
				t.Errorf("confirmed: payload=%v nfc=%v", payload.confirmed, nfc.confirmed)
			}
			if payload.confirmed || payload.problem == "" || payload.problem != nfc.problem {
				t.Errorf("the refusals differ:\n  payload %q\n  nfc     %q",
					payload.problem, nfc.problem)
			}
			if len(payload.strs) != len(nfc.strs) {
				t.Errorf("strings: payload=%d nfc=%d -- the NFC path DROPPED them",
					len(payload.strs), len(nfc.strs))
			}
			if payload.csid != nfc.csid {
				t.Errorf("csid: %05x vs %05x", payload.csid, nfc.csid)
			}
			// The one legitimate difference, and it is named on the screen.
			if payload.src == nfc.src {
				t.Error("src must differ: F3 requires the review screen to name the source")
			}
		})
	}
}

// Two sets of eight strings with one number, made with mt-codec from bytes that are no
// transaction: only their headers matter here.
var mtEight = []string{
	"mt1pqqqqqq8qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqg4xca0w7px7sl",
	"mt1pqqqqqq8qqpqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqq9aqkkzjusqsm9",
	"mt1pqqqqqq8qqzqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqj92yt4l622zxz",
	"mt1pqqqqqq8qqrqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqldv2qcrcmvvdc",
	"mt1pqqqqqq8qqyqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqq4u7fcj9kh704v",
	"mt1pqqqqqq8qq9qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqc5c8nle5xcp7k",
	"mt1pqqqqqq8qqxqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqq0vj4wg5jujnr3",
	"mt1pqqqqqq8qq8qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqzy5m99gsd5agt",
}

var mtOtherEight = []string{
	"mt1pqqqqqq8qqqllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllt0vmkz6shxsnl",
	"mt1pqqqqqq8qqpllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllx824a0xjxq7c9",
	"mt1pqqqqqq8qqzllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllll3lq8qct5u2v9z",
	"mt1pqqqqqq8qqrlllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllluhxft4hkdvzwc",
	"mt1pqqqqqq8qqyllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllkx52nl3cp7pkv",
	"mt1pqqqqqq8qq9llllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllmwjycjd6sc0ak",
	"mt1pqqqqqq8qqxllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllvkck99qu2jaq3",
	"mt1pqqqqqq8qq8llllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllllp77cwgu7m5ntt",
}

// Each way a set fails has its own sentence, because the remedies differ.
func TestTheRefusalNamesWhatIsWrong(t *testing.T) {
	for _, tc := range []struct {
		set  []string
		want string
	}{
		{txEven[:5], "Missing: string 6 of 6. Load the whole set."},
		{txEven[:3], "Missing: strings 4, 5 and 6 of 6. Load the whole set."},
		{mtEight[:2], "6 of 8 strings are missing. Load the whole set."},
		{append(append([]string{}, mtEight...), mtOtherEight[:6]...),
			"6 of 8 strings are here twice and differ. Leave out the wrong ones."},
		{append(append([]string{}, mtEight...), mtOtherEight[0]),
			"Two different copies of string 1 of 8. Leave out the wrong one."},
		{[]string{mtSmuggled}, "The strings do not make the transaction that their set number names. A string is " +
			"wrong, or they are of different signings, or an old `mt` made them. Check them with `mt verify`."},
		{mtStrippedSet, "Not every input is fully signed, so this is not engraved. An input that spends a pay-to-anchor output needs no signature: pack it with `me sysw pack --parent`. " +
			"Otherwise export the finished transaction from your wallet and encode it again."},
	} {
		if got := payloadCandidateFor(t, tc.set).problem; got != tc.want {
			t.Errorf("got  %q\nwant %q", got, tc.want)
		}
	}
}

// One string can declare 32,768 strings. A list of the missing ones would take most of
// the chip's memory.
func TestAFalseStringCountTakesNoMemory(t *testing.T) {
	set := []string{"mt1pzg69lllqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqc7r5d0fnvklz5"}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	got := setProblem(set, nil)
	runtime.ReadMemStats(&after)
	if want := "32767 of 32768 strings are missing. Load the whole set."; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if n := after.TotalAlloc - before.TotalAlloc; n > 32<<10 {
		t.Errorf("%d bytes allocated for one string", n)
	}
}
