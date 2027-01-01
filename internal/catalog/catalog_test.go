package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func mustDefault(t *testing.T) *Catalog {
	t.Helper()
	c, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestEmbeddedCatalogLoads(t *testing.T) {
	c := mustDefault(t)
	for _, id := range []string{"recruit", "champion", "speed_kills", "warrior", "tutorial_consume"} {
		if _, ok := c.Pack(id); !ok {
			t.Errorf("pack %s missing", id)
		}
	}
	champion, _ := c.Pack("champion")
	if champion.Paid == nil || champion.Paid.Currency != CurrencyGems || champion.Paid.Price != 30 {
		t.Errorf("champion paid offer = %+v", champion.Paid)
	}
	if champion.Voucher < 0 || c.Vouchers[champion.Voucher] != "champion" {
		t.Errorf("champion voucher = %d", champion.Voucher)
	}
	if c.RotationDays == 0 {
		t.Error("no rotation period")
	}
}

func TestDefaultPoolSkipsWispsAndBanners(t *testing.T) {
	c := mustDefault(t)
	for rarity := RarityCommon; rarity <= RarityLegendary; rarity++ {
		for _, index := range c.RarityPool(rarity) {
			hero := c.Heroes[index]
			if !hero.Obtainable || hero.Rarity != rarity || bytes.Contains([]byte(hero.ID), []byte("WISP")) ||
				bytes.Contains([]byte(hero.ID), []byte("BANNER")) {
				t.Fatalf("%s should not be in the %d pool", hero.ID, rarity)
			}
		}
	}
	if len(c.TaggedPool("WISP", RarityCommon))+len(c.TaggedPool("WISP", RarityUncommon)) == 0 {
		t.Error("no wisps for the wisp packs")
	}
}

func TestSchedulesUseUTCAndWrapTheYear(t *testing.T) {
	c := mustDefault(t)
	wintersend, _ := c.Pack("wintersend")
	for _, day := range []string{"2026-12-10", "2026-12-31", "2027-01-15"} {
		at, _ := time.Parse("2006-01-02", day)
		if !c.PackOnSale(wintersend, at) {
			t.Errorf("wintersend should be on sale on %s", day)
		}
	}
	off, _ := time.Parse("2006-01-02", "2027-01-16")
	if c.PackOnSale(wintersend, off) {
		t.Error("wintersend should be off sale on 2027-01-16")
	}
}

func TestASaleOverNewYearIsOneSaleWindow(t *testing.T) {
	c := mustDefault(t)
	wintersend, _ := c.Pack("wintersend")
	window := func(day string) int64 {
		at, _ := time.Parse("2006-01-02", day)
		return c.SaleWindow(wintersend, at)
	}
	if window("2026-12-20") != window("2027-01-10") {
		t.Error("the wintersend sale running over new year counts as two sales")
	}
	if window("2027-01-10") == window("2027-12-11") {
		t.Error("next winter's wintersend sale counts as this winter's")
	}
}

func TestFlashPacksRotateOnePerPeriod(t *testing.T) {
	c := mustDefault(t)
	at := time.Unix(1_800_000_000, 0)
	onSale := map[string]int{}
	for i := range c.Packs {
		if rotation := c.Packs[i].Rotation; rotation != nil && c.PackOnSale(&c.Packs[i], at) {
			onSale[rotation.Group]++
		}
	}
	for _, group := range []string{"flash", "booster"} {
		if onSale[group] != 1 {
			t.Errorf("%d %s packs on sale, want 1", onSale[group], group)
		}
	}
}

var clientDataSources = map[string]string{
	"characters.json":     filepath.Join("client-additional-data", "characters.json"),
	"battle_recipes.json": filepath.Join("tests", "golden", "battle_recipes.json"),
}

func clientSource(name string) string {
	if source, ok := clientDataSources[name]; ok {
		return source
	}
	return filepath.Join("data", name)
}

func TestEmbeddedDataMatchesClientCheckout(t *testing.T) {
	client := filepath.Join("..", "..", "..", "hoda-custom-client")
	if dir := os.Getenv("HOD_CLIENT_DIR"); dir != "" {
		client = dir
	}
	if _, err := os.Stat(filepath.Join(client, "data")); err != nil {
		t.Skipf("no client checkout at %s", client)
	}
	entries, err := embedded.ReadDir("data")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		ours, _ := embedded.ReadFile("data/" + entry.Name())
		theirs, err := os.ReadFile(filepath.Join(client, clientSource(entry.Name())))
		if err != nil {
			t.Errorf("%s: %v", entry.Name(), err)
			continue
		}
		if !bytes.Equal(ours, theirs) {
			t.Errorf("%s differs from the client; run scripts/sync-client-data.sh", entry.Name())
		}
	}
}

func TestOnslaughtReplacesEveryFewPvpEvents(t *testing.T) {
	c, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	events := &c.Pvp.Events
	guildCycles := 0
	for cycle := int64(0); cycle < events.GuildEveryCycles*int64(len(events.GuildCatalog)); cycle++ {
		details := events.ForCycle(cycle)
		if events.IsGuildCycle(cycle) {
			guildCycles++
			if len(details.GuildRankRewards) == 0 || details.GuildMinimumBanners <= 0 {
				t.Fatalf("Onslaught cycle %d has no guild rewards", cycle)
			}
			if reward, found := details.GuildReward(1); !found || reward.Gems <= 0 {
				t.Fatalf("Onslaught cycle %d pays nothing for first place", cycle)
			}
		} else if len(details.GuildRankRewards) != 0 {
			t.Fatalf("ordinary cycle %d has guild rewards", cycle)
		}
	}
	if guildCycles != len(events.GuildCatalog) {
		t.Fatalf("%d Onslaughts, want %d", guildCycles, len(events.GuildCatalog))
	}
}

func TestEventRanksBelowTheRewardTablePayItsLastTier(t *testing.T) {
	details := PvpEventDetails{RankRewards: []PvpRankReward{
		{First: 1, Last: 1, PvpReward: PvpReward{Gold: 500}},
		{First: 2, Last: 10, PvpReward: PvpReward{Gold: 200}},
	}}
	for rank, want := range map[int]int{1: 500, 2: 200, 10: 200, 11: 200, 4000: 200} {
		if reward, rewarded := details.RankReward(rank); !rewarded || reward.Gold != want {
			t.Errorf("rank %d pays %d gold (rewarded %v), want %d", rank, reward.Gold, rewarded, want)
		}
	}
	if _, rewarded := details.RankReward(0); rewarded {
		t.Error("rank 0 is rewarded")
	}
	if _, rewarded := (&PvpEventDetails{}).RankReward(1); rewarded {
		t.Error("an event without rank rewards pays one")
	}
}

func TestAHeroDrawnLegendaryCountsAtTheRarityItPlaysAt(t *testing.T) {
	c := mustDefault(t)
	const drawnLegendaryPlayedAsRare = "UNIT_SISTERNIGHTINGALE"
	hero, ok := c.Hero(drawnLegendaryPlayedAsRare)
	if !ok || hero.Rarity != RarityRare {
		t.Fatalf("%s plays at %d, want Rare", drawnLegendaryPlayedAsRare, hero.Rarity)
	}
	if !slices.Contains(c.NexusRewardPool(RarityRare, AnyFaction), c.heroIndex[hero.ID]) {
		t.Errorf("a Rare Nexus roll never hands out %s", hero.ID)
	}
}

func legendaryRawPack(starWeights map[string]int) rawPack {
	return rawPack{
		ID: "stars", HeroCount: 1, MinimumRarity: "Legendary", LegendaryStarWeights: starWeights,
		Weights: map[string]int{"Legendary": HeroWeightTotal},
	}
}

func TestOpenLegendaryPacksNeedWholeStarWeights(t *testing.T) {
	c := mustDefault(t)
	valid := map[string]int{"1": 2000, "2": 7000, "3": 1000}
	if err := c.parseHeroContents(&Pack{}, legendaryRawPack(valid)); err != nil {
		t.Fatalf("whole star weights refused: %v", err)
	}
	for name, weights := range map[string]map[string]int{
		"missing":      nil,
		"short":        {"1": 2000, "2": 7000},
		"unknown star": {"1": 2000, "2": 7000, "4": 1000},
		"negative":     {"1": 11000, "2": -1000},
	} {
		if err := c.parseHeroContents(&Pack{}, legendaryRawPack(weights)); err == nil {
			t.Errorf("%s star weights were accepted", name)
		}
	}
	tagged := legendaryRawPack(valid)
	tagged.PoolTag = "WISP"
	if err := c.parseHeroContents(&Pack{}, tagged); err == nil {
		t.Error("a tagged pack took star weights it never rolls")
	}
}

func TestStarWeightsNeedALegendaryOfThatStar(t *testing.T) {
	c := mustDefault(t)
	twoStarsOnly := *c
	twoStarsOnly.rarityPool[RarityLegendary] = nil
	for _, index := range c.rarityPool[RarityLegendary] {
		if c.Heroes[index].Stars == 2 {
			twoStarsOnly.rarityPool[RarityLegendary] = append(twoStarsOnly.rarityPool[RarityLegendary], index)
		}
	}
	if err := twoStarsOnly.parseHeroContents(&Pack{}, legendaryRawPack(map[string]int{"2": 10000})); err != nil {
		t.Fatalf("a two-star-only pack was refused: %v", err)
	}
	if err := twoStarsOnly.parseHeroContents(&Pack{}, legendaryRawPack(map[string]int{"1": 1, "2": 9999})); err == nil {
		t.Error("a weight on a star tier with no heroes was accepted")
	}
}

func pityRawPack(pity int, starWeights, guarantees map[string]int) rawPack {
	raw := legendaryRawPack(starWeights)
	raw.MinimumRarity = "Rare"
	raw.Weights = map[string]int{"Rare": HeroWeightTotal - 100, "Legendary": 100}
	raw.LegendaryPityPacks = pity
	raw.LegendaryStarGuarantees = guarantees
	return raw
}

func TestStarGuaranteesNeedAPitySlotAndATierToRoll(t *testing.T) {
	c := mustDefault(t)
	standard := map[string]int{"1": 2000, "2": 7000, "3": 1000}
	pack := &Pack{}
	if err := c.parseHeroContents(pack, pityRawPack(100, standard, map[string]int{"2": 125, "3": 1000})); err != nil {
		t.Fatalf("valid star guarantees refused: %v", err)
	}
	if pack.StarGuaranteePacks != [LegendaryStarMax + 1]int{0, 0, 125, 1000} || !pack.HasStarGuarantees() {
		t.Errorf("parsed star guarantees %v", pack.StarGuaranteePacks)
	}
	for name, raw := range map[string]rawPack{
		"one-star":            pityRawPack(100, standard, map[string]int{"1": 50}),
		"four-star":           pityRawPack(100, standard, map[string]int{"4": 50}),
		"unnamed":             pityRawPack(100, standard, map[string]int{"two": 50}),
		"negative":            pityRawPack(100, standard, map[string]int{"2": -1}),
		"without a pity":      pityRawPack(0, standard, map[string]int{"2": 125}),
		"on a missing weight": pityRawPack(100, map[string]int{"1": 2500, "2": 7500, "3": 0}, map[string]int{"3": 1000}),
	} {
		if err := c.parseHeroContents(&Pack{}, raw); err == nil {
			t.Errorf("a star guarantee %s was accepted", name)
		}
	}
}

func TestNexusRollsHeroesAtTheRarityTheyPlayAtButNeverALegendary(t *testing.T) {
	c := mustDefault(t)
	for rarity := RarityCommon; rarity <= RarityMythic; rarity++ {
		pool := c.NexusRewardPool(rarity, AnyFaction)
		if rewarded := rarity < RarityLegendary; rewarded != (len(pool) > 0) {
			t.Errorf("the Nexus hands out %d heroes at rarity %d", len(pool), rarity)
		}
		for _, index := range pool {
			if hero := c.Heroes[index]; hero.Rarity != rarity || !heroInDefaultPool(hero) {
				t.Fatalf("%s plays at %d, yet the Nexus hands it out at %d", hero.ID, hero.Rarity, rarity)
			}
		}
	}
	if !slices.Equal(c.NexusHighestRewardPool(nil, RarityLegendary), c.NexusRewardPool(RarityEpic, AnyFaction)) {
		t.Error("an unclaimed Legendary roll does not step down to the Epic heroes")
	}

	decode := func(rarities string) []rawNexusEvent {
		var events []rawNexusEvent
		raw := `[{"id":"Test","difficulties":[{"id":"Easy_Test","nodes":[{"reward_rarity":` + rarities + `}]}]}]`
		if err := json.Unmarshal([]byte(raw), &events); err != nil {
			t.Fatal(err)
		}
		return events
	}
	fresh := *c
	fresh.Nexus = nil
	if err := fresh.parseNexus(decode("[1, 1, 4]")); err != nil {
		t.Errorf("a Nexus node rolling Common twice as often as Epic: %v", err)
	}
	if err := fresh.parseNexus(decode("[1, 5]")); err == nil || !strings.Contains(err.Error(), "rarity 5") {
		t.Errorf("a Nexus node rolling Legendary loaded with %v", err)
	}
}

func TestANexusNodeRollsOnlyItemsTheCatalogHas(t *testing.T) {
	c := mustDefault(t)
	decode := func(fields, node string) []rawNexusEvent {
		var events []rawNexusEvent
		raw := `[{"id":"Test",` + fields + `"difficulties":[{"id":"Easy_Test","nodes":[{` + node + `}]}]}]`
		if err := json.Unmarshal([]byte(raw), &events); err != nil {
			t.Fatal(err)
		}
		return events
	}
	fresh := *c
	fresh.Nexus = nil
	greed := `"reward_rune_families":["rune-greed"],`
	if err := fresh.parseNexus(decode(greed, `"reward_rune_rarity":[2,5],"reward_gear_rarity":[1]`)); err != nil {
		t.Fatalf("a node rolling Greed runes and gear: %v", err)
	}
	want := []NexusLoot{{NexusLootRune, 2}, {NexusLootRune, 5}, {NexusLootGear, 1}}
	if loot := fresh.Nexus[0].Difficulties[0].Nodes[0].Loot; !slices.Equal(loot, want) {
		t.Errorf("the node rolls %v, want %v", loot, want)
	}
	for refusal, events := range map[string][]rawNexusEvent{
		"no rune of its families": decode(`"reward_rune_families":["rune-none"],`, `"reward_rune_rarity":[3]`),
		"no gear":                 decode("", `"reward_gear_rarity":[7]`),
	} {
		if err := fresh.parseNexus(events); err == nil || !strings.Contains(err.Error(), refusal) {
			t.Errorf("a node of missing items loaded with %v, want %q", err, refusal)
		}
	}
}

func TestLegendaryCowsDropOnlyFromTheHardestBossesAndRarely(t *testing.T) {
	bossLegendaryOneIn := map[string]int{"Insane": 6, "Nightmare": 4}
	seen := 0
	for _, event := range mustDefault(t).Nexus {
		if event.ID != "SecretCowLevel" {
			continue
		}
		for _, difficulty := range event.Difficulties {
			name, _, _ := strings.Cut(difficulty.ID, "_")
			for step, node := range difficulty.Nodes {
				seen++
				legendary := 0
				for _, rarity := range node.RewardRarity {
					if Rarity(rarity) == RarityLegendary {
						legendary++
					}
				}
				oneIn := bossLegendaryOneIn[name]
				boss := step == len(difficulty.Nodes)-1
				if !boss || oneIn == 0 {
					if legendary != 0 {
						t.Errorf("%s step %d rolls a Legendary cow", difficulty.ID, step+1)
					}
				} else if legendary != 1 || len(node.RewardRarity) != oneIn {
					t.Errorf("%s boss rolls %v, want a Legendary one time in %d", difficulty.ID, node.RewardRarity, oneIn)
				}
			}
		}
	}
	if seen == 0 {
		t.Fatal("the Secret Cow Level has no nodes")
	}
}

func TestFactionDailiesRewardOnlyHeroesOfTheirFaction(t *testing.T) {
	c := mustDefault(t)
	dailies := map[string]Faction{
		"DailyMonday": FactionRed, "DailyTuesday": FactionBlue, "DailyWednesday": FactionBlack,
		"DailyThursday": FactionWhite,
	}
	for _, event := range c.Nexus {
		if want := dailies[event.ID]; event.RewardFactions != want {
			t.Errorf("%s rewards factions %b, want %b", event.ID, event.RewardFactions, want)
		}
	}
	for rarity := RarityCommon; rarity < RarityLegendary; rarity++ {
		for _, faction := range dailies {
			pool := c.NexusRewardPool(rarity, faction)
			if len(pool) == 0 {
				t.Errorf("no hero of faction %b has rarity %d", faction, rarity)
			}
			for _, index := range pool {
				if hero := c.Heroes[index]; hero.Factions&faction == 0 || hero.Giant {
					t.Errorf("%s of factions %b is in the faction %b pool", hero.ID, hero.Factions, faction)
				}
			}
		}
	}

	decode := func(faction string) []rawNexusEvent {
		var events []rawNexusEvent
		raw := `[{"id":"Test","reward_faction":"` + faction +
			`","difficulties":[{"id":"Easy_Test","nodes":[{"reward_rarity":[1, 2, 3, 4]}]}]}]`
		if err := json.Unmarshal([]byte(raw), &events); err != nil {
			t.Fatal(err)
		}
		return events
	}
	fresh := *c
	fresh.Nexus = nil
	if err := fresh.parseNexus(decode("Blue")); err != nil || fresh.Nexus[0].RewardFactions != FactionBlue {
		t.Errorf("a Blue faction event loaded with %v", err)
	}
	fresh.Nexus = nil
	if err := fresh.parseNexus(decode("Large")); err == nil || !strings.Contains(err.Error(), "unknown faction") {
		t.Errorf("an event rewarding Large heroes loaded with %v", err)
	}
}

func TestTheWispDailyRewardsOnlyWispsUpToLegendary(t *testing.T) {
	c := mustDefault(t)
	wispEvents := 0
	for index := range c.Nexus {
		event := &c.Nexus[index]
		if !event.RewardsWisps {
			continue
		}
		wispEvents++
		if event.ID != "DailySaturday" || event.RewardFactions != AnyFaction {
			t.Errorf("%s rewards wisps with factions %b, want only DailySaturday", event.ID, event.RewardFactions)
		}
		for shown := RarityCommon; shown <= RarityLegendary; shown++ {
			pool := c.NexusEventRewardPool(event, shown)
			if len(pool) == 0 {
				t.Errorf("no wisp is shown at rarity %d", shown)
			}
			for _, index := range pool {
				hero := c.Heroes[index]
				if !strings.Contains(hero.ID, wispHeroMark) || hero.Rarity != shown || !hero.Obtainable {
					t.Errorf("%s shown at %d is in the rarity %d wisp pool", hero.ID, hero.Rarity, shown)
				}
			}
		}
	}
	if wispEvents != 1 {
		t.Errorf("%d events reward wisps, want DailySaturday alone", wispEvents)
	}

	decode := func(fields string) []rawNexusEvent {
		var events []rawNexusEvent
		raw := `[{"id":"Test",` + fields + `,"difficulties":[{"id":"Hard_Test","nodes":[{"reward_rarity":[3, 4, 5]}]}]}]`
		if err := json.Unmarshal([]byte(raw), &events); err != nil {
			t.Fatal(err)
		}
		return events
	}
	for fields, refusal := range map[string]string{
		`"reward_pool":"nugs"`:                         "unknown pool",
		`"reward_pool":"wisps","reward_faction":"Red"`: "both a faction",
	} {
		fresh := *c
		fresh.Nexus = nil
		if err := fresh.parseNexus(decode(fields)); err == nil || !strings.Contains(err.Error(), refusal) {
			t.Errorf("an event with %s loaded with %v", fields, err)
		}
	}
}

func TestTheCowLevelRewardsOnlyItsOwnCowsAndNoOtherPoolDoes(t *testing.T) {
	c := mustDefault(t)
	const cowPool = "cows"
	var cowLevel *NexusEvent
	for index := range c.Nexus {
		if c.Nexus[index].RewardHeroPool != "" {
			if cowLevel != nil {
				t.Fatalf("%s and %s both reward from a hero pool", cowLevel.ID, c.Nexus[index].ID)
			}
			cowLevel = &c.Nexus[index]
		}
	}
	if cowLevel == nil || cowLevel.ID != "SecretCowLevel" || cowLevel.RewardHeroPool != cowPool || cowLevel.RewardsWisps {
		t.Fatalf("the hero pool event is %+v, want SecretCowLevel rewarding cows", cowLevel)
	}
	legendaryCows := 0
	for _, shown := range []Rarity{RarityCommon, RarityRare, RarityEpic, RarityLegendary} {
		pool := c.NexusEventRewardPool(cowLevel, shown)
		if len(pool) == 0 {
			t.Errorf("no cow is shown at rarity %d", shown)
		}
		for _, index := range pool {
			hero := c.Heroes[index]
			if hero.RewardPool != cowPool || hero.Rarity != shown || !hero.Obtainable || hero.Giant {
				t.Errorf("%s shown at %d is in the rarity %d cow pool", hero.ID, hero.Rarity, shown)
			}
			if shown == RarityLegendary {
				legendaryCows++
			}
		}
	}
	if legendaryCows != 4 {
		t.Errorf("%d Legendary cows can drop, want 4", legendaryCows)
	}
	for _, hero := range c.Heroes {
		if hero.RewardPool != cowPool {
			continue
		}
		index := c.heroIndex[hero.ID]
		for rarity := RarityCommon; rarity <= RarityLegendary; rarity++ {
			if slices.Contains(c.RarityPool(rarity), index) || slices.Contains(c.NexusRewardPool(rarity, AnyFaction), index) {
				t.Errorf("%s is in the default pool at rarity %d", hero.ID, rarity)
			}
		}
	}
}

func TestKeyedEventsRewardOnlyTheHeroesTheyList(t *testing.T) {
	c := mustDefault(t)
	listing := map[string]bool{"BanishedPlane": true, "Giants2302": true, "GiantWisps2304": true}
	for index := range c.Nexus {
		event := &c.Nexus[index]
		if listing[event.ID] != (len(event.RewardHeroes) > 0) {
			t.Errorf("%s lists %d reward heroes", event.ID, len(event.RewardHeroes))
		}
		if len(event.RewardHeroes) == 0 {
			continue
		}
		reachable := 0
		for shown := RarityCommon; shown <= RarityMythic; shown++ {
			for _, hero := range c.NexusEventRewardPool(event, shown) {
				if !slices.Contains(event.RewardHeroes, hero) || c.Heroes[hero].Rarity != shown {
					t.Errorf("%s hands out %s at %d off its list", event.ID, c.Heroes[hero].ID, shown)
				}
				reachable++
			}
		}
		if reachable != len(event.RewardHeroes) || !slices.IsSorted(event.RewardHeroes) {
			t.Errorf("%s reaches %d of its %d listed heroes", event.ID, reachable, len(event.RewardHeroes))
		}
	}

	decode := func(fields string) []rawNexusEvent {
		var events []rawNexusEvent
		raw := `[{"id":"Test",` + fields + `,"difficulties":[{"id":"Hard_Test","nodes":[{"reward_rarity":[1, 5]}]}]}]`
		if err := json.Unmarshal([]byte(raw), &events); err != nil {
			t.Fatal(err)
		}
		return events
	}
	const goats = `"reward_heroes":["UNIT_AVVARGOATCOMMON","UNIT_AVVARGOATLEGENDARY"`
	fresh := *c
	fresh.Nexus = nil
	if err := fresh.parseNexus(decode(goats + `]`)); err != nil || len(fresh.Nexus[0].RewardHeroes) != 2 {
		t.Errorf("an event listing a Common and a Legendary goat loaded with %v", err)
	}
	for fields, refusal := range map[string]string{
		goats + `,"UNIT_NOBODY"]`:                     "no hero the game hands out",
		goats + `,"UNIT_MYTHICGIANTWISP"]`:            "no hero the game hands out",
		goats + `,"UNIT_AVVARGOATCOMMON"]`:            "twice",
		goats + `],"reward_faction":"Red"`:            "both its own hero list",
		goats + `],"reward_pool":"wisps"`:             "both its own hero list",
		`"reward_heroes":["UNIT_AVVARGOATLEGENDARY"]`: "rolls rarity 1",
	} {
		fresh := *c
		fresh.Nexus = nil
		if err := fresh.parseNexus(decode(fields)); err == nil || !strings.Contains(err.Error(), refusal) {
			t.Errorf("an event with %s loaded with %v", fields, err)
		}
	}
}

func TestWeeklyLadderGemsFollowTheOriginalBrackets(t *testing.T) {
	rewards := &mustDefault(t).Pvp.LadderRewards
	for rank, want := range map[int]int{
		1: 150, 50: 150, 51: 115, 100: 115, 101: 75, 250: 75, 251: 55, 500: 55, 501: 40, 750: 40, 751: 20, 1000: 20,
		0: 0, -3: 0, 1001: 0, 50000: 0,
	} {
		if got := rewards.Gems(rank); got != want {
			t.Errorf("rank %d earns %d gems a week, want %d", rank, got, want)
		}
	}
}

func TestLadderWeeksTurnOnMondayMidnightUTC(t *testing.T) {
	rewards := &mustDefault(t).Pvp.LadderRewards
	monday := time.Date(2026, time.December, 7, 0, 0, 0, 0, time.UTC)
	week := rewards.Week(monday.Unix())
	if rewards.WeekStart(week) != monday.Unix() || rewards.Week(monday.Unix()-1) != week-1 {
		t.Fatalf("week %d starts at %d, want Monday %d", week, rewards.WeekStart(week), monday.Unix())
	}
	sunday := monday.AddDate(0, 0, 6).Add(23*time.Hour + 59*time.Minute)
	if rewards.Week(sunday.Unix()) != week || rewards.SecondsLeft(sunday.Unix()) != 60 {
		t.Fatalf("Sunday 23:59 is week %d with %d seconds left, want week %d with 60",
			rewards.Week(sunday.Unix()), rewards.SecondsLeft(sunday.Unix()), week)
	}
	if left := rewards.SecondsLeft(monday.Unix()); left != rewards.PeriodSeconds {
		t.Fatalf("a week that just began has %d seconds left, want %d", left, rewards.PeriodSeconds)
	}
}

func TestLadderBracketsMustTileTheRanksFromFirstPlace(t *testing.T) {
	week := int64(7 * 24 * 60 * 60)
	for name, brackets := range map[string][]PvpLadderBracket{
		"none":       {},
		"gap":        {{First: 1, Last: 50, Gems: 150}, {First: 52, Last: 100, Gems: 115}},
		"overlap":    {{First: 1, Last: 50, Gems: 150}, {First: 50, Last: 100, Gems: 115}},
		"late start": {{First: 2, Last: 50, Gems: 150}},
		"backwards":  {{First: 1, Last: 0, Gems: 150}},
		"unpaid":     {{First: 1, Last: 50, Gems: 0}},
	} {
		rewards := PvpLadderRewards{PeriodSeconds: week, Brackets: brackets}
		if err := rewards.check(); err == nil {
			t.Errorf("brackets with %s were accepted", name)
		}
	}
	if err := (&PvpLadderRewards{Brackets: []PvpLadderBracket{{First: 1, Last: 50, Gems: 150}}}).check(); err == nil {
		t.Error("rewards without a period were accepted")
	}
}

func TestTheNexusRotationShowsThreeEventsAtATimeAsTheClientDoes(t *testing.T) {
	c := mustDefault(t)
	const rotationWindowStart = 1_899_676_800
	for at, want := range map[int64][]string{
		rotationWindowStart:          {"EnemiesOfTevinter", "Maric", "MaskedMayhem"},
		rotationWindowStart + 259199: {"EnemiesOfTevinter", "Maric", "MaskedMayhem"},
		rotationWindowStart + 259200: {"SkyHorror", "Tallis", "WinterWardenland"},
	} {
		var shown []string
		for index, event := range c.Nexus {
			if event.Rotates() && c.NexusRotationShows(index, time.Unix(at, 0)) {
				shown = append(shown, event.ID)
			}
		}
		if !slices.Equal(shown, want) {
			t.Errorf("at %d the rotation shows %v, want %v", at, shown, want)
		}
	}
	for index, event := range c.Nexus {
		if !event.Rotates() && !c.NexusRotationShows(index, time.Unix(rotationWindowStart, 0)) {
			t.Errorf("%s is held on a weekday or for a key, so it never rotates out", event.ID)
		}
	}
}

func TestTheNexusRotationShowsAsManyEventsAsTheClient(t *testing.T) {
	client := filepath.Join("..", "..", "..", "hoda-custom-client")
	if dir := os.Getenv("HOD_CLIENT_DIR"); dir != "" {
		client = dir
	}
	source, err := os.ReadFile(filepath.Join(client, "source", "nexus.c"))
	if err != nil {
		t.Skipf("no client checkout at %s", client)
	}
	want := fmt.Sprintf("#define NEXUS_ROTATION_VISIBLE_EVENTS %d\n", NexusRotationVisibleEvents)
	if !bytes.Contains(source, []byte(want)) {
		t.Errorf("the client's nexus.c does not define %q", strings.TrimSpace(want))
	}
}
