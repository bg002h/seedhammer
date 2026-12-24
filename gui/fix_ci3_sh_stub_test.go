package gui

import (
	"testing"

	"seedhammer.com/hashlock"
	"seedhammer.com/md"
	"seedhammer.com/sysw"
)

// The stub goes on a preimage plate only when the payload's one policy holds the
// plate's own lock, kind included (sh-hashlock-plate-stub-unrelated-policy).
func TestFixCi3ShHashlockStubNeedsTheDigest(t *testing.T) {
	x := hashlock.PreimageSHA256([]byte(hashlockAnchorPhrase))
	other := hashlock.PreimageSHA256([]byte("a second hashlock phrase"))
	st := composerH6PlateState(t, hashlockAnchorPhrase) // holds sha256 of x
	chunks, err := composerTemplateChunksFor(st)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		lock *md.HashLock
		want bool
	}{
		{"the policy's own lock", hashlockLockOf(md.KindSha256, &x), true},
		{"another preimage", hashlockLockOf(md.KindSha256, &other), false},
		{"the same preimage under another kind", hashlockLockOf(md.KindHash256, &x), false},
	} {
		s := composerSessionWith(chunks, []string{composerTestPhraseRecord(sysw.HashlockSHA256, hashlockAnchorPhrase)})
		stub, _ := hashlockPlatesStub(s, tc.lock)
		if got := stub != ""; got != tc.want {
			t.Errorf("%s: stub %q, want one: %v", tc.name, stub, tc.want)
		}
	}
}
