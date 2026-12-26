package profile

import "math/bits"

const (
	RecentBattlesChecked    = 64
	FlaggedRecentMismatches = 16
)

type BattleChecks struct {
	Finished       int64  `json:"finished"`
	Mismatched     int64  `json:"mismatched"`
	Abandoned      int64  `json:"abandoned"`
	Recent         uint64 `json:"recent"`
	LastMismatchAt int64  `json:"last_mismatch_at,omitempty"`
}

func (c *BattleChecks) Finish(matched bool, at int64) {
	c.Finished++
	c.Recent <<= 1
	if !matched {
		c.Mismatched++
		c.Recent |= 1
		c.LastMismatchAt = at
	}
}

func (c *BattleChecks) Abandon() {
	c.Abandoned++
	c.Recent = c.Recent<<1 | 1
}

func (c BattleChecks) RecentFinished() int64 {
	return min(c.Finished+c.Abandoned, RecentBattlesChecked)
}

func (c BattleChecks) RecentMismatches() int {
	return bits.OnesCount64(c.Recent)
}

func (c BattleChecks) Flagged() bool {
	return c.RecentMismatches() >= FlaggedRecentMismatches
}
