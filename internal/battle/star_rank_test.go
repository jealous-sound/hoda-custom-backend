package battle

import "testing"

const unreachableLevel = 1000

func TestStarRanksCostMoreCopiesInEachTier(t *testing.T) {
	for _, test := range []struct {
		rank   int
		tier   StarTier
		copies int
		levels int
	}{
		{0, Unstarred, 1, 0},
		{1, BronzeStars, 1, 1},
		{4, BronzeStars, 1, 4},
		{5, BronzeStars, 2, 5},
		{6, SilverStars, 2, 7},
		{9, SilverStars, 2, 13},
		{10, SilverStars, 3, 15},
		{11, GoldStars, 3, 18},
		{14, GoldStars, 3, 27},
		{15, GoldStars, 0, 30},
	} {
		if got := StarTierOf(test.rank); got != test.tier {
			t.Errorf("rank %d is in star tier %d, want %d", test.rank, got, test.tier)
		}
		if got := StarCopiesNeeded(test.rank); got != test.copies {
			t.Errorf("rank %d needs %d copies, want %d", test.rank, got, test.copies)
		}
		if got := StarBonusLevels(test.rank); got != test.levels {
			t.Errorf("rank %d adds %d levels, want %d", test.rank, got, test.levels)
		}
	}
}

func TestEveryMergedCopyIsOneBonusLevel(t *testing.T) {
	merged := 0
	for rank := 0; rank < StarRankMax; rank++ {
		merged += StarCopiesNeeded(rank)
		if got := StarBonusLevels(rank + 1); got != merged {
			t.Errorf("rank %d adds %d levels after %d copies", rank+1, got, merged)
		}
	}
	if merged != maxStarBonusLevels || StarBonusLevels(StarRankMax+1) != maxStarBonusLevels ||
		StarBonusLevels(-1) != 0 || StarCopiesNeeded(-1) != 0 {
		t.Errorf("gold stars take %d copies, want %d, and ranks out of range count as the nearest", merged,
			maxStarBonusLevels)
	}
}

func TestStarsCostMoreGoldInEachTier(t *testing.T) {
	for _, test := range []struct {
		rank, reached int
		gold          int64
	}{
		{0, 1, 500}, {4, 5, 500}, {5, 6, 1000}, {9, 10, 1000}, {10, 11, 1500}, {14, 15, 1500},
		{0, 5, 2500}, {5, 10, 5000}, {10, 15, 7500}, {4, 6, 1500}, {0, StarRankMax, 15000},
		{3, 3, 0}, {6, 5, 0}, {StarRankMax, StarRankMax + 1, 0}, {-1, 1, 500},
	} {
		if got := StarGoldCost(test.rank, test.reached); got != test.gold {
			t.Errorf("rank %d to %d costs %d gold, want %d", test.rank, test.reached, got, test.gold)
		}
	}
}

func TestTheHighestCatalogMaxLevelSizesTheAscendedDefaultTable(t *testing.T) {
	d := loadTestData(t)
	highest := 0
	for _, c := range d.characters {
		for tier, stats := range c.stats {
			if c.hasTier[tier] {
				highest = max(highest, stats.catalogMaxLevel)
			}
		}
	}
	if highest != highestCatalogMaxLevel {
		t.Errorf("the highest catalog max level is %d, want %d", highest, highestCatalogMaxLevel)
	}
}

func TestEveryHeroLevelTableGainsARowPerGoldStarLevel(t *testing.T) {
	d := loadTestData(t)
	for _, test := range []struct {
		hero  string
		table string
		rows  int
	}{
		{"UNIT_VIVIENNE", "unit-level-Default", 130},
		{"UNIT_INFERNOGOLEM", "giant-unit-level-1", 131},
		{"UNIT_ELVENMAGE", "unit-level-C-UC", 81},
	} {
		if got := len(d.consume[test.hero].levelTable); got != test.rows {
			t.Errorf("%s levels on %s with %d rows, want %d", test.hero, test.table, got, test.rows)
		}
	}
}

func TestLevelsPastTheCatalogCapKeepTheUsualXPGrowth(t *testing.T) {
	d := loadTestData(t)
	for _, id := range []string{"UNIT_VIVIENNE", "UNIT_INFERNOGOLEM", "UNIT_ELVENMAGE"} {
		table := d.consume[id].levelTable
		firstAdded := len(table) - maxStarBonusLevels
		if id == "UNIT_VIVIENNE" {
			firstAdded = highestCatalogMaxLevel
		}
		lastOriginalStep := table[firstAdded-1] - table[firstAdded-2]
		growth := lastOriginalStep - (table[firstAdded-2] - table[firstAdded-3])
		for row := firstAdded; row < len(table); row++ {
			want := lastOriginalStep + growth*(row-firstAdded+1)
			if step := table[row] - table[row-1]; step != want {
				t.Errorf("%s pays %d XP for level %d, want %d", id, step, row+1, want)
			}
		}
	}
}

func grownTotal(last, step, growth, added int) int {
	return last + step*added + growth*added*(added+1)/2
}

func TestExtendHeroLevelTablesStretchesEachLevelTableOnce(t *testing.T) {
	tables := map[string][]int{
		defaultHeroLevelTable: {0, 10, 30},
		"giant-levels":        {0, 5, 15, 30},
		"consume-levels":      {0, 100},
	}
	ExtendHeroLevelTables(tables, map[string]bool{defaultHeroLevelTable: true, "giant-levels": true})
	defaultRows := ascendedDefaultLevelRows + maxStarBonusLevels
	for name, want := range map[string]struct {
		rows int
		last int
	}{
		defaultHeroLevelTable: {defaultRows, grownTotal(30, 20, 10, defaultRows-3)},
		"giant-levels":        {4 + maxStarBonusLevels, grownTotal(30, 15, 5, maxStarBonusLevels)},
		"consume-levels":      {2, 100},
	} {
		table := tables[name]
		if len(table) != want.rows || table[len(table)-1] != want.last {
			t.Errorf("%s has %d rows ending at %d, want %d ending at %d", name, len(table), table[len(table)-1],
				want.rows, want.last)
		}
	}
}

func TestEveryHeroBuildLevelsToItsTopCapPlusAscensionAndGoldStars(t *testing.T) {
	d := loadTestData(t)
	checked := 0
	for id, c := range d.characters {
		if _, profiled := d.consume[id]; !profiled || !c.hasTier[c.maxTier] {
			continue
		}
		slot := 0
		if c.giant {
			slot = GiantSlot
		}
		h, err := d.buildHero(Unit{
			Slot: slot, ID: id, Tier: c.maxTier.String(), Level: unreachableLevel, Ascended: true, StarRank: StarRankMax,
		}, true)
		if err != nil {
			t.Fatal(err)
		}
		if want := c.stats[c.maxTier].catalogMaxLevel + ascensionBonusLevels + maxStarBonusLevels; h.level != want {
			t.Errorf("%s levels to %d, want %d", id, h.level, want)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no hero built")
	}
}

func TestStarRanksRaiseTheLevelCapOfAHeroBuild(t *testing.T) {
	d := loadTestData(t)
	topLevel := d.characters["UNIT_VIVIENNE"].stats[TierIV].catalogMaxLevel
	built := map[string]*hero{}
	for _, test := range []struct {
		name     string
		ascended bool
		rank     int
		want     int
	}{
		{"unstarred", false, 0, topLevel},
		{"ascended", true, 0, topLevel + ascensionBonusLevels},
		{"five bronze stars", false, 5, topLevel + 5},
		{"ascended with five gold stars", true, StarRankMax, topLevel + ascensionBonusLevels + maxStarBonusLevels},
	} {
		h := buildPlayerHero(t, d, Unit{
			Slot: 0, ID: "UNIT_VIVIENNE", Tier: "IV", Level: unreachableLevel, Ascended: test.ascended,
			StarRank: test.rank,
		})
		if h.level != test.want {
			t.Errorf("%s: level %d, want %d", test.name, h.level, test.want)
		}
		built[test.name] = h
	}
	starred, ascended := built["ascended with five gold stars"], built["ascended"]
	if starred.statPower() <= ascended.statPower() || starred.statHealth() <= ascended.statHealth() {
		t.Errorf("gold stars fight at %d/%d, no stronger than ascension's %d/%d", starred.statPower(),
			starred.statHealth(), ascended.statPower(), ascended.statHealth())
	}
}
