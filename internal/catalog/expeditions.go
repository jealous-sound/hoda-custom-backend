package catalog

import (
	"fmt"
	"slices"
	"time"
)

const (
	ExpeditionsFile           = "expeditions.json"
	ExpeditionPartyCapacity   = 5
	ExpeditionSlotCapacity    = 5
	ExpeditionDailyCapacity   = 2
	ExpeditionWeeklyCapacity  = 6
	ExpeditionActiveCapacity  = ExpeditionSlotCapacity + ExpeditionDailyCapacity + ExpeditionWeeklyCapacity
	ExpeditionDropGear        = "gear"
	ExpeditionDropRune        = "rune"
	ExpeditionDropHero        = "hero"
	supportedExpeditions      = 1
	expeditionPercent         = 100
	expeditionRangeEndpoints  = 2
	expeditionEpochDayMonday  = 3
	expeditionDaysPerWeek     = 7
	expeditionSecondsPerDay   = 86400
	expeditionOverlappingRuns = 2
	expeditionNoPreviousStep  = ""
)

type ExpeditionKind int

const (
	ExpeditionClassic ExpeditionKind = iota
	ExpeditionStory
	ExpeditionDaily
	ExpeditionWeekly
	ExpeditionMythic
)

type ExpeditionTrait struct {
	Group   string
	Faction Faction
	Rarity  Rarity
	Giant   bool
	Count   int
}

func (t ExpeditionTrait) Matches(hero Hero, rarity Rarity) bool {
	switch {
	case t.Group != "":
		return slices.Contains(hero.Groups, t.Group)
	case t.Faction != 0:
		return !hero.Giant && hero.Factions&t.Faction != 0
	case t.Rarity != 0:
		return rarity >= t.Rarity
	}
	return t.Giant && hero.Giant
}

type ExpeditionDrop struct {
	Kind        string
	Chance      int
	MinRarity   int
	MaxRarity   int
	HeroWeights [RarityLegendary + 1]int
}

type Expedition struct {
	ID           string
	Kind         ExpeditionKind
	Chain        string
	Previous     string
	Level        int
	Duration     time.Duration
	Party        int
	Requirements []ExpeditionTrait
	Bonus        ExpeditionTrait
	Gold         [expeditionRangeEndpoints]int64
	Gems         [expeditionRangeEndpoints]int64
	HeroXP       int64
	Drops        []ExpeditionDrop
}

func (e Expedition) UsesSlot() bool {
	return e.Kind != ExpeditionDaily && e.Kind != ExpeditionWeekly
}

func (e Expedition) Periodic() bool {
	return !e.UsesSlot()
}

func (e Expedition) HeroDropLimit() int {
	heroes := 0
	for _, drop := range e.Drops {
		if drop.Kind == ExpeditionDropHero {
			heroes++
		}
	}
	return heroes
}

type ExpeditionRules struct {
	SlotLevels      []int
	GreatSuccessPct int64
	DailyPicks      int
	WeeklyPicks     int
	List            []Expedition
	Daily           []string
	Weekly          []string
	Chains          []string
	index           map[string]int
}

func ExpeditionDay(at int64) int64 {
	if at >= 0 {
		return at / expeditionSecondsPerDay
	}
	return (at+1)/expeditionSecondsPerDay - 1
}

func ExpeditionWeek(at int64) int64 {
	return (ExpeditionDay(at) + expeditionEpochDayMonday) / expeditionDaysPerWeek
}

func ExpeditionPeriod(kind ExpeditionKind, at int64) int64 {
	if kind == ExpeditionWeekly {
		return ExpeditionWeek(at)
	}
	return ExpeditionDay(at)
}

func rotation(pool []string, picks int, period int64) []string {
	if len(pool) == 0 || picks <= 0 {
		return nil
	}
	start := int((period*int64(picks))%int64(len(pool))+int64(len(pool))) % len(pool)
	offered := make([]string, 0, picks)
	for i := range picks {
		offered = append(offered, pool[(start+i)%len(pool)])
	}
	return offered
}

func (r ExpeditionRules) DailyOffer(at int64) []string {
	return rotation(r.Daily, r.DailyPicks, ExpeditionDay(at)+expeditionEpochDayMonday)
}

func (r ExpeditionRules) WeeklyOffer(at int64) []string {
	return rotation(r.Weekly, r.WeeklyPicks, ExpeditionWeek(at))
}

func (r ExpeditionRules) Offered(expedition Expedition, at int64) bool {
	switch expedition.Kind {
	case ExpeditionDaily:
		return slices.Contains(r.DailyOffer(at), expedition.ID)
	case ExpeditionWeekly:
		return slices.Contains(r.WeeklyOffer(at), expedition.ID)
	}
	return true
}

func (r ExpeditionRules) Slots(level int) int {
	slots := 0
	for _, unlock := range r.SlotLevels {
		if level >= unlock {
			slots++
		}
	}
	return slots
}

func (r ExpeditionRules) GreatSuccess(amount int64) int64 {
	return amount * (expeditionPercent + r.GreatSuccessPct) / expeditionPercent
}

func (c *Catalog) Expedition(id string) (Expedition, bool) {
	index, ok := c.Expeditions.index[id]
	if !ok {
		return Expedition{}, false
	}
	return c.Expeditions.List[index], true
}

type rawExpeditionTrait struct {
	Group   string `json:"group"`
	Faction string `json:"faction"`
	Rarity  string `json:"rarity"`
	Giant   bool   `json:"giant"`
	Count   int    `json:"count"`
}

type rawExpeditionDrop struct {
	Kind      string         `json:"kind"`
	Chance    int            `json:"chance"`
	MinRarity int            `json:"min_rarity"`
	MaxRarity int            `json:"max_rarity"`
	Weights   map[string]int `json:"weights"`
}

type rawExpedition struct {
	ID           string               `json:"id"`
	Level        int                  `json:"level"`
	Minutes      int                  `json:"minutes"`
	Party        int                  `json:"party"`
	Requirements []rawExpeditionTrait `json:"requirements"`
	Bonus        rawExpeditionTrait   `json:"bonus"`
	Gold         []int64              `json:"gold"`
	Gems         []int64              `json:"gems"`
	HeroXP       int64                `json:"hero_xp"`
	Drops        []rawExpeditionDrop  `json:"drops"`
	Chain        string               `json:"chain"`
}

func (c *Catalog) parseExpeditionTrait(raw rawExpeditionTrait) (ExpeditionTrait, error) {
	trait := ExpeditionTrait{Group: raw.Group, Giant: raw.Giant, Count: raw.Count}
	if raw.Faction != "" {
		trait.Faction = parseFactions(raw.Faction)
	}
	if raw.Rarity != "" {
		trait.Rarity = ParseRarity(raw.Rarity)
	}
	if raw.Count < 1 || raw.Count > ExpeditionPartyCapacity {
		return trait, fmt.Errorf("trait count %d", raw.Count)
	}
	matches := 0
	for _, hero := range c.Heroes {
		if heroSellable(hero) && trait.Matches(hero, hero.Rarity) {
			matches++
		}
	}
	if matches < raw.Count {
		return trait, fmt.Errorf("only %d heroes match %+v", matches, raw)
	}
	return trait, nil
}

func parseExpeditionDrop(raw rawExpeditionDrop) (ExpeditionDrop, error) {
	drop := ExpeditionDrop{Kind: raw.Kind, Chance: raw.Chance, MinRarity: raw.MinRarity, MaxRarity: raw.MaxRarity}
	if raw.Chance <= 0 || raw.Chance > expeditionPercent {
		return drop, fmt.Errorf("drop chance %d", raw.Chance)
	}
	switch raw.Kind {
	case ExpeditionDropGear, ExpeditionDropRune:
		if raw.MinRarity < 1 || raw.MaxRarity < raw.MinRarity {
			return drop, fmt.Errorf("%s rarities %d-%d", raw.Kind, raw.MinRarity, raw.MaxRarity)
		}
	case ExpeditionDropHero:
		total := 0
		for name, weight := range raw.Weights {
			rarity := ParseRarity(name)
			if rarityNames[name] == 0 || rarity > RarityLegendary || weight < 0 {
				return drop, fmt.Errorf("hero weight %s=%d", name, weight)
			}
			drop.HeroWeights[rarity] = weight
			total += weight
		}
		if total == 0 {
			return drop, fmt.Errorf("hero drop has no weights")
		}
	default:
		return drop, fmt.Errorf("drop kind %q", raw.Kind)
	}
	return drop, nil
}

func (c *Catalog) parseExpedition(raw rawExpedition) (Expedition, error) {
	expedition := Expedition{
		ID: raw.ID, Level: raw.Level, Duration: time.Duration(raw.Minutes) * time.Minute, Party: raw.Party,
		HeroXP: raw.HeroXP,
	}
	if raw.ID == "" || raw.Minutes <= 0 || raw.Party < 1 || raw.Party > ExpeditionPartyCapacity || raw.HeroXP < 0 {
		return expedition, fmt.Errorf("bad shape")
	}
	for name, values := range map[string][]int64{"gold": raw.Gold, "gems": raw.Gems} {
		if len(values) != expeditionRangeEndpoints || values[0] < 0 || values[1] < values[0] {
			return expedition, fmt.Errorf("%s range %v", name, values)
		}
	}
	expedition.Gold = [expeditionRangeEndpoints]int64(raw.Gold)
	expedition.Gems = [expeditionRangeEndpoints]int64(raw.Gems)
	var err error
	if expedition.Bonus, err = c.parseExpeditionTrait(raw.Bonus); err != nil {
		return expedition, fmt.Errorf("bonus: %w", err)
	}
	for _, rawTrait := range raw.Requirements {
		trait, err := c.parseExpeditionTrait(rawTrait)
		if err != nil {
			return expedition, fmt.Errorf("requirement: %w", err)
		}
		expedition.Requirements = append(expedition.Requirements, trait)
	}
	for _, rawDrop := range raw.Drops {
		drop, err := parseExpeditionDrop(rawDrop)
		if err != nil {
			return expedition, err
		}
		expedition.Drops = append(expedition.Drops, drop)
	}
	return expedition, nil
}

type rawExpeditionChain struct {
	ID string `json:"id"`
}

func (c *Catalog) addExpedition(raw rawExpedition, kind ExpeditionKind) error {
	expedition, err := c.parseExpedition(raw)
	if err != nil {
		return fmt.Errorf("%s expedition %q: %w", ExpeditionsFile, raw.ID, err)
	}
	if _, duplicate := c.Expeditions.index[expedition.ID]; duplicate {
		return fmt.Errorf("%s repeats expedition %s", ExpeditionsFile, expedition.ID)
	}
	expedition.Kind = kind
	c.Expeditions.index[expedition.ID] = len(c.Expeditions.List)
	c.Expeditions.List = append(c.Expeditions.List, expedition)
	return nil
}

func (c *Catalog) addStory(chains []rawExpeditionChain, story []rawExpedition) error {
	last := map[string]string{}
	for _, chain := range chains {
		if chain.ID == "" || slices.Contains(c.Expeditions.Chains, chain.ID) {
			return fmt.Errorf("%s chain %q is blank or repeated", ExpeditionsFile, chain.ID)
		}
		c.Expeditions.Chains = append(c.Expeditions.Chains, chain.ID)
		last[chain.ID] = expeditionNoPreviousStep
	}
	for _, raw := range story {
		previous, known := last[raw.Chain]
		if !known {
			return fmt.Errorf("%s story %q names unknown chain %q", ExpeditionsFile, raw.ID, raw.Chain)
		}
		if err := c.addExpedition(raw, ExpeditionStory); err != nil {
			return err
		}
		added := &c.Expeditions.List[len(c.Expeditions.List)-1]
		added.Chain, added.Previous = raw.Chain, previous
		last[raw.Chain] = raw.ID
	}
	for chain, tail := range last {
		if tail == expeditionNoPreviousStep {
			return fmt.Errorf("%s chain %q has no chapters", ExpeditionsFile, chain)
		}
	}
	return nil
}

func periodSeconds(kind ExpeditionKind) int64 {
	if kind == ExpeditionWeekly {
		return expeditionDaysPerWeek * expeditionSecondsPerDay
	}
	return expeditionSecondsPerDay
}

func (c *Catalog) addPeriodic(pool []rawExpedition, picks, capacity int, kind ExpeditionKind) ([]string, error) {
	if len(pool) > 0 && (picks < 1 || picks*expeditionOverlappingRuns > capacity || picks > len(pool)) {
		return nil, fmt.Errorf("%s offers %d of %d periodic expeditions", ExpeditionsFile, picks, len(pool))
	}
	ids := make([]string, 0, len(pool))
	for _, raw := range pool {
		if err := c.addExpedition(raw, kind); err != nil {
			return nil, err
		}
		if added := c.Expeditions.List[len(c.Expeditions.List)-1]; int64(added.Duration.Seconds()) > periodSeconds(kind) {
			return nil, fmt.Errorf("%s expedition %s outlasts its period", ExpeditionsFile, raw.ID)
		}
		ids = append(ids, raw.ID)
	}
	return ids, nil
}

func (c *Catalog) loadExpeditions(read func(name string) ([]byte, error)) error {
	var raw struct {
		Version         int                  `json:"version"`
		SlotLevels      []int                `json:"slot_levels"`
		GreatSuccessPct int64                `json:"great_success_pct"`
		DailyPicks      int                  `json:"daily_picks"`
		WeeklyPicks     int                  `json:"weekly_picks"`
		Expeditions     []rawExpedition      `json:"expeditions"`
		Chains          []rawExpeditionChain `json:"chains"`
		Story           []rawExpedition      `json:"story"`
		Daily           []rawExpedition      `json:"daily"`
		Weekly          []rawExpedition      `json:"weekly"`
		Mythic          []rawExpedition      `json:"mythic"`
	}
	if err := decodeFile(read, ExpeditionsFile, &raw); err != nil {
		return err
	}
	if raw.Version != supportedExpeditions {
		return fmt.Errorf("%s version %d, want %d", ExpeditionsFile, raw.Version, supportedExpeditions)
	}
	if len(raw.SlotLevels) == 0 || len(raw.SlotLevels) > ExpeditionSlotCapacity || raw.GreatSuccessPct < 0 {
		return fmt.Errorf("%s has %d slot levels", ExpeditionsFile, len(raw.SlotLevels))
	}
	c.Expeditions = ExpeditionRules{
		SlotLevels: raw.SlotLevels, GreatSuccessPct: raw.GreatSuccessPct, DailyPicks: raw.DailyPicks,
		WeeklyPicks: raw.WeeklyPicks, index: map[string]int{},
	}
	for _, entry := range raw.Expeditions {
		if err := c.addExpedition(entry, ExpeditionClassic); err != nil {
			return err
		}
	}
	if err := c.addStory(raw.Chains, raw.Story); err != nil {
		return err
	}
	var err error
	if c.Expeditions.Daily, err = c.addPeriodic(raw.Daily, raw.DailyPicks, ExpeditionDailyCapacity,
		ExpeditionDaily); err != nil {
		return err
	}
	if c.Expeditions.Weekly, err = c.addPeriodic(raw.Weekly, raw.WeeklyPicks, ExpeditionWeeklyCapacity,
		ExpeditionWeekly); err != nil {
		return err
	}
	for _, entry := range raw.Mythic {
		if err := c.addExpedition(entry, ExpeditionMythic); err != nil {
			return err
		}
	}
	return nil
}
