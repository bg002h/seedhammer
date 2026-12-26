package gui

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"seedhammer.com/md"
	"seedhammer.com/seal"
)

// A payload whose public card is refused by name says why in the card's own
// sentence (R24), sealed or not. "Payload unreadable." is what a holder takes for
// a changed payload, and such a card is not that. Nothing else changes: no
// passphrase is asked and no plate is offered.
func TestUnlockNamesARefusedPublicCard(t *testing.T) {
	type card struct {
		name     string
		records  []string
		sentence string
	}
	cards := []card{
		{"16 keys", forkBuiltChunks(t, "bare_sh_16_keys"), (&md.MultisigKeyCountError{Keys: 16, Max: 15}).Error()},
		{"over 520 bytes", forkBuiltChunks(t, "bare_sh_521"), (&md.ScriptSizeError{Max: 520}).Error()},
	}
	// Another version: of one string and of a set, md1 and mk1. The single ones
	// are refused when the set is decoded, the sets when their headers are read.
	for _, id := range [][2]string{
		{"md1", "md1-version-2-single"}, {"md1", "md1-version-2-set"},
		{"md1", "md1-field-4-single"}, {"mk1", "mk1-version-0-set"},
	} {
		row := vrRow(t, id[0], id[1])
		cards = append(cards, card{id[1], row.Strings, row.Sentence})
	}
	secret := sealVector(t, "D").Secret
	for _, c := range cards {
		for _, sealed := range []bool{true, false} {
			name := c.name + ", unsealed"
			var blob []byte
			if sealed {
				name = c.name + ", sealed"
				blob = sealBlobForTest(t, c.records, secret, fixturePassphrase, fixtureIterations)
			} else {
				blob = sealBlobForTest(t, c.records, nil, "", 0)
			}
			t.Run(name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					frame, _, ctx, quit := runUnlock(t, payloadReaderFrom(t, blob))
					defer quit()
					content, ok := pumpUntil(frame, c.sentence, 32)
					if !ok {
						t.Fatalf("no %q; got %q", c.sentence, content)
					}
					if uiContains(content, "unreadable") {
						t.Errorf("the screen also says unreadable: %q", content)
					}
					for _, r := range append(append([]string(nil), c.records...), secret...) {
						if strings.Contains(content, r[4:20]) {
							t.Errorf("the screen holds part of a record: %q", content)
						}
					}
					click(&ctx.Router, Button3)
					for range 8 {
						content, ok := frame()
						if !ok {
							return
						}
						for _, next := range []string{"Public Data Hash", "passphrase", "Unauthenticated", "Text plate"} {
							if uiContains(content, next) {
								t.Fatalf("the flow went on to %q", content)
							}
						}
					}
					t.Error("the flow did not end")
				})
			})
		}
	}
}

// A card with one key on two seats is read by the unlock flow, and is refused by
// its own sentence when a plate is chosen, before any plate is cut.
func TestUnlockRefusesOneKeyOnTwoSeatsBeforeAPlate(t *testing.T) {
	const says = "Slots @0 and @1 hold the same key."
	blob := sealBlobForTest(t, forkBuiltChunks(t, "same_key_sorted_0_2"), nil, "", 0)
	synctest.Test(t, func(t *testing.T) {
		frame, _, ctx, quit := runUnlock(t, payloadReaderFrom(t, blob))
		defer quit()
		if content, ok := pumpUntil(frame, "Public data hash", 32); !ok {
			t.Fatalf("never reached the hash screen; got %q", content)
		}
		click(&ctx.Router, Button3)
		if content, ok := pumpUntil(frame, "NOT AUTHENTICATED", 32); !ok {
			t.Fatalf("never reached the warning; got %q", content)
		}
		press(&ctx.Router, Button3)
		frame()
		time.Sleep(confirmDelay)
		if content, ok := pumpUntil(frame, "md1 1/", 32); !ok {
			t.Fatalf("never reached the plate list; got %q", content)
		}
		click(&ctx.Router, Button3)
		if content, ok := pumpUntil(frame, says, 32); !ok {
			t.Fatalf("no %q before the plate; got %q", says, content)
		}
	})
}

// A sealed payload of such a card with one letter of the card changed is a
// changed payload, and says what it said.
func TestUnlockChangedSealedPublicCardStaysUnreadable(t *testing.T) {
	records := forkBuiltChunks(t, "bare_sh_521")
	blob := sealBlobForTest(t, records, sealVector(t, "D").Secret, fixturePassphrase, fixtureIterations)
	at := seal.HeaderLen + 10
	if blob[at] == 'q' {
		blob[at] = 'p'
	} else {
		blob[at] = 'q'
	}
	synctest.Test(t, func(t *testing.T) {
		frame, _, _, quit := runUnlock(t, payloadReaderFrom(t, blob))
		defer quit()
		if content, ok := pumpUntil(frame, "Payload unreadable.", 32); !ok {
			t.Fatalf("a changed payload: %q", content)
		}
	})
}
