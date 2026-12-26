// package nonstandard implements parsing of non-standard bitcoin output
// descriptors.
package nonstandard

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"seedhammer.com/bip32"
	"seedhammer.com/bip380"
)

// ElectrumSeed reports whether the seed phrase is a valid Electrum
// seed.
func ElectrumSeed(phrase string) bool {
	// Compute version number.
	// From https://electrum.readthedocs.io/en/latest/seedphrase.html#version-number
	mac := hmac.New(sha512.New, []byte("Seed version"))
	mac.Write(bytes.ToLower([]byte(phrase)))
	hsum := hex.EncodeToString(mac.Sum(nil))
	switch {
	case strings.HasPrefix(hsum, "01"), strings.HasPrefix(hsum, "100"), strings.HasPrefix(hsum, "101"):
		return true
	}
	return false
}

func OutputDescriptor(enc []byte) (*bip380.Descriptor, error) {
	if bw, err := parseBlueWalletDescriptor(string(enc)); err == nil && bw.Title != "" {
		return bw, nil
	}
	desc, err := bip380.Parse(string(enc))
	if err == nil {
		return desc, nil
	}
	var jsonDesc struct {
		Label      string `json:"label"`
		Descriptor string `json:"descriptor"`
	}
	if err := json.Unmarshal(enc, &jsonDesc); err == nil {
		desc, err := bip380.Parse(jsonDesc.Descriptor)
		if err != nil {
			return desc, err
		}
		desc.Title = jsonDesc.Label
		return desc, err
	}
	// If the derivation path of a cosigner key expression matches
	// a single-sig script, convert it to an output descriptor.
	if k, err := bip380.ParseKey(nil, enc); err == nil {
		for _, s := range []bip380.Script{bip380.P2PKH, bip380.P2WPKH, bip380.P2SH_P2WPKH} {
			path := s.DerivationPath()
			if !slices.Equal(path, k.DerivationPath) {
				continue
			}
			return &bip380.Descriptor{
				Type:      bip380.Singlesig,
				Threshold: 1,
				Script:    s,
				Keys: []bip380.Key{
					k,
				},
			}, nil
		}
	}
	return nil, errors.New("nonstandard: unrecognized output descriptor format")
}

func parseBlueWalletDescriptor(txt string) (*bip380.Descriptor, error) {
	lines := strings.Split(txt, "\n")
	desc := &bip380.Descriptor{
		Type: bip380.SortedMulti,
	}
	var nkeys int
	// THE PATHS. A Derivation line counts for the keys after it, until the next
	// one, as in Coldcard's reader (firmware shared/multisig.py,
	// from_simple_text). BlueWallet writes the path of one key as a
	// `# derivation:` comment before it; that one counts for that key alone.
	var path, own bip32.Path
	var hasPath, hasOwn, otherOwn, coldcard bool
	// A Derivation line with no key yet, a key with a path, a key spelled for a script.
	var unused, anyPlaced, slip132 bool
	seen := make(map[string]string) // the other header lines
	for len(lines) > 0 {
		l := lines[0]
		lines = lines[1:]
		if l == "" {
			continue
		}
		if comment, ok := strings.CutPrefix(l, "#"); ok {
			comment = strings.TrimSpace(comment)
			coldcard = coldcard || coldcardExport(comment)
			// In any case of letters, as Sparrow reads it: a path that is not
			// taken must not pass in silence.
			name, val, ok := strings.Cut(comment, ":")
			if !ok || !strings.EqualFold(strings.TrimSpace(name), "derivation") {
				continue
			}
			if hasOwn {
				return nil, errors.New("bluewallet: two derivation comments before one key")
			}
			p, err := bip32.ParsePath(strings.TrimSpace(val))
			if err != nil {
				return nil, err
			}
			own, hasOwn = p, true
			continue
		}
		header := strings.SplitN(l, ": ", 2)
		if len(header) != 2 {
			return nil, fmt.Errorf("bluewallet: invalid header: %q", l)
		}
		key, val := header[0], header[1]
		switch key {
		case "Name", "Policy", "Format":
			if old, again := seen[key]; again {
				if old != val {
					return nil, fmt.Errorf("bluewallet: inconsistent header value %q", key)
				}
				continue
			}
			seen[key] = val
		}
		switch key {
		case "Name":
			desc.Title = val
		case "Policy":
			if _, err := fmt.Sscanf(val, "%d of %d", &desc.Threshold, &nkeys); err != nil {
				return nil, fmt.Errorf("bluewallet: invalid Policy header: %q", val)
			}
		case "Derivation":
			p, err := bip32.ParsePath(val)
			if err != nil {
				return nil, err
			}
			if hasOwn {
				return nil, errors.New("bluewallet: a derivation comment and a Derivation line before one key")
			}
			path, hasPath, unused = p, true, true
		case "Format":
			switch val {
			case "P2WSH":
				desc.Script = bip380.P2WSH
			case "P2SH":
				desc.Script = bip380.P2SH
			case "P2WSH-P2SH", "P2SH-P2WSH":
				desc.Script = bip380.P2SH_P2WSH
			default:
				return nil, fmt.Errorf("bluewallet: unknown format %q", val)
			}
		default:
			_, xpub, err := bip380.ParseExtendedKey(val)
			if err != nil {
				return nil, fmt.Errorf("bluewallet: invalid xpub: %q", val)
			}
			_, err = xpub.ECPubKey()
			if err != nil {
				return nil, fmt.Errorf("bluewallet: invalid xpub: %q: %v", xpub, err)
			}
			fp, err := hex.DecodeString(key)
			if err != nil {
				return nil, fmt.Errorf("bluewallet: invalid fingerprint: %q", key)
			}
			if len(fp) != 4 {
				// A master fingerprint is exactly 4 bytes. Shorter used to fall
				// through to binary.BigEndian.Uint32 below and PANIC (S4.2
				// defect 4); the host refuses the same input cleanly.
				return nil, fmt.Errorf("bluewallet: invalid fingerprint: %q", key)
			}
			_, err = bip32.NetworkFor(xpub)
			if err != nil {
				return nil, fmt.Errorf("bluewallet: unknown network: %q", key)
			}
			// The path of this key. A key with no path at all is read with none,
			// so that the door can name it (sysw conjunct 6).
			keyPath, placed := path, hasPath
			switch {
			case hasOwn:
				otherOwn = otherOwn || !hasPath || !slices.Equal(own, path)
				keyPath, placed, hasOwn = own, true, false
			case otherOwn:
				// The writer of the file gives this key the header's path,
				// and readers give it the comment's.
				return nil, fmt.Errorf("bluewallet: no derivation comment before %q, after one for another key", key)
			}
			k, err := bip380.ParseKey(keyPath, []byte(val))
			if err != nil {
				return nil, fmt.Errorf("bluewallet: invalid xpub: %q", val)
			}
			// Not the script's usual path, which ParseKey takes for none.
			k.DerivationPath = keyPath
			k.MasterFingerprint = binary.BigEndian.Uint32(fp)
			k.ZeroOrigin = k.MasterFingerprint == 0
			if err := checkKeyPath(xpub, k, placed); err != nil {
				return nil, err
			}
			desc.Keys = append(desc.Keys, k)
			unused, anyPlaced = false, anyPlaced || placed
			slip132 = slip132 || !strings.HasPrefix(val, "xpub") && !strings.HasPrefix(val, "tpub")
		}
	}
	// Keys that have no path at all are left for the door to name.
	if hasOwn || unused && anyPlaced {
		return nil, errors.New("bluewallet: a path with no key after it")
	}
	if nkeys != len(desc.Keys) {
		return nil, fmt.Errorf("bluewallet: expected %d keys, but got %d", nkeys, len(desc.Keys))
	}
	if _, ok := seen["Policy"]; !ok {
		return nil, errors.New("bluewallet: missing Policy header")
	}
	if _, ok := seen["Format"]; !ok {
		// Coldcard writes no Format line for P2SH (render_export) and reads a
		// file without one as P2SH. Only its own files, with the plain xpubs it
		// writes and BIP 45 paths, are taken so. What that leaves: a file it
		// wrote for segwit under m/45', cut by hand, reads here as on a Coldcard.
		if !coldcard || slip132 || !allBIP45(desc.Keys) {
			return nil, errors.New("bluewallet: missing Format header")
		}
		desc.Script = bip380.P2SH
	}
	if len(desc.Keys) == 0 {
		return nil, errors.New("bluewallet: no keys")
	}
	if desc.Threshold < 1 || desc.Threshold > len(desc.Keys) {
		return nil, fmt.Errorf("bluewallet: invalid threshold %d of %d", desc.Threshold, len(desc.Keys))
	}
	return desc, nil
}

// checkKeyPath is what Coldcard's check_xpub asks of a key and its path: the path
// is as long as the xpub is deep, and at depth 1 it names the xpub's own child
// and the fingerprint is the xpub's parent. A key with no path and no
// fingerprint names nothing at all.
func checkKeyPath(xpub *hdkeychain.ExtendedKey, k bip380.Key, placed bool) error {
	if !placed {
		if k.MasterFingerprint == 0 {
			return errors.New("bluewallet: a key before any Derivation line")
		}
		return nil
	}
	if int(xpub.Depth()) != len(k.DerivationPath) {
		return fmt.Errorf("bluewallet: a path of %d steps for an xpub of depth %d", len(k.DerivationPath), xpub.Depth())
	}
	if xpub.Depth() != 1 {
		return nil
	}
	if k.DerivationPath[0] != xpub.ChildIndex() {
		return errors.New("bluewallet: the path is not that of this xpub")
	}
	if k.MasterFingerprint != 0 && k.MasterFingerprint != xpub.ParentFingerprint() {
		return errors.New("bluewallet: the fingerprint is not that of this xpub")
	}
	return nil
}

// coldcardExport reports whether comment is the head of a file that a Coldcard
// itself exported: it ends in the fingerprint of the device. Sparrow, Caravan and
// Specter begin theirs with the same words, and always write a Format line.
func coldcardExport(comment string) bool {
	fp, ok := strings.CutPrefix(comment, "Coldcard Multisig setup file (exported from ")
	if !ok {
		return false
	}
	fp, ok = strings.CutSuffix(fp, ")")
	b, err := hex.DecodeString(fp)
	return ok && err == nil && len(b) == 4
}

func allBIP45(keys []bip380.Key) bool {
	for _, k := range keys {
		if len(k.DerivationPath) == 0 || k.DerivationPath[0] != hdkeychain.HardenedKeyStart+45 {
			return false
		}
	}
	return true
}

type Decoder struct {
	parts [][]byte
}

func (d *Decoder) Add(part string) error {
	header, rem, ok := strings.Cut(part, " ")
	if !ok {
		return errors.New("nonstandard: invalid animated QR part")
	}
	var m, n int
	if _, err := fmt.Sscanf(header, "p%dof%d", &m, &n); err != nil {
		return errors.New("nonstandard: invalid animated QR part")
	}
	if m < 1 || m > n {
		return errors.New("nonstandard: invalid animated QR part")
	}
	if n != len(d.parts) {
		d.parts = make([][]byte, n)
	}
	if d.parts[m-1] == nil {
		d.parts[m-1] = []byte(rem)
	}
	return nil
}

func (d *Decoder) Progress() float32 {
	if len(d.parts) == 0 {
		return 0
	}
	n := 0
	for _, p := range d.parts {
		if p != nil {
			n++
		}
	}
	return float32(n) / float32(len(d.parts))
}

func (d *Decoder) Result() []byte {
	var res []byte
	for _, p := range d.parts {
		if p == nil {
			return nil
		}
		res = append(res, p...)
	}
	return res
}
