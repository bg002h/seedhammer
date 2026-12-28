package gui

import (
	"testing"

	"seedhammer.com/md"
)

// The menus of "Time lock" open on the lock that the path has, and "None" asks
// before it takes a lock off a path.

// lockMenu runs the lock editor on the one path of a state.
type lockMenu struct {
	t     *testing.T
	ctx   *Context
	frame func() (string, bool)
	st    *composerState
	ok    bool
	ended bool
	seen  []string
}

func openLockMenu(t *testing.T, w md.ComposeWrapper, path md.SpendPath, onlyBlocks bool) *lockMenu {
	t.Helper()
	p := newPlatform()
	p.display = sh2DisplaySize
	m := &lockMenu{
		t:   t,
		ctx: NewContext(p),
		st: &composerState{
			onlyBlocks: onlyBlocks,
			list:       md.PathList{Wrapper: w, Paths: []md.SpendPath{path}},
		},
	}
	frame, quit := runUI(m.ctx, func() {
		m.ok = composerLockEdit(m.ctx, &descriptorTheme, m.st, 0)
		m.ended = true
	})
	t.Cleanup(quit)
	m.frame = frame
	return m
}

func (m *lockMenu) at(want string) string {
	m.t.Helper()
	got, ok := pumpUntil(func() (string, bool) {
		c, ok := m.frame()
		if ok {
			m.seen = append(m.seen, c)
		}
		return c, ok
	}, want, 24)
	if !ok {
		m.t.Fatalf("never reached %q.\nLast frame: %q", want, got)
	}
	return got
}

// press presses the buttons.
func (m *lockMenu) press(bs ...Button) { click(&m.ctx.Router, bs...) }

// end reads frames until the editor has returned.
func (m *lockMenu) end() {
	m.t.Helper()
	for range 24 {
		c, ok := m.frame()
		if !ok {
			break
		}
		m.seen = append(m.seen, c)
	}
	if !m.ended {
		m.t.Fatalf("the editor did not return.\nFrames: %q", m.seen)
	}
}

// lock is the lock of the path, or nil.
func (m *lockMenu) lock() *md.Lock { return m.st.list.Paths[0].Lock }

func (m *lockMenu) keeps(before md.Lock) {
	m.t.Helper()
	if got := m.lock(); got == nil || *got != before {
		m.t.Errorf("the lock is %v, it was %v", got, before)
	}
}

func oneKeyPath(lock *md.Lock) md.SpendPath {
	return md.SpendPath{Keys: composerPresetKeys(1, 1), Lock: lock}
}

func TestComposerLockMenusOpenOnTheLock(t *testing.T) {
	for _, tc := range []struct {
		name          string
		lock          md.Lock
		second, third string
	}{
		{"blocks", *composerPresetOlder(26280), "Measured how?", "How many blocks?"},
		{"days", md.Lock{Kind: md.LockOlderUnits, Value: composerDaysToUnits(184)}, "Measured how?", "How many days?"},
		{"date", md.Lock{Kind: md.LockAfterTime, Value: 1814140800}, "Named how?", "Date as YYYYMMDD"},
		{"height", *composerPresetAfter(1100000), "Named how?", "Block height"},
		{"still to be typed", *composerPresetAfter(0), "Named how?", "Block height"},
	} {
		for _, onlyBlocks := range []bool{false, true} {
			name := tc.name
			second, third := tc.second, tc.third
			if onlyBlocks {
				name += ", only blocks"
				second, third = "Measured how?", "How many blocks?"
			}
			t.Run(name, func(t *testing.T) {
				before := tc.lock
				lock := tc.lock
				m := openLockMenu(t, md.ComposeWsh, oneKeyPath(&lock), onlyBlocks)
				m.at("What kind of time lock?")
				m.press(Button3)
				m.at(second)
				m.press(Button3)
				m.at(third)
				m.press(Button1)
				m.end()
				if m.ok {
					t.Error("the editor says that it changed the path")
				}
				m.keeps(before)
			})
		}
	}
}

func TestComposerNoneAsksBeforeItRemovesALock(t *testing.T) {
	for _, tc := range []struct {
		name string
		path md.SpendPath
		lead string
	}{
		{
			"one key and blocks",
			oneKeyPath(composerPresetOlder(26280)),
			"Path 1 has a time lock: 26280 blocks. Without it, ONE key alone can spend at any time.",
		},
		{
			"two of three and days",
			md.SpendPath{Keys: composerPresetKeys(2, 3),
				Lock: &md.Lock{Kind: md.LockOlderUnits, Value: composerDaysToUnits(184)}},
			"Path 1 has a time lock: 184 days. Without it, 2 of its 3 keys can spend at any time.",
		},
		{
			"a hash alone and a date",
			md.SpendPath{Hash: composerPresetDigest(),
				Lock: &md.Lock{Kind: md.LockAfterTime, Value: 1814140800}},
			"Path 1 has a time lock: 2027-06-28. Without it, anyone who has the preimage can spend at any time.",
		},
		{
			"a key, a hash and a height",
			md.SpendPath{Keys: composerPresetKeys(1, 1), Hash: composerPresetDigest(),
				Lock: composerPresetAfter(1100000)},
			"Path 1 has a time lock: block 1100000. Without it, ONE key alone with the preimage can spend at any time.",
		},
	} {
		for _, remove := range []bool{false, true} {
			leg := "keep"
			if remove {
				leg = "remove"
			}
			t.Run(tc.name+", "+leg, func(t *testing.T) {
				path := tc.path
				lock := *tc.path.Lock
				path.Lock = &lock
				before := lock
				m := openLockMenu(t, md.ComposeWsh, path, false)
				asked := func() {
					t.Helper()
					got := m.at("Keep the lock")
					// The title, the whole lead and the two rows, in one piece.
					if want := "Path 1 lock " + tc.lead + " Keep the lock Remove the lock"; !uiContains(got, want) {
						t.Errorf("the question does not read %q.\nFrame: %q", want, got)
					}
				}
				m.at("What kind of time lock?")
				m.press(Up, Up, Button3) // None
				asked()
				m.press(Button1) // Back
				m.at("What kind of time lock?")
				m.press(Button3) // still None
				asked()
				if remove {
					m.press(Down, Button3)
					m.end()
					if !m.ok || m.lock() != nil {
						t.Errorf("Remove the lock answered %v and left the lock %v", m.ok, m.lock())
					}
					return
				}
				m.press(Button3) // the row the screen opens on
				m.end()
				if m.ok {
					t.Error("Keep the lock says that the path changed")
				}
				m.keeps(before)
			})
		}
	}
}

func TestComposerNoneWithoutALockAsksNothing(t *testing.T) {
	for _, tc := range []struct {
		name string
		path md.SpendPath
		up   []Button
	}{
		{"no lock", oneKeyPath(nil), nil},
		{"a lock still to be typed", oneKeyPath(composerPresetAfter(0)), []Button{Up, Up}},
		{"neither keys nor a hash", md.SpendPath{Lock: composerPresetOlder(26280)}, []Button{Up, Up}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := openLockMenu(t, md.ComposeWsh, tc.path, false)
			m.at("What kind of time lock?")
			m.press(append(tc.up, Button3)...)
			m.end()
			if !m.ok || m.lock() != nil {
				t.Errorf("None answered %v and left the lock %v", m.ok, m.lock())
			}
			for _, f := range m.seen {
				if uiContains(f, "Remove the lock") {
					t.Errorf("a question was asked.\nFrame: %q", f)
				}
			}
		})
	}
}

// TestComposerOnePressKeepsEveryTemplateLock: forward, on the row that the menu
// opens on, leads on to the next menu and keeps the lock of every template.
func TestComposerOnePressKeepsEveryTemplateLock(t *testing.T) {
	tried := 0
	for _, w := range []md.ComposeWrapper{md.ComposeTr, md.ComposeWsh} {
		for _, pr := range composerPresets(w) {
			for i, path := range pr.list.Paths {
				if path.Lock == nil {
					continue
				}
				tried++
				before := *path.Lock
				m := openLockMenu(t, w, path, pr.name == "decaying-multisig")
				m.at("What kind of time lock?")
				m.press(Button3)
				m.at("how?")
				if got := m.lock(); got == nil || *got != before {
					t.Errorf("%s, path %d: the lock is %v, it was %v", pr.name, i+1, got, before)
				}
			}
		}
	}
	if tried < 10 {
		t.Errorf("%d locks were tried, at least 10 are expected", tried)
	}
}
