package catalog

import (
	"encoding/json"
	"strings"
	"testing"
)

func editedClassicLevels(t *testing.T, edit func(table map[string]any)) func(name string) ([]byte, error) {
	t.Helper()
	shipped, err := embedded.ReadFile("data/" + ClassicLevelsFile)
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

func TestClassicLevelsCostWhatTheOriginalGameRecorded(t *testing.T) {
	levels := mustDefault(t).ClassicLevels
	for finished, xp := range map[int]int64{5: 760, 7: 1300, 10: 2400, 14: 5850, 16: 9830, 56: 406390} {
		if got := levels.XPToFinish(finished); got != xp {
			t.Errorf("finishing level %d takes %d xp, the original took %d", finished, got, xp)
		}
	}
	previousCost := int64(0)
	for level := 1; level < MaxAccountLevel; level++ {
		cost := levels.XPToFinish(level) - levels.XPToFinish(level-1)
		if cost <= previousCost {
			t.Errorf("level %d costs %d xp after a level that cost %d", level, cost, previousCost)
		}
		previousCost = cost
	}
	if levels.XPToFinish(MaxAccountLevel) != levels.XPToFinish(MaxAccountLevel-1) || levels.XPToFinish(-1) != 0 {
		t.Error("levels run outside 1 to the cap")
	}
}

func TestClassicLevelsPayGoldAndAPackEveryTenLevels(t *testing.T) {
	levels := mustDefault(t).ClassicLevels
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

func TestABrokenClassicLevelTableIsRejected(t *testing.T) {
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
	}
	for _, b := range broken {
		err := c.loadClassicLevels(editedClassicLevels(t, b.edit))
		if err == nil || !strings.Contains(err.Error(), b.refusedFor) {
			t.Errorf("%s: %v", b.name, err)
		}
	}
	if err := c.loadClassicLevels(editedClassicLevels(t, func(map[string]any) {})); err != nil {
		t.Errorf("the shipped table: %v", err)
	}
}
