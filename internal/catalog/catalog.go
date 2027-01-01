package catalog

import (
	"embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
)

//go:embed data/*.json
var embedded embed.FS

type Rarity int

const (
	RarityCommon Rarity = iota + 1
	RarityUncommon
	RarityRare
	RarityEpic
	RarityLegendary
	RarityMythic
)

var rarityNames = map[string]Rarity{
	"Common":    RarityCommon,
	"Uncommon":  RarityUncommon,
	"Rare":      RarityRare,
	"Epic":      RarityEpic,
	"Legendary": RarityLegendary,
	"Mythic":    RarityMythic,
}

func ParseRarity(name string) Rarity {
	if rarity, ok := rarityNames[name]; ok {
		return rarity
	}
	return RarityCommon
}

type PackKind string

const (
	KindHero PackKind = "hero"
	KindRune PackKind = "rune"
	KindGear PackKind = "gear"
)

type Currency string

const (
	CurrencyGold    Currency = "gold"
	CurrencyGems    Currency = "gems"
	CurrencyVoucher Currency = "voucher"
)

const (
	StoreCounterCount   = 4
	VoucherCapacity     = 16
	HeroWeightTotal     = 10000
	LegendaryStarMin    = 1
	LegendaryStarMax    = 3
	StarGuaranteeLowest = 2
	maxHeroesPerPack    = 10
	runePackSlotLimit   = 3
	gearPackItemLimit   = 5
	neverSoldHeroMark   = "BANNER"
	wispHeroMark        = "WISP"
	defaultPoolExcluded = wispHeroMark
	defaultRewardPool   = ""
	overchargedRuneMark = "-6-"
	specialRuneMark     = "Special"
)

type Offer struct {
	Currency Currency
	Price    int
	Voucher  int
}

type RuneSlot struct {
	Families  []string
	MinRarity int
	MaxRarity int
}

type Schedule struct {
	StartMonthDay int
	EndMonthDay   int
}

type Rotation struct {
	Group string
	Index int
	Count int
}

type Pack struct {
	ID           string
	Kind         PackKind
	Paid         *Offer
	Voucher      int
	TutorialOnly bool
	Schedule     *Schedule
	Rotation     *Rotation

	OpenedCounter       int
	HeroCount           int
	MinimumRarity       Rarity
	GuaranteedLegendary int
	GuaranteedEpic      int
	GuaranteedRare      int
	FixedHeroes         []string
	PoolTag             string
	UniqueHeroes        bool
	LegendaryPityPacks  int
	Weights             [RarityLegendary + 1]int
	RuneChancePct       int
	RuneCount           int
	RuneMinRarity       int
	RuneMaxRarity       int
	GearChancePct       int
	GearMinRarity       int
	GearMaxRarity       int

	Slots []RuneSlot

	GearCount            int
	GearGuaranteedRarity int
	GearWeights          GearWeights
	TomeChancePct        int

	LegendaryStarWeights       [LegendaryStarMax + 1]int
	LegendaryNoDupeAcrossStars bool
	StarGuaranteePacks         [LegendaryStarMax + 1]int
}

type Hero struct {
	ID          string
	Rarity      Rarity
	Stars       int
	Obtainable  bool
	InitialTier string
	Name        string
	Factions    Faction
	Groups      []string
	Giant       bool
	MaxTier     int
	Tiers       [TierCount]HeroTier
	Consume     *ConsumeProfile
	RewardPool  string
}

type Rune struct {
	ID              string
	Family          string
	Rarity          int
	DurationMinutes int
	CraftTo         string
	GoldPct         int
	XPPct           int
}

func (r Rune) Rollable() bool {
	return r.DurationMinutes > 0 && !strings.Contains(r.ID, overchargedRuneMark) &&
		!strings.Contains(r.ID, specialRuneMark)
}

type Gear struct {
	ID     string
	Rarity int
}

type ScriptedPack struct {
	Heroes []string
	Rune   string
}

type Catalog struct {
	Packs        []Pack
	Vouchers     []string
	RotationDays int
	Heroes       []Hero
	Runes        []Rune
	Gear         []Gear
	Scripted     map[string]ScriptedPack

	Campaign         []CampaignMap
	Nexus            []NexusEvent
	Pvp              PvpRules
	Missions         []Mission
	Tutorial         TutorialRewards
	GearSellGold     []int
	GearPrestigeGems int
	Fortify          FortifyRules
	Expeditions      ExpeditionRules
	TimedQuests      TimedQuestRules
	ClassicLevels    ClassicLevels
	Renown           RenownRules
	Vault            VaultRules
	NewsClaims       []NewsClaim
	ChallengeDrops   ChallengeDrops
	GuildBoss        GuildBossRules
	Gauntlets        Gauntlets
	Battle           *battle.Data

	packIndex    map[string]int
	missionIndex map[string]int
	gearIndex    map[string]int
	heroIndex    map[string]int
	runeIndex    map[string]int
	rarityPool   [RarityLegendary + 1][]int
	wispPool     [RarityMythic + 1][]int
	heroPools    map[string]*[RarityMythic + 1][]int
}

func (p *Pack) PityCounter() string {
	if p.Rotation != nil {
		return p.Rotation.Group
	}
	return p.ID
}

func (p *Pack) RollsOpenLegendary() bool {
	return p.PoolTag == "" && (p.Weights[RarityLegendary] > 0 || p.GuaranteedLegendary > 0)
}

func (p *Pack) GuaranteedSlots() int {
	return len(p.FixedHeroes) + p.GuaranteedLegendary + p.GuaranteedEpic + p.GuaranteedRare
}

func (p *Pack) GearItemGuaranteed(item int) bool {
	return p.GearGuaranteedRarity > 0 && item == p.GearCount-1
}

func (p *Pack) GearItemMinRarity(item int) int {
	if p.GearItemGuaranteed(item) {
		return p.GearGuaranteedRarity
	}
	return p.GearMinRarity
}

func (p *Pack) GearItemWeights(item int) GearWeights {
	return p.GearWeights.from(p.GearItemMinRarity(item))
}

func (p *Pack) PitySlot() int {
	return p.GuaranteedLegendary + p.GuaranteedEpic + p.GuaranteedRare
}

func (p *Pack) StarWeightFrom(lowestStars int) int {
	total := 0
	for stars := lowestStars; stars <= LegendaryStarMax; stars++ {
		total += p.LegendaryStarWeights[stars]
	}
	return total
}

func (p *Pack) HasStarGuarantees() bool {
	for stars := StarGuaranteeLowest; stars <= LegendaryStarMax; stars++ {
		if p.StarGuaranteePacks[stars] > 0 {
			return true
		}
	}
	return false
}

func (c *Catalog) Pack(id string) (*Pack, bool) {
	index, ok := c.packIndex[id]
	if !ok {
		return nil, false
	}
	return &c.Packs[index], true
}

func (c *Catalog) Hero(id string) (Hero, bool) {
	index, ok := c.heroIndex[id]
	if !ok {
		return Hero{}, false
	}
	return c.Heroes[index], true
}

func (c *Catalog) HeroIndex(id string) (int, bool) {
	index, ok := c.heroIndex[id]
	return index, ok
}

func (c *Catalog) RuneKnown(id string) bool {
	_, ok := c.runeIndex[id]
	return ok
}

func (c *Catalog) LegendaryStarCount(stars int) int {
	count := 0
	for _, index := range c.rarityPool[RarityLegendary] {
		if c.Heroes[index].Stars == stars {
			count++
		}
	}
	return count
}

func (c *Catalog) RarityPool(rarity Rarity) []int {
	if rarity < RarityCommon || rarity > RarityLegendary {
		return nil
	}
	return c.rarityPool[rarity]
}

func (c *Catalog) NexusRewardPool(rarity Rarity, factions Faction) []int {
	if rarity >= RarityLegendary {
		return nil
	}
	if factions == AnyFaction {
		return c.RarityPool(rarity)
	}
	var pool []int
	for _, index := range c.RarityPool(rarity) {
		if c.Heroes[index].Factions&factions != 0 {
			pool = append(pool, index)
		}
	}
	return pool
}

func (c *Catalog) NexusHighestRewardPool(event *NexusEvent, rolled Rarity) []int {
	for rarity := rolled; rarity >= RarityCommon; rarity-- {
		if pool := c.NexusEventRewardPool(event, rarity); len(pool) > 0 {
			return pool
		}
	}
	return nil
}

func (c *Catalog) NexusEventRewardPool(event *NexusEvent, rarity Rarity) []int {
	if event == nil {
		return c.NexusRewardPool(rarity, AnyFaction)
	}
	if len(event.RewardHeroes) > 0 {
		var pool []int
		for _, index := range event.RewardHeroes {
			if c.Heroes[index].Rarity == rarity {
				pool = append(pool, index)
			}
		}
		return pool
	}
	if event.RewardsWisps || event.RewardHeroPool != "" {
		if rarity < RarityCommon || rarity > RarityMythic {
			return nil
		}
		if event.RewardsWisps {
			return c.wispPool[rarity]
		}
		return c.heroPools[event.RewardHeroPool][rarity]
	}
	return c.NexusRewardPool(rarity, event.RewardFactions)
}

func (c *Catalog) hasHeroPool(name string) bool {
	_, ok := c.heroPools[name]
	return ok
}

func (c *Catalog) TaggedPool(tag string, rarity Rarity) []int {
	var pool []int
	for index, hero := range c.Heroes {
		if heroSellable(hero) && strings.Contains(hero.ID, tag) && hero.Rarity == rarity {
			pool = append(pool, index)
		}
	}
	return pool
}

func heroSellable(hero Hero) bool {
	return hero.Obtainable && !strings.Contains(hero.ID, neverSoldHeroMark) &&
		hero.Rarity >= RarityCommon && hero.Rarity <= RarityLegendary
}

func heroInRewardPool(hero Hero, pool string) bool {
	return heroSellable(hero) && hero.RewardPool == pool
}

func heroInDefaultPool(hero Hero) bool {
	return heroInRewardPool(hero, defaultRewardPool) && !strings.Contains(hero.ID, defaultPoolExcluded)
}

var defaultCatalog *Catalog

func Default() (*Catalog, error) {
	if defaultCatalog != nil {
		return defaultCatalog, nil
	}
	loaded, err := Load(func(name string) ([]byte, error) { return embedded.ReadFile("data/" + name) })
	if err != nil {
		return nil, err
	}
	defaultCatalog = loaded
	return loaded, nil
}

type rawOffer struct {
	Currency string `json:"currency"`
	Price    int    `json:"price"`
	Voucher  string `json:"voucher"`
}

type rawPack struct {
	ID           string     `json:"id"`
	Kind         string     `json:"kind"`
	Offers       []rawOffer `json:"offers"`
	TutorialOnly bool       `json:"tutorial_only"`
	Schedule     *struct {
		Start string `json:"start"`
		End   string `json:"end"`
	} `json:"schedule"`
	Rotation *struct {
		Group string `json:"group"`
		Index int    `json:"index"`
	} `json:"rotation"`
	OpenedCounter       int            `json:"opened_counter"`
	HeroCount           int            `json:"hero_count"`
	MinimumRarity       string         `json:"minimum_rarity"`
	GuaranteedLegendary int            `json:"guaranteed_legendary"`
	GuaranteedEpic      int            `json:"guaranteed_epic"`
	GuaranteedRare      int            `json:"guaranteed_rare"`
	FixedHeroes         []string       `json:"fixed_heroes"`
	PoolTag             string         `json:"pool_tag"`
	UniqueHeroes        bool           `json:"unique_heroes"`
	LegendaryPityPacks  int            `json:"legendary_pity_packs"`
	Weights             map[string]int `json:"weights"`
	RuneChancePct       int            `json:"rune_chance_pct"`
	RuneCount           int            `json:"rune_count"`
	RuneMinRarity       int            `json:"rune_min_rarity"`
	RuneMaxRarity       int            `json:"rune_max_rarity"`
	GearChancePct       int            `json:"gear_chance_pct"`
	GearMinRarity       int            `json:"gear_min_rarity"`
	GearMaxRarity       int            `json:"gear_max_rarity"`
	Slots               []struct {
		Families  []string `json:"families"`
		MinRarity int      `json:"min_rarity"`
		MaxRarity int      `json:"max_rarity"`
	} `json:"slots"`
	Count            int `json:"count"`
	MinRarity        int `json:"min_rarity"`
	MaxRarity        int `json:"max_rarity"`
	GuaranteedRarity int `json:"guaranteed_rarity"`
	TomeChancePct    int `json:"tome_chance_pct"`

	RarityWeights map[string]int `json:"rarity_weights"`

	LegendaryStarWeights       map[string]int `json:"legendary_star_weights"`
	LegendaryNoDupeAcrossStars bool           `json:"legendary_no_dupe_across_stars"`
	LegendaryStarGuarantees    map[string]int `json:"legendary_star_guarantees"`
}

type rawStore struct {
	Version   int `json:"version"`
	FlashDays int `json:"flash_days"`
	Vouchers  []struct {
		ID string `json:"id"`
	} `json:"vouchers"`
	Packs []rawPack `json:"packs"`
}

type rawHeroPool struct {
	Version int `json:"version"`
	Heroes  []struct {
		ID          string         `json:"id"`
		Rarity      string         `json:"rarity"`
		Stars       int            `json:"stars"`
		Obtainable  bool           `json:"obtainable"`
		InitialTier string         `json:"initial_tier"`
		Name        string         `json:"name"`
		Faction     string         `json:"faction"`
		Groups      []string       `json:"groups"`
		Giant       bool           `json:"giant"`
		MaxTier     string         `json:"max_tier"`
		TierLevels  map[string]int `json:"tier_levels"`
		RewardPool  string         `json:"reward_pool"`
	} `json:"heroes"`
}

type rawRunes struct {
	Runes []struct {
		ID              string `json:"id"`
		Family          string `json:"family"`
		Rarity          int    `json:"rarity"`
		DurationMinutes int    `json:"duration_minutes"`
	} `json:"runes"`
}

type rawGear struct {
	Items []struct {
		ID     string `json:"id"`
		Rarity int    `json:"rarity"`
	} `json:"items"`
}

type rawTutorial struct {
	Packs map[string]struct {
		Heroes []string `json:"heroes"`
		Rune   string   `json:"rune"`
	} `json:"packs"`
}

const supportedStoreVersion = 3

func Load(read func(name string) ([]byte, error)) (*Catalog, error) {
	var store rawStore
	var heroes rawHeroPool
	var runes rawRunes
	var gear rawGear
	var tutorial rawTutorial
	for name, target := range map[string]any{
		"store_packs.json":      &store,
		"hero_pool.json":        &heroes,
		"runes.json":            &runes,
		"gear.json":             &gear,
		"tutorial_rewards.json": &tutorial,
	} {
		data, err := read(name)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		if err := json.Unmarshal(data, target); err != nil {
			return nil, fmt.Errorf("decode %s: %w", name, err)
		}
	}
	if store.Version != supportedStoreVersion {
		return nil, fmt.Errorf("store_packs.json version %d, want %d", store.Version, supportedStoreVersion)
	}
	c := &Catalog{
		RotationDays: store.FlashDays,
		Scripted:     map[string]ScriptedPack{},
		packIndex:    map[string]int{},
		heroIndex:    map[string]int{},
		runeIndex:    map[string]int{},
		heroPools:    map[string]*[RarityMythic + 1][]int{},
	}
	if heroes.Version != supportedHeroPool {
		return nil, fmt.Errorf("hero_pool.json version %d, want %d", heroes.Version, supportedHeroPool)
	}
	for _, raw := range heroes.Heroes {
		maxTier, known := TierIndex(raw.MaxTier)
		if _, initialKnown := TierIndex(raw.InitialTier); !known || !initialKnown {
			return nil, fmt.Errorf("hero %s has tiers %q to %q", raw.ID, raw.InitialTier, raw.MaxTier)
		}
		hero := Hero{
			ID: raw.ID, Rarity: ParseRarity(raw.Rarity), Stars: raw.Stars, Obtainable: raw.Obtainable,
			InitialTier: raw.InitialTier, Name: raw.Name, Factions: parseFactions(raw.Faction), Groups: raw.Groups,
			Giant: raw.Giant, MaxTier: maxTier, RewardPool: raw.RewardPool,
		}
		for name, level := range raw.TierLevels {
			tier, ok := TierIndex(name)
			if !ok {
				return nil, fmt.Errorf("hero %s has no tier %q", raw.ID, name)
			}
			hero.Tiers[tier] = HeroTier{Present: true, MaxLevel: level}
		}
		c.heroIndex[hero.ID] = len(c.Heroes)
		c.Heroes = append(c.Heroes, hero)
	}
	for index, hero := range c.Heroes {
		if heroSellable(hero) && strings.Contains(hero.ID, wispHeroMark) {
			c.wispPool[hero.Rarity] = append(c.wispPool[hero.Rarity], index)
		}
		if hero.RewardPool != defaultRewardPool && heroInRewardPool(hero, hero.RewardPool) {
			if c.heroPools[hero.RewardPool] == nil {
				c.heroPools[hero.RewardPool] = &[RarityMythic + 1][]int{}
			}
			pool := c.heroPools[hero.RewardPool]
			pool[hero.Rarity] = append(pool[hero.Rarity], index)
		}
		if !heroInDefaultPool(hero) {
			continue
		}
		c.rarityPool[hero.Rarity] = append(c.rarityPool[hero.Rarity], index)
	}
	for _, index := range c.rarityPool[RarityLegendary] {
		if stars := c.Heroes[index].Stars; stars < 1 || stars > LegendaryStarMax {
			return nil, fmt.Errorf("hero %s is Legendary with %d stars, want 1 to %d", c.Heroes[index].ID, stars,
				LegendaryStarMax)
		}
	}
	for _, rune := range runes.Runes {
		c.runeIndex[rune.ID] = len(c.Runes)
		c.Runes = append(c.Runes, Rune{
			ID: rune.ID, Family: rune.Family, Rarity: rune.Rarity, DurationMinutes: rune.DurationMinutes,
		})
	}
	for _, item := range gear.Items {
		c.Gear = append(c.Gear, Gear{ID: item.ID, Rarity: item.Rarity})
	}
	if len(store.Vouchers) > VoucherCapacity {
		return nil, fmt.Errorf("%d vouchers, capacity is %d", len(store.Vouchers), VoucherCapacity)
	}
	voucherIndex := map[string]int{}
	for index, voucher := range store.Vouchers {
		voucherIndex[voucher.ID] = index
		c.Vouchers = append(c.Vouchers, voucher.ID)
	}
	for _, raw := range store.Packs {
		pack, err := c.parsePack(raw, voucherIndex)
		if err != nil {
			return nil, fmt.Errorf("pack %s: %w", raw.ID, err)
		}
		c.packIndex[pack.ID] = len(c.Packs)
		c.Packs = append(c.Packs, pack)
	}
	rotationSizes := map[string]int{}
	for _, pack := range c.Packs {
		if pack.Rotation != nil {
			rotationSizes[pack.Rotation.Group]++
		}
	}
	for _, pack := range c.Packs {
		if pack.Rotation != nil {
			pack.Rotation.Count = rotationSizes[pack.Rotation.Group]
		}
	}
	for id, scripted := range tutorial.Packs {
		for _, hero := range scripted.Heroes {
			if _, ok := c.heroIndex[hero]; !ok {
				return nil, fmt.Errorf("tutorial pack %s names unknown hero %s", id, hero)
			}
		}
		if scripted.Rune != "" && !c.RuneKnown(scripted.Rune) {
			return nil, fmt.Errorf("tutorial pack %s names unknown rune %s", id, scripted.Rune)
		}
		c.Scripted[id] = ScriptedPack{Heroes: scripted.Heroes, Rune: scripted.Rune}
	}
	for _, rarity := range []Rarity{RarityCommon, RarityUncommon, RarityRare, RarityEpic, RarityLegendary} {
		if len(c.rarityPool[rarity]) == 0 {
			return nil, fmt.Errorf("no obtainable heroes of rarity %d", rarity)
		}
	}
	if err := c.loadConsumeTables(read); err != nil {
		return nil, err
	}
	if err := c.loadFortifyRules(read); err != nil {
		return nil, err
	}
	if err := c.loadRules(read); err != nil {
		return nil, err
	}
	if err := c.loadChallengeDrops(read); err != nil {
		return nil, err
	}
	if err := c.loadExpeditions(read); err != nil {
		return nil, err
	}
	if err := c.loadTimedQuests(read); err != nil {
		return nil, err
	}
	if err := c.loadClassicLevels(read); err != nil {
		return nil, err
	}
	if err := c.loadRenown(read); err != nil {
		return nil, err
	}
	if err := c.loadVault(read); err != nil {
		return nil, err
	}
	if err := c.loadNewsClaims(read); err != nil {
		return nil, err
	}
	battleData, err := battle.Load(read)
	if err != nil {
		return nil, err
	}
	c.Battle = battleData
	if err := c.loadGuildBoss(read); err != nil {
		return nil, err
	}
	if err := c.loadGauntlets(read); err != nil {
		return nil, err
	}
	return c, nil
}

func parseMonthDay(text string) (int, error) {
	var month, day int
	if _, err := fmt.Sscanf(text, "%d-%d", &month, &day); err != nil {
		return 0, fmt.Errorf("bad month-day %q", text)
	}
	return month*100 + day, nil
}

func (c *Catalog) parsePack(raw rawPack, voucherIndex map[string]int) (Pack, error) {
	pack := Pack{
		ID:           raw.ID,
		Kind:         PackKind(raw.Kind),
		Voucher:      -1,
		TutorialOnly: raw.TutorialOnly,
	}
	if pack.Kind == "" {
		pack.Kind = KindHero
	}
	for _, offer := range raw.Offers {
		if Currency(offer.Currency) == CurrencyVoucher {
			index, ok := voucherIndex[offer.Voucher]
			if !ok {
				return pack, fmt.Errorf("unknown voucher %s", offer.Voucher)
			}
			pack.Voucher = index
			continue
		}
		currency := Currency(offer.Currency)
		if currency != CurrencyGems {
			currency = CurrencyGold
		}
		pack.Paid = &Offer{Currency: currency, Price: offer.Price, Voucher: -1}
	}
	if pack.Paid == nil && pack.Voucher < 0 {
		return pack, fmt.Errorf("no offer")
	}
	if raw.Schedule != nil {
		start, err := parseMonthDay(raw.Schedule.Start)
		if err != nil {
			return pack, err
		}
		end, err := parseMonthDay(raw.Schedule.End)
		if err != nil {
			return pack, err
		}
		pack.Schedule = &Schedule{StartMonthDay: start, EndMonthDay: end}
	}
	if raw.Rotation != nil {
		pack.Rotation = &Rotation{Group: raw.Rotation.Group, Index: raw.Rotation.Index}
	}
	switch pack.Kind {
	case KindHero:
		return pack, c.parseHeroContents(&pack, raw)
	case KindRune:
		for _, slot := range raw.Slots {
			pack.Slots = append(pack.Slots, RuneSlot{
				Families: slot.Families, MinRarity: slot.MinRarity, MaxRarity: slot.MaxRarity,
			})
		}
		if len(pack.Slots) == 0 || len(pack.Slots) > runePackSlotLimit {
			return pack, fmt.Errorf("rune pack needs 1-%d slots", runePackSlotLimit)
		}
		return pack, nil
	case KindGear:
		pack.GearCount = raw.Count
		pack.GearMinRarity = raw.MinRarity
		pack.GearMaxRarity = raw.MaxRarity
		pack.GearGuaranteedRarity = raw.GuaranteedRarity
		pack.TomeChancePct = raw.TomeChancePct
		if pack.GearCount <= 0 || pack.GearCount > gearPackItemLimit || pack.GearMinRarity > pack.GearMaxRarity {
			return pack, fmt.Errorf("invalid gear pack contents")
		}
		if pack.GearGuaranteedRarity != 0 &&
			(pack.GearGuaranteedRarity < pack.GearMinRarity || pack.GearGuaranteedRarity > pack.GearMaxRarity) {
			return pack, fmt.Errorf("gear pack guarantee is outside the rarities it rolls")
		}
		weights, err := parseGearWeights(raw)
		if err != nil {
			return pack, err
		}
		pack.GearWeights = weights
		if pack.GearItemWeights(pack.GearCount-1).Total() == 0 {
			return pack, fmt.Errorf("gear pack weights leave its last item nothing to roll")
		}
		return pack, nil
	default:
		return pack, fmt.Errorf("unknown kind %s", raw.Kind)
	}
}

func (c *Catalog) parseHeroContents(pack *Pack, raw rawPack) error {
	pack.OpenedCounter = raw.OpenedCounter
	pack.HeroCount = raw.HeroCount
	pack.MinimumRarity = ParseRarity(raw.MinimumRarity)
	pack.GuaranteedLegendary = raw.GuaranteedLegendary
	pack.GuaranteedEpic = raw.GuaranteedEpic
	pack.GuaranteedRare = raw.GuaranteedRare
	pack.FixedHeroes = raw.FixedHeroes
	pack.PoolTag = raw.PoolTag
	pack.UniqueHeroes = raw.UniqueHeroes
	pack.LegendaryPityPacks = raw.LegendaryPityPacks
	pack.RuneChancePct = raw.RuneChancePct
	pack.RuneCount = raw.RuneCount
	pack.RuneMinRarity = raw.RuneMinRarity
	pack.RuneMaxRarity = raw.RuneMaxRarity
	pack.GearChancePct = raw.GearChancePct
	pack.GearMinRarity = raw.GearMinRarity
	pack.GearMaxRarity = raw.GearMaxRarity
	total := 0
	for name, rarity := range rarityNames {
		if rarity > RarityLegendary {
			continue
		}
		pack.Weights[rarity] = raw.Weights[name]
		total += raw.Weights[name]
	}
	guaranteed := pack.GuaranteedSlots()
	if pack.HeroCount <= 0 || pack.HeroCount > maxHeroesPerPack || guaranteed > pack.HeroCount ||
		pack.OpenedCounter < 0 || pack.OpenedCounter >= StoreCounterCount || total != HeroWeightTotal ||
		pack.LegendaryPityPacks < 0 {
		return fmt.Errorf("invalid hero pack contents")
	}
	if pack.LegendaryPityPacks > 0 && (guaranteed == pack.HeroCount || pack.Weights[RarityLegendary] == 0) {
		return fmt.Errorf("a Legendary pity needs a rolled slot that can be Legendary")
	}
	for _, id := range pack.FixedHeroes {
		if _, ok := c.heroIndex[id]; !ok {
			return fmt.Errorf("fixed hero %s is not in the hero pool", id)
		}
	}
	return c.parseLegendaryStars(pack, raw)
}

func (c *Catalog) parseLegendaryStars(pack *Pack, raw rawPack) error {
	pack.LegendaryNoDupeAcrossStars = raw.LegendaryNoDupeAcrossStars
	total := 0
	for name, weight := range raw.LegendaryStarWeights {
		stars, err := strconv.Atoi(name)
		if err != nil || stars < 1 || stars > LegendaryStarMax || weight < 0 {
			return fmt.Errorf("invalid star weight %q: %d", name, weight)
		}
		if weight > 0 && c.LegendaryStarCount(stars) == 0 {
			return fmt.Errorf("weights %d-star Legendaries but the pool has none", stars)
		}
		pack.LegendaryStarWeights[stars] = weight
		total += weight
	}
	if pack.RollsOpenLegendary() && total != HeroWeightTotal {
		return fmt.Errorf("star weights total %d, want %d", total, HeroWeightTotal)
	}
	if !pack.RollsOpenLegendary() && total != 0 {
		return fmt.Errorf("star weights on a pack that rolls no open Legendary")
	}
	return parseStarGuarantees(pack, raw)
}

func parseStarGuarantees(pack *Pack, raw rawPack) error {
	for name, every := range raw.LegendaryStarGuarantees {
		lowest, err := strconv.Atoi(name)
		if err != nil || lowest < StarGuaranteeLowest || lowest > LegendaryStarMax || every < 0 {
			return fmt.Errorf("invalid star guarantee %q: %d", name, every)
		}
		if every > 0 && (pack.LegendaryPityPacks <= 0 || pack.StarWeightFrom(lowest) <= 0) {
			return fmt.Errorf("a %d-star guarantee needs a Legendary pity slot and a star weight to roll", lowest)
		}
		pack.StarGuaranteePacks[lowest] = every
	}
	return nil
}
