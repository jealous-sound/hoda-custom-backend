package catalog

import (
	"encoding/json"
	"strings"
	"testing"
)

func editedAccountLevels(t *testing.T, edit func(table map[string]any)) func(name string) ([]byte, error) {
	t.Helper()
	shipped, err := embedded.ReadFile("data/" + AccountLevelsFile)
	if err != nil {
		t.Fatal(err)
	}
	var table map[string]any
	if err := json.Unmarshal(shipped, &table); err != nil {
		t.Fatal(err)
	}
	edit(table)
	edited, err := json.Marshal(table)
	if err != nil {
		t.Fatal(err)
	}
	return func(string) ([]byte, error) { return edited, nil }
}

func TestLevelsCostWhatTheOriginalGameRecorded(t *testing.T) {
	levels := mustDefault(t).AccountLevels
	for finished, xp := range map[int]int64{5: 760, 7: 1300, 10: 2400, 14: 5850, 16: 9830, 56: 406390} {
		if got := levels.XPToReach(finished + 1); got != xp {
			t.Errorf("finishing level %d takes %d xp, the original took %d", finished, got, xp)
		}
	}
	previousCost := int64(0)
	for level := 2; level <= MaxAccountLevel; level++ {
		reached := levels.XPToReach(level)
		cost := reached - levels.XPToReach(level-1)
		if cost <= previousCost {
			t.Errorf("level %d costs %d xp after a level that cost %d", level, cost, previousCost)
		}
		previousCost = cost
		if levels.LevelFor(reached) != level || levels.LevelFor(reached-1) != level-1 {
			t.Errorf("level %d does not start at %d xp", level, reached)
		}
	}
	if levels.XPToReach(MaxAccountLevel+1) != levels.XPToReach(MaxAccountLevel) || levels.LevelFor(-1) != 1 {
		t.Error("levels run outside 1 to the cap")
	}
}

func TestLevelsPayGoldAndAPackEveryTenLevels(t *testing.T) {
	levels := mustDefault(t).AccountLevels
	if nothing := levels.RewardBetween(7, 7); nothing.Gold != 0 || len(nothing.Prizes) != 0 {
		t.Errorf("no level paid %+v", nothing)
	}
	if plain := levels.RewardBetween(1, 2); plain.Gold != 200 || len(plain.Prizes) != 0 {
		t.Errorf("level 2 paid %+v", plain)
	}
	if two := levels.RewardBetween(8, 10); two.Gold != 900+1000 || len(two.Prizes) != 1 {
		t.Errorf("levels 9 and 10 paid %+v", two)
	}
	for level := 1; level <= MaxAccountLevel; level++ {
		packs := 0
		for _, prize := range levels.RewardBetween(level-1, level).Prizes {
			packs += prize.Count
		}
		if milestone := level%10 == 0; milestone != (packs > 0) {
			t.Errorf("level %d pays %d packs", level, packs)
		}
	}
}

func TestRefillPricesRiseAndStayAtTheLastStep(t *testing.T) {
	levels := mustDefault(t).AccountLevels
	for kind, prices := range map[string][]int64{
		RefillEnergy: {3, 3, 5, 8, 12, 16, 16}, RefillStamina: {6, 6, 10, 16, 24, 32, 32},
	} {
		for used, gems := range prices {
			if got := levels.RefillGems(kind, int64(used)); got != gems {
				t.Errorf("%s refill %d costs %d gems, want %d", kind, used+1, got, gems)
			}
		}
		if levels.RefillGems(kind, -4) != prices[0] {
			t.Errorf("a negative count changed the %s price", kind)
		}
	}
}

func TestABrokenLevelTableIsRejected(t *testing.T) {
	c := mustDefault(t)
	firstReward := func(table map[string]any) map[string]any {
		return table["level_rewards"].([]any)[0].(map[string]any)
	}
	broken := []struct {
		name, refusedFor string
		edit             func(table map[string]any)
	}{
		{"another version", "version 2", func(table map[string]any) { table["version"] = 2 }},
		{"a missing level", "98 levels", func(table map[string]any) {
			table["xp_to_finish_level"] = table["xp_to_finish_level"].([]any)[1:]
		}},
		{"a free level", "level 3 needs more XP", func(table map[string]any) {
			xp := table["xp_to_finish_level"].([]any)
			xp[2] = xp[1]
		}},
		{"a gold fine", "gold per level", func(table map[string]any) { table["gold_per_level"] = -1 }},
		{"a reward past the cap", "rewards level 101", func(table map[string]any) { firstReward(table)["level"] = 101 }},
		{"a hero as a reward", "want a voucher", func(table map[string]any) {
			firstReward(table)["prizes"].([]any)[0].(map[string]any)["kind"] = PrizeUnit
		}},
		{"no stamina price", "no stamina refill price", func(table map[string]any) {
			delete(table["refill_gems"].(map[string]any), RefillStamina)
		}},
		{"a falling price", "never fall", func(table map[string]any) {
			table["refill_gems"].(map[string]any)[RefillEnergy] = []any{3, 2}
		}},
		{"a free refill", "must be positive", func(table map[string]any) {
			table["refill_gems"].(map[string]any)[RefillEnergy] = []any{0}
		}},
	}
	for _, b := range broken {
		err := c.loadAccountLevels(editedAccountLevels(t, b.edit))
		if err == nil || !strings.Contains(err.Error(), b.refusedFor) {
			t.Errorf("%s: %v", b.name, err)
		}
	}
	if err := c.loadAccountLevels(editedAccountLevels(t, func(map[string]any) {})); err != nil {
		t.Errorf("the shipped table: %v", err)
	}
}

func TestFirstClearsOfTheOpeningMapsPayWhatTheOriginalRecorded(t *testing.T) {
	const openingMaps, recordedXP, tolerance = 2, 506, 10
	c := mustDefault(t)
	total := 0
	for _, campaignMap := range c.Campaign[:openingMaps] {
		for _, node := range campaignMap.Nodes {
			total += node.XP + node.FirstWinXP
		}
	}
	if total < recordedXP-tolerance || total > recordedXP+tolerance {
		t.Errorf("clearing the first %d maps pays %d xp, the original paid %d", openingMaps, total, recordedXP)
	}
	for _, campaignMap := range c.Campaign {
		for _, node := range campaignMap.Nodes {
			if node.Grind != (node.FirstWinXP == 0) {
				t.Errorf("a node of %s with grind %v pays %d first-clear xp", campaignMap.ID, node.Grind, node.FirstWinXP)
			}
		}
	}
}
