package sysw

import "testing"

// TestSyswMDMKRunGroupBoundByFirstStringsCount is the Go twin of mnemonic-engrave's
// rv_mdmk_run_group_is_bound_by_the_first_strings_count (S1 §14d): a group is full
// at its FIRST string's count, so a later string that says a smaller count still
// joins. Records: that row's three rewritten md1 strings (counts 3, 3, 2).
func TestSyswMDMKRunGroupBoundByFirstStringsCount(t *testing.T) {
	recs := []string{
		"md1p33ceqsqyq802gggqpsq95zdx5fvqx4zsqqqqqq99tzyzyzdv7xh9v9l9l6g8we7mqk",
		"md1p33ceqsy94ms7gqw47lsycv0fmntzckj6440phx39n3kqfttv5zskkjr2r6y45lcqax",
		"md1p33ceqgyq9fat27l2sc9n3pdxa5hc4ggerjvn0dl5ag9ktn2k4geefvvc0jvxq7v",
	}
	g := mdmkGroups(recs)
	if len(g) != 1 || len(g[0].idxs) != 3 {
		t.Fatalf("groups %+v, want one group of all three (bound by the first string's count, 3)", g)
	}
}
