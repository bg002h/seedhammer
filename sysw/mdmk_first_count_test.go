package sysw

import "testing"

// TestSyswMDMKRunGroupBoundByFirstStringsCount is the Go twin of mnemonic-engrave's
// rv_mdmk_run_group_is_bound_by_the_first_strings_count (S1 §14d): a group is full
// at its FIRST string's count, so a later string that says a smaller count still
// joins. Records: that row's three rewritten md1 strings (counts 3, 3, 2).
func TestSyswMDMKRunGroupBoundByFirstStringsCount(t *testing.T) {
	recs := []string{
		"md1pesneqsqyq802gggqpsq95zdx5fvqz4qs54vgsgsf4nc6u4s946ka89vmlgdhsmq",
		"md1pesneqs8pusqatalqfsc7nhxk93d94t27rwdzt8rvqjkkeg9pdvc7zkehdh4cklu",
		"md1pesneqgyq9fat27l2sc9n3pdxa5hc4ggerjvn0dl5ag9ktn2k4ggkc36j68yv8nc",
	}
	g := mdmkGroups(recs)
	if len(g) != 1 || len(g[0].idxs) != 3 {
		t.Fatalf("groups %+v, want one group of all three (bound by the first string's count, 3)", g)
	}
}
