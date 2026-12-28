package catalog

import "fmt"

const (
	ClassicLevelsFile      = "classic_levels.json"
	supportedClassicLevels = 1

	MaxAccountLevel = 100
)

type LevelReward struct {
	Level  int        `json:"level"`
	Prizes []PvpPrize `json:"prizes"`
}

type ClassicLevels struct {
	xpToFinish   []int64
	goldPerLevel int
	rewards      []LevelReward
}

func (l ClassicLevels) XPToFinish(level int) int64 {
	if level <= 0 {
		return 0
	}
	return l.xpToFinish[min(level, len(l.xpToFinish))-1]
}

func (l ClassicLevels) RewardBetween(before, after int) PvpReward {
	var due PvpReward
	for level := before + 1; level <= after; level++ {
		due.Gold += level * l.goldPerLevel
	}
	for _, reward := range l.rewards {
		if reward.Level > before && reward.Level <= after {
			due.Prizes = append(due.Prizes, reward.Prizes...)
		}
	}
	return due
}

func (c *Catalog) loadClassicLevels(read func(name string) ([]byte, error)) error {
	var raw struct {
		Version      int           `json:"version"`
		XPToFinish   []int64       `json:"xp_to_finish_level"`
		GoldPerLevel int           `json:"gold_per_level"`
		Rewards      []LevelReward `json:"level_rewards"`
	}
	if err := decodeFile(read, ClassicLevelsFile, &raw); err != nil {
		return err
	}
	if raw.Version != supportedClassicLevels {
		return fmt.Errorf("%s version %d, want %d", ClassicLevelsFile, raw.Version, supportedClassicLevels)
	}
	if len(raw.XPToFinish) != MaxAccountLevel-1 {
		return fmt.Errorf("%s has the XP of %d levels, want %d", ClassicLevelsFile, len(raw.XPToFinish),
			MaxAccountLevel-1)
	}
	previous := int64(0)
	for index, xp := range raw.XPToFinish {
		if xp <= previous {
			return fmt.Errorf("%s level %d needs more XP than the level before", ClassicLevelsFile, index+1)
		}
		previous = xp
	}
	if raw.GoldPerLevel < 0 {
		return fmt.Errorf("%s pays %d gold per level", ClassicLevelsFile, raw.GoldPerLevel)
	}
	for _, reward := range raw.Rewards {
		if err := c.checkLevelReward(reward); err != nil {
			return err
		}
	}
	c.ClassicLevels = ClassicLevels{xpToFinish: raw.XPToFinish, goldPerLevel: raw.GoldPerLevel, rewards: raw.Rewards}
	return nil
}

func (c *Catalog) checkLevelReward(reward LevelReward) error {
	if reward.Level <= 1 || reward.Level > MaxAccountLevel {
		return fmt.Errorf("%s rewards level %d", ClassicLevelsFile, reward.Level)
	}
	for _, prize := range reward.Prizes {
		if prize.Kind != PrizeVoucher {
			return fmt.Errorf("%s level %d grants a %s, want a voucher", ClassicLevelsFile, reward.Level, prize.Kind)
		}
		if err := c.CheckPrize(prize); err != nil {
			return err
		}
	}
	return nil
}
