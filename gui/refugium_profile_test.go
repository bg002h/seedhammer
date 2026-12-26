//go:build refugium

package gui

// THE REFUGIUM PROFILE'S BEHAVIOUR (Refugium plan F7 §4.1-§4.4), run only under
// -tags refugium. Each test names the default-build test that is its positive
// control: the same drive, with the opposite verdict, in the untagged suite.
//
// The source-level half (no forbidden literal or call in the Refugium file sets,
// every reader request through nfcReader, every passphrase prompt asked,
// every seed-string plate through the ms1 gate) is
// refugium_build_test.go, which runs in both builds.

import (
	"bytes"
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"seedhammer.com/backup"
	"seedhammer.com/bundle"
	"seedhammer.com/codex32"
	"seedhammer.com/engrave"
	"seedhammer.com/font/constant"
	"seedhammer.com/sysw"
)

// countingTagReader counts every Read, so "nothing was read" is a number and not
// the absence of a screen.
type countingTagReader struct {
	rec    []byte
	reads  atomic.Int32
	closes atomic.Int32
}

func (r *countingTagReader) Read(p []byte) (int, error) {
	r.reads.Add(1)
	return copy(p, r.rec), nil
}

func (r *countingTagReader) Close() error {
	r.closes.Add(1)
	return nil
}

func TestRefugiumProfileIsOn(t *testing.T) {
	if !refugiumProfile || proofTriggersEnabled {
		t.Fatalf("-tags refugium built refugiumProfile=%v proofTriggersEnabled=%v; want true, false",
			refugiumProfile, proofTriggersEnabled)
	}
}

// §4.2, the gui layer. startScanner is handed a LIVE reader and reads nothing.
// Control: TestNFCScannerStillDeliversATag (nfc_scan_test.go).
func TestRefugiumStartScannerReadsNothing(t *testing.T) {
	r := &countingTagReader{rec: []byte("command: lock-boot")}
	ctx := NewContext(newPlatform())
	scans, stop := startScanner(ctx, r)
	select {
	case s := <-scans:
		t.Fatalf("the scanner delivered %+v under the profile", s)
	case <-time.After(300 * time.Millisecond):
	}
	stop()
	if n := r.reads.Load(); n != 0 {
		t.Fatalf("the reader was Read %d times under the profile", n)
	}
}

// §4.2. nfcReader and nfcAvailable never consult the platform, even one that
// has a reader to hand out.
func TestRefugiumNeverAsksThePlatformForAReader(t *testing.T) {
	p := newPlatform()
	var asked atomic.Int32
	p.nfc = func() io.ReadCloser {
		asked.Add(1)
		return &countingTagReader{rec: []byte("x")}
	}
	ctx := NewContext(p)
	if !p.Features().Has(FeatureNFC) {
		t.Fatal("INCONCLUSIVE: the test platform reports no reader, so this proves nothing")
	}
	if r := ctx.nfcReader(); r != nil {
		t.Fatalf("nfcReader() = %T under the profile, want untyped nil", r)
	}
	if ctx.nfcAvailable() {
		t.Fatal("nfcAvailable() is true under the profile")
	}
	if ctx.scanOffered() {
		t.Fatal("scanOffered() is true under the profile")
	}
	if n := asked.Load(); n != 0 {
		t.Fatalf("Platform.NFCReader was called %d times", n)
	}
}

// §4.1 + §4.2, end to end on the start screen: a lock-boot tag held over a
// machine whose platform HAS a reader is never read, LockBoot is never called,
// and the start screen stays. Control:
// TestDebugCommandLockBootIsUnknownInTheDefaultBuild (the default build reads
// the same tag and hands it on).
func TestRefugiumStartScreenReadsNoTag(t *testing.T) {
	p := newPlatform()
	r := &countingTagReader{rec: []byte("command: lock-boot")}
	var asked atomic.Int32
	p.nfc = func() io.ReadCloser { asked.Add(1); return r }
	p.lockBoot = func() error {
		t.Error("LockBoot called in the Refugium build")
		return nil
	}
	ctx := NewContext(p)
	returned := false
	frame, quit := runUI(ctx, func() {
		_, returned = new(StartScreen).Flow(ctx, &descriptorTheme)
	})
	defer quit()
	var last string
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		c, ok := frame()
		if !ok {
			break
		}
		last = c
		time.Sleep(time.Millisecond)
	}
	if returned {
		t.Fatal("StartScreen.Flow returned: something arrived from the reader")
	}
	if !uiContains(last, "Backup Wallet") {
		t.Fatalf("not on the start screen; got %q", last)
	}
	if n := r.reads.Load() + asked.Load(); n != 0 {
		t.Fatalf("reader touched: %d reads, %d NFCReader calls", r.reads.Load(), asked.Load())
	}
}

// §4.1. The Refugium debug arm recognises nothing, whatever the command.
func TestRefugiumDebugCommandsAreInert(t *testing.T) {
	ctx := NewContext(newPlatform())
	for _, cmd := range []string{"lock-boot", "FOREVERLAURA!", "nope"} {
		res, act := handleDebugCommand(ctx, new(StartScreen), debugCommand{Command: cmd})
		if res != debugStay || act != (startScreenAction{}) {
			t.Errorf("command %q: got (%v, %+v), want (debugStay, zero action)", cmd, res, act)
		}
	}
}

// §4.2, scan offer: seed entry. A platform WITH a reader still draws no
// "Where from?" picker. Control: TestSyswSeedPickerOffersScanWithoutAPayload.
func TestRefugiumSeedEntryOffersNoScan(t *testing.T) {
	p := newPlatform()
	p.display = sh2DisplaySize
	p.nfc = nfcTag(testSeedPhrase)
	ctx := NewContext(p)
	frame, _, quit := runUITouch(ctx, func() { seedEntryFlow(ctx, &descriptorTheme) })
	defer quit()
	content, ok := frame()
	if !ok {
		t.Fatal("seed entry drew nothing")
	}
	if !uiContains(content, "Choose number of words") || uiContains(content, "Where from?") {
		t.Fatalf("seed entry's first screen is not the keyboard's word count; got %q", content)
	}
}

// §4.2, scan offer: verify address. The Scan/Type choice is not drawn; the
// keyboard opens. Control: the default build's "Input method" screen.
func TestRefugiumVerifyAddressOffersNoScan(t *testing.T) {
	p := newPlatform()
	p.nfc = nfcTag("bc1qxyz")
	ctx := NewContext(p)
	frame, quit := runUI(ctx, func() { verifyAddressFlow(ctx, &descriptorTheme, nil) })
	defer quit()
	content, ok := frame()
	if !ok {
		t.Fatal("verify address drew nothing")
	}
	if uiContains(content, "Input method") || uiContains(content, "Scan") {
		t.Fatalf("verify address offered a scan; got %q", content)
	}
}

// §4.2, scan offer: the composer door. "Scan cards" is gone; "Build a new
// policy" is still there.
func TestRefugiumComposerDoorOffersNoScan(t *testing.T) {
	p := newPlatform()
	p.display = sh2DisplaySize
	p.nfc = nfcTag("x")
	ctx := NewContext(p)
	frame, quit := runUI(ctx, func() { composerDoorFlow(ctx, &descriptorTheme) })
	defer quit()
	content, ok := frame()
	if !ok {
		t.Fatal("the composer door drew nothing")
	}
	if uiContains(content, "Scan cards") {
		t.Fatalf("the composer door offers Scan cards; got %q", content)
	}
	if !uiContains(content, "Build a new policy") {
		t.Fatalf("the composer door lost its typed route; got %q", content)
	}
}

// §4.2, scan offer: the payload/scan decline picker takes the payload without
// drawing a one-row choice.
func TestRefugiumSyswChooseTakesThePayloadWithoutAPicker(t *testing.T) {
	ctx := NewContext(newPlatform())
	var got bool
	frame, quit := runUI(ctx, func() {
		got = syswChoose(ctx, &descriptorTheme, "Seed", "lead", syswAltScan)
	})
	defer quit()
	if c, ok := frame(); ok {
		t.Fatalf("syswChoose drew a frame for the scan alternative: %q", c)
	}
	if !got {
		t.Fatal("syswChoose declined the payload")
	}
}

// §4.2, review M-2: a single-card chunk gather the payload does not complete
// is refused with one screen and returns -- never a gather loop waiting on a
// reader this build does not have. Control: TestMK1GatherFlowBackNoReader
// (the default build's Back-only gather).
func TestRefugiumIncompleteChunkGathersRefuse(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(ctx *Context) bool
		want string
	}{
		{"md1", func(ctx *Context) bool { return md1GatherFlow(ctx, &descriptorTheme, wshSortedmultiChunks[0]) },
			fmt.Sprintf("Captured 1 of %d.", len(wshSortedmultiChunks))},
		{"mk1", func(ctx *Context) bool { _, ok := mk1GatherFlow(ctx, &descriptorTheme, v1c0); return ok },
			"Captured 1 of 2."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPlatform()
			r := &countingTagReader{rec: []byte(wshSortedmultiChunks[1])}
			p.nfc = func() io.ReadCloser { return r }
			ctx := NewContext(p)
			got := true
			frame, quit := runUI(ctx, func() { got = tc.run(ctx) })
			defer quit()
			c, ok := pumpUntil(frame, "pack the full set", 8)
			if !ok {
				t.Fatalf("no refusal; got %q", c)
			}
			if !uiContains(c, tc.want) || uiContains(c, "Scan the next chunk") {
				t.Fatalf("refusal text: %q", c)
			}
			click(&ctx.Router, Button3)
			if c, more := frame(); more {
				t.Fatalf("the gather went on after the refusal: %q", c)
			}
			if got {
				t.Fatal("an incomplete gather reported success")
			}
			if r.reads.Load() != 0 {
				t.Fatal("the reader was read")
			}
		})
	}
}

// §4.2. Both verify flows refuse the readback up front, before the seed is
// retyped, and record nothing observed.
func TestRefugiumVerifyFlowsRefuseTheReadback(t *testing.T) {
	t.Run("single-sig", func(t *testing.T) {
		ctx := NewContext(newPlatform())
		rec := &verifyRecord{}
		var got = true
		frame, quit := runUI(ctx, func() {
			got = singleSigVerifyFlow(ctx, &descriptorTheme, true, false, false, bundle.Bundle{}, rec)
		})
		defer quit()
		content, ok := pumpUntil(frame, "Verify on another build", 8)
		if !ok {
			t.Fatalf("no refusal drawn; got %q", content)
		}
		click(&ctx.Router, Button3)
		for {
			if _, ok := frame(); !ok {
				break
			}
		}
		if got {
			t.Fatal("singleSigVerifyFlow reported success")
		}
		if !reflect.DeepEqual(*rec, verifyRecord{}) {
			t.Fatalf("the verify record was written: %+v", *rec)
		}
	})
}

// A BIP-39 passphrase typed on the device is taken: both entry flows draw the
// keyboard and return what was typed, PASSPROOF! included, with no test-pattern
// offer.
func TestRefugiumTypedPassphraseIsReturned(t *testing.T) {
	for _, typed := range []string{"TREZOR", "PASSPROOF!", ""} {
		for name, flow := range map[string]func(*Context, *Colors, string) (string, bool){
			"typed":   passphraseFlowTitled,
			"payload": syswPassphraseFlowTitled,
		} {
			ctx := NewContext(newPlatform())
			got, ok := "unset", false
			frame, quit := runUI(ctx, func() { got, ok = flow(ctx, &descriptorTheme, "Enter Passphrase") })
			c, seen := pumpUntil(frame, "Enter Passphrase", 8)
			if !seen {
				quit()
				t.Fatalf("%s: no keyboard: %q", name, c)
			}
			runes(&ctx.Router, typed)
			click(&ctx.Router, Button3)
			if typed == "" { // asked about once, then returned
				if c, asked := pumpUntil(frame, "No passphrase?", 8); !asked {
					quit()
					t.Fatalf("%s: an empty pad is not asked about: %q", name, c)
				}
				click(&ctx.Router, Down, Button3)
			}
			for {
				c, more := frame()
				if !more {
					break
				}
				if uiContains(c, "test pattern") {
					t.Fatalf("%s: %q offered the test pattern: %q", name, typed, c)
				}
			}
			quit()
			if !ok || got != typed {
				t.Errorf("%s: typed %q, got (%q, %v)", name, typed, got, ok)
			}
		}
	}
}

// PASSPROOF! in the passphrase engrave program is just a passphrase here: the
// plate is for those ten characters, and no test pattern is offered or loaded.
func TestRefugiumPassProofIsJustAPassphrase(t *testing.T) {
	r := startPPFlow(t)
	r.enterPassphrase("PASSPROOF!")
	r.enterFingerprint("")
	r.enterFingerprint("")
	r.chooseQR(false)
	r.h.mustReach("10chars")
	if uiContains(r.h.content, "test pattern") || uiContains(r.h.content, "DEAD") {
		t.Fatalf("the trigger fired: %q", r.h.content)
	}
	if string(bytes.TrimRight(r.secret, "\x00")) != "PASSPROOF!" {
		t.Fatalf("the secret buffer holds %q", r.secret)
	}
}

// An empty passphrase fires nothing: the program does not load the test
// pattern or move on to a plate.
func TestRefugiumEmptyPassphraseFiresNothing(t *testing.T) {
	r := startPPFlow(t)
	r.enterPassphrase("")
	for range 8 {
		r.h.step()
	}
	if uiContains(r.h.content, "test pattern") || uiContains(r.h.content, "DEAD") || len(bytes.TrimRight(r.secret, "\x00")) != 0 {
		t.Fatalf("an empty passphrase fired something: %q secret %q", r.h.content, r.secret)
	}
}

// A SLIP-39 set with a passphrase is recovered, to the secret that passphrase
// gives. Control: TestRecoverSLIP39Passphrase (slip39_polish_test.go).
func TestRefugiumSLIP39PassphraseRecovers(t *testing.T) {
	first := parseFixtureShare(t, slip39Vec3[0])
	ctx := NewContext(newPlatform())
	m, ok := driveRecover(t, ctx, first, []string{slip39Vec3[1]}, "TREZOR")
	if !ok || hexOfEntropy(m) != slip39Vec3SecretTrezor {
		t.Fatalf("recovered ok=%v entropy=%s, want %s", ok, hexOfEntropy(m), slip39Vec3SecretTrezor)
	}
}

// The passphrase engrave program is in the carousel.
func TestRefugiumCarouselHasThePassphraseProgram(t *testing.T) {
	ctx := NewContext(newPlatform())
	s := new(StartScreen)
	frame, quit := runUI(ctx, func() { s.Flow(ctx, &descriptorTheme) })
	defer quit()
	if _, ok := frame(); !ok {
		t.Fatal("no start screen")
	}
	for i := 0; i <= int(s.lastNav())+1; i++ {
		c, _ := frame()
		if s.prog == engravePassphrase && uiContains(c, "BIP-39 Password") {
			return
		}
		click(&ctx.Router, Right)
		frame()
	}
	t.Fatal("the carousel never stopped on the passphrase program")
}

// §4.3. A payload holding a pass: record is refused whole, at load, naming the
// record by position. Control: the chain-pass walk (chain_class_walk_test.go).
func TestRefugiumPayloadWithAPassRecordIsRefused(t *testing.T) {
	p := newPlatform()
	p.sysw = chainRegion(t, chainPayloadNamed(t, "chain-pass"))
	ctx := NewContext(p)
	loaded := true
	frame, quit := runUI(ctx, func() {
		loaded = syswLoadFlow(ctx, &descriptorTheme, ctx.Platform.SyswReader(), true)
	})
	defer quit()
	if c, ok := pumpUntil(frame, "Load it?", 32); !ok {
		t.Fatalf("no load offer; got %q", c)
	}
	click(&ctx.Router, Button3) // LOAD
	c, ok := pumpUntil(frame, "Record 1 of this payload is a BIP-39 passphrase", 64)
	if !ok {
		t.Fatalf("no pass: refusal; got %q", c)
	}
	if !uiContains(c, "takes a BIP-39 passphrase only as typed on the device") {
		t.Errorf("the refusal does not say where a passphrase comes from: %q", c)
	}
	if strings.Contains(c, "636f7272") || uiContains(c, "correct horse") {
		t.Fatalf("the refusal shows the secret: %q", c)
	}
	click(&ctx.Router, Button3)
	for {
		if _, more := frame(); !more {
			break
		}
	}
	if loaded || ctx.sysw != nil {
		t.Fatalf("payload loaded=%v session=%v", loaded, ctx.sysw != nil)
	}
}

// A QR of an ms1 STRING would repeat the error correction the string already
// carries, so no ms1 card producer makes one (engraveSeedStringPlate, the text
// plate of every card with no SeedQR). This covers the ms1 CARD producers, not
// Engrave Text, which offers a QR of whatever text is typed
// (TestFreeTextQRStaysOn).
func TestRefugiumMS1SeedStringPlateHasNoQR(t *testing.T) {
	const vec = "ms10testsxxxxxxxxxxxxxxxxxxxxxxxxxx4nzvca9cmczlw"
	if _, err := codex32.New(vec); err != nil {
		t.Fatalf("INCONCLUSIVE: the BIP-93 vector does not parse: %v", err)
	}
	params := engraverParams
	s := backup.SeedString{Title: "test", Seed: vec, Font: constant.Font}
	got, err := engraveSeedStringPlate(params, s)
	if err != nil {
		t.Fatal(err)
	}
	want, err := backup.EngraveSeedStringTextOnly(params, s)
	if err != nil {
		t.Fatal(err)
	}
	withQR, err := backup.EngraveSeedString(params, s)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(planBytes(t, got), planBytes(t, want)) {
		t.Fatal("the ms1 plate is not the text-only plate")
	}
	if bytes.Equal(planBytes(t, got), planBytes(t, withQR)) {
		t.Fatal("INCONCLUSIVE: the text-only and QR plates are identical")
	}
}

func planBytes(t *testing.T, e engrave.Engraving) []byte {
	t.Helper()
	var b bytes.Buffer
	for c := range e {
		fmt.Fprintf(&b, "%v\n", c)
	}
	return b.Bytes()
}

// §4.4. A bundle ms1 card offers TEXT ONLY; an md1 card keeps its QR variants.
func TestRefugiumMS1CardOffersTextOnly(t *testing.T) {
	const ms1 = "ms10testsxxxxxxxxxxxxxxxxxxxxxxxxxx4nzvca9cmczlw"
	names, _, err := validateMdmkStrings(newPlatform(), []string{ms1}, "MS1", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != "TEXT ONLY" {
		t.Fatalf("an ms1 card offers %v, want [TEXT ONLY]", names)
	}
}

// §4.2, the fault screen: drawn first, takes no input, and nothing advances it.
func TestRefugiumNFCFaultScreenTakesNoInput(t *testing.T) {
	p := &faultPlatform{testPlatform: newPlatform(), fault: io.ErrUnexpectedEOF}
	ctx := NewContext(p)
	frame, quit := runUI(ctx, func() { uiFlow(ctx, "test") })
	defer quit()
	c, ok := frame()
	if !ok || !uiContains(c, nfcFaultLead) {
		t.Fatalf("the first screen is not the NFC fault; got %q", c)
	}
	for _, b := range []Button{Button1, Button2, Button3, Center, Left, Right, Up, Down} {
		click(&ctx.Router, b)
		c, ok = frame()
		if !ok || !uiContains(c, nfcFaultLead) {
			t.Fatalf("after %v the fault screen was left; got %q", b, c)
		}
	}
}

// faultPlatform is a testPlatform that reports an NFC fault.
type faultPlatform struct {
	*testPlatform
	fault error
}

func (p *faultPlatform) NFCFault() error { return p.fault }

// review M-4: the refusal keys on the `pass:` PREFIX, so a record whose body
// does not decode -- which sysw.Classify calls ClassUnknown -- is refused too.
// It is still a passphrase record, and still secret.
func TestRefugiumAnyPassPrefixedRecordIsFound(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    sysw.Payload
		want int
	}{
		{"well-formed, public", sysw.Payload{Public: []string{"text:41", "pass:636f7272"}}, 2},
		{"undecodable body", sysw.Payload{Public: []string{"pass:zz-not-hex"}}, 1},
		{"empty body", sysw.Payload{Secret: []string{"pass:"}}, 1},
		{"secret section, after one public", sysw.Payload{Public: []string{"text:41"}, Secret: []string{"pass:nothex"}}, 2},
	} {
		n, ok := syswFirstPassphraseRecord(&tc.p)
		if !ok || n != tc.want {
			t.Errorf("%s: got (%d, %v), want (%d, true)", tc.name, n, ok, tc.want)
		}
	}
	if _, ok := syswFirstPassphraseRecord(&sysw.Payload{Public: []string{"text:70617373"}}); ok {
		t.Error("a text record was taken for a passphrase")
	}
}

// refugiumMS1Vec is BIP-93's test vector: a valid ms1 string, public by
// construction.
const refugiumMS1Vec = "ms10testsxxxxxxxxxxxxxxxxxxxxxxxxxx4nzvca9cmczlw"
