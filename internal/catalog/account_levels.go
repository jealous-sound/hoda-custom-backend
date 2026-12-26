package catalog

import "fmt"

const (
	AccountLevelsFile      = "account_levels.json"
	supportedAccountLevels = 1

	MaxAccountLevel = 100

	RefillEnergy  = "energy"
	RefillStamina = "stamina"
)

var refillKinds = []string{RefillEnergy, RefillStamina}

type LevelReward struct {
	Level  int        `json:"level"`
	Prizes []PvpPrize `json:"prizes"`
}

type AccountLevels struct {
	xpToFinish   []int64
	goldPerLevel int
	rewards      []LevelReward
	refillGems   map[string][]int64
}

func ClampAccountLevel(level int) int {
	return min(max(level, 1), MaxAccountLevel)
}

func (l AccountLevels) XPToReach(level int) int64 {
	level = ClampAccountLevel(level)
	if level == 1 {
		return 0
	}
	return l.xpToFinish[level-2]
}

func (l AccountLevels) LevelFor(xp int64) int {
	level := 1
	for level < MaxAccountLevel && xp >= l.XPToReach(level+1) {
		level++
	}
	return level
}

func (l AccountLevels) RewardBetween(before, after int) PvpReward {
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

func (l AccountLevels) RefillGems(kind string, refillsToday int64) int64 {
	prices := l.refillGems[kind]
	return prices[min(max(refillsToday, 0), int64(len(prices)-1))]
}

func (c *Catalog) loadAccountLevels(read func(name string) ([]byte, error)) error {
	var raw struct {
		Version      int                `json:"version"`
		XPToFinish   []int64            `json:"xp_to_finish_level"`
		GoldPerLevel int                `json:"gold_per_level"`
		Rewards      []LevelReward      `json:"level_rewards"`
		RefillGems   map[string][]int64 `json:"refill_gems"`
	}
	if err := decodeFile(read, AccountLevelsFile, &raw); err != nil {
		return err
	}
	if raw.Version != supportedAccountLevels {
		return fmt.Errorf("%s version %d, want %d", AccountLevelsFile, raw.Version, supportedAccountLevels)
	}
	if len(raw.XPToFinish) != MaxAccountLevel-1 {
		return fmt.Errorf("%s has the XP of %d levels, want %d", AccountLevelsFile, len(raw.XPToFinish),
			MaxAccountLevel-1)
	}
	previous := int64(0)
	for index, xp := range raw.XPToFinish {
		if xp <= previous {
			return fmt.Errorf("%s level %d needs more XP than the level before", AccountLevelsFile, index+1)
		}
		previous = xp
	}
	if raw.GoldPerLevel < 0 {
		return fmt.Errorf("%s pays %d gold per level", AccountLevelsFile, raw.GoldPerLevel)
	}
	for _, reward := range raw.Rewards {
		if err := c.checkLevelReward(reward); err != nil {
			return err
		}
	}
	for _, kind := range refillKinds {
		if err := checkRefillPrices(kind, raw.RefillGems[kind]); err != nil {
			return err
		}
	}
	c.AccountLevels = AccountLevels{
		xpToFinish: raw.XPToFinish, goldPerLevel: raw.GoldPerLevel, rewards: raw.Rewards, refillGems: raw.RefillGems,
	}
	return nil
}

func (c *Catalog) checkLevelReward(reward LevelReward) error {
	if reward.Level <= 1 || reward.Level > MaxAccountLevel {
		return fmt.Errorf("%s rewards level %d", AccountLevelsFile, reward.Level)
	}
	for _, prize := range reward.Prizes {
		if prize.Kind != PrizeVoucher {
			return fmt.Errorf("%s level %d grants a %s, want a voucher", AccountLevelsFile, reward.Level, prize.Kind)
		}
		if err := c.CheckPrize(prize); err != nil {
			return err
		}
	}
	return nil
}

func checkRefillPrices(kind string, prices []int64) error {
	if len(prices) == 0 {
		return fmt.Errorf("%s has no %s refill price", AccountLevelsFile, kind)
	}
	previous := int64(1)
	for _, gems := range prices {
		if gems < previous {
			return fmt.Errorf("%s %s refill prices must be positive and never fall", AccountLevelsFile, kind)
		}
		previous = gems
	}
	return nil
}
