package gui

import (
	"testing"
	"testing/synctest"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bundle"
)

// A Back never goes on without the passphrase unsaid. At every BIP-39
// passphrase prompt: Back on the keyboard asks the question again, and Back on
// the question leaves the step.

// backFromKeyboard: at the question pick "Add passphrase", type, press Back on
// the keyboard titled kbd, and require the question again.
func backFromKeyboard(t *testing.T, ctx *Context, frame func() (string, bool), kbd string) {
	t.Helper()
	if c, ok := pumpUntil(frame, ppQuestion, 240); !ok {
		t.Fatalf("no question: %q", c)
	}
	click(&ctx.Router, Down) // "Add passphrase"
	frame()
	click(&ctx.Router, Button3)
	if c, ok := pumpUntil(frame, kbd, 16); !ok {
		t.Fatalf("no keyboard: %q", c)
	}
	frame()
	runes(&ctx.Router, "TREZOR")
	frame()
	click(&ctx.Router, Button1)
	if c, ok := pumpUntil(frame, ppQuestion, 16); !ok {
		t.Fatalf("Back on the keyboard did not ask the question again: %q", c)
	}
}

// backFromQuestion presses Back on the question and requires the previous
// step's screen.
func backFromQuestion(t *testing.T, ctx *Context, frame func() (string, bool), previous string) {
	t.Helper()
	click(&ctx.Router, Button1)
	c, ok := pumpUntil(frame, previous, 32)
	if !ok || uiContains(c, ppQuestion) {
		t.Fatalf("Back on the question did not leave the step: want %q, got %q", previous, c)
	}
}

// wantLeft presses Back on the question and requires the flow to return.
func wantLeft(t *testing.T, ctx *Context, frame func() (string, bool), done *bool) {
	t.Helper()
	click(&ctx.Router, Button1)
	var c string
	for i := 0; i < 16 && !*done; i++ {
		c, _ = frame()
	}
	if !*done {
		t.Fatalf("Back on the question did not leave the step: %q", c)
	}
}

func TestPassphraseBackBackupWallet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := NewContext(typedPPPlatform())
		m := typedPPMnemonic(t)
		frame, quit := runUI(ctx, func() { backupWalletFlow(ctx, &descriptorTheme, m) })
		defer quit()
		confirm, _ := frame()
		click(&ctx.Router, Button3) // confirm seed
		backFromKeyboard(t, ctx, frame, "Enter Passphrase")
		backFromQuestion(t, ctx, frame, confirm)
	})
}

func TestPassphraseBackDeriveXpub(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := NewContext(typedPPPlatform())
		done := false
		frame, quit := runUI(ctx, func() { deriveXpubFlow(ctx, &descriptorTheme); done = true })
		defer quit()
		typedPPSeed(ctx, frame)
		backFromKeyboard(t, ctx, frame, "Enter Passphrase")
		wantLeft(t, ctx, frame, &done)
	})
}

func TestPassphraseBackBip85(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := NewContext(typedPPPlatform())
		frame, quit := runUI(ctx, func() { bip85DeriveFlow(ctx, &descriptorTheme) })
		defer quit()
		typedPPSeed(ctx, frame)
		backFromKeyboard(t, ctx, frame, "Enter Passphrase")
		backFromQuestion(t, ctx, frame, "A seed of 12 words is entered.") // the seed step
	})
}

func TestPassphraseBackMultisigSupply(t *testing.T) {
	md1, _ := s5PassphrasedSupplyPolicy(t)
	synctest.Test(t, func(t *testing.T) {
		ctx := NewContext(typedPPPlatform())
		ctx.syswBundleSeeds = append([]string(nil), md1...)
		done := false
		frame, quit := runUI(ctx, func() { supplyMultisigPolicyFlow(ctx, &descriptorTheme); done = true })
		defer quit()
		if c, ok := pumpUntil(frame, "md1 descriptors: 1", 64); !ok {
			t.Fatalf("gather: %q", c)
		}
		click(&ctx.Router, Button3)
		frame()
		if c, ok := pumpUntil(frame, "Choose number of words", 64); !ok {
			t.Fatalf("seed: %q", c)
		}
		typedPPSeed(ctx, frame)
		backFromKeyboard(t, ctx, frame, "Enter Passphrase")
		wantLeft(t, ctx, frame, &done)
	})
}

// The composer and Multisig Build ask through seedPassphraseStep.
func TestPassphraseBackSeedStep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reg := &seedRegistry{}
		id, err := reg.add("@0", typedPPMnemonic(t), "", &chaincfg.MainNetParams)
		if err != nil {
			t.Fatal(err)
		}
		ctx := NewContext(typedPPPlatform())
		done, got := false, false
		frame, quit := runUI(ctx, func() {
			got = seedPassphraseStep(ctx, &descriptorTheme, reg, id, "@0", "Build")
			done = true
		})
		defer quit()
		backFromKeyboard(t, ctx, frame, "Passphrase @0")
		wantLeft(t, ctx, frame, &done)
		if got || len(reg.seeds) != 0 {
			t.Fatalf("ok %v, %d seeds registered", got, len(reg.seeds))
		}
	})
}

func TestPassphraseBackSingleSig(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := NewContext(typedPPPlatform())
		frame, quit := runUI(ctx, func() { engraveSingleSigFlow(ctx, &descriptorTheme) })
		defer quit()
		if c, ok := pumpUntil(frame, "Choose number of words", 64); !ok {
			t.Fatalf("seed: %q", c)
		}
		typedPPSeed(ctx, frame)
		if c, ok := pumpUntil(frame, "Wallet Type", 240); !ok {
			t.Fatalf("no wallet type: %q", c)
		}
		click(&ctx.Router, Button3)
		backFromKeyboard(t, ctx, frame, "Enter Passphrase")
		backFromQuestion(t, ctx, frame, "Wallet Type")
	})
}

func TestPassphraseBackSingleSigVerify(t *testing.T) {
	skipUnderRefugium(t, refugiumSkipVerify)
	synctest.Test(t, func(t *testing.T) {
		ctx := NewContext(typedPPPlatform())
		done := false
		frame, quit := runUI(ctx, func() {
			singleSigVerifyFlow(ctx, &descriptorTheme, false, false, true, bundle.Bundle{MK1: []string{"mk1"}, MD1: []string{"md1"}}, &verifyRecord{})
			done = true
		})
		defer quit()
		if c, ok := pumpUntil(frame, "Choose number of words", 96); !ok {
			t.Fatalf("seed: %q", c)
		}
		typedPPSeed(ctx, frame)
		if c, ok := pumpUntil(frame, "Wallet Type", 240); !ok {
			t.Fatalf("no wallet type: %q", c)
		}
		click(&ctx.Router, Button3)
		backFromKeyboard(t, ctx, frame, "Enter Passphrase")
		wantLeft(t, ctx, frame, &done)
	})
}

func TestPassphraseBackMultisigVerify(t *testing.T) {
	skipUnderRefugium(t, refugiumSkipVerify)
	md1, keys := s5PassphrasedSupplyPolicy(t)
	idx, origin, ok := findUserSlot(typedPPMnemonic(t), s5Passphrase, &chaincfg.MainNetParams, keys)
	if !ok {
		t.Fatal("no slot")
	}
	b, err := deriveMultisigLeg(typedPPMnemonic(t), s5Passphrase, &chaincfg.MainNetParams, origin, md1, tiesOf(t, md1), false)
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		ctx := NewContext(typedPPPlatform())
		ctx.syswBundleSeeds = append(append([]string(nil), md1...), b.MK1...)
		frame, quit := runUI(ctx, func() {
			multisigVerifyFlow(ctx, &descriptorTheme, false, []int{idx}, md1, &verifyRecord{ties: cutTies(md1)})
		})
		defer quit()
		if c, ok := pumpUntil(frame, "mk1 keys:", 32); !ok {
			t.Fatalf("gather: %q", c)
		}
		click(&ctx.Router, Button3)
		frame()
		if c, ok := pumpUntil(frame, "Choose number of words", 32); !ok {
			t.Fatalf("seed: %q", c)
		}
		typedPPSeed(ctx, frame)
		backFromKeyboard(t, ctx, frame, "Enter Passphrase")
		backFromQuestion(t, ctx, frame, "A seed of 12 words is entered.") // the seed step
	})
}

func TestEmptyPassphraseNeedsExplicitSkip(t *testing.T) {
	next := map[string]string{"xpub": "Choose address type", "bip85": "Child word count"}
	for name, flow := range map[string]func(*Context, *Colors){"xpub": deriveXpubFlow, "bip85": bip85DeriveFlow} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := NewContext(typedPPPlatform())
				frame, quit := runUI(ctx, func() { flow(ctx, &descriptorTheme) })
				defer quit()
				typedPPSeed(ctx, frame)
				if _, ok := pumpUntil(frame, ppQuestion, 240); !ok {
					t.Fatal("missing passphrase question")
				}
				click(&ctx.Router, Down)
				frame()
				click(&ctx.Router, Button3)
				if _, ok := pumpUntil(frame, "Enter Passphrase", 16); !ok {
					t.Fatal("missing keyboard")
				}
				frame()
				click(&ctx.Router, Button3)
				if c, ok := pumpUntil(frame, "No passphrase?", 16); !ok {
					t.Fatalf("empty input advanced: %q", c)
				}
				click(&ctx.Router, Button3)
				if _, ok := pumpUntil(frame, "Enter Passphrase", 16); !ok {
					t.Fatal("the same button answered the question")
				}
				click(&ctx.Router, Button3)
				if _, ok := pumpUntil(frame, "No passphrase?", 16); !ok {
					t.Fatal("the question is not asked again")
				}
				click(&ctx.Router, Down, Button3)
				// Asked once: the answer goes on to the next step.
				if c, ok := pumpUntil(frame, next[name], 2); !ok {
					t.Fatalf("the answer did not go on: %q", c)
				}
			})
		})
	}
}
