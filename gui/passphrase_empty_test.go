package gui

import "testing"

// OK on an empty passphrase pad asks "No passphrase?" once before it goes on.
// It went on in silence, so a person who had picked "Add passphrase" got the
// keys of the bare seed.
func TestEmptyPassphrasePadAsks(t *testing.T) {
	for name, flow := range map[string]func(*Context, *Colors) (string, bool){
		"making":  syswPassphraseFlow,
		"reading": passphraseFlow,
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlatform()
			p.display = sh2DisplaySize
			ctx := NewContext(p)
			got, ok, returned := "unset", false, false
			frame, quit := runUI(ctx, func() {
				got, ok = flow(ctx, &descriptorTheme)
				returned = true
			})
			defer quit()
			until := func(want string) {
				t.Helper()
				if c, found := pumpUntil(frame, want, 16); !found {
					t.Fatalf("never reached %q (returned %v with %q, %v); last frame %q", want, returned, got, ok, c)
				}
			}
			until("Enter Passphrase")

			// The highlighted row goes back to the pad, and so does Back.
			for _, b := range []Button{Button3, Button1} {
				click(&ctx.Router, Button3)
				until("No passphrase?")
				click(&ctx.Router, b)
				until("Enter Passphrase")
			}

			click(&ctx.Router, Button3)
			// The rows in their order: pressed below by place, not by word.
			if c, _ := pumpUntil(frame, "No passphrase?", 16); !uiContains(c, "Type a passphrase No passphrase") {
				t.Errorf("the rows are not the way back, then no passphrase: %q", c)
			}
			click(&ctx.Router, Down, Button3)
			for range 8 {
				if _, more := frame(); !more {
					break
				}
			}
			if !returned || got != "" || !ok {
				t.Errorf("returned %v with (%q, %v), want the empty passphrase after one question", returned, got, ok)
			}
		})
	}
}

// An empty `pass:` record says as little as an empty pad, and is asked about in
// the same words. Declining it leads to the pad.
func TestEmptyPassphraseRecordAsks(t *testing.T) {
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx := NewContext(p)
	ctx.sysw = sessionHolding("pass:")
	frame, quit := runUI(ctx, func() { syswPassphraseFlow(ctx, &descriptorTheme) })
	defer quit()
	for _, want := range []string{"Password from where?", "No passphrase?", "Enter Passphrase"} {
		if c, ok := pumpUntil(frame, want, 16); !ok {
			t.Fatalf("never reached %q; last frame %q", want, c)
		}
		click(&ctx.Router, Button3)
	}
}

// A passphrase that was typed is never questioned.
func TestTypedPassphraseIsNotQuestioned(t *testing.T) {
	ctx := NewContext(newPlatform())
	runes(&ctx.Router, "a")
	click(&ctx.Router, Button3)
	if s, ok := syswPassphraseFlow(ctx, &descriptorTheme); s != "a" || !ok {
		t.Errorf("got (%q, %v), want (\"a\", true)", s, ok)
	}
}
