package gui

import "testing"

// vrSink is a chunkSink that reads none of what it is offered.
type vrSink struct{ last string }

func (s *vrSink) offer(c string) gatherStatus { s.last = c; return gatherUnsupportedVersion }
func (s *vrSink) isPrimed() bool              { return true }
func (s *vrSink) unreadText() string          { return s.last }

// R16: with several unread strings in a payload, the first names the refusal.
func TestVersioningFirstUnreadNames(t *testing.T) {
	first := vrRow(t, "mk1", "mk1-version-1-set")
	second := vrRow(t, "mk1", "mk1-content-version-1")

	ctx := NewContext(newPlatform())
	ctx.sysw = sessionWith(first.Strings[0], second.Strings[0])
	if got := syswPrimeCard(ctx, &vrSink{}); got != first.Strings[0] {
		t.Errorf("gather: named %q, want the first string's", got)
	}

	// The bundle gather's seeds: two cards of one string each.
	md1 := vrRow(t, "md1", "md1-version-2-single")
	md2 := vrRow(t, "md1", "md1-field-4-single")
	p := newPlatform()
	p.display = sh2DisplaySize
	ctx = NewContext(p)
	ctx.syswBundleSeeds = []string{md1.Strings[0], md2.Strings[0]}
	frame, quit := runUI(ctx, func() { bundleGatherFlow(ctx, &descriptorTheme, "Engrave Bundle") })
	defer quit()
	if c, ok := vrPump(frame, md1.Sentence); !ok {
		t.Errorf("bundle: want %q; got %q", md1.Sentence, c)
	}
}
