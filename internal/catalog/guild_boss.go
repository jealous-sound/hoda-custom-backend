package catalog

import (
	"encoding/json"
	"fmt"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
)

const (
	GuildBossFile      = "guild_boss.json"
	supportedGuildBoss = 2

	GuildBossMaxHealth      = 700_000_000
	GuildBossUnitTier       = "IV"
	guildBossMinLevelShare  = 1000
	guildBossMinLevelGrowth = 110
)

type GuildBoss struct {
	Unit     battle.Unit
	Renown   *battle.SideRenown
	Favoured *battle.Changer
	TextKey  string
	Health   int64
}

func (b *GuildBoss) Enemy() battle.Side {
	return battle.Side{Units: []battle.Unit{b.Unit}, Runes: []string{}, Renown: b.Renown}
}

type GuildBossMilestone struct {
	Damage int64 `json:"damage"`
	PvpReward
}

type GuildBossRules struct {
	PeriodSeconds      int64
	EpochOffsetSeconds int64
	AttacksPerDay      int
	ActiveDays         int64
	LevelShare         int64
	LevelGrowthPct     int64
	ChestMinAttacks    int
	Bosses             []GuildBoss
	Milestones         []GuildBossMilestone
	Chests             []PvpReward
}

func (r *GuildBossRules) Week(at int64) int64 {
	return (at + r.EpochOffsetSeconds) / r.PeriodSeconds
}

func (r *GuildBossRules) WeekStart(week int64) int64 {
	return week*r.PeriodSeconds - r.EpochOffsetSeconds
}

func (r *GuildBossRules) BossIndex(week int64) int {
	return int(week % int64(len(r.Bosses)))
}

func (r *GuildBossRules) BossFor(week int64) *GuildBoss {
	return &r.Bosses[r.BossIndex(week)]
}

func (r *GuildBossRules) MilestonesReached(damage int64) int {
	reached := 0
	for _, milestone := range r.Milestones {
		if damage >= milestone.Damage {
			reached++
		}
	}
	return reached
}

type rawGuildBoss struct {
	Unit      string `json:"unit"`
	Tier      string `json:"tier"`
	Level     int    `json:"level"`
	HealthPct int    `json:"health_pct"`
	PowerPct  int    `json:"power_pct"`
	Favoured  struct {
		TextKey string          `json:"text_key"`
		Effects json.RawMessage `json:"effects"`
	} `json:"favoured"`
}

func (c *Catalog) loadGuildBoss(read func(name string) ([]byte, error)) error {
	var raw struct {
		Version int `json:"version"`
		Week    struct {
			PeriodSeconds      int64 `json:"period_seconds"`
			EpochOffsetSeconds int64 `json:"epoch_offset_seconds"`
		} `json:"week"`
		AttacksPerDay   int                  `json:"attacks_per_day"`
		ActiveDays      int64                `json:"active_days"`
		LevelShare      int64                `json:"level_share"`
		LevelGrowthPct  int64                `json:"level_growth_pct"`
		ChestMinAttacks int                  `json:"chest_min_attacks"`
		Bosses          []rawGuildBoss       `json:"bosses"`
		Milestones      []GuildBossMilestone `json:"milestones"`
		Chests          []PvpReward          `json:"chests"`
	}
	if err := decodeFile(read, GuildBossFile, &raw); err != nil {
		return err
	}
	if raw.Version != supportedGuildBoss {
		return fmt.Errorf("%s version %d, want %d", GuildBossFile, raw.Version, supportedGuildBoss)
	}
	if raw.Week.PeriodSeconds <= 0 || raw.Week.EpochOffsetSeconds < 0 || raw.AttacksPerDay <= 0 ||
		raw.ActiveDays <= 0 || raw.ChestMinAttacks <= 0 {
		return fmt.Errorf("%s needs a positive week, attacks_per_day, active_days and chest_min_attacks", GuildBossFile)
	}
	if raw.LevelShare < guildBossMinLevelShare {
		return fmt.Errorf("%s level_share %d is below %d", GuildBossFile, raw.LevelShare, guildBossMinLevelShare)
	}
	if raw.LevelGrowthPct < guildBossMinLevelGrowth {
		return fmt.Errorf("%s level_growth_pct %d is below %d, so the levels barely grow", GuildBossFile,
			raw.LevelGrowthPct, guildBossMinLevelGrowth)
	}
	rules := GuildBossRules{
		PeriodSeconds: raw.Week.PeriodSeconds, EpochOffsetSeconds: raw.Week.EpochOffsetSeconds,
		AttacksPerDay: raw.AttacksPerDay, ActiveDays: raw.ActiveDays, LevelShare: raw.LevelShare,
		LevelGrowthPct: raw.LevelGrowthPct, ChestMinAttacks: raw.ChestMinAttacks,
	}
	if len(raw.Bosses) == 0 {
		return fmt.Errorf("%s has no bosses", GuildBossFile)
	}
	for index, entry := range raw.Bosses {
		boss, err := c.parseGuildBoss(entry)
		if err != nil {
			return fmt.Errorf("%s boss %d: %w", GuildBossFile, index, err)
		}
		rules.Bosses = append(rules.Bosses, boss)
	}
	if err := c.checkGuildBossMilestones(raw.Milestones); err != nil {
		return err
	}
	if err := c.checkGuildBossChests(raw.Chests); err != nil {
		return err
	}
	rules.Milestones, rules.Chests = raw.Milestones, raw.Chests
	c.GuildBoss = rules
	return nil
}

func (c *Catalog) parseGuildBoss(raw rawGuildBoss) (GuildBoss, error) {
	if raw.Tier != GuildBossUnitTier || raw.Level <= 0 || raw.HealthPct < 0 || raw.PowerPct < 0 {
		return GuildBoss{}, fmt.Errorf("%s needs tier %s, a level and non-negative percentages", raw.Unit,
			GuildBossUnitTier)
	}
	boss := GuildBoss{
		Unit:    battle.Unit{Slot: battle.GiantSlot, ID: raw.Unit, Tier: raw.Tier, Level: raw.Level},
		Renown:  battle.NewSideRenown(raw.PowerPct, raw.HealthPct, 0),
		TextKey: raw.Favoured.TextKey,
	}
	health, err := c.Battle.UnitMaxHealth(boss.Unit, boss.Renown)
	if err != nil {
		return GuildBoss{}, err
	}
	if health > GuildBossMaxHealth {
		return GuildBoss{}, fmt.Errorf("%s has %d health, above the %d ceiling", raw.Unit, health, GuildBossMaxHealth)
	}
	boss.Health = health
	if len(raw.Favoured.Effects) > 0 {
		if boss.Favoured, err = battle.DecodeChanger(raw.Favoured.Effects); err != nil {
			return GuildBoss{}, err
		}
		for _, effect := range boss.Favoured.Effects {
			if effect.FactionMask != 0 {
				return GuildBoss{}, fmt.Errorf("%s favours a faction; favour groups or units", raw.Unit)
			}
		}
		if c.Battle.ChangerReaches(boss.Favoured, raw.Unit) {
			return GuildBoss{}, fmt.Errorf("%s is favoured by its own week", raw.Unit)
		}
	}
	return boss, nil
}

func (c *Catalog) checkGuildBossMilestones(milestones []GuildBossMilestone) error {
	if len(milestones) == 0 {
		return fmt.Errorf("%s has no milestones", GuildBossFile)
	}
	var previous int64
	for index, milestone := range milestones {
		if milestone.Damage <= previous {
			return fmt.Errorf("%s milestone %d needs more damage than the one before", GuildBossFile, index)
		}
		if err := c.checkGuildBossPay("milestone", index, milestone.PvpReward); err != nil {
			return err
		}
		previous = milestone.Damage
	}
	return nil
}

func (c *Catalog) checkGuildBossChests(chests []PvpReward) error {
	if len(chests) == 0 {
		return fmt.Errorf("%s has no chests", GuildBossFile)
	}
	for index, chest := range chests {
		if err := c.checkGuildBossPay("chest", index, chest); err != nil {
			return err
		}
	}
	return nil
}

func (c *Catalog) checkGuildBossPay(kind string, index int, reward PvpReward) error {
	if reward.Gold < 0 || reward.Gems < 0 {
		return fmt.Errorf("%s %s %d has negative pay", GuildBossFile, kind, index)
	}
	for _, prize := range reward.Prizes {
		if prize.Count <= 0 {
			return fmt.Errorf("%s %s %d has a prize without a count", GuildBossFile, kind, index)
		}
		if err := c.CheckPrize(prize); err != nil {
			return fmt.Errorf("%s %s %d: %w", GuildBossFile, kind, index, err)
		}
	}
	return nil
}
