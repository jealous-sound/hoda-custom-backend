package catalog

import (
	"fmt"
	"time"
)

const (
	GauntletsFile      = "gauntlets.json"
	supportedGauntlets = 1
	GauntletMaxNodes   = 40
	GauntletMaxMaps    = 5
	gauntletPercent    = 100
)

type GauntletWeights struct {
	FromStep int   `json:"from_step"`
	Weights  []int `json:"weights"`
}

type gauntletLoot[T any] [RarityMythic + 1][]T

type GauntletNode struct {
	Gold         int
	XP           int
	FirstClearXP int
	FirstClear   PvpReward
	heroes       gauntletLoot[string]
	items        gauntletLoot[PvpPrize]
}

type GauntletMap struct {
	ID            string
	NodeEnergy    int
	GearChancePct int
	TomeChancePct int
	HeroWeights   []GauntletWeights
	Nodes         []GauntletNode
}

type Gauntlets struct {
	MaxRuns        int
	UnlockDuration time.Duration
	GearWeights    []int
	Maps           []GauntletMap
}

type GauntletDrops struct {
	Hero string
	Item PvpPrize
	Tome bool
}

type rawGauntletMap struct {
	ID            string            `json:"id"`
	NodeEnergy    *int              `json:"node_energy"`
	GearChancePct int               `json:"gear_chance_pct"`
	TomeChancePct int               `json:"tome_chance_pct"`
	HeroWeights   []GauntletWeights `json:"hero_rarity_weights"`
	Nodes         []struct {
		Step         int       `json:"step"`
		Gold         int       `json:"gold"`
		XP           int       `json:"xp"`
		FirstClearXP int       `json:"first_clear_xp"`
		Heroes       []string  `json:"heroes"`
		Gear         []string  `json:"gear"`
		Runes        []string  `json:"runes"`
		FirstClear   PvpReward `json:"first_clear"`
	} `json:"nodes"`
}

func (g *Gauntlets) Map(id string) (*GauntletMap, bool) {
	for index := range g.Maps {
		if g.Maps[index].ID == id {
			return &g.Maps[index], true
		}
	}
	return nil, false
}

func (m *GauntletMap) weightsAt(step int) []int {
	weights := m.HeroWeights[0].Weights
	for _, band := range m.HeroWeights {
		if step >= band.FromStep {
			weights = band.Weights
		}
	}
	return weights
}

func (l *gauntletLoot[T]) nearestRarity(rolled Rarity) Rarity {
	for rarity := rolled; rarity >= RarityCommon; rarity-- {
		if len(l[rarity]) > 0 {
			return rarity
		}
	}
	for rarity := rolled + 1; rarity <= RarityMythic; rarity++ {
		if len(l[rarity]) > 0 {
			return rarity
		}
	}
	return RarityCommon
}

func (l *gauntletLoot[T]) pick(weights []int, below func(int) int) T {
	total := 0
	for _, weight := range weights {
		total += weight
	}
	roll, rolled := below(total), RarityCommon
	for index, weight := range weights {
		if roll < weight {
			rolled = Rarity(index) + RarityCommon
			break
		}
		roll -= weight
	}
	items := l[l.nearestRarity(rolled)]
	return items[below(len(items))]
}

func (n *GauntletNode) addItem(kind, id string, rarity int) {
	pool := min(Rarity(rarity), RarityMythic)
	n.items[pool] = append(n.items[pool], PvpPrize{Kind: kind, ID: id, Count: 1})
}

func (g *Gauntlets) Roll(m *GauntletMap, step int, below func(int) int) GauntletDrops {
	node := &m.Nodes[step-1]
	drops := GauntletDrops{Hero: node.heroes.pick(m.weightsAt(step), below)}
	if below(gauntletPercent) < m.GearChancePct {
		drops.Item = node.items.pick(g.GearWeights, below)
	}
	drops.Tome = below(gauntletPercent) < m.TomeChancePct
	return drops
}

func checkGauntletWeights(weights []int) error {
	if len(weights) != int(RarityMythic) {
		return fmt.Errorf("needs a weight for each of the %d rarities", RarityMythic)
	}
	total := 0
	for _, weight := range weights {
		if weight < 0 {
			return fmt.Errorf("has a negative rarity weight")
		}
		total += weight
	}
	if total == 0 {
		return fmt.Errorf("has no rarity weight above zero")
	}
	return nil
}

func (c *Catalog) loadGauntlets(read func(name string) ([]byte, error)) error {
	var raw struct {
		Version int `json:"version"`
		Event   struct {
			MaxRuns        int `json:"max_runs"`
			UnlockDuration int `json:"unlock_duration"`
			NodeEnergy     int `json:"node_energy"`
		} `json:"event"`
		GearWeights []int            `json:"gear_rarity_weights"`
		Maps        []rawGauntletMap `json:"maps"`
		LaterMaps   []rawGauntletMap `json:"later_maps"`
	}
	if err := decodeFile(read, GauntletsFile, &raw); err != nil {
		return err
	}
	if raw.Version != supportedGauntlets {
		return fmt.Errorf("%s version %d, want %d", GauntletsFile, raw.Version, supportedGauntlets)
	}
	if raw.Event.MaxRuns <= 0 || raw.Event.UnlockDuration <= 0 || raw.Event.NodeEnergy < 0 {
		return fmt.Errorf("%s needs a positive max_runs and unlock_duration", GauntletsFile)
	}
	if err := checkGauntletWeights(raw.GearWeights); err != nil {
		return fmt.Errorf("%s gear %w", GauntletsFile, err)
	}
	maps := append(raw.LaterMaps, raw.Maps...)
	if len(maps) == 0 || len(maps) > GauntletMaxMaps {
		return fmt.Errorf("%s has %d maps, want 1-%d", GauntletsFile, len(maps), GauntletMaxMaps)
	}
	gauntlets := Gauntlets{
		MaxRuns: raw.Event.MaxRuns, UnlockDuration: time.Duration(raw.Event.UnlockDuration) * time.Second,
		GearWeights: raw.GearWeights,
	}
	for _, entry := range maps {
		if _, listed := gauntlets.Map(entry.ID); listed || entry.ID == "" {
			return fmt.Errorf("%s lists map %q twice or without an id", GauntletsFile, entry.ID)
		}
		if entry.NodeEnergy == nil {
			entry.NodeEnergy = &raw.Event.NodeEnergy
		}
		parsed, err := c.parseGauntletMap(entry)
		if err != nil {
			return fmt.Errorf("%s %s: %w", GauntletsFile, entry.ID, err)
		}
		gauntlets.Maps = append(gauntlets.Maps, parsed)
	}
	c.Gauntlets = gauntlets
	return nil
}

func (c *Catalog) parseGauntletMap(raw rawGauntletMap) (GauntletMap, error) {
	m := GauntletMap{
		ID: raw.ID, NodeEnergy: *raw.NodeEnergy, GearChancePct: raw.GearChancePct, TomeChancePct: raw.TomeChancePct,
		HeroWeights: raw.HeroWeights,
	}
	if m.NodeEnergy < 0 {
		return m, fmt.Errorf("has a negative node_energy")
	}
	if len(raw.HeroWeights) == 0 || raw.HeroWeights[0].FromStep != 1 {
		return m, fmt.Errorf("needs hero weights from step 1")
	}
	for index, band := range raw.HeroWeights {
		if index > 0 && band.FromStep <= raw.HeroWeights[index-1].FromStep {
			return m, fmt.Errorf("hero weights are out of order at step %d", band.FromStep)
		}
		if err := checkGauntletWeights(band.Weights); err != nil {
			return m, fmt.Errorf("from step %d %w", band.FromStep, err)
		}
	}
	if len(raw.Nodes) == 0 || len(raw.Nodes) > GauntletMaxNodes {
		return m, fmt.Errorf("has %d nodes, want 1-%d", len(raw.Nodes), GauntletMaxNodes)
	}
	for index, entry := range raw.Nodes {
		step := index + 1
		node := GauntletNode{
			Gold: entry.Gold, XP: entry.XP, FirstClearXP: entry.FirstClearXP, FirstClear: entry.FirstClear,
		}
		if entry.Step != step || entry.Gold < 0 || entry.XP < 0 || entry.FirstClearXP < 0 {
			return m, fmt.Errorf("node %d is step %d or has negative pay", step, entry.Step)
		}
		if _, ok := c.Battle.GauntletRoster(raw.ID, step); !ok {
			return m, fmt.Errorf("step %d has no roster", step)
		}
		for _, id := range entry.Heroes {
			hero, ok := c.Hero(id)
			if !ok || !hero.Obtainable {
				return m, fmt.Errorf("step %d names unknown or unobtainable hero %s", step, id)
			}
			node.heroes[hero.Rarity] = append(node.heroes[hero.Rarity], id)
		}
		for _, id := range entry.Gear {
			gear, ok := c.GearIndex(id)
			if !ok {
				return m, fmt.Errorf("step %d names unknown gear %s", step, id)
			}
			node.addItem(PrizeGear, id, c.Gear[gear].Rarity)
		}
		for _, id := range entry.Runes {
			rune, ok := c.RuneByID(id)
			if !ok {
				return m, fmt.Errorf("step %d names unknown rune %s", step, id)
			}
			node.addItem(PrizeRune, id, rune.Rarity)
		}
		if len(entry.Heroes) == 0 || len(entry.Gear)+len(entry.Runes) == 0 {
			return m, fmt.Errorf("step %d needs hero and item drops", step)
		}
		for _, prize := range entry.FirstClear.Prizes {
			if prize.Count <= 0 {
				return m, fmt.Errorf("step %d has a first clear prize without a count", step)
			}
			if err := c.CheckPrize(prize); err != nil {
				return m, fmt.Errorf("step %d first clear: %w", step, err)
			}
		}
		m.Nodes = append(m.Nodes, node)
	}
	return m, nil
}
