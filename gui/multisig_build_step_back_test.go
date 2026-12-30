package gui

import (
	"testing"
	"testing/synctest"

	"seedhammer.com/bip39"
)

// Back from one seed of the build to the one before it, and typing that one
// again, leaves only the new entry: the first one is wiped, and the engrave
// choice speaks of the seeds of the wallet.
func TestBuildStepBackDropsTheSeedItLeaves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var seen []bip39.Mnemonic
		buildMultisigSeedHook = func(m bip39.Mnemonic) { seen = append(seen, m) }
		defer func() { buildMultisigSeedHook = nil }()

		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		frame, quit := runUI(ctx, func() { buildMultisigPolicyFlow(ctx, &descriptorTheme) })
		defer quit()

		at := func(want string) string {
			t.Helper()
			got, ok := pumpUntil(frame, want, 64)
			if !ok {
				t.Fatalf("never reached %q.\nLast frame: %q", want, got)
			}
			return got
		}
		row := func(lead string, down int) {
			t.Helper()
			at(lead)
			for range down {
				click(&ctx.Router, Down)
			}
			click(&ctx.Router, Button3)
		}
		// seed enters a seed for slot, and its passphrase, or none for "".
		seed := func(slot, words, passphrase string) {
			t.Helper()
			got := at("Choose number of words")
			if !uiContains(got, slot) {
				t.Errorf("the screen does not name %s.\nFrame: %q", slot, got)
			}
			click(&ctx.Router, Button3) // 12 words
			frame()
			typeWords(&ctx.Router, frame, words)
			if passphrase == "" {
				row(ppQuestion, 0)
				return
			}
			row(ppQuestion, 1)
			at("ABCspaceshow")
			runes(&ctx.Router, passphrase)
			frame()
			click(&ctx.Router, Button3)
		}

		row("Choose policy type", 0)
		row("How many keys (n)?", 0)
		row("Required signatures", 1)
		row("Which slot is your key?", 0)
		row("Do you hold another slot?", 1)
		row("Include key fingerprints?", 0)
		seed("@0", fixtureMasterA, "typo")
		at("Choose number of words")
		click(&ctx.Router, Button1) // Back, at @1
		seed("@0", fixtureMasterA, "")
		seed("@1", fixtureMasterB, "")
		at("Key sources")
		readAndContinue(ctx, frame)
		at("Wallet tie:")

		if len(seen) != 3 {
			t.Fatalf("%d seeds were typed, 3 are expected", len(seen))
		}
		for i, m := range seen {
			zero := true
			for _, w := range m {
				if w != 0 {
					zero = false
				}
			}
			if i == 0 && !zero {
				t.Error("the seed that was left is still in memory")
			}
			if i > 0 && zero {
				t.Errorf("seed %d of the wallet is wiped", i)
			}
		}

		readToEnd(&ctx.Router, frame)
		click(&ctx.Router, Button3)
		row("Which md1?", 0)
		at("EXPERIMENTAL")
		fableHold(ctx, frame)
		got := at("What to engrave?")
		if !uiContains(got, "Full (seed + keys)") || uiContains(got, "NOT passphrase") {
			t.Errorf("the engrave choice speaks of a passphrase that is not in the wallet.\nFrame: %q", got)
		}
	})
}
