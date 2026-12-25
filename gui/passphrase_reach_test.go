package gui

import (
	"slices"
	"testing"
	"testing/synctest"

	"github.com/btcsuite/btcd/chaincfg/v2"
	"seedhammer.com/bip39"
)

func typedPPMnemonic(t *testing.T) bip39.Mnemonic {
	m, err := bip39.ParseMnemonic(fixtureMasterA)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// at the question: pick "Add passphrase", type pp, OK.
func typedPPAnswer(t *testing.T, ctx *Context, frame func() (string, bool), pp string) {
	t.Helper()
	if c, ok := pumpUntil(frame, "Add a BIP-39 passphrase?", 240); !ok {
		t.Fatalf("no question: %q", c)
	}
	click(&ctx.Router, Down)
	frame()
	click(&ctx.Router, Button3)
	if c, ok := pumpUntil(frame, "Passphrase", 16); !ok {
		t.Fatalf("no keyboard: %q", c)
	}
	frame()
	runes(&ctx.Router, pp)
	frame()
	click(&ctx.Router, Button3)
}

func typedPPSeed(ctx *Context, frame func() (string, bool)) {
	frame()
	click(&ctx.Router, Button3) // 12 WORDS
	frame()
	driveWords(&ctx.Router, abandonAboutPhrase())
}

func TestTypedPassphraseReachesBackupWallet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := NewContext(typedPPPlatform())
		m := typedPPMnemonic(t)
		frame, quit := runUI(ctx, func() { backupWalletFlow(ctx, &descriptorTheme, m) })
		defer quit()
		frame()
		click(&ctx.Router, Button3) // confirm seed
		typedPPAnswer(t, ctx, frame, "TREZOR")
		if c, ok := pumpUntil(frame, "B4E3F5ED", 32); !ok {
			t.Fatalf("typed passphrase did not reach: %q", c)
		}
	})
}

func TestTypedPassphraseReachesDeriveXpub(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := NewContext(typedPPPlatform())
		frame, quit := runUI(ctx, func() { deriveXpubFlow(ctx, &descriptorTheme) })
		defer quit()
		typedPPSeed(ctx, frame)
		typedPPAnswer(t, ctx, frame, "TREZOR")
		frame()
		var c string
		ok := false
		for i := 0; i < 4 && !ok; i++ {
			click(&ctx.Router, Button3) // network, path
			c, ok = pumpUntil(frame, "b4e3f5ed", 8)
		}
		if !ok {
			t.Fatalf("typed passphrase did not reach: %q", c)
		}
	})
}

func TestTypedPassphraseReachesBip85(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var child []bip39.Word
		bip85SeedHook = func(_, c bip39.Mnemonic) { child = slices.Clone(c) }
		defer func() { bip85SeedHook = nil }()
		want, err := deriveBip85Child(typedPPMnemonic(t), "TREZOR", 12, 0)
		if err != nil {
			t.Fatal(err)
		}
		ctx := NewContext(typedPPPlatform())
		frame, quit := runUI(ctx, func() { bip85DeriveFlow(ctx, &descriptorTheme) })
		defer quit()
		typedPPSeed(ctx, frame)
		typedPPAnswer(t, ctx, frame, "TREZOR")
		for i := 0; i < 8 && child == nil; i++ {
			c, _ := pumpUntil(frame, "\x00", 8)
			if uiContains(c, "Childindex") || uiContains(c, "Child index") {
				runes(&ctx.Router, "0")
				frame()
			}
			click(&ctx.Router, Button3)
		}
		if !slices.Equal(child, []bip39.Word(want)) {
			t.Fatalf("child %v, want %v", child, want)
		}
	})
}

func TestTypedPassphraseReachesMultisigSupply(t *testing.T) {
	md1, _ := s5PassphrasedSupplyPolicy(t)
	synctest.Test(t, func(t *testing.T) {
		ctx := NewContext(typedPPPlatform())
		ctx.syswBundleSeeds = append([]string(nil), md1...)
		frame, quit := runUI(ctx, func() { supplyMultisigPolicyFlow(ctx, &descriptorTheme) })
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
		typedPPAnswer(t, ctx, frame, s5Passphrase)
		if c, ok := pumpUntil(frame, "What to engrave?", 96); !ok {
			t.Fatalf("typed passphrase did not reach: %q", c)
		}
	})
}

func TestTypedPassphraseReachesMultisigBuildSlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := typedPPMnemonic(t)
		reg := &seedRegistry{}
		id, err := reg.add("@0", m, "", &chaincfg.MainNetParams)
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
		typedPPAnswer(t, ctx, frame, "TREZOR")
		for i := 0; i < 16 && !done; i++ {
			frame()
		}
		if !done || !got || reg.seeds[id].Passphrase != "TREZOR" || reg.seeds[id].MasterFP != 0xb4e3f5ed {
			t.Fatalf("done %v ok %v seed %q %08x", done, got, reg.seeds[id].Passphrase, reg.seeds[id].MasterFP)
		}
	})
}

func TestTypedPassphraseReachesMultisigVerify(t *testing.T) {
	skipUnderRefugium(t, refugiumSkipVerify)
	md1, keys := s5PassphrasedSupplyPolicy(t)
	m := typedPPMnemonic(t)
	idx, origin, ok := findUserSlot(m, s5Passphrase, &chaincfg.MainNetParams, keys)
	if !ok {
		t.Fatal("no slot")
	}
	b, err := deriveMultisigLeg(m, s5Passphrase, &chaincfg.MainNetParams, origin, md1, tiesOf(t, md1), false)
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
		typedPPAnswer(t, ctx, frame, s5Passphrase)
		if c, ok := pumpUntil(frame, "Verify OK", 64); !ok {
			t.Fatalf("typed passphrase did not reach: %q", c)
		}
	})
}

func typedPPPlatform() *testPlatform {
	p := newPlatform()
	p.display = sh2DisplaySize
	return p
}
