// Command biptool manipulates Bitcoin seeds, keys and
// mnemonics. It reads codex32 shares, BIP39 mnemonics,
// extended keys (xprv, xpub), or raw entropy from standard
// in.
//
// Do not use for real funds or important secrets!
package main

import (
	"bytes"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	qr "github.com/seedhammer/kortschak-qr"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip32"
	"seedhammer.com/bip39"
	"seedhammer.com/bip85"
	"seedhammer.com/codex32"
)

var (
	seedFlags = flag.NewFlagSet("seed", flag.ExitOnError)
	threshold = seedFlags.Int("threshold", 1, "threshold number of shares")
	id        = seedFlags.String("id", "", "4-character bech32 id")
	seedLen   = seedFlags.Int("seedlen", 32, "seed length in bytes (16-64)")
	seedIdx   = seedFlags.String("idx", "S", "codex32 share index ('A', 'C', 'D', ...) or 'S'")
	hrp       = seedFlags.String("hrp", "ms", "codex32 HRP")

	randFlags = flag.NewFlagSet("rand", flag.ExitOnError)
	randLen   = randFlags.Int("n", 32, "number of bytes to generate (min 16)")

	interpolateFlags = flag.NewFlagSet("interpolate", flag.ExitOnError)
	interpolateIdx   = interpolateFlags.String("idx", "S", "codex32 share index ('A', 'C', 'D', ...) or 'S'")

	deriveFlags = flag.NewFlagSet("derive", flag.ExitOnError)
	derivePath  = deriveFlags.String("path", "m", "the derivation path (e.g. 'm/1234h/567h/8')")

	bip39Flags = flag.NewFlagSet("bip39", flag.ExitOnError)
	words      = bip39Flags.Int("words", 24, "number of seed words")

	deriveSeedFlags = flag.NewFlagSet("seed", flag.ExitOnError)
	bytesLength     = deriveSeedFlags.Int("n", 0, "seed length in bytes (zero means all available)")
)

var chain = &chaincfg.MainNetParams

type codex32Conf struct {
	Threshold int
	ID        string
	SeedLen   int
	Index     rune
}

// errOutput marks a failed write of a verb's output to stdout
// (FIX-sh-go-cli-output-sink, ruling T6).
var errOutput = errors.New("cannot write the output")

// outputErr wraps a stdout write error in errOutput; nil stays nil.
func outputErr(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", errOutput, err)
}

func main() {
	// A closed pipe returns EPIPE instead of killing the process, so it
	// only stops the output and the exit code stays the verb's own.
	signal.Ignore(syscall.SIGPIPE)
	err := run(os.Stdout, os.Stdin, os.Args[1:])
	switch {
	case err == nil:
	case errors.Is(err, errOutput) && errors.Is(err, syscall.EPIPE):
		// The reader went away: output stops; the verb itself succeeded.
	case errors.Is(err, errOutput):
		fmt.Fprintf(os.Stderr, "biptool: %v\n", err)
		os.Exit(1)
	default:
		fmt.Fprintf(os.Stderr, "biptool: %v\n", err)
		os.Exit(2)
	}
}

func run(stdout io.Writer, stdin io.Reader, args []string) error {
	if len(args) == 0 {
		return errors.New("missing command (derive, interpolate, rand, seed)")
	}
	cmd := args[0]
	args = args[1:]
	switch cmd {
	case "rand":
		if err := randFlags.Parse(args); err != nil {
			randFlags.Usage()
		}
		if rest := randFlags.Args(); len(rest) > 0 {
			return fmt.Errorf("rand: %s", unexpectedArg(rest[0]))
		}
		return genRand(stdout)
	case "seed":
		if err := seedFlags.Parse(args); err != nil {
			seedFlags.Usage()
		}
		if rest := seedFlags.Args(); len(rest) > 0 {
			return fmt.Errorf("seed: %s", unexpectedArg(rest[0]))
		}
		return genSeed(stdout, os.Stderr, stdin)
	case "interpolate":
		if err := interpolateFlags.Parse(args); err != nil {
			interpolateFlags.Usage()
		}
		if rest := interpolateFlags.Args(); len(rest) > 0 {
			return fmt.Errorf("interpolate: %s", unexpectedArg(rest[0]))
		}
		return interpolate(stdout, stdin)
	case "derive":
		if err := deriveFlags.Parse(args); err != nil {
			deriveFlags.Usage()
		}
		return derive(stdout, stdin)
	default:
		if !optionShaped(cmd) {
			return errors.New("unknown command (the value is not shown)")
		}
		return fmt.Errorf("unknown command: %q", cmd)
	}
}

func derive(stdout io.Writer, stdin io.Reader) error {
	args := deriveFlags.Args()
	if len(args) < 1 {
		return errors.New("derive: specify format (pubkey, privkey, xpub, xprv, bip39, seed)")
	}
	dpath := *derivePath
	var path []uint32
	if dpath != "" {
		p, err := bip32.ParsePath(dpath)
		if err != nil {
			return err
		}
		path = p
	}
	b, err := io.ReadAll(stdin)
	if err != nil {
		return fmt.Errorf("derive: %w", err)
	}
	s := string(bytes.TrimSpace(b))
	var seed []byte
	// Attempt to decode input as an extended key.
	xkey, err := hdkeychain.NewKeyFromString(s)
	if err != nil {
		// And then as (a set of) codex32 shares.
		shares, err := parseShares(s)
		if err != nil {
			return err
		}
		k, err := codex32.Interpolate(shares, 'S')
		if err != nil {
			return err
		}
		seed = k.Seed()
		xkey, err = hdkeychain.NewMaster(seed, chain)
		if err != nil {
			return err
		}
	}
	if len(path) > 0 {
		if path[0] != bip85.PathRoot {
			return fmt.Errorf("derive: derivation path %q must start with m/%dh/...", dpath,
				bip85.PathRoot-hdkeychain.HardenedKeyStart)
		}
		for _, p := range path {
			if p < hdkeychain.HardenedKeyStart {
				return fmt.Errorf("derive: derivation path contains unhardened elements: %s", dpath)
			}
			seed = nil
			xkey, err = xkey.Derive(p)
			if err != nil {
				return err
			}
		}
		// Derive BIP85 seed.
		pkey, err := xkey.ECPrivKey()
		if err != nil {
			return err
		}
		s := bip85.Entropy(pkey.Serialize())
		if err != nil {
			return err
		}
		seed = s
		// Derive BIP85 extended private key.
		chaincode := seed[:32]
		key := seed[32:64]
		parent := []byte{0, 0, 0, 0}
		xkey = hdkeychain.NewExtendedKey(chain.HDPrivateKeyID[:], key, chaincode, parent, 0, 0, true)
	}

	const h = hdkeychain.HardenedKeyStart
	isXprvDeriv := len(path) == 0 || (len(path) == 3 && path[1] == 32+h)
	f := args[0]
	args = args[1:]
	switch f {
	case "bip39":
		if err := bip39Flags.Parse(args); err != nil {
			bip39Flags.Usage()
		}
		if err := noArgsLeft(f, bip39Flags.Args()); err != nil {
			return err
		}
		n := *words
		if n < 12 || 24 < n || n%3 != 0 {
			return fmt.Errorf("derive: invalid bip39 seed length: %d", n)
		}
		if len(path) > 0 {
			if len(path) != 5 || path[1] != 39+h || path[2] != 0+h ||
				path[3] != uint32(n)+h {
				return fmt.Errorf("derive: bip39 derivation path %q does not begin with m/83696968h/39h/0h/", dpath)
			}
		}
		entLen := (n*11 - n/3) / 8
		if len(seed) == 0 {
			return errors.New("derive: an extended key does not contain the original seed. To derive new words from a private extended key, specify a BIP-85 path such as -path m/83696968h/39h/0h/12h/0h with -words 12")
		}
		if len(seed) < entLen || (len(path) == 0 && len(seed) != entLen) {
			return fmt.Errorf("derive: seed is %d bytes; -words %d needs exactly %d bytes", len(seed), n, entLen)
		}
		m := bip39.New(seed[:entLen])
		if _, err := fmt.Fprintln(stdout, m); err != nil {
			return outputErr(err)
		}
	case "seed":
		if err := deriveSeedFlags.Parse(args); err != nil {
			deriveSeedFlags.Usage()
		}
		if err := noArgsLeft(f, deriveSeedFlags.Args()); err != nil {
			return err
		}
		n := *bytesLength
		if n == 0 {
			n = len(seed)
		}
		if n > len(seed) {
			return fmt.Errorf("derive: only %d bytes of seed available", len(seed))
		}
		if len(seed) == 0 {
			return fmt.Errorf("derive: no seed provided")
		}
		if _, err := stdout.Write(seed[:n]); err != nil {
			return outputErr(err)
		}
	case "xpub":
		if err := noArgsLeft(f, args); err != nil {
			return err
		}
		if !isXprvDeriv {
			return fmt.Errorf("derive: xpub derivation path %q does not begin with m/83696968h/32h/", dpath)
		}
		xpub, err := xkey.Neuter()
		if err != nil {
			return fmt.Errorf("derive: %w", err)
		}
		if _, err := fmt.Fprintln(stdout, xpub); err != nil {
			return outputErr(err)
		}
	case "xprv":
		if err := noArgsLeft(f, args); err != nil {
			return err
		}
		if !isXprvDeriv {
			return fmt.Errorf("derive: xprv derivation path %q does not begin with m/83696968h/32h/", dpath)
		}
		if !xkey.IsPrivate() {
			return errors.New("derive: cannot derive a private key from a public key")
		}
		if _, err := fmt.Fprintln(stdout, xkey); err != nil {
			return outputErr(err)
		}
	case "pubkey":
		if err := noArgsLeft(f, args); err != nil {
			return err
		}
		if !isXprvDeriv {
			return fmt.Errorf("derive: pubkey derivation path %q does not begin with m/83696968h/32h/", dpath)
		}
		pkey, err := xkey.ECPubKey()
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(stdout, "%x\n", pkey.SerializeCompressed()); err != nil {
			return outputErr(err)
		}
	case "privkey":
		if err := noArgsLeft(f, args); err != nil {
			return err
		}
		if !isXprvDeriv {
			return fmt.Errorf("derive: privkey derivation path %q does not begin with m/83696968h/32h/", dpath)
		}
		pkey, err := xkey.ECPrivKey()
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(stdout, "%x\n", pkey.Serialize()); err != nil {
			return outputErr(err)
		}
	default:
		if !optionShaped(f) {
			return errors.New("derive: unknown format (the value is not shown)")
		}
		return fmt.Errorf("derive: unknown format %q", f)
	}
	return nil
}

// noArgsLeft refuses an argument left after a derive format and its own
// options: the flag package stops at the first non-flag, so a misplaced option
// would otherwise be dropped silently (FIX-sh-biptool-args, bh-sh-I3).
func noArgsLeft(format string, rest []string) error {
	if len(rest) == 0 {
		return nil
	}
	if !optionShaped(rest[0]) {
		return fmt.Errorf("derive: unexpected argument after format %q (the value is not shown)", format)
	}
	return fmt.Errorf("derive: unexpected argument %q after format %q", rest[0], format)
}

// optionShaped reports whether an argument starts with '-'. Only such an
// argument is quoted back in a refusal: no input biptool takes (a codex32
// share, a BIP-39 word, an extended key, hex) starts with '-', while any other
// argument may be one of those typed in the wrong place, and stderr ends up in
// scrollback and logs (secmn batch E, sh11-s1o-sm1-leftover-arg-echo).
func optionShaped(s string) bool {
	return strings.HasPrefix(s, "-")
}

// unexpectedArg names a leftover argument for a verb's refusal; see
// optionShaped.
func unexpectedArg(s string) string {
	if !optionShaped(s) {
		return "unexpected argument (the value is not shown)"
	}
	return fmt.Sprintf("unexpected argument %q", s)
}

func parseCodex32Conf() (codex32Conf, error) {
	shareIdx, err := parseShareIndex(*seedIdx)
	if err != nil {
		return codex32Conf{}, err
	}
	alph := strings.ToLower(codex32.Alphabet)
	c := codex32Conf{
		Threshold: *threshold,
		ID:        strings.ToLower(*id),
		SeedLen:   *seedLen,
		Index:     shareIdx,
	}
	if len(c.ID) != 4 {
		return codex32Conf{}, fmt.Errorf("codex32: id too short: %q", c.ID)
	}
	for _, r := range c.ID {
		if !strings.ContainsRune(alph, r) {
			return codex32Conf{}, fmt.Errorf("codex32: invalid bech32 character %q in %q", r, c.ID)
		}
	}
	if c.Threshold <= 0 || len(codex32.Alphabet) <= c.Threshold {
		return codex32Conf{}, fmt.Errorf("codex32: invalid threshold: %d", c.Threshold)
	}
	if c.Threshold == 1 {
		// Zero is the encoding of a single share.
		c.Threshold = 0
	}
	if c.SeedLen < 16 || 64 < c.SeedLen {
		return codex32Conf{}, fmt.Errorf("codex32: seed length %d not in range [16,64]", c.SeedLen)
	}
	return c, nil
}

func parseShareIndex(s string) (rune, error) {
	sl := strings.ToLower(s)
	alph := strings.ToLower(codex32.Alphabet)
	if len(sl) != 1 || !strings.ContainsRune(alph, rune(sl[0])) {
		return 0, fmt.Errorf("codex32: invalid share index: %q", s)
	}
	return rune(sl[0]), nil
}

func genRand(stdout io.Writer) error {
	n := *randLen
	if n < 16 {
		return errors.New("rand: length must be at least 16")
	}
	written, err := io.Copy(outputWriter{stdout}, io.LimitReader(rand.Reader, int64(n)))
	if err == nil && written != int64(n) {
		return io.ErrUnexpectedEOF
	}
	return err
}

// outputWriter marks write errors with errOutput; read errors stay plain.
type outputWriter struct{ w io.Writer }

func (o outputWriter) Write(p []byte) (int, error) {
	n, err := o.w.Write(p)
	return n, outputErr(err)
}

// genSeed encodes a secret in codex32 form.
func genSeed(stdout, stderr io.Writer, stdin io.Reader) error {
	conf, err := parseCodex32Conf()
	if err != nil {
		return err
	}
	seed, err := io.ReadAll(stdin)
	if err != nil {
		return err
	}
	if got, want := len(seed), conf.SeedLen; got != want {
		return fmt.Errorf("codex32: read %d bytes of entropy, expected %d", got, want)
	}
	key, err := codex32.NewSeed(*hrp, conf.Threshold, conf.ID, conf.Index, seed)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(stdout, key); err != nil {
		return outputErr(err)
	}
	warnUnengraveable(stderr, key.String())
	return nil
}

// warnUnengraveable prints to stderr when a generated codex32 string is one the
// SeedHammer cannot cut (F-116).
//
// -seedlen admits 16-64 bytes, and the top of that range produces a 125-127
// character LONG code whose plate QR needs more modules than the seed plate
// allows. So this tool is DESIGNED to reach a range the engraver refuses, and
// said nothing about it -- we shipped a generator whose output our own machine
// rejects, which reads as an engraver bug rather than a generator one.
//
// It WARNS rather than refusing, deliberately. F-113's test vectors need a
// generator for 125/127-character strings and this is the only one; capping
// -seedlen would delete the fixtures for the very refusal being added.
//
// The limit is MEASURED here, not hardcoded, by making the same call
// backup.EngraveSeedString makes (backup/backup.go:126-131): uppercase, qr.M,
// refuse Size > 33. A literal 90 would silently drift if the plate's QR cap or
// its error-correction level ever moved.
func warnUnengraveable(stderr io.Writer, s string) {
	// Worse than unengraveable, and found by exercising the full -seedlen range:
	// 41-62 bytes lands in codex32's DEAD ZONE (94-124 characters), which
	// codex32.New rejects outright -- neither the short band (48-93) nor the
	// long one (125-127). Such a string is not merely uncuttable, it is not a
	// valid codex32 string, and saying "cannot be engraved" would understate it.
	if _, err := codex32.New(s); err != nil {
		fmt.Fprintf(stderr,
			"biptool: WARNING -- this %d-character string is NOT VALID codex32: %v\n"+
				"    -seedlen 41-62 falls between codex32's two length bands (48-93 short,\n"+
				"    125-127 long). Nothing will parse this, let alone engrave it.\n",
			len(s), err)
		return
	}
	qrc, err := qr.Encode(strings.ToUpper(s), qr.M)
	if err != nil {
		// Encoding failed entirely, which is a stronger form of the same news.
		fmt.Fprintf(stderr, "biptool: WARNING -- this string cannot be encoded as a QR "+
			"code at all (%v), so the SeedHammer cannot engrave it.\n", err)
		return
	}
	if qrc.Size <= 33 {
		return
	}
	fmt.Fprintf(stderr,
		"biptool: WARNING -- this %d-character string CANNOT BE ENGRAVED.\n"+
			"    Its plate QR needs %d modules; the seed plate allows 33.\n"+
			"    The machine will accept and decrypt it, then refuse at the plate.\n"+
			"    Use -seedlen 32 or less for a string this machine can cut.\n",
		len(s), qrc.Size)
}

// interpolate a set of codex32 shares.
func interpolate(stdout io.Writer, stdin io.Reader) error {
	input, err := io.ReadAll(stdin)
	if err != nil {
		return err
	}
	shares, err := parseShares(string(input))
	if err != nil {
		return err
	}
	shareIdx, err := parseShareIndex(*interpolateIdx)
	if err != nil {
		return err
	}
	k, err := codex32.Interpolate(shares, shareIdx)
	if err != nil {
		return err
	}
	shareIdx++
	if shareIdx == 'S' {
		shareIdx++
	}
	if _, err := fmt.Fprintln(stdout, k); err != nil {
		return outputErr(err)
	}
	return nil
}

func parseShares(s string) ([]codex32.String, error) {
	var shares []codex32.String
	for l := range strings.Lines(s) {
		l = strings.TrimSpace(l)
		k, err := codex32.New(string(l))
		if err != nil {
			return nil, err
		}
		shares = append(shares, k)
	}
	return shares, nil
}
