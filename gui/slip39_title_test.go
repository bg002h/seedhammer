package gui

import (
	"fmt"
	"testing"

	"seedhammer.com/backup"
	slip39words "seedhammer.com/slip39"
)

// The title of a share says how many are needed, and of which group.
func TestSLIP39PlateTitle(t *testing.T) {
	for _, c := range []struct {
		s    slip39words.Share
		want string
	}{
		{slip39words.Share{Identifier: 7945, MemberIndex: 0, MemberThreshold: 2, GroupCount: 1, GroupThreshold: 1}, "7945 #1 ANY2"},
		{slip39words.Share{Identifier: 7945, GroupIndex: 1, GroupCount: 3, GroupThreshold: 2, MemberIndex: 2, MemberThreshold: 3}, "7945 G2#3 ANY3"},
		{slip39words.Share{Identifier: 32767, GroupIndex: 15, GroupCount: 16, GroupThreshold: 16, MemberIndex: 15, MemberThreshold: 16}, "32767 G16#16 ANY16"},
	} {
		got := slip39PlateTitle(c.s)
		if got != c.want || len(got) > backup.MaxTitleLen {
			t.Errorf("%q, want %q of at most %d characters", got, c.want, backup.MaxTitleLen)
		}
	}
	// The screen says the same, with the groups of a backup that has them.
	s := parseFixtureShare(t, slip39MultiGroup[2])
	ctx := NewContext(newPlatform())
	frame, quit := runUI(ctx, func() { confirmSLIP39Flow(ctx, &descriptorTheme, s) })
	defer quit()
	c, _ := frame()
	for _, want := range []string{"member 1, any 2 needed", fmt.Sprintf("group 2 of %d, any 2 needed", s.GroupCount)} {
		if !uiContains(c, want) {
			t.Errorf("the screen does not say %q; got %q", want, c)
		}
	}
}
