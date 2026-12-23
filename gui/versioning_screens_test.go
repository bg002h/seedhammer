package gui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"seedhammer.com/codex32"
	"seedhammer.com/internal/versionrule"
	"seedhammer.com/sysw"
)

// vrRow is one row of the shared version-rule vector file, by format and id.
func vrRow(t *testing.T, format, id string) versionrule.Row {
	t.Helper()
	rows, err := versionrule.Load("../testdata/version-rule.tsv", format)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no row %s", id)
	return versionrule.Row{}
}

// vrPump reads frames until one holds want; a scan arrives from a goroutine, so
// it waits between frames.
func vrPump(frame func() (string, bool), want string) (string, bool) {
	var content string
	for i := 0; i < 500; i++ {
		c, ok := frame()
		if !ok {
			break
		}
		content = c
		if uiContains(c, want) {
			return c, true
		}
		time.Sleep(time.Millisecond)
	}
	return content, false
}

// vrRegion is a payload region that holds blob.
func vrRegion(t *testing.T, blob []byte) sysw.Reader {
	t.Helper()
	region := make([]byte, sysw.RegionLen)
	for i := range region {
		region[i] = 0xFF
	}
	copy(region, blob)
	f := filepath.Join(t.TempDir(), "region.bin")
	if err := os.WriteFile(f, region, 0o600); err != nil {
		t.Fatal(err)
	}
	return sysw.FileReader{Path: f}
}

// vrMK1Type is a chunk of mk1ThreeChunks with another value in its type symbol.
func vrMK1Type(t *testing.T, typ byte) string {
	t.Helper()
	const alphabet = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
	s := mk1ThreeChunks[0]
	syms, err := codex32.MKDataSymbols(s)
	if err != nil {
		t.Fatal(err)
	}
	syms[1] = typ
	chk, err := codex32.MKChecksumSymbols(syms, len(s)-3-len(syms) == 15)
	if err != nil {
		t.Fatal(err)
	}
	out := []byte("mk1")
	for _, v := range append(append([]byte{}, syms...), chk...) {
		out = append(out, alphabet[v])
	}
	return string(out)
}

func TestVersioningScreens(t *testing.T) {
	md2 := vrRow(t, "md1", "md1-version-2-single")
	md2set := vrRow(t, "md1", "md1-version-2-set")
	mdField := vrRow(t, "md1", "md1-field-4-single")
	mdDiffer := vrRow(t, "md1", "md1-content-version-2")
	mk1v := vrRow(t, "mk1", "mk1-version-1-set")
	mkRes := vrRow(t, "mk1", "mk1-content-reserved-1")
	mt0 := vrRow(t, "mt1", "mt1-version-0-set")
	mr2 := vrRow(t, "mr1", "mr1-version-2-single")
	mrDiffer := vrRow(t, "mr1", "mr1-content-version-2")
	mrOK := vrRow(t, "mr1", "mr1-ok-single")
	const mk1Type = "mk1 type 2 is not one this release reads (it reads 0, 1)"

	t.Run("kit", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			records []string
			want    string
		}{
			{"md1-T1", []string{mrOK.Strings[0], md2.Strings[0]}, "Record 2 of this payload: " + md2.Sentence},
			{"md1-T2", append([]string{mrOK.Strings[0]}, mdDiffer.Strings...), "Record 2 of this payload: " + mdDiffer.Sentence},
			{"md1-T3", []string{mrOK.Strings[0], mdField.Strings[0]}, "Record 2 of this payload: " + mdField.Sentence},
			{"mk1-T1", append([]string{mrOK.Strings[0]}, mk1v.Strings...), "Record 2 of this payload: " + mk1v.Sentence},
			{"mr1-T1", mr2.Strings, "Record 1 of this payload: " + mr2.Sentence},
			{"mr1-T2", mrDiffer.Strings, "Record 1 of this payload: " + mrDiffer.Sentence},
		} {
			ctx := NewContext(kitPlatform(nil))
			ctx.sysw = sessionWith(tc.records...)
			frame, _, quit := runUITouch(ctx, func() { syswPayloadMenu(ctx, &descriptorTheme) })
			if content, ok := pumpUntil(frame, "Kit Refused", 32); !ok {
				t.Errorf("%s: no Kit Refused screen; got %q", tc.name, content)
			} else {
				kitSentences(t, content, tc.want)
			}
			quit()
		}
	})

	// A gathering screen shows the sentence and keeps what it had gathered.
	gather := func(t *testing.T, name, scanned string, flow func(*Context), wants ...string) {
		t.Helper()
		p := newPlatform()
		p.display = sh2DisplaySize
		p.nfc = nfcTag(scanned)
		ctx := NewContext(p)
		frame, quit := runUI(ctx, func() { flow(ctx) })
		defer quit()
		content, ok := vrPump(frame, wants[0])
		if !ok {
			t.Errorf("%s: no %q; got %q", name, wants[0], content)
			return
		}
		kitSentences(t, content, wants[1:]...)
	}
	md := loadVectorChunks(t, "compose_wsh_eight_paths")
	mdFlow := func(ctx *Context) { md1GatherFlow(ctx, &descriptorTheme, md[0]) }
	mkFlow := func(ctx *Context) { mk1GatherFlow(ctx, &descriptorTheme, mk1ThreeChunks[0]) }
	mtFlow := func(ctx *Context) { transactionGatherFlow(ctx, &descriptorTheme, txEven[0]) }
	bundle := func(seed string) func(*Context) {
		return func(ctx *Context) {
			ctx.syswBundleSeeds = []string{seed}
			bundleGatherFlow(ctx, &descriptorTheme, "Bundle")
		}
	}

	t.Run("gather", func(t *testing.T) {
		skipUnderRefugium(t, refugiumSkipNFC)
		gather(t, "md1", md2set.Strings[0], mdFlow, md2set.Sentence, "Captured 1 of 3")
		gather(t, "mk1", mk1v.Strings[0], mkFlow, mk1v.Sentence, "Captured 1 of 3")
		gather(t, "mk1-type", vrMK1Type(t, 2), mkFlow, mk1Type, "Captured 1 of 3")
		gather(t, "mt1", mt0.Strings[0], mtFlow, mt0.Sentence, "mt1 strings: 1")
		gather(t, "bundle-md1", md2set.Strings[0], bundle(md[0]), md2set.Sentence)
		gather(t, "bundle-mk1", mk1v.Strings[0], bundle(mk1ThreeChunks[0]), mk1v.Sentence)
		gather(t, "bundle-mk1-type", vrMK1Type(t, 2), bundle(mk1ThreeChunks[0]), mk1Type)

		// The bundle keeps the started card: the rest of its chunks still
		// complete it. The payload's own unread string is named too.
		var g bundleGatherer
		scr := &bundleGatherScreen{g: &g}
		g.offer(mdmkText(mk1ThreeChunks[0]))
		if msg := scr.feedback(g.offer(mdmkText(mk1v.Strings[0]))); msg != mk1v.Sentence {
			t.Errorf("bundle says %q, want %q", msg, mk1v.Sentence)
		}
		g.offer(mdmkText(mk1ThreeChunks[1]))
		if st := g.offer(mdmkText(mk1ThreeChunks[2])); st != bundleCardComplete {
			t.Errorf("the started card did not complete: status %v", st)
		}
		bundleSeed := func(ctx *Context) {
			ctx.syswBundleSeeds = []string{mk1v.Strings[0]}
			bundleGatherFlow(ctx, &descriptorTheme, "Bundle")
		}
		gather(t, "bundle-seed", "", bundleSeed, mk1v.Sentence)
	})

	// A card that is not read says why, not that it does not decode.
	t.Run("alone", func(t *testing.T) {
		single := func(s string) func(*Context) {
			return func(ctx *Context) { mdmkFlow(ctx, &descriptorTheme, mdmkText(s)) }
		}
		for _, tc := range []struct{ name, str, want string }{
			{"md1-T3", mdField.Strings[0], mdField.Sentence},
			{"mk1-T1", mk1v.Strings[0], mk1v.Sentence},
		} {
			p := newPlatform()
			p.display = sh2DisplaySize
			ctx := NewContext(p)
			ctx.sysw = nil
			frame, quit := runUI(ctx, func() { single(tc.str)(ctx) })
			content, ok := vrPump(frame, "Inspect")
			if ok {
				click(&ctx.Router, Button3)
				content, ok = vrPump(frame, tc.want)
			}
			if !ok {
				t.Errorf("%s: no %q; got %q", tc.name, tc.want, content)
			}
			quit()
		}
		// A set that completes and whose content is not read.
		for _, tc := range []struct {
			name string
			set  []string
			want string
		}{
			{"md1-T2", mdDiffer.Strings, mdDiffer.Sentence},
			{"mk1-T5", mkRes.Strings, mkRes.Sentence},
		} {
			var g bundleGatherer
			var msg string
			for _, s := range tc.set {
				scr := &bundleGatherScreen{g: &g}
				msg = scr.feedback(g.offer(mdmkText(s)))
			}
			if msg != tc.want {
				t.Errorf("%s: bundle says %q, want %q", tc.name, msg, tc.want)
			}
			p := newPlatform()
			p.display = sh2DisplaySize
			ctx := NewContext(p)
			ctx.sysw = sessionWith(tc.set...)
			flow := func() { md1GatherFlow(ctx, &descriptorTheme, tc.set[0]) }
			if strings.HasPrefix(tc.set[0], "mk1") {
				flow = func() { mk1GatherFlow(ctx, &descriptorTheme, tc.set[0]) }
			}
			frame, quit := runUI(ctx, flow)
			if content, ok := vrPump(frame, tc.want); !ok {
				t.Errorf("%s: no %q; got %q", tc.name, tc.want, content)
			}
			quit()
		}
	})
}

func TestVersioningMs1NotEngraved(t *testing.T) {
	refused := []versionrule.Row{
		vrRow(t, "ms1", "ms1-version-1-length-33"),
		vrRow(t, "ms1", "ms1-version-1-length-40"),
		vrRow(t, "ms1", "ms1-kind-1-length-40"),
	}
	const confirm = "Confirm Codex32 Secret"

	// check runs one flow that ends by itself once its screen is dismissed.
	check := func(t *testing.T, name, want string, flow func(*Context)) {
		t.Helper()
		p, e := kitRunPlatform()
		ctx := NewContext(p)
		done := false
		frame, quit := runUI(ctx, func() { flow(ctx); done = true })
		defer quit()
		content, ok := frame()
		if !ok || !uiContains(content, want) {
			t.Errorf("%s: want %q; got %q", name, want, content)
			return
		}
		if uiContains(content, confirm) {
			t.Errorf("%s: a confirm screen: %q", name, content)
		}
		click(&ctx.Router, Button3)
		for i := 0; i < 16 && !done; i++ {
			frame()
		}
		if !done {
			t.Errorf("%s: the flow did not end", name)
		}
		select {
		case <-e.opens:
			t.Errorf("%s: something was cut", name)
		default:
		}
	}

	scanned := func(t *testing.T, s string) any {
		t.Helper()
		sc, r := new(scanner), strings.NewReader(s)
		obj, err := sc.Scan(r)
		for errors.Is(err, errScanInProgress) {
			obj, err = sc.Scan(r)
		}
		if obj == nil {
			t.Fatalf("scan %q: %v", s, err)
		}
		return obj
	}
	typed := func(t *testing.T, s string) any {
		t.Helper()
		ctx := NewContext(newPlatform())
		var obj any
		var ok bool
		frame, quit := runUI(ctx, func() { obj, ok = inputCodex32Flow(ctx, &descriptorTheme, "Input m*1 string") })
		defer quit()
		frame()
		runes(&ctx.Router, s)
		click(&ctx.Router, Button3)
		for i := 0; i < 8 && !ok; i++ {
			if _, more := frame(); !more {
				break
			}
		}
		if !ok {
			t.Fatalf("typed %q was not accepted", s)
		}
		return obj
	}

	for _, r := range refused {
		s := r.Strings[0]
		for name, door := range map[string]func(*testing.T, string) any{"scanned": scanned, "typed": typed} {
			obj := door(t, s)
			check(t, r.ID+" "+name, r.Sentence, func(ctx *Context) {
				engraveObjectFlow(ctx, &descriptorTheme, obj)
			})
		}
		check(t, r.ID+" sealed", r.Sentence, func(ctx *Context) {
			unlockEngraveCodex32(ctx, &descriptorTheme, []byte(s), "ms1")
		})
		check(t, r.ID+" verify", r.Sentence, func(ctx *Context) {
			runes(&ctx.Router, s)
			click(&ctx.Router, Button3)
			multisigVerifyMS1Entry(ctx, &descriptorTheme)
		})
	}

	// A plain BIP-93 seed stays as it was.
	seed := vrRow(t, "ms1", "ms1-bip93-seed").Strings[0]
	for name, door := range map[string]func(*testing.T, string) any{"scanned": scanned, "typed": typed} {
		obj := door(t, seed)
		ctx := NewContext(newPlatform())
		frame, quit := runUI(ctx, func() { engraveObjectFlow(ctx, &descriptorTheme, obj) })
		if content, ok := frame(); !ok || !uiContains(content, confirm) {
			t.Errorf("seed %s: want %q; got %q", name, confirm, content)
		}
		quit()
	}
}

func TestVersioningContainer(t *testing.T) {
	for _, tc := range []struct {
		name string
		at   int
		to   byte
		want string
	}{
		{"version", 8, 2, "payload version 2 is not one this release reads (it reads 1)"},
		{"reserved", 11, 1, "payload: reserved bits are not 0"},
	} {
		blob := plaintextContainer("text:00")
		blob[tc.at] = tc.to
		ctx := NewContext(kitPlatform(vrRegion(t, blob)))
		frame, quit := runUI(ctx, func() { syswLoadFlow(ctx, &descriptorTheme, ctx.Platform.SyswReader(), false) })
		content, ok := frame()
		if !ok {
			t.Fatalf("%s: no screen", tc.name)
		}
		kitSentences(t, content, "Load Payload", tc.want)
		if uiContains(content, "There is no systemwide container") {
			t.Errorf("%s: the old sentence: %q", tc.name, content)
		}
		quit()
	}
}
