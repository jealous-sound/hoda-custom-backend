package catalog

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func editedGauntlets(t *testing.T, edit func(table map[string]any)) func(name string) ([]byte, error) {
	t.Helper()
	shipped, err := embedded.ReadFile("data/" + GauntletsFile)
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

func gauntletMap(t *testing.T, c *Catalog, id string) *GauntletMap {
	t.Helper()
	m, ok := c.Gauntlets.Map(id)
	if !ok {
		t.Fatalf("no gauntlet map %s", id)
	}
	return m
}

func TestTheGauntletsKeepTheirOriginalLengthEnergyAndPay(t *testing.T) {
	c := mustDefault(t)
	for _, want := range []struct {
		id                              string
		nodes, energy, lastGold, lastXP int
		firstClears                     []int
	}{
		{"origins", 15, 75, 6678, 3937, []int{3, 6, 9, 12, 15}},
		{"civil_war", 40, 200, 2500, 2000, []int{10, 15, 20, 25, 30, 35, 40}},
		{"lonely_path", 20, 200, 4341, 2554, []int{4, 8, 12, 16, 20}},
		{"metas_ii", 20, 400, 3195, 3195, []int{5, 10, 15, 18, 20}},
		{"metas", 30, 180, 6291, 3700, []int{5, 10, 15, 20, 25, 30}},
	} {
		m := gauntletMap(t, c, want.id)
		last := m.Nodes[len(m.Nodes)-1]
		if len(m.Nodes) != want.nodes || len(m.Nodes)*m.NodeEnergy != want.energy ||
			last.Gold != want.lastGold || last.XP != want.lastXP {
			t.Errorf("%s: %d nodes at %d energy ending with %d gold and %d xp", want.id, len(m.Nodes),
				m.NodeEnergy, last.Gold, last.XP)
		}
		var paid []int
		for index, node := range m.Nodes {
			bonusXP := 0
			if node.FirstClear.Gold > 0 || node.FirstClear.Gems > 0 || len(node.FirstClear.Prizes) > 0 {
				paid = append(paid, index+1)
				bonusXP = 100
			}
			if node.FirstClearXP != bonusXP {
				t.Errorf("%s: node %d pays %d bonus xp, want %d", want.id, index+1, node.FirstClearXP, bonusXP)
			}
		}
		if !slices.Equal(paid, want.firstClears) {
			t.Errorf("%s pays first clears at %v, want %v", want.id, paid, want.firstClears)
		}
	}
	if c.Gauntlets.MaxRuns != 3 || c.Gauntlets.UnlockDuration.Minutes() != 45 {
		t.Errorf("the gauntlet opens for %d runs or %v", c.Gauntlets.MaxRuns, c.Gauntlets.UnlockDuration)
	}
}

func scriptedRolls(t *testing.T, rolls ...int) func(int) int {
	t.Helper()
	return func(count int) int {
		if len(rolls) == 0 {
			t.Fatalf("an unexpected roll below %d", count)
		}
		roll := rolls[0]
		rolls = rolls[1:]
		if roll >= count {
			t.Fatalf("scripted roll %d is not below %d", roll, count)
		}
		return roll
	}
}

func TestAGauntletNodeAlwaysDropsAHeroAndSometimesGearAndATome(t *testing.T) {
	c := mustDefault(t)
	origins := gauntletMap(t, c, "origins")
	lucky := c.Gauntlets.Roll(origins, 3, scriptedRolls(t, 99, 0, origins.GearChancePct-1, 0, 0, origins.TomeChancePct-1))
	hero, _ := c.Hero(lucky.Hero)
	if hero.Rarity != RarityLegendary || lucky.Item.Kind != PrizeGear || !lucky.Tome {
		t.Errorf("the lucky roll dropped %+v of rarity %d", lucky, hero.Rarity)
	}
	plain := c.Gauntlets.Roll(origins, 3, scriptedRolls(t, 0, 0, origins.GearChancePct, origins.TomeChancePct))
	if plain.Hero == "" || plain.Item.Kind != "" || plain.Tome {
		t.Errorf("the plain roll dropped %+v", plain)
	}
}

func TestANodeWithoutGearDropsItsRunesAndPrestigeOnesCountAsMythic(t *testing.T) {
	c := mustDefault(t)
	path := gauntletMap(t, c, "lonely_path")
	last := path.Nodes[len(path.Nodes)-1]
	prestige := 0
	for rarity, items := range last.items {
		for _, item := range items {
			rune, ok := c.RuneByID(item.ID)
			if item.Kind != PrizeRune || !ok || min(rune.Rarity, int(RarityMythic)) != rarity {
				t.Errorf("%+v is listed as rarity %d", item, rarity)
			}
			if rune.Rarity > int(RarityMythic) {
				prestige++
			}
		}
	}
	if prestige == 0 {
		t.Error("the last node lists no prestige rune")
	}
	heaviest := len(c.Gauntlets.GearWeights) - 1
	total := 0
	for _, weight := range c.Gauntlets.GearWeights[:heaviest] {
		total += weight
	}
	drops := c.Gauntlets.Roll(path, len(path.Nodes), scriptedRolls(t, 0, 0, 0, total, 0, path.TomeChancePct))
	if drops.Item != last.items[RarityMythic][0] || drops.Tome {
		t.Errorf("the mythic roll dropped %+v", drops)
	}
}

func TestReleasedClientsStillReadEveryMapListedForThem(t *testing.T) {
	const releasedNodeItems = 8
	shipped, err := embedded.ReadFile("data/" + GauntletsFile)
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Maps []rawGauntletMap `json:"maps"`
	}
	if err := json.Unmarshal(shipped, &table); err != nil {
		t.Fatal(err)
	}
	for _, m := range table.Maps {
		if m.NodeEnergy != nil {
			t.Errorf("%s has its own energy, which released clients ignore", m.ID)
		}
		for _, node := range m.Nodes {
			if len(node.Gear) == 0 || len(node.Gear) > releasedNodeItems || len(node.Runes) > 0 {
				t.Errorf("%s step %d drops %d gear and %d runes", m.ID, node.Step, len(node.Gear), len(node.Runes))
			}
		}
	}
}

func TestARarityANodeLacksDropsTheNextLowerOneInstead(t *testing.T) {
	var loot gauntletLoot[string]
	loot[RarityRare] = []string{"rare"}
	loot[RarityEpic] = []string{"epic"}
	for rolled, want := range map[Rarity]Rarity{
		RarityCommon: RarityRare, RarityUncommon: RarityRare, RarityRare: RarityRare, RarityEpic: RarityEpic,
		RarityLegendary: RarityEpic, RarityMythic: RarityEpic,
	} {
		if got := loot.nearestRarity(rolled); got != want {
			t.Errorf("rarity %d dropped rarity %d, want %d", rolled, got, want)
		}
	}
}

func TestABrokenGauntletTableIsRejected(t *testing.T) {
	first := func(table map[string]any) map[string]any { return table["maps"].([]any)[0].(map[string]any) }
	node := func(table map[string]any) map[string]any { return first(table)["nodes"].([]any)[2].(map[string]any) }
	broken := []struct {
		name, refusedFor string
		edit             func(table map[string]any)
	}{
		{"another version", "version 2", func(table map[string]any) { table["version"] = 2 }},
		{"no runs", "max_runs", func(table map[string]any) { table["event"].(map[string]any)["max_runs"] = 0 }},
		{"a map listed twice", "twice", func(table map[string]any) {
			table["maps"].([]any)[1] = first(table)
		}},
		{"a map without rosters", "step 1 has no roster", func(table map[string]any) { first(table)["id"] = "metas_iii" }},
		{"a missing step", "node 3 is step 4", func(table map[string]any) { node(table)["step"] = 4 }},
		{"an unknown hero", "UNIT_NOBODY", func(table map[string]any) { node(table)["heroes"] = []any{"UNIT_NOBODY"} }},
		{"an unknown gear", "gear nothing", func(table map[string]any) { node(table)["gear"] = []any{"nothing"} }},
		{"a node without heroes", "needs hero and item drops", func(table map[string]any) {
			node(table)["heroes"] = []any{}
		}},
		{"an unknown rune", "rune nothing", func(table map[string]any) { node(table)["runes"] = []any{"nothing"} }},
		{"free energy", "negative node_energy", func(table map[string]any) { first(table)["node_energy"] = -1 }},
		{"a later map listed twice", "twice", func(table map[string]any) {
			table["later_maps"].([]any)[0] = first(table)
		}},
		{"missing rarity weights", "each of the 6 rarities", func(table map[string]any) {
			table["gear_rarity_weights"] = []any{1, 2}
		}},
		{"an uncounted prize", "without a count", func(table map[string]any) {
			node(table)["first_clear"].(map[string]any)["prizes"].([]any)[0].(map[string]any)["count"] = 0
		}},
	}
	c := mustDefault(t)
	for _, b := range broken {
		err := c.loadGauntlets(editedGauntlets(t, b.edit))
		if err == nil || !strings.Contains(err.Error(), b.refusedFor) {
			t.Errorf("%s: %v", b.name, err)
		}
	}
	if err := c.loadGauntlets(editedGauntlets(t, func(map[string]any) {})); err != nil {
		t.Errorf("the shipped table: %v", err)
	}
}
