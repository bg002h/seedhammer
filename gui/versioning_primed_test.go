package gui

import "testing"

// R50 where the strings come from the payload: the only source in a build with
// no reader, so this test does not skip under the refugium tag.
func TestVersioningPrimedUnread(t *testing.T) {
	md2set := vrRow(t, "md1", "md1-version-2-set")
	mk1v := vrRow(t, "mk1", "mk1-version-0-set")
	md := loadVectorChunks(t, "compose_wsh_eight_paths")
	for _, tc := range []struct {
		name, want string
		records    []string
		flow       func(*Context)
	}{
		{"md1", md2set.Sentence, []string{md[0], md2set.Strings[0]},
			func(ctx *Context) { md1GatherFlow(ctx, &descriptorTheme, md[0]) }},
		{"mk1", mk1v.Sentence, []string{mk1ThreeChunks[0], mk1v.Strings[0]},
			func(ctx *Context) { mk1GatherFlow(ctx, &descriptorTheme, mk1ThreeChunks[0]) }},
	} {
		p := newPlatform()
		p.display = sh2DisplaySize
		ctx := NewContext(p)
		ctx.sysw = sessionWith(tc.records...)
		frame, quit := runUI(ctx, func() { tc.flow(ctx) })
		if content, ok := vrPump(frame, tc.want); !ok {
			t.Errorf("%s: no %q; got %q", tc.name, tc.want, content)
		}
		quit()
	}

	// A one-string card that the bundle does not read is named, not dropped.
	mdField := vrRow(t, "md1", "md1-field-4-single")
	var g bundleGatherer
	scr := &bundleGatherScreen{g: &g}
	if msg := scr.feedback(g.offer(mdmkText(mdField.Strings[0]))); msg != mdField.Sentence {
		t.Errorf("bundle says %q, want %q", msg, mdField.Sentence)
	}

	// T2 for mk1 on the screen, not only from the codec.
	mkDiffers := vrRow(t, "mk1", "mk1-content-version-2")
	var k bundleGatherer
	kscr := &bundleGatherScreen{g: &k}
	msg := ""
	for _, s := range mkDiffers.Strings {
		msg = kscr.feedback(k.offer(mdmkText(s)))
	}
	if msg != mkDiffers.Sentence {
		t.Errorf("bundle says %q, want %q", msg, mkDiffers.Sentence)
	}
}
