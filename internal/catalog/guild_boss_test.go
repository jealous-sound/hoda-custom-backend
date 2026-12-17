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
	rules := mustDefault(t).GuildBoss
	if len(rules.Bosses) == 0 {
		t.Fatal("no guild bosses")
	}
	for _, boss := range rules.Bosses {
		if boss.Health <= 0 || boss.Health > GuildBossMaxHealth {
			t.Errorf("%s has %d health", boss.Unit.ID, boss.Health)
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

func TestTheLastShippedGuildChestIsTheKill(t *testing.T) {
	pcts := mustDefault(t).GuildBoss.TierPcts()
	if len(pcts) == 0 || pcts[len(pcts)-1] != guildBossKillPct {
		t.Fatalf("tier health percentages %v do not end at the kill", pcts)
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
		{"another version", "version 2", func(table map[string]any) { table["version"] = 2 }},
		{"no attacks", "attacks_per_day", func(table map[string]any) { table["attacks_per_day"] = 0 }},
		{"no share", "member_share", func(table map[string]any) { delete(table, "member_share") }},
		{"cap under a share", "below one share", func(table map[string]any) { table["member_cap_pct"] = 99 }},
		{"no bosses", "no bosses", func(table map[string]any) { table["bosses"] = []any{} }},
		{"over the ceiling", "ceiling", func(table map[string]any) { boss(table)["health_pct"] = 99999999 }},
		{"wrong tier", "tier IV", func(table map[string]any) { boss(table)["tier"] = "III" }},
		{"unknown unit", "unknown unit", func(table map[string]any) { boss(table)["unit"] = "UNIT_NOBODY" }},
		{"favours itself", "its own week", func(table map[string]any) { effect(table)["groups"] = []any{"Demon"} }},
		{"favours a faction", "faction", func(table map[string]any) { effect(table)["factions"] = []any{"Red"} }},
		{"falling milestone", "milestone 1", func(table map[string]any) {
			table["milestones"].([]any)[1].(map[string]any)["damage"] = 1
		}},
		{"no tiers", "no tiers", func(table map[string]any) { table["tiers"] = []any{} }},
		{"tier past the kill", "tier 6", func(table map[string]any) {
			table["tiers"].([]any)[6].(map[string]any)["health_pct"] = 101
		}},
		{"no kill tier", "last tier must be the kill", func(table map[string]any) {
			table["tiers"].([]any)[6].(map[string]any)["health_pct"] = 99
		}},
		{"unknown prize", "unknown kind", func(table map[string]any) {
			table["tiers"].([]any)[0].(map[string]any)["prizes"] = []any{map[string]any{"kind": "pet", "count": 1}}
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
