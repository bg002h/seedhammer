package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"seedhammer.com/seal"
	"seedhammer.com/sysw"
)

// region.go is untagged so this suite can exist: region_js.go and index.html,
// which join it to the page, are walked by scripts/emu-region-walk.sh.

// fakeBuiltinSealed stands in for the js-only built-in payload. Only the magic
// matters to Probe.
var fakeBuiltinSealed = seal.BytesReader{Data: []byte(seal.Magic + "built in")}

// sealedV2Image is the region image of mnemonic-engrave's published MNEMBLOB v2
// vector V2-A: the blob, then 0xFF to 65,536 bytes, as mr-sitting writes it.
func sealedV2Image(t *testing.T) (image, blob []byte) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "seal", "testdata", "seal_v2_vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Vectors []struct {
			Name string `json:"name"`
			Blob string `json:"blob_hex"`
		} `json:"vectors"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	for _, v := range f.Vectors {
		if v.Name != "V2-A" {
			continue
		}
		blob, err := hex.DecodeString(v.Blob)
		if err != nil {
			t.Fatal(err)
		}
		image := bytes.Repeat([]byte{0xFF}, seal.RegionLen)
		copy(image, blob)
		return image, blob
	}
	t.Fatal("INCONCLUSIVE: no vector V2-A")
	return nil, nil
}

func TestSealedRegionServesTheLoadedFile(t *testing.T) {
	r := newSealedRegion(fakeBuiltinSealed)
	if got, want := r.status(), "Sealed region: built-in test payload"; got != want {
		t.Errorf("status at start = %q, want %q", got, want)
	}
	if !r.reader().Probe() {
		t.Fatal("the built-in payload is not offered at start")
	}

	image, blob := sealedV2Image(t)
	if msg := r.load("refugium-emulator-70000007.bin", image); msg != "" {
		t.Fatalf("a region image was refused: %s", msg)
	}
	if got, want := r.status(), "Sealed region: loaded refugium-emulator-70000007.bin"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	// The caller's buffer is not the region.
	clear(image)
	if !r.reader().Probe() {
		t.Fatal("the loaded payload is not offered")
	}
	got, err := r.reader().Read()
	if err != nil {
		t.Fatal(err)
	}
	// The device returns the blob without the region's padding.
	if !bytes.Equal(got, blob) {
		t.Errorf("read %d bytes, want the vector's %d-byte blob", len(got), len(blob))
	}
}

func TestSealedRegionRefusesAnyOtherFile(t *testing.T) {
	const refusal = "This file is not a 65536-byte sealed region image; the sealed region is unchanged."
	image, blob := sealedV2Image(t)
	wrongMagic := bytes.Clone(image)
	wrongMagic[0] = 'X'
	files := map[string][]byte{
		"empty":           {},
		"the bare blob":   blob,
		"one byte short":  image[:seal.RegionLen-1],
		"one byte long":   append(bytes.Clone(image), 0xFF),
		"another magic":   wrongMagic,
		"an erased image": bytes.Repeat([]byte{0xFF}, seal.RegionLen),
	}
	for name, data := range files {
		t.Run(name, func(t *testing.T) {
			r := newSealedRegion(fakeBuiltinSealed)
			if msg := r.load("first.bin", image); msg != "" {
				t.Fatalf("CONTROL: a region image was refused: %s", msg)
			}
			if msg := r.load("second.bin", data); msg != refusal {
				t.Errorf("load = %q, want %q", msg, refusal)
			}
			if got, want := r.status(), "Sealed region: loaded first.bin"; got != want {
				t.Errorf("status = %q, want %q", got, want)
			}
			if got, err := r.reader().Read(); err != nil || !bytes.Equal(got, blob) {
				t.Errorf("the refused file changed the region (err %v)", err)
			}
		})
	}
}

func TestSealedRegionEraseLeavesItBlank(t *testing.T) {
	image, _ := sealedV2Image(t)
	for _, loadFirst := range []bool{false, true} {
		r := newSealedRegion(fakeBuiltinSealed)
		if loadFirst {
			if msg := r.load("a.bin", image); msg != "" {
				t.Fatal(msg)
			}
		}
		held := r.data
		if loadFirst && len(held) != seal.RegionLen {
			t.Fatalf("INCONCLUSIVE: the region holds %d bytes", len(held))
		}
		before := r.reader()
		r.erase()
		if got, want := r.status(), "Sealed region: blank"; got != want {
			t.Errorf("status = %q, want %q", got, want)
		}
		if r.reader().Probe() {
			t.Error("an erased region still offers a payload")
		}
		if _, err := r.reader().Read(); !errors.Is(err, seal.ErrNoPayload) {
			t.Errorf("Read of an erased region: %v, want ErrNoPayload", err)
		}
		// A loaded payload is gone, also for a reader taken before the erase.
		if loadFirst && (before.Probe() || !bytes.Equal(held, make([]byte, len(held)))) {
			t.Error("the erased payload is still in memory")
		}
	}
}

func fakeSyswBuiltins() map[string]sysw.Reader {
	out := map[string]sysw.Reader{}
	for _, which := range []string{"records", "cards", "composer"} {
		out[which] = sysw.BytesReader{Data: append(sysw.MAGIC[:], which...)}
	}
	return out
}

// syswVector is mnemonic-engrave's published plaintext container S-A.
func syswVector(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "sysw", "testdata", "sysw_vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var vs []struct {
		Name string `json:"name"`
		Blob string `json:"blob"`
	}
	if err := json.Unmarshal(raw, &vs); err != nil {
		t.Fatal(err)
	}
	for _, v := range vs {
		if v.Name == "S-A" {
			b, err := hex.DecodeString(v.Blob)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
	}
	t.Fatal("INCONCLUSIVE: no vector S-A")
	return nil
}

func TestSyswRegionServesTheOperatorsPayload(t *testing.T) {
	blob := syswVector(t)
	padded := bytes.Repeat([]byte{0xFF}, sysw.RegionLen)
	copy(padded, blob)
	// `me sysw pack` writes the container; with --region, the padded image.
	for name, file := range map[string][]byte{"container": blob, "region image": padded} {
		t.Run(name, func(t *testing.T) {
			r := newSyswRegion(fakeSyswBuiltins())
			if msg := r.load("payload2.bin", file); msg != "" {
				t.Fatalf("refused: %s", msg)
			}
			if got, want := r.status(), "Systemwide region: loaded payload2.bin"; got != want {
				t.Errorf("status = %q, want %q", got, want)
			}
			got, err := r.reader().Read()
			if err != nil || !bytes.Equal(got, blob) {
				t.Errorf("read %d bytes (err %v), want the %d-byte container", len(got), err, len(blob))
			}
		})
	}
}

func TestSyswRegionRefusesAnyOtherFile(t *testing.T) {
	const refusal = "This file is not a systemwide payload written by me sysw pack; the systemwide region is unchanged."
	sealed, _ := sealedV2Image(t)
	blob := syswVector(t)
	long := bytes.Repeat([]byte{0xFF}, sysw.RegionLen+1)
	copy(long, blob)
	for name, file := range map[string][]byte{
		"empty": {}, "a sealed region image": sealed, "longer than the region": long,
	} {
		t.Run(name, func(t *testing.T) {
			r := newSyswRegion(fakeSyswBuiltins())
			if msg := r.load("x.bin", file); msg != refusal {
				t.Errorf("load = %q, want %q", msg, refusal)
			}
			if got, want := r.status(), "Systemwide region: built-in test payload (records)"; got != want {
				t.Errorf("status = %q, want %q", got, want)
			}
		})
	}
}

// The walks choose a built-in payload by name; the operator's payload must not
// change what those names mean.
func TestSyswRegionChoosesABuiltInByName(t *testing.T) {
	r := newSyswRegion(fakeSyswBuiltins())
	if msg := r.load("mine.bin", syswVector(t)); msg != "" {
		t.Fatal(msg)
	}
	for _, which := range []string{"records", "cards", "composer"} {
		if !r.choose(which) {
			t.Fatalf("%q was not accepted", which)
		}
		if got, want := r.status(), "Systemwide region: built-in test payload ("+which+")"; got != want {
			t.Errorf("status = %q, want %q", got, want)
		}
		if got := r.reader().(sysw.BytesReader).Data; !bytes.HasSuffix(got, []byte(which)) {
			t.Errorf("%q serves %q", which, got)
		}
	}
	if r.choose("payload2.bin") {
		t.Error("an unknown name was accepted")
	}
	if got, want := r.status(), "Systemwide region: built-in test payload (composer)"; got != want {
		t.Errorf("an unknown name changed the region: %q, want %q", got, want)
	}
	if !r.choose("none") {
		t.Fatal("none was not accepted")
	}
	if r.reader() != nil {
		t.Error("none must be the nil reader, the machine with an empty region")
	}
	if got, want := r.status(), "Systemwide region: blank"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
}
