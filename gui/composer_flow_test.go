package gui

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"seedhammer.com/md"
)

// TestComposerConsentLinesDescribeEveryPathFromTheDecodedMd1 is §7e.
//
// The input is CHUNKS, not a PathList: the consent must be derivable from
// what the device is about to engrave, or §8q's self-check has nothing to
// compare against.
func TestComposerConsentLinesDescribeEveryPathFromTheDecodedMd1(t *testing.T) {
	raw := [32]byte{0xab, 0xcd}
	raw[31] = 0xef
	digest := composerTestLock(raw)
	list := md.PathList{Wrapper: md.ComposeWsh, Paths: []md.SpendPath{
		{Keys: &md.KeySet{K: 2, N: 3, Sorted: true}},
		{Keys: &md.KeySet{K: 1, N: 1}, Lock: &md.Lock{Kind: md.LockOlderBlocks, Value: 1000}, Hash: digest},
	}}
	c, err := md.Compose(list)
	if err != nil {
		t.Fatalf("md.Compose: %v", err)
	}
	chunks, err := c.Chunks()
	if err != nil {
		t.Fatal(err)
	}
	lines, err := composerConsentLinesFor(chunks, nil, 0, false)
	if err != nil {
		t.Fatalf("composerConsentLines: %v", err)
	}
	joined := strings.Join(lines, "\n")
	for _, want := range []string{
		"Path 1: 2-of-3",
		"Path 2:",
		"1000 blocks",  // §6b echo form, in operator units
		"abcd",         // the digest's first bytes
		"Template-ID:", // the id, NAMED by kind (§7c)
		"template id starts: ",
		// D4, and it is the SECOND of noAddressLines' four cases, not the
		// first. This policy declares three key slots and carries an xpub for
		// none of them, so "Keyless template" -- which the composer's own copy
		// used to print for every refusal -- was the wrong sentence: it names a
		// template with no slots at all. Fixed with F-531, which routed this
		// branch through the shared producer.
		"Template has no keys - no addresses.",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("the consent surface does not say %q:\n%s", want, joined)
		}
	}
	// NOT the shipped Wallet Policy consent's words: md1Summary prints
	// "Complex policy - cannot display safely." for every shape this composer
	// exists to author (md/md_test.go:337,416), which is exactly why §7e gives
	// the composer its own surface.
	if strings.Contains(joined, "cannot display safely") {
		t.Errorf("the composer's consent fell back to md1Summary's complex-policy line, "+
			"which describes nothing:\n%s", joined)
	}
}

// TestComposerConsentMarksTheExperimentalForms is §7e's "EXPERIMENTAL marks",
// derived from the decoded shape rather than from the operator's answers.
func TestComposerConsentMarksTheExperimentalForms(t *testing.T) {
	digest := composerTestLock([32]byte{0x01})
	keyless := md.PathList{Wrapper: md.ComposeWsh, Paths: []md.SpendPath{
		{Keys: &md.KeySet{K: 1, N: 1}},
		{Hash: digest},
	}}
	c, err := md.Compose(keyless)
	if err != nil {
		t.Fatalf("md.Compose: %v", err)
	}
	chunks, _ := c.Chunks()
	lines, err := composerConsentLinesFor(chunks, nil, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "KEY-LESS") {
		t.Errorf("a key-less path is not marked on the consent surface:\n%s", strings.Join(lines, "\n"))
	}

	unsorted := md.PathList{Wrapper: md.ComposeWsh, Paths: []md.SpendPath{
		{Keys: &md.KeySet{K: 2, N: 3, Sorted: false}},
	}}
	c2, err := md.Compose(unsorted)
	if err != nil {
		t.Fatalf("md.Compose: %v", err)
	}
	chunks2, _ := c2.Chunks()
	lines2, err := composerConsentLinesFor(chunks2, nil, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(lines2, "\n"), "UNSORTED") {
		t.Errorf("a sole unsorted key set is not marked EXPERIMENTAL:\n%s", strings.Join(lines2, "\n"))
	}
	// And a LOWERING-FORCED multi carries no such mark: the operator declined
	// nothing, and a mark there would teach them to discount the real one.
	forced := md.PathList{Wrapper: md.ComposeWsh, Paths: []md.SpendPath{
		{Keys: &md.KeySet{K: 2, N: 3, Sorted: true}},
		{Keys: &md.KeySet{K: 1, N: 2, Sorted: true}},
	}}
	c3, err := md.Compose(forced)
	if err != nil {
		t.Fatalf("md.Compose: %v", err)
	}
	chunks3, _ := c3.Chunks()
	lines3, err := composerConsentLinesFor(chunks3, nil, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(lines3, "\n"), "UNSORTED") {
		t.Errorf("a lowering-forced multi is marked UNSORTED (EXPERIMENTAL); §5a says the "+
			"mark belongs only where sorted was legal and declined:\n%s", strings.Join(lines3, "\n"))
	}
}

// TestComposerNUMSNoteFiresOnlyForATaprootFallback is §8f's condition test.
func TestComposerNUMSNoteFiresOnlyForATaprootFallback(t *testing.T) {
	digest := composerTestLock([32]byte{0x02})
	// tr with no unlocked single-key path: §5 extracts no internal key, so
	// the policy falls back to NUMS.
	nums := md.PathList{Wrapper: md.ComposeTr, Paths: []md.SpendPath{
		{Keys: &md.KeySet{K: 2, N: 3, Sorted: true}},
		{Keys: &md.KeySet{K: 1, N: 1}, Hash: digest},
	}}
	c, err := md.Compose(nums)
	if err != nil {
		t.Fatalf("md.Compose: %v", err)
	}
	chunks, _ := c.Chunks()
	lines, err := composerConsentLinesFor(chunks, nil, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "KEY PATH: NONE (NUMS)") {
		t.Errorf("a NUMS taproot policy does not carry §8f:\n%s", strings.Join(lines, "\n"))
	}
	// An EXTRACTED internal key says the opposite thing, and it is the line
	// that must never be missing: a spendable key path moves funds without
	// satisfying any leaf.
	extracted := md.PathList{Wrapper: md.ComposeTr, Paths: []md.SpendPath{
		{Keys: &md.KeySet{K: 1, N: 1}},
		{Keys: &md.KeySet{K: 2, N: 3, Sorted: true}},
	}}
	c2, err := md.Compose(extracted)
	if err != nil {
		t.Fatalf("md.Compose: %v", err)
	}
	chunks2, _ := c2.Chunks()
	lines2, err := composerConsentLinesFor(chunks2, nil, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(lines2, "\n")
	if !strings.Contains(joined, "A KEY CAN SPEND ALONE") {
		t.Errorf("an extracted internal key is not stated:\n%s", joined)
	}
	if strings.Contains(joined, "NUMS") {
		t.Errorf("§8f fired on a policy with a real key path:\n%s", joined)
	}
	assertModalBodyFits(t, "the §8f NUMS note", errorScreenBody, composerCopyNUMS())
}

// ═══ PART A's EXIT: SPEC §12 item 3, the C26 no-payload walk ════════════════
//
// A device with NO payload reaches Wallet Policy, chooses Build, composes a
// shape, reads the wallet tie screen with its per-slot expected origins, consents,
// and engraves a keyless template whose md1 DECODES on the device.
//
// THIS WALK LIVES IN PART A because §12 item 3 is PART A's declared exit, and
// a claim that "Part A ships alone" is only measured if the test that
// discharges it runs with Part B absent. It is written to pass in BOTH states:
// once Part B's seating step lands between the wallet tie screen and consent, the
// walk takes that step's key-less choice and the rest of the journey is
// unchanged. A walk that had to be rewritten when the next task landed would
// stop being the same claim.
//
// It stops at the census: no hardware, no plate.

// TestComposerNoPayloadWalkEngravesAKeylessTemplate is Part A's declared exit,
// §12 item 3, WALKED.
//
// The test that carried this name before asserted only that the door drew. §12
// item 3 asks for "door line present, shape, tie screen with per-slot
// expected origins, consent stating no addresses, form choice collapsed,
// keyless-template engrave whose md1 decodes" -- six clauses, of which one was
// covered, by a separate artifact-level test.
func TestComposerNoPayloadWalkEngravesAKeylessTemplate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newEngravedAwarePlatform()
		p.engraver = newEngraver()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		// NO payload at all: ctx.sysw stays nil, which is C26's whole case.

		frame, quit := runUI(ctx, func() { walletPolicyFlow(ctx, &descriptorTheme) })
		defer quit()

		got, ok := pumpUntil(frame, "Build a new policy", 24)
		if !ok {
			t.Fatalf("the door never drew.\nLast frame: %q", got)
		}
		if !uiContains(got, composerCopyNoKeys()) {
			t.Errorf("the door does not say the build will be key-less.\nFrame: %q", got)
		}
		if uiContains(got, "From payload") {
			t.Errorf("From payload was offered with no payload loaded.\nFrame: %q", got)
		}
		click(&ctx.Router, Down) // Scan cards -> Build a new policy
		click(&ctx.Router, Button3)

		if got, ok = pumpUntil(frame, "Which script?", 24); !ok {
			t.Fatalf("the wrapper picker never drew.\nLast frame: %q", got)
		}
		click(&ctx.Router, Down) // -> Segwit (wsh)
		click(&ctx.Router, Button3)

		// The preset picker (§4d, task A10) sits between the wrapper and the
		// path list. Back is §7b's BLANK route, which is the one C26 walks:
		// §12 item 3 composes a shape by hand on a machine with no payload.
		if got, ok = pumpUntil(frame, "Start from?", 24); !ok {
			t.Fatalf("the preset picker never drew.\nLast frame: %q", got)
		}
		click(&ctx.Router, Button3) // row 0 = Build my own paths (W-1)

		// §7b's live line carries NO key count with no payload loaded.
		if got, ok = pumpUntil(frame, "Add a spend path", 24); !ok {
			t.Fatalf("the path list never drew.\nLast frame: %q", got)
		}
		if uiContains(got, "keys available") {
			t.Errorf("the path list counts keys on a machine with no payload; §7b scopes "+
				"that line to \"whenever a payload is loaded\".\nFrame: %q", got)
		}
		click(&ctx.Router, Button3) // Add a spend path

		pumpUntil(frame, "What can spend on this path?", 24)
		click(&ctx.Router, Button3) // Keys
		pumpUntil(frame, "how many keys?", 24)
		click(&ctx.Router, Down, Down) // 1 -> 3
		click(&ctx.Router, Button3)
		pumpUntil(frame, "how many must sign?", 24)
		click(&ctx.Router, Down) // 1 -> 2
		click(&ctx.Router, Button3)

		if got, ok = pumpUntil(frame, "Path 1: 2-of-3", 24); !ok {
			t.Fatalf("the path list does not show the new path.\nLast frame: %q", got)
		}
		click(&ctx.Router, Down, Down, Down)
		click(&ctx.Router, Button3) // Done
		pumpUntil(frame, "Sorted keys, or your order?", 24)
		click(&ctx.Router, Button3) // Sorted

		// THE TIE SCREEN, with a per-slot expected origin for every slot.
		if got, ok = pumpUntil(frame, "Wallet tie: needs every key", 32); !ok {
			t.Fatalf("the wallet tie screen never drew.\nLast frame: %q", got)
		}
		// The per-slot "expects a key at" lines are pages in: the body grows
		// one line per slot and the grammar admits 32, which is why §7c makes
		// this a paged widget at all.
		if got, ok = composerPageUntil(t, ctx, frame, "expects a key at", 10); !ok {
			t.Fatalf("the wallet tie screen never named an expected origin.\nLast frame: %q", got)
		}
		composerPageToEnd(t, ctx, frame)

		// PART B'S SEATING STEP, IF IT IS PRESENT. With nothing to seat from it
		// asks whether to engrave the key-less template; in Part A alone there
		// is no such screen and consent follows the tie screen directly. The walk
		// tolerates both, because it is the same journey either way, and a walk
		// rewritten when the next task lands is no longer the same claim.
		if got, ok = pumpUntil(frame, "Seat keys into this template?", 12); ok {
			click(&ctx.Router, Button3) // Engrave a key-less template
		}

		// CONSENT, STATING NO ADDRESSES (D4).
		//
		// "Template has no keys", not "Keyless template": this walk builds a
		// template that DECLARES key slots and carries an xpub for none of
		// them, which is noAddressLines' second case. The composer's consent
		// printed the first case for every refusal until F-531 routed it
		// through the shared producer, so the sentence it used to show here was
		// describing a different card.
		if got, ok = composerPageUntil(t, ctx, frame, "Template has no keys - no addresses", 12); !ok {
			t.Fatalf("the consent never says there are no addresses.\nLast frame: %q", got)
		}
		composerPageToEnd(t, ctx, frame)

		if got, ok = pumpUntil(frame, "Nothing outside this device", 48); !ok {
			t.Fatalf("§8l never drew.\nLast frame: %q", got)
		}
		press(&ctx.Router, Button3)
		frame()
		time.Sleep(confirmDelay)
		frame()

		// THE FORM CHOICE COLLAPSED, and saying so is §7f's rule.
		if got, ok = pumpUntil(frame, "No slot is seated", 48); !ok {
			t.Fatalf("the collapsed form choice never said why it collapsed.\nLast frame: %q", got)
		}
		click(&ctx.Router, Button3)

		if got, ok = pumpUntil(frame, "This engraves", 64); !ok {
			t.Fatalf("the plate census never drew.\nLast frame: %q", got)
		}
		if !uiContains(got, "md1 template") {
			t.Errorf("the census does not name the key-less template.\nFrame: %q", got)
		}
		if uiContains(got, "mk1 key") {
			t.Errorf("a key-less composition cut a key card.\nFrame: %q", got)
		}
	})
}

// TestComposerKeylessTemplateDecodesOnTheDevice is the artifact half of
// §12 item 3, at the layer that can assert it: the chunk set this flow
// engraves is read back by the device's own decoder, every slot declares an
// origin, and no two slots share one (§4f's invariant, which is what makes
// the template seatable at all).
func TestComposerKeylessTemplateDecodesOnTheDevice(t *testing.T) {
	for _, w := range []md.ComposeWrapper{md.ComposeTr, md.ComposeWsh, md.ComposeShWsh, md.ComposeSh} {
		list := md.PathList{Wrapper: w, Paths: []md.SpendPath{
			{Keys: &md.KeySet{K: 2, N: 3, Sorted: true}},
		}}
		c, err := md.Compose(list)
		if err != nil {
			t.Fatalf("wrapper %v: md.Compose: %v", w, err)
		}
		chunks, err := c.Chunks()
		if err != nil {
			t.Fatalf("wrapper %v: Chunks: %v", w, err)
		}
		tpl, keys, err := md.ExpandWalletPolicyChunks(chunks)
		if err != nil {
			t.Fatalf("wrapper %v: the device cannot decode what it just built: %v", w, err)
		}
		if tpl.N != 3 {
			t.Errorf("wrapper %v: decoded N = %d, want 3", w, tpl.N)
		}
		seen := map[string]bool{}
		for _, k := range keys {
			if k.XpubPresent {
				t.Errorf("wrapper %v: slot @%d carries a key in a KEYLESS template", w, k.Index)
			}
			if len(k.OriginPath) == 0 {
				t.Errorf("wrapper %v: slot @%d declares no origin; the fork's decoder "+
					"refuses a pathless slot (F-166)", w, k.Index)
			}
			o := k.OriginPath.String()
			if seen[o] && !k.FingerprintPresent {
				t.Errorf("wrapper %v: two slots declare %s with no fingerprints, which "+
					"errSeatSlotContested makes unseatable (§4f's invariant)", w, o)
			}
			seen[o] = true
		}
		// And the consent surface reads it.
		if _, err := composerConsentLinesFor(chunks, nil, 0, false); err != nil {
			t.Errorf("wrapper %v: composerConsentLines: %v", w, err)
		}
	}
}

// composerPageUntil pages forward looking for a string, returning the frame it
// was found on. Paging is forward-only with wrap, so a bounded number of
// pages either finds it or proves it is not on the screen at all.
func composerPageUntil(t *testing.T, ctx *Context, frame func() (string, bool), want string, pages int) (string, bool) {
	t.Helper()
	var last string
	for i := 0; i < pages; i++ {
		c, ok := frame()
		if !ok {
			return last, false
		}
		last = c
		if uiContains(c, want) {
			return c, true
		}
		click(&ctx.Router, Button2)
	}
	return last, false
}

// composerPageToEnd pages a composer read screen to its last page and
// confirms.
//
// The checkmark is withheld until the last page has been laid out once (§7e's
// proof is the addresses, and consenting before they are drawn is consenting
// to a wallet nobody saw), so a walk has to page as an operator would.
func composerPageToEnd(t *testing.T, ctx *Context, frame func() (string, bool)) {
	t.Helper()
	for i := 0; i < 12; i++ {
		click(&ctx.Router, Button2)
		if _, ok := frame(); !ok {
			return
		}
	}
	click(&ctx.Router, Button3)
	frame()
}

// TestComposerBackAtThePathListKeepsTheComposition is §7b's rule, walked --
// and before this the answer to "is any Back asserted by a test that would
// fail if Back lost state" was no, for every one of them.
func TestComposerBackAtThePathListKeepsTheComposition(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		frame, quit := runUI(ctx, func() { composerFlow(ctx, &descriptorTheme) })
		defer quit()

		pumpUntil(frame, "Which script?", 24)
		click(&ctx.Router, Down)
		click(&ctx.Router, Button3)
		// The preset picker (§4d, task A10) sits between the wrapper and the
		// path list, and Back out of the path list returns THROUGH it, so it
		// appears again below (S4 walk W-6: the leg used to run the wrapper
		// picker alone, in both directions).
		pumpUntil(frame, "Start from?", 24)
		click(&ctx.Router, Button3) // row 0 = Build my own paths (W-1)
		pumpUntil(frame, "Add a spend path", 24)
		click(&ctx.Router, Button3)
		pumpUntil(frame, "What can spend on this path?", 24)
		click(&ctx.Router, Button3)
		pumpUntil(frame, "how many keys?", 24)
		click(&ctx.Router, Down)
		click(&ctx.Router, Button3)
		pumpUntil(frame, "how many must sign?", 24)
		click(&ctx.Router, Button3)
		got, ok := pumpUntil(frame, "Path 1: 1-of-2", 24)
		if !ok {
			t.Fatalf("the path was never added.\nLast frame: %q", got)
		}

		// BACK at the path list goes back ONE SCREEN, to "Start from?", and
		// one more reaches the wrapper -- the inverse of the way in (W-6).
		click(&ctx.Router, Button1)
		if got, ok = pumpUntil(frame, "Start from?", 24); !ok {
			t.Fatalf("Back at the path list did not land on the preset screen; it used "+
				"to drop the whole composition, and then to skip two screens.\n"+
				"Last frame: %q", got)
		}
		click(&ctx.Router, Button1)
		if got, ok = pumpUntil(frame, "Which script?", 24); !ok {
			t.Fatalf("Back on the preset screen did not land on the wrapper picker.\n"+
				"Last frame: %q", got)
		}
		click(&ctx.Router, Down)
		click(&ctx.Router, Button3)
		if got, ok = pumpUntil(frame, "Start from?", 24); !ok {
			t.Fatalf("re-picking a script skipped the preset screen (W-6).\nLast frame: %q", got)
		}
		click(&ctx.Router, Button3) // row 0: keep the paths I built

		// ...and the list is still there, across all four screens of it.
		if got, ok = pumpUntil(frame, "Path 1: 1-of-2", 24); !ok {
			t.Fatalf("the path list lost its path across a Back; §7b's rule is that going "+
				"back loses nothing.\nLast frame: %q", got)
		}
	})
}

// TestComposerKeylessConfirmFiresAgainForANewPathAtAReusedIndex is C16's
// unskippable-confirm rule, and the reproduction is the one the fidelity lens
// constructed: the confirm was memoised by path INDEX, and "Remove path"
// splices the slice without touching the memo.
func TestComposerKeylessConfirmFiresAgainForANewPathAtAReusedIndex(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		st := &composerState{list: md.PathList{Wrapper: md.ComposeWsh}, reg: &seedRegistry{}}
		frame, quit := runUI(ctx, func() { composerShapeFlow(ctx, &descriptorTheme, st) })
		defer quit()

		add := func(which string) {
			t.Helper()
			pumpUntil(frame, "Add a spend path", 24)
			// An empty list opens on "Add a spend path".
			for i := 0; i < len(st.list.Paths); i++ {
				click(&ctx.Router, Down)
			}
			click(&ctx.Router, Button3)
			pumpUntil(frame, "What can spend on this path?", 24)
			click(&ctx.Router, Down) // Keys -> A hash, no keys
			click(&ctx.Router, Button3)
			got, ok := pumpUntil(frame, "KEY-LESS PATH", 24)
			if !ok {
				t.Fatalf("%s: §8a did not fire for a key-less path -- an unskippable "+
					"confirm that can be skipped is the defect §12 item 4 exists "+
					"for.\nLast frame: %q", which, got)
			}
			// Decline it: the path is truncated and we are back at the list.
			click(&ctx.Router, Button1)
			frame()
		}
		add("first key-less path")
		add("a second key-less path at the same index")
	})
}

// TestConsentNamesTheScript is journey I-7: the Review must say which script
// wrapper the policy uses, in the words the operator chose it with.
//
// Before this, all four Review pages under wsh -- paths, Template-ID, the hash
// rule, the keyless notice -- never said wsh, Segwit, tr or Taproot. That is
// what made journey C-1 invisible: the picker committed Taproot over a Segwit
// policy, the path list is byte-identical under every wrapper, and the Review
// was the last place before steel where the choice could have been confirmed.
// C-1 is fixed, but the blind spot outlives it -- any future way to change a
// wrapper inherits the same silence.
//
// The label is asserted against composerWrapperLabels rather than a literal,
// because "the words the operator chose it with" is the requirement: a Review
// that said "P2WSH" while the picker said "Segwit (wsh)" would pass a literal
// check and still leave the operator comparing two vocabularies.
//
// MUTATION: drop the composerScriptLine append in composerConsentLinesFor and
// every sub-test fails with its wrapper's label missing.
func TestConsentNamesTheScript(t *testing.T) {
	for _, tc := range []struct {
		wrapper md.ComposeWrapper
		want    string
	}{
		{md.ComposeWsh, composerWrapperLabels[1]},
		{md.ComposeTr, composerWrapperLabels[0]},
		{md.ComposeShWsh, composerWrapperLabels[2]},
		{md.ComposeSh, composerWrapperLabels[3]},
	} {
		t.Run(tc.want, func(t *testing.T) {
			list := md.PathList{Wrapper: tc.wrapper, Paths: []md.SpendPath{
				{Keys: &md.KeySet{K: 2, N: 3, Sorted: true}},
			}}
			c, err := md.Compose(list)
			if err != nil {
				t.Fatalf("md.Compose: %v", err)
			}
			chunks, err := c.Chunks()
			if err != nil {
				t.Fatal(err)
			}
			lines, err := composerConsentLinesFor(chunks, nil, 0, false)
			if err != nil {
				t.Fatalf("composerConsentLinesFor: %v", err)
			}
			joined := strings.Join(lines, "\n")
			if !strings.Contains(joined, tc.want) {
				t.Errorf("the Review never names the script.\nwant a line carrying %q\ngot:\n%s",
					tc.want, joined)
			}
		})
	}
}

// TestConsentWarnsOnDuplicateKeys is F-514: the device derived a fundable
// receive address, in silence, for a policy whose descriptor Bitcoin Core
// refuses as "is not sane: contains duplicate public keys".
//
// THE ADDRESSES ARE GONE NOW (F-531), and this test outlived that change
// because it never asserted them -- it asserts the SENTENCE, on the surface an
// operator passes on the way to steel, and that sentence is still owed whether
// an address follows it or not. What F-514 established and F-531 did not
// disturb: silence is the failure. Under the refusal it is if anything the
// likelier failure, because the code path that carries the warning is no longer
// the code path that has something to warn ABOUT.
//
// (The comment here used to argue the opposite -- "the addresses are CORRECT
// ... that is why this is a warning rather than a refusal". That reasoning was
// sound for this wsh vector and did not survive contact with the top-level
// multisig one, where the flat route's address was not correct at all. See
// gui/duplicate_seat_address_test.go.)
//
// The positive and negative cases are both here, against vectors whose Core
// verdicts were measured on a throwaway regtest datadir.
//
// THE TAPROOT PAIR MOVED SIDES AT F-533, and the negative case moved with it.
// They used to be here as vectors that must NOT be warned about, on the ground
// that Core ACCEPTS them; Core still does, and they are warned about anyway,
// because BIP 388 forbids a slot that is both the key path and a leaf key and
// the operator's ruling is that such a wallet is not supported. The negative
// case is now keyed_compose_wsh_timelock_hashlock, which reuses nothing at all
// -- a row that still fails if the predicate warns about everything.
//
// MUTATION: remove the duplicate-key block from noAddressLines -- which is
// where composerConsentLinesFor's sentence comes from since F-531 -- and the
// wsh case fails; make md.DuplicateKeySlot ignore the tap-leaf scoping and the
// taproot cases fail.
func TestConsentWarnsOnDuplicateKeys(t *testing.T) {
	for _, tc := range []struct {
		vector string
		want   md.DuplicateKind
		core   string
	}{
		{"keyed_wsh_timelock_hashlock", md.DuplicateRefusedByCore, "Core REFUSES: duplicate keys in one miniscript"},
		// F-533 REVERSED THESE TWO, and the Core half of the rationale is still
		// true: Core ACCEPTS both, because the internal key is outside the
		// miniscript. What changed is that Core is no longer the only rule --
		// BIP 388 forbids a slot at both the key path and a leaf, and the
		// predicate reports it as its own kind so Core's verdict stays
		// available to the sentences that quote it.
		{"keyed_tr_multi_a", md.DuplicateTaprootInternalKey,
			"Core ACCEPTS (internal key outside the miniscript); BIP 388 FORBIDS: @0 is key path AND leaf"},
		{"keyed_tr_sortedmulti_a", md.DuplicateTaprootInternalKey,
			"Core ACCEPTS (internal key outside the miniscript); BIP 388 FORBIDS: @0 is key path AND leaf"},
		{"keyed_compose_wsh_timelock_hashlock", md.DuplicateNone, "no key reuse at all"},
	} {
		t.Run(tc.vector, func(t *testing.T) {
			chunks := loadVectorChunks(t, tc.vector)
			slot, kind, err := md.DuplicateKeySlotChunks(chunks)
			if err != nil {
				t.Fatalf("DuplicateKeySlotChunks: %v", err)
			}
			if kind != tc.want {
				t.Fatalf("the predicate says %v (@%d), want %v; %s", kind, slot, tc.want, tc.core)
			}
			lines, err := composerConsentLinesFor(chunks, nil, 0, false)
			if err != nil {
				t.Fatalf("composerConsentLinesFor: %v", err)
			}
			joined := strings.Join(lines, "\n")
			// AGAINST THE COPY FUNCTION, NOT A LITERAL. This assertion used to
			// search for "duplicate public keys", and trimming that parenthetical
			// out of the sentence to make it fit the Inspect screen's page broke
			// it -- the third time in this cycle a copy edit broke a test that
			// had hardcoded the words rather than asking for them.
			got := strings.Contains(joined, composerCopyDuplicateKeys(slot, tc.want))
			// ANY non-None kind is warned about, not only Core's refusal
			// (F-533). This read `tc.want == md.DuplicateRefusedByCore`, which
			// was the same thing while the taproot rows were DuplicateNone and
			// would now assert that a BIP-388-forbidden wallet gets NO warning.
			if got != (tc.want != md.DuplicateNone) {
				if tc.want != md.DuplicateNone {
					t.Errorf("the consent screen says nothing about a policy this device "+
						"reports as %v (%s).\n%s", tc.want, tc.core, joined)
				} else {
					t.Errorf("the consent screen warns about key reuse on a wallet that "+
						"has none (%s); a warning that cries wolf is one the "+
						"operator reads past.\n%s", tc.core, joined)
				}
			}
		})
	}
}

// TestEveryAddressSurfaceCarriesTheDuplicateWarning is review C-1 and I-2.
//
// C-1: the warning was added to two surfaces and there was a THIRD — the
// Inspect-descriptor route, md1GatherFlow -> gatheredDescriptorFlow ->
// md1PolicyFlow, which puts a live deriver on Button2 and lists real mainnet
// addresses. It carried nothing, and it is the screen F-514 was measured on.
//
// I-2: deleting the walletPolicyAddressLines block outright left 1302/1302 gui
// tests green. That call site had no test at all, so the warning could be
// removed from a screen that shows addresses and nothing would say so.
//
// The rule this pins is the one worth having: every surface that WOULD have
// carried a derived address carries the warning. Adding a fourth surface
// without it should fail here.
//
// BOTH HALVES, SINCE F-531. The device no longer derives an address for a
// duplicate-key policy at all, which would have left this test passing for a
// reason it was not written to check -- a warning trivially present because
// nothing else is. So each row now asserts the warning IS there and an address
// is NOT, and the deriver is asserted absent directly. A gate that survives the
// removal of its own subject is not a gate.
//
// MUTATION, CORRECTED at review I-1. The producers this once named --
// composerConsentLinesFor's, walletPolicyAddressLines' and policyIDHeader's
// F-514 blocks -- were made UNREACHABLE by F-531's gates and have been deleted;
// the reviewer demonstrated that removing all three left 1312/1312 green, so
// the note asserting they were covered was the second time this gate went
// vacuous while claiming it had not.
//
// The live producers are noAddressLines (gui/wallet_policy.go) for both consent
// rows and duplicateRefusalBody (gui/md1_gather.go) for the inspect row.
// Deleting either turns its rows red; removing either gate (repeatsASeat, or
// complexAddressSource's) turns the address half red.
func TestEveryAddressSurfaceCarriesTheDuplicateWarning(t *testing.T) {
	chunks := loadVectorChunks(t, "keyed_wsh_timelock_hashlock")
	slot, kind, err := md.DuplicateKeySlotChunks(chunks)
	if err != nil {
		t.Fatalf("DuplicateKeySlotChunks: %v", err)
	}
	if kind != md.DuplicateRefusedByCore {
		t.Fatalf("the fixture no longer carries a miniscript duplicate (%v); this "+
			"test needs one, and a re-vendor from the primary would remove it (F-529)", kind)
	}
	want := composerCopyDuplicateKeys(slot, kind)

	tpl, keys, err := md.ExpandWalletPolicyChunks(chunks)
	if err != nil {
		t.Fatalf("ExpandWalletPolicyChunks: %v", err)
	}

	t.Run("no deriver at all", func(t *testing.T) {
		if at, ok := policyAddressAt(chunks, tpl, keys); ok {
			a, _ := at(0, false)
			t.Errorf("policyAddressAt derives %s for a policy whose descriptor Bitcoin "+
				"Core refuses as \"not sane: contains duplicate public keys\"; want no "+
				"deriver (F-531)", a)
		}
	})

	t.Run("composer consent", func(t *testing.T) {
		lines, err := composerConsentLinesFor(chunks, nil, 0, false)
		if err != nil {
			t.Fatalf("composerConsentLinesFor: %v", err)
		}
		assertCarriesWarning(t, lines, want, "the composer consent screen")
		assertShowsNoAddress(t, lines, "the composer consent screen")
	})

	t.Run("wallet policy consent", func(t *testing.T) {
		lines := walletPolicyAddressLines(chunks, tpl, keys)
		assertCarriesWarning(t, lines, want, "the Engrave Wallet Policy address block")
		assertShowsNoAddress(t, lines, "the Engrave Wallet Policy address block")
	})

	t.Run("inspect descriptor", func(t *testing.T) {
		// THE REAL ENTRY POINT, not the header and not md1PolicyFlow directly.
		//
		// Review I-4 was that this gate asserted policyIDHeader's return value,
		// so trimming the CONSUMER put the screen back to silent while the test
		// passed. My first fix for that drove md1PolicyFlow with a header the
		// test built itself -- which is the same defect one level out, and the
		// reviewer's own mutation (`h = h[len(h)-1:]` in gatheredDescriptorFlow)
		// still left it green. Measured, not assumed.
		//
		// So it drives gatheredDescriptorFlow, the function the operator's tap
		// actually reaches, and everything between it and the pixels is inside
		// the test.
		synctest.Test(t, func(t *testing.T) {
			p := newPlatform()
			p.display = sh2DisplaySize
			ctx := NewContext(p)
			frame, quit := runUI(ctx, func() {
				gatheredDescriptorFlow(ctx, &descriptorTheme, chunks)
			})
			defer quit()
			// The OPENING of the warning, not its tail: this screen pages and
			// the sentence is longer than one page, so asserting the last
			// clause would prove the warning exists somewhere, which for a
			// warning is not the same as being seen.
			if got, ok := pumpUntil(frame, "repeats in one script", 24); !ok {
				t.Errorf("the Inspect-descriptor screen lists mainnet addresses for a "+
					"descriptor Bitcoin Core refuses and never shows the warning.\n"+
					"Last frame: %q", got)
			}
		})
	})
}

// assertCarriesWarning fails when a line set for a duplicate-key policy does
// not carry the duplicate-key warning.
func assertCarriesWarning(t *testing.T, lines []string, want, where string) {
	t.Helper()
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, want) {
		t.Errorf("%s says nothing about a policy that reuses a key.\n"+
			"want a line: %s\ngot:\n%s", where, want, joined)
	}
}

// assertShowsNoAddress fails when a line set offers an address for a policy the
// device has refused to derive.
//
// IT LOOKS FOR THE ADDRESS AND FOR ITS LABEL. A bech32 mainnet string is the
// thing that must not be there, and "Receive 0:" is the row that would carry
// one -- checking both means a future address encoding, or a label with an
// empty value under it, still fails here.
func assertShowsNoAddress(t *testing.T, lines []string, where string) {
	t.Helper()
	joined := strings.Join(lines, "\n")
	// "bc1q"/"bc1p", NOT "bc1" (review N-1): these same line sets carry 32-hex
	// wallet ids, and an id containing "bc1" would fail here with an
	// address-shaped accusation about a hex string.
	for _, forbidden := range []string{"bc1q", "bc1p", "Receive 0:", "Change 0:"} {
		if strings.Contains(joined, forbidden) {
			t.Errorf("%s offers an address (%q) for a policy that reuses a key. The "+
				"device does not derive for this shape (F-531), so anything address-shaped "+
				"here is either stale or from a route that skipped the gate.\ngot:\n%s",
				where, forbidden, joined)
		}
	}
}

// TestDuplicateWarningNamesTheRightHarm is review I-1.
//
// The first version of this warning told the operator Bitcoin Core refuses the
// descriptor, for ANY repeated slot. That is false for a top-level
// multi/sortedmulti: Core parses one as a MultisigDescriptor and never runs the
// miniscript sanity check. Measured on Core 25.0.0, getdescriptorinfo, same key
// twice:
//
//	wsh(sortedmulti(2,A,A,B))  ACCEPTED
//	wsh(multi(2,A,A,B))        ACCEPTED
//	wsh(and_v(v:pk(A),pk(A)))  "is not sane: contains duplicate public keys"
//
// So the multisig shape keeps a warning — it is the MORE dangerous of the two,
// since one key filling two seats drops the distinct keys needed from k to
// max(1, k-m+1) — but it gets
// the sentence that is true of it.
//
// MUTATION: make kindForRoot always return DuplicateRefusedByCore and the
// multisig rows fail on the Core claim.
func TestDuplicateWarningNamesTheRightHarm(t *testing.T) {
	for _, tc := range []struct {
		name    string
		want    md.DuplicateKind
		says    string
		notSays string
	}{
		{
			name: "top-level sortedmulti",
			want: md.DuplicateFewerKeys,
			says: "fewer separate keys", notSays: "Bitcoin Core refuses",
		},
		{
			name: "nested miniscript",
			want: md.DuplicateRefusedByCore,
			says: "Bitcoin Core refuses", notSays: "fewer separate keys",
		},
		// F-533's kind, and the notSays is the whole reason it is a KIND. Core
		// 31.1 imports tr(@0, multi_a(2,@0,@1)) -- measured -- so the
		// "Bitcoin Core refuses" sentence is FALSE here, and it is exactly the
		// sentence this card would have inherited from the fallthrough.
		{
			name: "taproot key path reused in a leaf",
			want: md.DuplicateTaprootInternalKey,
			says: "BIP 388", notSays: "Bitcoin Core refuses",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := composerCopyDuplicateKeys(0, tc.want)
			if !strings.Contains(got, tc.says) {
				t.Errorf("the %s warning does not say %q:\n%s", tc.name, tc.says, got)
			}
			if strings.Contains(got, tc.notSays) {
				t.Errorf("the %s warning says %q, which is not true of it:\n%s",
					tc.name, tc.notSays, got)
			}
		})
	}
}
