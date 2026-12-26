package profile

import "testing"

func TestTheFlagLooksAtTheLatestBattlesOnly(t *testing.T) {
	var checks BattleChecks
	for range FlaggedRecentMismatches - 1 {
		checks.Finish(false, 100)
	}
	if checks.Flagged() {
		t.Fatalf("flagged after %d mismatches", checks.RecentMismatches())
	}
	checks.Finish(false, 200)
	if !checks.Flagged() || checks.LastMismatchAt != 200 || checks.RecentFinished() != FlaggedRecentMismatches {
		t.Fatalf("checks after %d mismatches in a row = %+v", FlaggedRecentMismatches, checks)
	}
	for range RecentBattlesChecked - FlaggedRecentMismatches {
		checks.Finish(true, 300)
	}
	if !checks.Flagged() {
		t.Fatalf("the flag dropped while the last mismatch was still in the window: %+v", checks)
	}
	checks.Finish(true, 300)
	if checks.Flagged() || checks.RecentMismatches() != FlaggedRecentMismatches-1 {
		t.Fatalf("an old mismatch stayed in the window: %+v", checks)
	}
	if checks.Finished != RecentBattlesChecked+1 || checks.Mismatched != FlaggedRecentMismatches ||
		checks.RecentFinished() != RecentBattlesChecked || checks.LastMismatchAt != 200 {
		t.Fatalf("lifetime counts = %+v", checks)
	}
}

func TestBattlesLeftUnfinishedCountTowardsTheFlag(t *testing.T) {
	var checks BattleChecks
	for range FlaggedRecentMismatches {
		checks.Abandon()
	}
	if !checks.Flagged() || checks.Mismatched != 0 || checks.RecentFinished() != FlaggedRecentMismatches {
		t.Fatalf("checks after %d battles left unfinished = %+v", FlaggedRecentMismatches, checks)
	}
}
