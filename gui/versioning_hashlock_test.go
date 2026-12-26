package gui

import (
	"testing"
	"testing/synctest"

	"seedhammer.com/sysw"
)

// R49: a hashlock plate takes its wallet row from the payload's md1. When that
// card is not read, the flow says why before it lists a plate without a stub.
func TestVersioningHashlockStubUnread(t *testing.T) {
	row := vrRow(t, "md1", "md1-content-version-2")
	synctest.Test(t, func(t *testing.T) {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		ctx.sysw = composerSessionWith(row.Strings,
			[]string{composerTestPhraseRecord(sysw.HashlockSHA256, "a payload hashlock phrase")})
		frame, quit := runUI(ctx, func() { composerHashlockPlatesFlow(ctx, &descriptorTheme) })
		defer quit()
		if c, ok := pumpUntil(frame, row.Sentence, 24); !ok {
			t.Fatalf("want %q; got %q", row.Sentence, c)
		}
		click(&ctx.Router, Button3)
		if c, ok := pumpUntil(frame, "derive to see the digest", 24); !ok {
			t.Fatalf("no list after it; got %q", c)
		}
	})
}
