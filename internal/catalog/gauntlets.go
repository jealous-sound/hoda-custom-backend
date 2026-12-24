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

type gauntletLoot [RarityMythic + 1][]string

type GauntletNode struct {
	Gold         int
	XP           int
	FirstClearXP int
	FirstClear   PvpReward
	heroes       gauntletLoot
	gear         gauntletLoot
}

type GauntletMap struct {
	ID            string
	GearChancePct int
	TomeChancePct int
	HeroWeights   []GauntletWeights
	Nodes         []GauntletNode
}

type Gauntlets struct {
	MaxRuns        int
	UnlockDuration time.Duration
	NodeEnergy     int
	GearWeights    []int
	Maps           []GauntletMap
}

type GauntletDrops struct {
	Hero string
	Gear string
	Tome bool
}

type rawGauntletMap struct {
	ID            string            `json:"id"`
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

func (l *gauntletLoot) nearestRarity(rolled Rarity) Rarity {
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

func (l *gauntletLoot) pick(weights []int, below func(int) int) string {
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

func (g *Gauntlets) Roll(m *GauntletMap, step int, below func(int) int) GauntletDrops {
	node := &m.Nodes[step-1]
	drops := GauntletDrops{Hero: node.heroes.pick(m.weightsAt(step), below)}
	if below(gauntletPercent) < m.GearChancePct {
		drops.Gear = node.gear.pick(g.GearWeights, below)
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
	if len(raw.Maps) == 0 || len(raw.Maps) > GauntletMaxMaps {
		return fmt.Errorf("%s has %d maps, want 1-%d", GauntletsFile, len(raw.Maps), GauntletMaxMaps)
	}
	gauntlets := Gauntlets{
		MaxRuns: raw.Event.MaxRuns, UnlockDuration: time.Duration(raw.Event.UnlockDuration) * time.Second,
		NodeEnergy: raw.Event.NodeEnergy, GearWeights: raw.GearWeights,
	}
	for _, entry := range raw.Maps {
		if _, listed := gauntlets.Map(entry.ID); listed || entry.ID == "" {
			return fmt.Errorf("%s lists map %q twice or without an id", GauntletsFile, entry.ID)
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
		ID: raw.ID, GearChancePct: raw.GearChancePct, TomeChancePct: raw.TomeChancePct, HeroWeights: raw.HeroWeights,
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
			rarity := c.Gear[gear].Rarity
			node.gear[rarity] = append(node.gear[rarity], id)
		}
		if len(entry.Heroes) == 0 || len(entry.Gear) == 0 {
			return m, fmt.Errorf("step %d needs hero and gear drops", step)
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
