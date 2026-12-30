package gui

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip39"
	"seedhammer.com/md"
)

// seatingXpub derives without the device's own code: the account xpub of words at
// m/48'/0'/account'/2'.
func seatingXpub(t *testing.T, words string, account uint32) string {
	t.Helper()
	m, err := bip39.ParseMnemonic(words)
	if err != nil {
		t.Fatal(err)
	}
	k, err := hdkeychain.NewMaster(bip39.MnemonicSeed(m, ""), &chaincfg.MainNetParams)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []uint32{48, 0, account, 2} {
		if k, err = k.Derive(hdkeychain.HardenedKeyStart + step); err != nil {
			t.Fatal(err)
		}
	}
	if k, err = k.Neuter(); err != nil {
		t.Fatal(err)
	}
	return k.String()
}

// TestSeatingAtRandom seats seeds, a seed typed twice and key: records in random
// orders with random steps back, as composerSeatFlow does. A record stays at its own
// account, the seats of a seed are at the lowest accounts that no record of that seed
// holds, and the cards are those of md encode and mk encode.
func TestSeatingAtRandom(t *testing.T) {
	mdBin, mdErr := exec.LookPath("md")
	mkBin, mkErr := exec.LookPath("mk")
	if mkErr == nil {
		// mk before 0.24.0 writes no wallet tie.
		if help, _ := exec.Command(mkBin, "encode", "--help").CombinedOutput(); !strings.Contains(string(help), "--tie ") {
			mkErr = errors.New("mk is too old")
		}
	}
	words := []string{originsUser, originsLegal}
	r := rand.New(rand.NewPCG(1225, 8))
	compared, moved := 0, 0
	for round := range 150 {
		n := 2 + r.IntN(4)
		st := &composerState{reg: &seedRegistry{}, list: md.PathList{Wrapper: md.ComposeWsh, Paths: []md.SpendPath{
			{Keys: &md.KeySet{K: 1, N: uint8(n), Sorted: true}},
		}}}
		composerSizeAssignments(st)
		var owner []int      // whose key a source is
		var account []uint32 // the account of a record
		for _, who := range []int{0, 1, 0} {
			m, err := bip39.ParseMnemonic(words[who])
			if err != nil {
				t.Fatal(err)
			}
			id, err := st.reg.add(fmt.Sprintf("seed %d", len(owner)), m, "", &chaincfg.MainNetParams)
			if err != nil {
				t.Fatal(err)
			}
			seed, _ := st.reg.at(id)
			src := composerSource{kind: composerSourceSeed, seedID: id, fpPresent: true}
			binary.BigEndian.PutUint32(src.fingerprint[:], seed.MasterFP)
			st.sources = append(st.sources, src)
			owner, account = append(owner, who), append(account, 0)
		}
		for _, who := range []int{0, 1} {
			for _, a := range r.Perm(4)[:2] {
				ctx := NewContext(newPlatform())
				ctx.sysw = composerSessionWith([]string{composerKeyRecordAt(t, words[who], fmt.Sprintf("m/48'/0'/%d'/2'", a))}, nil)
				st.sources = append(st.sources, composerKeySources(ctx)...)
				owner, account = append(owner, who), append(account, uint32(a))
			}
		}
		if len(st.sources) != len(owner) {
			t.Fatal("set-up: a record is not taken")
		}

		var trace []string
		for i := 0; i < n; {
			if i > 0 && r.IntN(4) == 0 {
				i--
				composerReleaseSeat(st, i)
				trace = append(trace, "back")
				continue
			}
			j := r.IntN(len(st.sources))
			if st.sources[j].used {
				continue
			}
			before := make([]uint32, i)
			for k := range before {
				before[k] = st.assigned[k].origin[2].Value
			}
			if err := composerSeatSource(st, i, j); err != nil {
				t.Fatal(err)
			}
			for k := range before {
				if st.assigned[k].origin[2].Value != before[k] {
					moved++
				}
			}
			trace = append(trace, fmt.Sprintf("@%d=source%d(owner %d, account %d)", i, j, owner[j], account[j]))
			i++
		}

		var seats [2][]uint32
		var held [2][]uint32
		var args, cardArgs []string
		var expr []string
		for i, a := range st.assigned {
			who, acct := owner[a.src], a.origin[2].Value
			if want := seatingXpub(t, words[who], acct); a.xpub != want {
				t.Fatalf("round %d %v: @%d is %s, the seed gives %s", round, trace, i, a.xpub, want)
			}
			if st.sources[a.src].kind == composerSourceSeed {
				seats[who] = append(seats[who], acct)
			} else {
				held[who] = append(held[who], acct)
				if acct != account[a.src] {
					t.Fatalf("round %d %v: the record at @%d moved", round, trace, i)
				}
			}
			expr = append(expr, fmt.Sprintf("@%d/48'/0'/%d'/2'/<0;1>/*", i, acct))
			args = append(args, "--key", fmt.Sprintf("@%d=%s", i, a.xpub), "--fingerprint", fmt.Sprintf("@%d=%x", i, a.fingerprint))
			cardArgs = append(cardArgs, fmt.Sprintf("%x %d %s", a.fingerprint, acct, a.xpub))
		}
		for who := range seats {
			slices.Sort(seats[who])
			var want []uint32
			for a := uint32(0); len(want) < len(seats[who]); a++ {
				if !slices.Contains(held[who], a) {
					want = append(want, a)
				}
			}
			if !slices.Equal(seats[who], want) {
				t.Errorf("round %d %v: the seats of owner %d are at accounts %v, the lowest free ones are %v",
					round, trace, who, seats[who], want)
			}
		}
		if composerInvariantViolation(st) {
			t.Fatalf("round %d %v: two slots declare one origin", round, trace)
		}
		if a, b, dup := composerDuplicateXpub(st); dup {
			t.Fatalf("round %d %v: @%d and @%d hold one key", round, trace, a, b)
		}
		screen := strings.Join(composerMappingLines(st), "\n")
		for i, a := range st.assigned {
			if want := fmt.Sprintf("@%d, %s: %x m/48h/0h/%dh/2h", i, composerSlotPlace(st.list, uint8(i)), a.fingerprint, a.origin[2].Value); !strings.Contains(screen, want) {
				t.Fatalf("round %d: Key mapping lacks %q:\n%s", round, want, screen)
			}
		}
		if mdErr != nil || mkErr != nil || round%5 != 0 {
			continue
		}
		template, keyed, err := composerArtifactsFor(st)
		if err != nil {
			t.Fatal(err)
		}
		expression := fmt.Sprintf("wsh(sortedmulti(1,%s))", strings.Join(expr, ","))
		out, err := exec.Command(mdBin, append([]string{"encode", expression}, args...)...).Output()
		if err != nil {
			t.Fatalf("md encode %s %v: %v", expression, args, err)
		}
		if got, want := strings.Join(keyed, "\n"), seatingStrings(string(out), "md1"); got != want {
			t.Fatalf("round %d %v: the device cuts\n%s\nmd encode gives\n%s", round, trace, got, want)
		}
		tie := tiesOf(t, keyed)
		cards, err := composerMintCards(st, template, tie, false)
		if err != nil {
			t.Fatal(err)
		}
		for i, c := range cards {
			f := strings.Fields(cardArgs[i])
			out, err := exec.Command(mkBin, "encode", "--xpub", f[2], "--origin-fingerprint", f[0],
				"--origin-path", fmt.Sprintf("m/48'/0'/%s'/2'", f[1]), "--tie", fmt.Sprintf("%x", tie[0])).Output()
			if err != nil {
				t.Fatalf("mk encode for @%d: %v", i, err)
			}
			if got, want := strings.Join(c.strings, "\n"), seatingStrings(string(out), "mk1"); got != want {
				t.Fatalf("round %d %v: the device cuts for @%d\n%s\nmk encode gives\n%s", round, trace, i, got, want)
			}
		}
		compared++
	}
	t.Logf("%d wallets compared with md encode and mk encode, %d seats moved by a record", compared, moved)
}

// seatingStrings keeps the lines of a tool's output that begin with hrp.
func seatingStrings(out, hrp string) string {
	var keep []string
	for _, l := range strings.Fields(out) {
		if strings.HasPrefix(l, hrp) {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}
