package gui

import (
	"slices"
	"testing"
	"testing/synctest"

	"seedhammer.com/backup"
	"seedhammer.com/hashlock"
	"seedhammer.com/md"
	"seedhammer.com/sysw"
)

// sh-hashlock-plate-kind-without-hash-record: a payload with a preimage and no
// hash: record of it. The kind on the plate is that of the md1 that holds the
// preimage; when none holds it, the flow says so before the plate.

func fixHuntLockedPolicy(t *testing.T, locks ...*md.HashLock) []string {
	t.Helper()
	st := composerH6PlateState(t)
	for _, l := range locks {
		st.list.Paths = append(st.list.Paths, md.SpendPath{Hash: l})
	}
	composerSizeAssignments(st)
	chunks, err := composerTemplateChunksFor(st)
	if err != nil {
		t.Fatal(err)
	}
	return chunks
}

func TestFixHuntShHashKindComesFromThePolicy(t *testing.T) {
	const phrase = hashlockAnchorPhrase
	x := hashlock.PreimageSHA256([]byte(phrase))
	other := hashlock.PreimageSHA256([]byte("a second hashlock phrase"))
	const none = "holds a hash of this preimage"
	type row struct {
		name   string
		public []string
		kind   md.HashKind
		stub   bool
		notice string
	}
	rows := []row{
		{"no md1", nil, md.KindSha256, false, ""},
		{"an md1 without it", fixHuntLockedPolicy(t, hashlockLockOf(md.KindHash160, &other)), md.KindSha256, false, none},
		{"a hash: record of another preimage", append(fixHuntLockedPolicy(t, hashlockLockOf(md.KindHash160, &x)),
			sysw.HashRecord(hashlockLockOf(md.KindHash256, &other))), md.KindHash160, true, ""},
		{"two policies, one with it", append(fixHuntLockedPolicy(t, hashlockLockOf(md.KindHash256, &x)),
			fixHuntLockedPolicy(t, hashlockLockOf(md.KindHash160, &other))...), md.KindHash256, false, "This plate names no wallet"},
	}
	for _, k := range composerHashKinds {
		rows = append(rows, row{"an md1 with " + k.Token(), fixHuntLockedPolicy(t, hashlockLockOf(k, &x)), k, true, ""})
	}
	for _, tc := range rows {
		for name, secret := range map[string]string{
			"preimage": composerTestPreimageRecord(t, x),
			"phrase":   composerTestPhraseRecord(sysw.HashlockSHA256, phrase),
		} {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					var built []backup.Hashlock
					composerHashlockPlateBuiltHook = func(d backup.Hashlock) { built = append(built, d) }
					t.Cleanup(func() { composerHashlockPlateBuiltHook = nil })
					p := newEngravedAwarePlatform()
					p.engraver = newEngraver()
					p.display = sh2DisplaySize
					ctx := NewContext(p)
					ctx.sysw = composerSessionWith(tc.public, []string{secret})
					frame, drawer, quit := runUITouch(ctx, func() { composerHashlockPlatesFlow(ctx, &descriptorTheme) })
					defer quit()
					until := func(want string) string {
						t.Helper()
						c, ok := pumpUntil(frame, want, 48)
						if !ok {
							t.Fatalf("no %q; got %q", want, c)
						}
						return c
					}
					until("can be cut as")
					tap(&ctx.Router, drawer(), plateHitPoints(ctx, drawer())[0])
					frame()
					click(&ctx.Router, Button3)
					if tc.notice != "" {
						until(tc.notice)
						click(&ctx.Router, Button3)
					}
					// With no notice expected, one would stand in the way here.
					if pick := until("do not cut this preimage"); !uiContains(pick, tc.kind.Token()) {
						t.Errorf("the screen does not name %s: %q", tc.kind.Token(), pick)
					}
					form := 0 // the ms1 string
					if name == "phrase" {
						form = 1 // phrase + method
					}
					tap(&ctx.Router, drawer(), plateHitPoints(ctx, drawer())[form])
					frame()
					click(&ctx.Router, Button3)
					until("Engrave Plate")
					if len(built) != 1 {
						t.Fatalf("built %d plates", len(built))
					}
					loc := built[0].Locator
					want := "hash  " + tc.kind.Token() + " " + hashlockFirst8Last8(hashlockLockOf(tc.kind, &x))
					if !slices.Contains(loc, want) {
						t.Errorf("locator %q, want the row %q", loc, want)
					}
					if stub := len(loc) > 1; stub != tc.stub {
						t.Errorf("locator %q, want a stub: %v", loc, tc.stub)
					}
					click(&ctx.Router, Button1)
				})
			})
		}
	}
}
