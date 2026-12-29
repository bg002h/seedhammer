package gui

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip39"
)

// The menu offers every length of a BIP-39 seed, and each one can be engraved.
func TestSeedsOfEveryLengthCanBeEntered(t *testing.T) {
	// The lengths of the second menu, by their row in it.
	for row, n := range []int{15, 18, 21} {
		want := bip39.New(make([]byte, n*4/3))
		ctx := NewContext(newPlatform())
		var got any
		frame, quit := runUI(ctx, func() { got, _ = newInputFlow(ctx, &descriptorTheme) })
		click(&ctx.Router, Down, Down, Down, Down, Down, Button3)
		if c, ok := pumpUntil(frame, "21 WORDS", 24); !ok {
			t.Fatalf("no second menu; got %q", c)
		}
		for range row {
			click(&ctx.Router, Down)
		}
		click(&ctx.Router, Button3)
		driveWords(&ctx.Router, want.String())
		for range 200 {
			if _, ok := frame(); !ok {
				break
			}
		}
		quit()
		m, _ := got.(bip39.Mnemonic)
		if m.String() != want.String() {
			t.Fatalf("%d words: got %q", n, m)
		}
	}
	// The menu of the programs that ask for a typed seed.
	for row, n := range []int{12, 24, 15, 18, 21} {
		want := bip39.New(make([]byte, n*4/3))
		ctx := NewContext(newPlatform())
		var got bip39.Mnemonic
		frame, quit := runUI(ctx, func() { got, _ = seedEntryFlowTypedOnly(ctx, &descriptorTheme) })
		c, ok := pumpUntil(frame, fmt.Sprintf("%d WORDS", n), 24)
		if !ok {
			t.Fatalf("%d words are not offered; got %q", n, c)
		}
		for range row {
			click(&ctx.Router, Down)
		}
		click(&ctx.Router, Button3)
		driveWords(&ctx.Router, want.String())
		for range 200 {
			if _, ok := frame(); !ok {
				break
			}
		}
		quit()
		if got.String() != want.String() {
			t.Fatalf("%d words, typed: got %q", n, got)
		}
	}
	for _, n := range seedWordCounts {
		m := bip39.New(make([]byte, n*4/3))
		mfp, err := masterFingerprintFor(m, &chaincfg.MainNetParams, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := engraveSeedTitled(newPlatform().EngraverParams(), m, mfp, ""); err != nil {
			t.Errorf("%d words cannot be engraved: %v", n, err)
		}
	}
}

// A seed that was typed for a plate is wiped when its screen is left.
func TestBackupWalletWipesTheSeed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, err := bip39.ParseMnemonic(abandonAboutPhrase())
		if err != nil {
			t.Fatal(err)
		}
		m = append(bip39.Mnemonic{}, m...)
		ctx := NewContext(newPlatform())
		returned := false
		frame, quit := runUI(ctx, func() {
			backupWalletFlow(ctx, &descriptorTheme, m)
			returned = true
		})
		defer quit()
		if c, ok := pumpUntil(frame, "EngraveSeed", 24); !ok {
			t.Fatalf("no seed screen; got %q", c)
		}
		click(&ctx.Router, Button1)
		if c, ok := pumpUntil(frame, "discard the seed", 24); !ok {
			t.Fatalf("no question; got %q", c)
		}
		press(&ctx.Router, Button3)
		frame()
		time.Sleep(confirmDelay)
		for range 8 {
			if _, ok := frame(); !ok {
				break
			}
		}
		if !returned {
			t.Fatal("the seed screen was not left")
		}
		if m[len(m)-1] != 0 {
			t.Errorf("the words are still in memory: %q", m)
		}
	})
}
