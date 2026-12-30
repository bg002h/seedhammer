package gui

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	btcaddr "github.com/btcsuite/btcd/address/v2"
	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip32"
	"seedhammer.com/md"
	"seedhammer.com/mk"
)

// Random sets of key cards for a key-less policy card, and what the device says
// of them beside what md says of the same strings. The expected values in
// testdata/wallet_tie_random.tsv are md's. scripts/wallet-tie-random.sh makes them
// again and runs the large comparison, with Bitcoin Core for the addresses.
var (
	tieRandomMD   = flag.String("tie-md", "", "md binary: judge the random sets by it")
	tieRandomCLI  = flag.String("tie-core", "", "bitcoin-cli and its arguments, space separated: judge the addresses by it")
	tieRandomSeed = flag.Int64("tie-seed", 20261225, "seed of the random sets")
	tieRandomN    = flag.Int("tie-sets", 600, "number of random sets")
	tieRandomOut  = flag.String("tie-write", "", "write md's answers to this file")
)

type tieSetCard struct {
	strs    []string
	id      string
	ties    [][4]byte
	foreign bool // its key is not of wallet one
}

type tieSet struct {
	kind    string
	network string
	tmpl    []string
	keyed   []string // wallet one, with its keys
	own     [4]byte  // wallet one's tie
	cards   []tieSetCard
	double  string // the id of a second card with one of the keys
}

type tieKey struct{ pub, cc []byte }

func randomTieKey(r *rand.Rand) tieKey {
	b := make([]byte, 64)
	r.Read(b)
	_, pub := btcec.PrivKeyFromBytes(b[:32])
	return tieKey{pub.SerializeCompressed(), b[32:]}
}

func (k tieKey) bytes() (out [65]byte) {
	copy(out[:32], k.cc)
	copy(out[32:], k.pub)
	return out
}

// randomTieSet makes the n-th set of a seed: a wallet, a second one of the same
// shape at the same origins, and cards of the kind asked for.
func randomTieSet(t testing.TB, r *rand.Rand, kind string) tieSet {
	for range 1000 {
		if s, ok := tryTieSet(t, r, kind); ok {
			return s
		}
	}
	t.Fatalf("no set of kind %q in 1000 tries", kind)
	return tieSet{}
}

func tryTieSet(t testing.TB, r *rand.Rand, kind string) (s tieSet, ok bool) {
	list := md.PathList{Wrapper: []md.ComposeWrapper{md.ComposeWsh, md.ComposeWsh, md.ComposeShWsh, md.ComposeTr}[r.Intn(4)]}
	slots := 0
	for i := range 1 + r.Intn(3) {
		n := 1 + r.Intn(3)
		p := md.SpendPath{Keys: &md.KeySet{N: uint8(n), K: uint8(1 + r.Intn(n)), Sorted: r.Intn(2) == 0}}
		if i > 0 {
			p.Lock = &md.Lock{Kind: md.LockOlderBlocks, Value: uint32(1 + r.Intn(60000))}
		}
		list.Paths = append(list.Paths, p)
		slots += n
	}
	if slots > 6 || slots < 2 && kind != "right" && kind != "untied" && kind != "names another" {
		return s, false
	}
	s.kind, s.network = kind, "testnet"
	coin := uint32(1)
	if r.Intn(4) == 0 {
		s.network, coin = "mainnet", 0
	}
	form := r.Intn(4) // of the origins
	declared := make([]*md.SlotOrigin, slots)
	for i := range declared {
		account := uint32(i)
		if form == 0 {
			account = 0 // one path, told apart by the fingerprints
		}
		path := []md.PathComponent{{Hardened: true, Value: 48}, {Hardened: true, Value: coin}, {Hardened: true, Value: account}, {Hardened: true, Value: 2}}
		if form == 3 {
			path = []md.PathComponent{{Hardened: true, Value: 270028}, {Hardened: true, Value: coin}, {Hardened: true, Value: account}}
		}
		declared[i] = &md.SlotOrigin{Origin: path}
		if form != 1 {
			r.Read(declared[i].Fingerprint[:])
			declared[i].FpPresent = true
		}
	}
	compose := func(keys []tieKey) ([]string, bool) {
		c, err := md.ComposeWith(list, declared)
		if err != nil {
			return nil, false
		}
		if keys != nil {
			pub, fps := map[uint8]md.AccountKey{}, map[uint8][4]byte{}
			for i, k := range keys {
				pub[uint8(i)] = md.AccountKey{Key: k.bytes()}
				if declared[i].FpPresent {
					fps[uint8(i)] = declared[i].Fingerprint
				}
			}
			if err := c.Bind(pub, fps); err != nil {
				return nil, false
			}
		}
		strs, err := c.Chunks()
		return strs, err == nil
	}
	one, two := make([]tieKey, slots), make([]tieKey, slots)
	common := r.Intn(slots) // how many keys the second wallet shares
	for i := range one {
		one[i], two[i] = randomTieKey(r), randomTieKey(r)
		if i < common {
			two[i] = one[i]
		}
	}
	if s.tmpl, ok = compose(nil); !ok {
		return s, false
	}
	var keyedTwo []string
	if s.keyed, ok = compose(one); !ok {
		return s, false
	}
	if keyedTwo, ok = compose(two); !ok {
		return s, false
	}
	var err error
	if s.own, err = md.WalletTie(s.keyed); err != nil {
		t.Fatal(err)
	}
	other, err := md.WalletTie(keyedTwo)
	if err != nil {
		t.Fatal(err)
	}
	third := [4]byte{0xfe, byte(r.Intn(256)), byte(r.Intn(256)), 1}
	add := func(place int, k tieKey, foreign bool, ties ...[4]byte) {
		d := declared[place]
		var path bip32.Path
		for _, c := range d.Origin {
			path = append(path, hdkeychain.HardenedKeyStart+c.Value)
		}
		version := []byte{0x04, 0x35, 0x87, 0xcf}
		if s.network == "mainnet" {
			version = []byte{0x04, 0x88, 0xb2, 0x1e}
		}
		card := mk.Card{Network: s.network, Path: path.String(), WalletTies: ties,
			Xpub: hdkeychain.NewExtendedKey(version, k.pub, k.cc, []byte{1, 2, 3, 4}, uint8(len(path)), path[len(path)-1], false).String()}
		if d.FpPresent {
			card.Fingerprint = fmt.Sprintf("%x", d.Fingerprint)
		}
		card = mk.AddTies(mk.Card{Network: card.Network, Path: card.Path, Fingerprint: card.Fingerprint, Xpub: card.Xpub}, ties...)
		strs, err := mk.Encode(card)
		if err != nil {
			t.Fatal(err)
		}
		h, err := mk.ParseHeader(strs[0])
		if err != nil {
			t.Fatal(err)
		}
		s.cards = append(s.cards, tieSetCard{strs, fmt.Sprintf("%05x", h.ChunkSetID), card.WalletTies, foreign})
	}
	at := common + r.Intn(slots-common) // a key that the wallets do not share
	for i := range one {
		switch {
		case kind == "right":
			add(i, one[i], false, s.own)
		case kind == "untied":
			add(i, one[i], false)
		case kind == "some untied":
			if i == at || r.Intn(2) == 0 {
				add(i, one[i], false)
			} else {
				add(i, one[i], false, s.own)
			}
		case kind == "several ties":
			add(i, one[i], false, [][][4]byte{{s.own, other}, {s.own, third}, {s.own}, {other, third}}[r.Intn(4)]...)
		case kind == "names another":
			add(i, one[i], false, third)
		case kind == "one names another":
			if i == at {
				add(i, one[i], false, other)
			} else {
				add(i, one[i], false, s.own)
			}
		case kind == "missing":
			if i != at {
				add(i, one[i], false, [][][4]byte{{s.own}, {}, {other}}[r.Intn(3)]...)
			}
		case kind == "swapped": // two keys at each other's places, tied or not
			k := one[i]
			if i == at {
				k = one[(at+1)%slots]
			} else if i == (at+1)%slots {
				k = one[at]
			}
			if r.Intn(4) == 0 {
				add(i, k, false)
			} else {
				add(i, k, false, s.own)
			}
		case kind == "foreign":
			if i == at {
				add(i, two[i], true, other)
			} else {
				add(i, one[i], false, s.own)
			}
		case kind == "foreign untied":
			if i == at {
				add(i, two[i], true)
			} else {
				add(i, one[i], false, [][][4]byte{{s.own}, {}}[r.Intn(2)]...)
			}
		case kind == "foreign, all untied":
			if i == at {
				add(i, two[i], true)
			} else {
				add(i, one[i], false)
			}
		case kind == "foreign, names this wallet":
			if i == at {
				add(i, two[i], true, s.own)
			} else {
				add(i, one[i], false, s.own)
			}
		case kind == "second wallet":
			add(i, two[i], i >= common, other)
		default: // doubled, one too many
			add(i, one[i], false, s.own)
		}
	}
	switch kind {
	case "doubled": // the key once more, naming the same or another wallet
		add(at, one[at], false, [][][4]byte{{s.own, third}, {}, {other}}[r.Intn(3)]...)
		s.double = s.cards[len(s.cards)-1].id
	case "one too many":
		add(at, two[at], true, [][][4]byte{{other}, {}}[r.Intn(2)]...)
	}
	r.Shuffle(len(s.cards), func(i, j int) { s.cards[i], s.cards[j] = s.cards[j], s.cards[i] })
	return s, true
}

// tieAnswer is one program's word on a set.
type tieAnswer struct {
	verdict string // V1, V2, V3, refused
	naming  int    // V1: how many cards name the wallet
	others  int    // V1: how many name only others
	tie     string // V1
	n1      bool   // two cards name different wallets
	why     string // refused: in short
	address string
}

func (a tieAnswer) String() string {
	return strings.Join([]string{a.verdict, strconv.Itoa(a.naming), strconv.Itoa(a.others), a.tie, strconv.FormatBool(a.n1), a.why, a.address}, "\t")
}

func parseTieAnswer(f []string) tieAnswer {
	n, _ := strconv.Atoi(f[1])
	o, _ := strconv.Atoi(f[2])
	return tieAnswer{f[0], n, o, f[3], f[4] == "true", f[5], f[6]}
}

var (
	tieAddressRE = regexp.MustCompile(`^(tb1|bc1|2|3)[0-9A-Za-z]{30,}$`)
	deviceV1RE   = regexp.MustCompile(`^(Key cards name|One key card names|(\d+) key cards name) this wallet: ([0-9a-f]{8})$`)
	mdV1RE       = regexp.MustCompile(`(?m)^note: the keys? makes? wallet ([0-9a-f]{8}), and (?:the key card names it|(\d+) of \d+ key cards name it):`)
	mdOtherRE    = regexp.MustCompile(`(?m)^warning: key card \S+ names another wallet`)
)

// deviceTieAnswer is Wallet Policy's: the cards gathered, then the consent.
func deviceTieAnswer(t testing.TB, s tieSet) (tieAnswer, []bundleCard) {
	g := &bundleGatherer{}
	for _, c := range s.cards {
		for _, str := range c.strs {
			g.offer(mdmkText(str))
		}
	}
	keyCards, ids, err := walletPolicyKeyCards(g.cards)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := walletPolicyConsentLines(s.tmpl, keyCards, ids...)
	if err != nil {
		a := tieAnswer{verdict: "refused", why: err.Error(), n1: strings.Contains(err.Error(), "name different wallets.")}
		if err.Error() == otherWalletText {
			a = tieAnswer{verdict: "V2"}
		}
		return a, g.cards
	}
	a := tieAnswer{verdict: "none"}
	for _, l := range lines {
		m := deviceV1RE.FindStringSubmatch(l)
		switch {
		case a.address != "": // what is said after the address is not said before it
		case tieAddressRE.MatchString(l):
			a.address = l
		case l == untiedAddressLine:
			a.verdict = "V3"
		case m != nil:
			a.verdict, a.tie, a.naming = "V1", m[3], len(keyCards)
			if m[2] != "" {
				a.naming, _ = strconv.Atoi(m[2])
			} else if strings.HasPrefix(m[1], "One") {
				a.naming = 1
			}
		case strings.Contains(l, "names another wallet."):
			a.others++
		}
	}
	return a, g.cards
}

func tieSetArgs(verb string, s tieSet, without string) []string {
	args := append([]string{verb, "--network", s.network}, s.tmpl...)
	args = append(args, "--from-mk1")
	for _, c := range s.cards {
		if c.id != without {
			args = append(args, c.strs...)
		}
	}
	return args
}

// mdTieAnswer is md's word on the set. md takes one card for each place and says
// so; the device takes a second card with the same key. Its address is then held
// against that of the set without the second card.
func mdTieAnswer(t testing.TB, bin string, s tieSet) tieAnswer {
	cmd := exec.Command(bin, tieSetArgs("address", s, "")...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	said := stderr.String()
	a := tieAnswer{n1: strings.Contains(said, "name different wallets")}
	if err == nil {
		a.address = strings.TrimSpace(string(out))
		m := mdV1RE.FindStringSubmatch(said)
		switch {
		case m != nil:
			a.verdict, a.tie, a.naming, a.others = "V1", m[1], 1, len(mdOtherRE.FindAllString(said, -1))
			if m[2] != "" {
				a.naming, _ = strconv.Atoi(m[2])
			}
		case strings.Contains(said, "no key card names its wallet") || strings.Contains(said, "the key card names no wallet"):
			a.verdict = "V3"
		default:
			t.Errorf("md says nothing known: %s", said)
		}
		return a
	}
	a.verdict = "refused"
	for text, why := range map[string]string{
		"no key card names it":                     "V2",
		"the key card does not name it":            "V2",
		"in none of the":                           "V2 of several orders",
		"complete candidate assignments":           "several orders",
		"admits more than 720":                     "several orders",
		"this card set does not seat":              "does not seat",
		"carry the SAME":                           "one key twice",
		"both declare origin":                      "one origin, two keys",
		"By the wallet they name":                  "too many cards",
		"None names its wallet, so md cannot tell": "too many cards",
	} {
		if strings.Contains(said, text) {
			a.why = why
		}
	}
	if a.why == "V2" {
		a = tieAnswer{verdict: "V2"}
	}
	if a.verdict == "refused" && a.why == "" {
		t.Errorf("md refuses with an unknown text: %s", said)
	}
	if s.double != "" {
		out, err := exec.Command(bin, tieSetArgs("address", s, s.double)...).Output()
		if err != nil {
			t.Errorf("md refuses the set without the second card: %v", err)
		}
		a.address = strings.TrimSpace(string(out))
	}
	return a
}

// tieDisagreement is what is wrong between the device and md, or "".
func tieDisagreement(s tieSet, dev, host tieAnswer) string {
	switch {
	case s.double != "" && dev.address != "":
		if dev.address != host.address || dev.verdict != "V1" || dev.tie != fmt.Sprintf("%x", s.own) {
			return "a second card with the same key changes the wallet"
		}
	case s.double != "":
	case dev.address != "" || dev.verdict == "V1" || dev.verdict == "V3" || dev.verdict == "none":
		if dev != host {
			return "the device goes on otherwise than md"
		}
	case dev.verdict == "V2":
		if host.verdict != "V2" {
			return "the device sees another wallet, and md does not"
		}
	case host.address != "" || host.verdict == "V2" || host.why == "V2 of several orders":
		// Two cards for one place stay refused on the device, also where md takes
		// the order that a tie names (G5).
		if !strings.Contains(dev.why, "claim the same slot") {
			return "the device refuses what md decides"
		}
	case dev.n1 != host.n1 && host.why == "does not seat" && !strings.Contains(dev.why, "claim the same slot"):
		return "one of them says that two cards name different wallets"
	}
	return ""
}

var tieSetKinds = []string{"right", "untied", "some untied", "several ties", "names another", "one names another",
	"missing", "swapped", "foreign", "foreign untied", "foreign, all untied", "foreign, names this wallet", "second wallet",
	"doubled", "one too many"}

func TestWalletTieRandomSets(t *testing.T) {
	r := rand.New(rand.NewSource(*tieRandomSeed))
	sets := make([]tieSet, *tieRandomN)
	for i := range sets {
		sets[i] = randomTieSet(t, r, tieSetKinds[i%len(tieSetKinds)])
	}
	host := make([]tieAnswer, len(sets))
	if *tieRandomMD != "" {
		var wg sync.WaitGroup
		for w := range runtime.NumCPU() {
			wg.Go(func() {
				for i := w; i < len(sets); i += runtime.NumCPU() {
					host[i] = mdTieAnswer(t, *tieRandomMD, sets[i])
				}
			})
		}
		wg.Wait()
	} else {
		readTieAnswers(t, sets, host)
	}
	if *tieRandomOut != "" {
		writeTieAnswers(t, *tieRandomOut, sets, host)
	}

	count, kinds := map[string]int{}, map[string]map[string]int{}
	var shown []int
	for i, s := range sets {
		dev, cards := deviceTieAnswer(t, s)
		if d := tieDisagreement(s, dev, host[i]); d != "" {
			t.Errorf("set %d, %s: %s\ndevice %v\nmd     %v\nmd1 %q\ncards %+v", i, s.kind, d, dev, host[i], s.tmpl, s.cards)
		}
		checkTieSetTruth(t, i, s, dev)
		checkTieSetRun(t, i, s, dev, cards)
		if dev.address != "" {
			shown = append(shown, i)
		}
		word := dev.verdict
		if s.double != "" && word == "V1" {
			word = "V1 with a key on two cards"
		} else if word == "refused" && host[i].verdict != "refused" {
			word = "refused, md decides by the tie"
		}
		count[word]++
		if kinds[s.kind] == nil {
			kinds[s.kind] = map[string]int{}
		}
		kinds[s.kind][word]++
	}
	t.Logf("%d sets, %d first addresses equal to md's", len(sets), len(shown))
	for _, w := range slices.Sorted(maps.Keys(count)) {
		t.Logf("  %5d %s", count[w], w)
	}
	for _, k := range tieSetKinds {
		t.Logf("  %-28s %v", k, kinds[k])
	}
	for _, want := range []string{"V1", "V2", "V3", "refused"} {
		if count[want] < len(sets)/50 {
			t.Errorf("only %d sets with %s: the sets no longer reach it", count[want], want)
		}
	}
	if *tieRandomCLI != "" {
		checkTieAddressesWithCore(t, sets, shown, host)
	}
}

// checkTieSetTruth holds the device to how the set was made: a key of another
// wallet is never under an address without a word.
func checkTieSetTruth(t *testing.T, i int, s tieSet, dev tieAnswer) {
	foreign := slices.ContainsFunc(s.cards, func(c tieSetCard) bool { return c.foreign })
	switch {
	case dev.address == "":
	case dev.verdict == "V3":
		if slices.ContainsFunc(s.cards, func(c tieSetCard) bool { return len(c.ties) > 0 }) {
			t.Errorf("set %d, %s: tied cards, and the device says that none is", i, s.kind)
		}
	case dev.verdict != "V1":
		t.Errorf("set %d, %s: an address without a word on the wallet", i, s.kind)
	case s.kind == "second wallet":
		if dev.tie == fmt.Sprintf("%x", s.own) {
			t.Errorf("set %d: the second wallet is called the first", i)
		}
	case foreign && dev.tie != fmt.Sprintf("%x", s.own) && dev.others > 0:
		// Every other key is of both wallets: the cards make the second one, which
		// the foreign card names, and the other cards are said to name another.
	case foreign:
		t.Errorf("set %d, %s: a key of another wallet, and the device says that the cards name this one", i, s.kind)
	case dev.others != countOthers(s):
		t.Errorf("set %d, %s: %d cards said to name another wallet, want %d", i, s.kind, dev.others, countOthers(s))
	}
}

func countOthers(s tieSet) (n int) {
	for _, c := range s.cards {
		if len(c.ties) > 0 && !slices.Contains(c.ties, s.own) {
			n++
		}
	}
	return n
}

// checkTieSetRun holds the engraving paths to the same: with the key-less policy
// card and with the one that has its keys, a card of another wallet is refused,
// set apart, named, or not counted as checked.
func checkTieSetRun(t *testing.T, i int, s tieSet, dev tieAnswer, cards []bundleCard) {
	byID := map[string]tieSetCard{}
	for _, c := range s.cards {
		byID[c.id] = c
	}
	for name, md1 := range map[string][]string{"key-less": s.tmpl, "keyed": s.keyed} {
		run := withPolicy(md1, cards...)
		got := checkRun(run)
		if name == "key-less" && dev.verdict == "V2" && got.refusal != otherWalletText {
			t.Errorf("set %d, %s: the run is not refused: %+v", i, s.kind, got)
		}
		if got.refusal != "" {
			continue
		}
		foreign, err := foreignKeyCards(run)
		if err != nil {
			t.Fatal(err)
		}
		for n, c := range run[1:] {
			h, err := mk.ParseHeader(c.strings[0])
			if err != nil {
				t.Fatal(err)
			}
			card := byID[fmt.Sprintf("%05x", h.ChunkSetID)]
			said := foreign[n+1] || !got.sure[n+1] || slices.ContainsFunc(got.notes, func(l string) bool { return strings.Contains(l, card.id) })
			wrong := card.foreign || len(card.ties) > 0 && !slices.Contains(card.ties, s.own)
			if s.kind == "second wallet" && name == "key-less" {
				wrong = false // the cards make the second wallet, and name it
			}
			if name == "key-less" && dev.verdict == "V1" && slices.ContainsFunc(card.ties, func(t [4]byte) bool { return fmt.Sprintf("%x", t) == dev.tie }) {
				wrong = false // it names the wallet that the cards make
			}
			if wrong && !said {
				t.Errorf("set %d, %s, %s: card %s is taken without a word: %+v", i, s.kind, name, card.id, got)
			}
		}
	}
}

const tieRandomFile = "testdata/wallet_tie_random.tsv"

func readTieAnswers(t *testing.T, sets []tieSet, host []tieAnswer) {
	f, err := os.Open(tieRandomFile)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	n := 0
	for sc := bufio.NewScanner(f); sc.Scan(); {
		l := sc.Text()
		if strings.HasPrefix(l, "#") {
			continue
		}
		c := strings.Split(l, "\t")
		if len(c) != 9 || n >= len(sets) || c[0] != sets[n].kind || c[1] != sets[n].cards[0].id {
			t.Fatalf("%s, set %d: %q is not of these sets; run scripts/wallet-tie-random.sh", tieRandomFile, n, l)
		}
		host[n] = parseTieAnswer(c[2:])
		n++
	}
	if n != len(sets) {
		t.Fatalf("%s has %d sets, want %d", tieRandomFile, n, len(sets))
	}
}

func writeTieAnswers(t *testing.T, name string, sets []tieSet, host []tieAnswer) {
	v, err := exec.Command(*tieRandomMD, "--version").Output()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# What %s says of the sets of TestWalletTieRandomSets, seed %d. Made by scripts/wallet-tie-random.sh.\n", strings.TrimSpace(string(v)), *tieRandomSeed)
	b.WriteString("# kind, first card, verdict, cards naming the wallet, cards naming another, tie, two cards of different wallets, why refused, first address\n")
	for i, s := range sets {
		fmt.Fprintf(&b, "%s\t%s\t%v\n", s.kind, s.cards[0].id, host[i])
	}
	if err := os.WriteFile(filepath.Clean(name), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// checkTieAddressesWithCore derives the first address of the wallet of every set
// that the device shows one for, from md's descriptor of the keyed policy.
func checkTieAddressesWithCore(t *testing.T, sets []tieSet, shown []int, host []tieAnswer) {
	cli := strings.Fields(*tieRandomCLI)
	n := 0
	for _, i := range shown {
		s := sets[i]
		out, err := exec.Command(*tieRandomMD, tieSetArgs("descriptor", s, s.double)...).Output()
		if err != nil {
			t.Fatalf("set %d: md descriptor: %v", i, err)
		}
		// Core's chain is a test network: a mainnet key is given with the test
		// version, and the address is compared by its script.
		desc := strings.Fields(string(out))[0]
		desc, _, _ = strings.Cut(desc, "#")
		desc = strings.ReplaceAll(desc, "/<0;1>/", "/0/")
		if s.network == "mainnet" {
			desc = regexp.MustCompile(`xpub[0-9A-Za-z]+`).ReplaceAllStringFunc(desc, func(x string) string {
				k, err := hdkeychain.NewKeyFromString(x)
				if err != nil {
					t.Fatal(err)
				}
				k, err = k.CloneWithVersion([]byte{0x04, 0x35, 0x87, 0xcf})
				if err != nil {
					t.Fatal(err)
				}
				return k.String()
			})
		}
		core := func(v any, args ...string) {
			out, err := exec.Command(cli[0], append(slices.Clone(cli[1:]), args...)...).Output()
			if err == nil {
				err = json.Unmarshal(out, v)
			}
			if err != nil {
				t.Fatalf("set %d: %v: %v", i, args, err)
			}
		}
		var info struct{ Descriptor string }
		core(&info, "getdescriptorinfo", desc)
		var addrs []string
		core(&addrs, "deriveaddresses", info.Descriptor, "[0,0]")
		if got, want := addressProgram(t, addrs[0]), addressProgram(t, host[i].address); got != want {
			t.Errorf("set %d, %s: Bitcoin Core %s, device %s", i, s.kind, addrs[0], host[i].address)
		}
		n++
	}
	t.Logf("%d first addresses equal to Bitcoin Core's", n)
}

// addressProgram is what an address pays to, without its network.
func addressProgram(t *testing.T, a string) string {
	t.Helper()
	for _, n := range []*chaincfg.Params{&chaincfg.MainNetParams, &chaincfg.TestNet3Params, &chaincfg.RegressionNetParams} {
		if d, err := btcaddr.DecodeAddress(a, n); err == nil {
			return fmt.Sprintf("%T %x", d, d.ScriptAddress())
		}
	}
	t.Fatalf("%s is no address", a)
	return ""
}
