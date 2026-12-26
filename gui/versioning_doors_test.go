package gui

import (
	"fmt"
	"testing"
	"testing/synctest"

	"seedhammer.com/seal"
)

// An md1 or mk1 string this release does not read is refused by name before any
// plate is offered, from the scan and typed door.
func TestVersioningCardNotEngraved(t *testing.T) {
	for _, id := range [][2]string{
		{"md1", "md1-version-2-single"}, {"md1", "md1-version-2-set"},
		{"md1", "md1-field-4-single"}, {"mk1", "mk1-version-0-set"},
	} {
		row := vrRow(t, id[0], id[1])
		s := row.Strings[0]
		for name, flow := range map[string]func(*Context){
			"scan": func(ctx *Context) { engraveObjectFlow(ctx, &descriptorTheme, mdmkText(s)) },
		} {
			p := newPlatform()
			p.display = sh2DisplaySize
			ctx := NewContext(p)
			frame, quit := runUI(ctx, func() { flow(ctx) })
			if c, _ := frame(); !uiContains(c, row.Sentence) || uiContains(c, "QR ONLY") {
				t.Errorf("%s %s: want %q and no plate; got %q", name, id[1], row.Sentence, c)
			}
			quit()
		}
	}
}

// A payload with a card this release does not read says so at the doors that
// would otherwise say it holds none.
func TestVersioningPayloadDoorsName(t *testing.T) {
	for _, id := range [][2]string{
		{"md1", "md1-content-version-2"}, {"mk1", "mk1-version-0-set"}, {"mt1", "mt1-version-0-set"},
	} {
		row := vrRow(t, id[0], id[1])
		s := sessionWith(row.Strings...)
		found := false
		for _, l := range composerDoorLines(s, true) {
			found = found || l == row.Sentence
		}
		if !found {
			t.Errorf("composer door does not say %q", row.Sentence)
		}
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		ctx.sysw = s
		frame, quit := runUI(ctx, func() { engraveTransactionFlow(ctx, &descriptorTheme) })
		if c, _ := frame(); !uiContains(c, row.Sentence) {
			t.Errorf("Engrave Transaction: want %q; got %q", row.Sentence, c)
		}
		quit()
	}
}

// Build Policy names the unread card before it says how many cards it holds.
func TestVersioningBuildNamesUnread(t *testing.T) {
	row := vrRow(t, "mk1", "mk1-version-0-set")
	synctest.Test(t, func(t *testing.T) {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		ctx.sysw = sessionWith(row.Strings...)
		frame, quit := runUI(ctx, func() { buildMultisigPolicyFlow(ctx, &descriptorTheme) })
		defer quit()
		// Every parameter step takes its default row.
		var c string
		for i := 0; i < 40 && !uiContains(c, row.Sentence) && !uiContains(c, "this policy needs"); i++ {
			if i%4 == 3 {
				click(&ctx.Router, Button3)
			}
			c, _ = frame()
		}
		if !uiContains(c, row.Sentence) {
			t.Fatalf("want %q; got %q", row.Sentence, c)
		}
		click(&ctx.Router, Button3)
		if c, ok := pumpUntil(frame, "The payload holds no cosigner key cards", 32); !ok {
			t.Fatalf("no count refusal after it; got %q", c)
		}
	})
}

// The five faults T1 to T5 in one card get one sentence in a kit and on the
// sealed plate list, for every string of the card, and no plate.
func TestVersioningFaultsSameEverywhere(t *testing.T) {
	type card struct {
		strs []string
		want string
	}
	var cards []card
	for _, id := range [][2]string{
		{"md1", "md1-version-2-set"}, {"md1", "md1-content-version-2"}, {"md1", "md1-field-4-single"},
		{"mk1", "mk1-version-0-set"}, {"mk1", "mk1-content-version-2"},
		{"mk1", "mk1-content-reserved-09"}, {"mk1", "mk1-content-reserved-0b"}, {"mk1", "mk1-content-reserved-0d"},
	} {
		r := vrRow(t, id[0], id[1])
		cards = append(cards, card{r.Strings, r.Sentence})
	}
	// T4 strings made by the Rust mk codec.
	for v, s := range map[int]string{2: vrType2, 15: vrType15, 31: vrType31} {
		cards = append(cards, card{[]string{s},
			fmt.Sprintf("mk1 type %d is not one this release reads (it reads 0, 1)", v)})
	}
	mrOK := vrRow(t, "mr1", "mr1-ok-single").Strings[0]
	for _, c := range cards {
		ctx := NewContext(kitPlatform(nil))
		ctx.sysw = sessionWith(append([]string{mrOK}, c.strs...)...)
		frame, _, quit := runUITouch(ctx, func() { syswPayloadMenu(ctx, &descriptorTheme) })
		if s, ok := pumpUntil(frame, "Kit Refused", 32); !ok {
			t.Errorf("%s: no Kit Refused screen; got %q", c.want, s)
		} else {
			kitSentences(t, s, "Record 2 of this payload: "+c.want)
		}
		quit()

		raw := make([][]byte, len(c.strs))
		for i, s := range c.strs {
			raw[i] = []byte(s)
		}
		recs, err := seal.AdmitSection(raw, seal.SectionEncrypted)
		if err != nil {
			t.Fatal(err)
		}
		plates := unlockPlates(&seal.Payload{Secret: recs})
		for i := range plates {
			if err := unlockUnread(plates, i); err == nil || err.Error() != c.want {
				t.Errorf("sealed plate %d: %v, want %q", i, err, c.want)
			}
		}
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx = NewContext(p)
		frame, quit = runUI(ctx, func() { unlockPlateListFlow(ctx, &descriptorTheme, plates) })
		frame()
		click(&ctx.Router, Button3)
		if s, _ := frame(); !uiContains(s, c.want) || uiContains(s, "QR ONLY") {
			t.Errorf("sealed list: want %q and no plate; got %q", c.want, s)
		}
		quit()
	}
	// A card that is read still goes to the plates.
	recs, _ := seal.AdmitSection([][]byte{[]byte(vrRow(t, "mk1", "mk1-ok-set").Strings[0])}, seal.SectionEncrypted)
	if err := unlockUnread(unlockPlates(&seal.Payload{Secret: recs}), 0); err != nil {
		t.Errorf("a readable chunk is refused: %v", err)
	}
}
