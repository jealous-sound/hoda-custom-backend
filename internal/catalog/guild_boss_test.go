package catalog

import (
	"encoding/json"
	"strings"
	"testing"
)

func guildBossTable(t *testing.T, edit func(table map[string]any)) func(name string) ([]byte, error) {
	t.Helper()
	shipped, err := embedded.ReadFile("data/" + GuildBossFile)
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

func TestShippedGuildBossesStayUnderTheHealthCeiling(t *testing.T) {
	shipped := mustDefault(t)
	rules := shipped.GuildBoss
	if len(rules.Bosses) == 0 {
		t.Fatal("no guild bosses")
	}
	for _, boss := range rules.Bosses {
		health, err := shipped.Battle.UnitMaxHealth(boss.Unit, boss.Renown)
		if err != nil || health <= 0 || health > GuildBossMaxHealth {
			t.Errorf("%s has %d health, %v", boss.Unit.ID, health, err)
		}
		if boss.Unit.Slot != 4 || boss.Unit.Tier != GuildBossUnitTier {
			t.Errorf("%s stands in slot %d at tier %s", boss.Unit.ID, boss.Unit.Slot, boss.Unit.Tier)
		}
	}
}

func TestGuildBossWeeksTurnOnTheConfiguredDay(t *testing.T) {
	rules := mustDefault(t).GuildBoss
	const tuesday = 1766448000
	week := rules.Week(tuesday)
	if rules.Week(tuesday-1) != week-1 || rules.WeekStart(week) != tuesday {
		t.Errorf("week %d starts at %d, want Tuesday %d", week, rules.WeekStart(week), tuesday)
	}
	if rules.BossIndex(week+int64(len(rules.Bosses))) != rules.BossIndex(week) {
		t.Error("the boss rotation does not repeat")
	}
}

func TestMilestonesCountEveryDamageThresholdPassed(t *testing.T) {
	rules := GuildBossRules{Milestones: []GuildBossMilestone{{Damage: 10}, {Damage: 20}, {Damage: 30}}}
	for damage, want := range map[int64]int{0: 0, 9: 0, 10: 1, 29: 2, 30: 3, 1000: 3} {
		if got := rules.MilestonesReached(damage); got != want {
			t.Errorf("%d damage reaches %d milestones, want %d", damage, got, want)
		}
	}
}

func TestShippedGuildBossLevelsGrowAndPayAChestEach(t *testing.T) {
	rules := mustDefault(t).GuildBoss
	if len(rules.Chests) == 0 || rules.LevelShare < guildBossMinLevelShare ||
		rules.LevelGrowthPct < guildBossMinLevelGrowth || rules.ChestMinAttacks <= 0 {
		t.Fatalf("shipped levels: share %d, growth %d%%, %d chests from %d attacks", rules.LevelShare,
			rules.LevelGrowthPct, len(rules.Chests), rules.ChestMinAttacks)
	}
}

func TestABrokenGuildBossTableIsRejected(t *testing.T) {
	boss := func(table map[string]any) map[string]any { return table["bosses"].([]any)[0].(map[string]any) }
	effect := func(table map[string]any) map[string]any {
		return boss(table)["favoured"].(map[string]any)["effects"].([]any)[0].(map[string]any)
	}
	broken := []struct {
		name, refusedFor string
		edit             func(table map[string]any)
	}{
		{"another version", "version 1", func(table map[string]any) { table["version"] = 1 }},
		{"no attacks", "attacks_per_day", func(table map[string]any) { table["attacks_per_day"] = 0 }},
		{"no chest attacks", "chest_min_attacks", func(table map[string]any) { delete(table, "chest_min_attacks") }},
		{"no share", "level_share", func(table map[string]any) { delete(table, "level_share") }},
		{"flat levels", "level_growth_pct", func(table map[string]any) { table["level_growth_pct"] = 105 }},
		{"no bosses", "no bosses", func(table map[string]any) { table["bosses"] = []any{} }},
		{"over the ceiling", "ceiling", func(table map[string]any) { boss(table)["health_pct"] = 99999999 }},
		{"wrong tier", "tier IV", func(table map[string]any) { boss(table)["tier"] = "III" }},
		{"unknown unit", "unknown unit", func(table map[string]any) { boss(table)["unit"] = "UNIT_NOBODY" }},
		{"favours itself", "its own week", func(table map[string]any) { effect(table)["groups"] = []any{"Demon"} }},
		{"favours a faction", "faction", func(table map[string]any) { effect(table)["factions"] = []any{"Red"} }},
		{"falling milestone", "milestone 1", func(table map[string]any) {
			table["milestones"].([]any)[1].(map[string]any)["damage"] = 1
		}},
		{"no chests", "no chests", func(table map[string]any) { table["chests"] = []any{} }},
		{"negative chest", "chest 2 has negative pay", func(table map[string]any) {
			table["chests"].([]any)[2].(map[string]any)["gems"] = -1
		}},
		{"unknown prize", "unknown kind", func(table map[string]any) {
			table["chests"].([]any)[0].(map[string]any)["prizes"] = []any{map[string]any{"kind": "pet", "count": 1}}
		}},
	}
	for _, c := range broken {
		shipped := *mustDefault(t)
		err := shipped.loadGuildBoss(guildBossTable(t, c.edit))
		if err == nil || !strings.Contains(err.Error(), c.refusedFor) {
			t.Errorf("%s: %v, want an error naming %q", c.name, err, c.refusedFor)
		}
	}
	shipped := *mustDefault(t)
	if err := shipped.loadGuildBoss(guildBossTable(t, func(map[string]any) {})); err != nil {
		t.Errorf("the shipped table: %v", err)
	}
}
