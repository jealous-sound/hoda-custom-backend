package battle

import "testing"

const goldStarredHeroLevelRows = 130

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

func TestTheHeroLevelTableHoldsTheHighestGoldStarredCap(t *testing.T) {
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
	longest := 0
	for _, profile := range d.consume {
		longest = max(longest, len(profile.levelTable))
	}
	if HeroLevelRows != goldStarredHeroLevelRows || longest != HeroLevelRows {
		t.Errorf("the hero level table has %d of %d rows, want %d", longest, HeroLevelRows, goldStarredHeroLevelRows)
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
		{"ascended with five gold stars", true, StarRankMax, HeroLevelRows},
	} {
		h := buildPlayerHero(t, d, Unit{
			Slot: 0, ID: "UNIT_VIVIENNE", Tier: "IV", Level: HeroLevelRows, Ascended: test.ascended, StarRank: test.rank,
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
