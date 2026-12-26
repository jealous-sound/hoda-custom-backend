package battle

import (
	"slices"
	"testing"
)

func TestPvpSquadsRankFromWeakestToStrongest(t *testing.T) {
	tables := loadTestData(t).pvp
	eventsOnly := 0
	for _, squad := range tables.squads {
		if squad.eventsOnly {
			eventsOnly++
		}
	}
	if len(tables.ladder)+eventsOnly != len(tables.squads) {
		t.Fatalf("%d ladder and %d event squads of %d", len(tables.ladder), eventsOnly, len(tables.squads))
	}
	ranked := make([]bool, len(tables.squads))
	for rank, squad := range tables.ladder {
		if ranked[squad] {
			t.Fatalf("squad %d is ranked twice", squad)
		}
		ranked[squad] = true
		if rank == 0 {
			continue
		}
		weaker := tables.ladder[rank-1]
		elite, afterElite := tables.squads[squad].elite, tables.squads[weaker].elite
		if afterElite && !elite {
			t.Fatalf("rank %d: campaign squad %d follows elite squad %d", rank, squad, weaker)
		}
		gap := tables.squads[squad].strength - tables.squads[weaker].strength
		if elite == afterElite && (gap < 0 || (gap == 0 && squad < weaker)) {
			t.Fatalf("rank %d: squad %d (strength %d) follows squad %d (strength %d)", rank, squad,
				tables.squads[squad].strength, weaker, tables.squads[weaker].strength)
		}
	}
	strongest := tables.ladder[len(tables.ladder)-1]
	if !tables.squads[strongest].elite || tables.squads[tables.ladder[0]].elite {
		t.Fatalf("the ladder does not end on an elite squad")
	}
	lowest, top := tables.botStrengthRank(0), tables.botStrengthRank(len(tables.bots)-1)
	if lowest != 0 || top != len(tables.ladder)-1 {
		t.Fatalf("the ladder spans strength ranks %d to %d of %d squads", lowest, top, len(tables.ladder))
	}
}

func TestPvpOpponentsGrowStrongerUpTheLadder(t *testing.T) {
	d := loadTestData(t)
	const matches, day = 200, 20000
	previous := -1.0
	for _, trophies := range []int{0, 500, 1500, 3000, 6000} {
		total := 0
		for seed := uint32(1); seed <= matches; seed++ {
			total += d.pvp.squads[d.PvpLadderOpponent(30, trophies, day, seed).Squad].strength
		}
		mean := float64(total) / matches
		if mean <= previous {
			t.Fatalf("opponents at %d trophies average strength %.0f, no stronger than %.0f below", trophies, mean,
				previous)
		}
		previous = mean
	}
}

func TestPvpOpponentSquadIgnoresThePlayerLevel(t *testing.T) {
	d := loadTestData(t)
	for seed := uint32(1); seed <= 40; seed++ {
		newcomer := d.PvpLadderOpponent(1, 1500, 20000, seed)
		veteran := d.PvpLadderOpponent(PvpMaxLevel, 1500, 20000, seed)
		if newcomer.Squad != veteran.Squad {
			t.Fatalf("seed %d: squad %d at level 1, squad %d at level %d", seed, newcomer.Squad, veteran.Squad,
				PvpMaxLevel)
		}
	}
}

func TestThePvpTopBotFieldsAnEliteSquadInFullGear(t *testing.T) {
	d := loadTestData(t)
	top := d.PvpBotCount() - 1
	for seed := uint32(1); seed <= 12; seed++ {
		opponent := d.PvpOpponentFromBot(top, 10, 20000, seed)
		roster, err := d.PvpRoster(opponent)
		if err != nil {
			t.Fatal(err)
		}
		if !d.pvp.squads[opponent.Squad].elite || len(roster.Runes) != RuneSlotCount {
			t.Fatalf("seed %d: the top bot fields squad %d with runes %v", seed, opponent.Squad, roster.Runes)
		}
		for _, unit := range roster.Units {
			if !unit.Ascended || len(unit.Gear) != gearSlotCapacity || slices.Contains(unit.Gear, "") {
				t.Fatalf("seed %d: the top bot's %s wears %v (ascended %v)", seed, unit.ID, unit.Gear, unit.Ascended)
			}
		}
		newcomer, err := d.PvpRoster(d.PvpOpponentFromBot(0, 10, 20000, seed))
		if err != nil {
			t.Fatal(err)
		}
		for _, unit := range newcomer.Units {
			if unit.Gear != nil || unit.Ascended {
				t.Fatalf("seed %d: the bottom bot's %s wears %v", seed, unit.ID, unit.Gear)
			}
		}
		if len(newcomer.Runes) != 0 {
			t.Fatalf("seed %d: the bottom bot holds runes %v", seed, newcomer.Runes)
		}
	}
}

func TestPvpLoadoutsMustNameKnownGearAndRunes(t *testing.T) {
	d := loadTestData(t)
	for _, squad := range []pvpSquad{
		{runes: []string{"rune-that-does-not-exist"}},
		{cells: []Unit{{ID: "UNIT_BEAR", Gear: []string{"gear-that-does-not-exist", "", "", "", ""}}}},
	} {
		broken, tables := *d, *d.pvp
		tables.squads = append([]pvpSquad{squad}, d.pvp.squads...)
		broken.pvp = &tables
		if err := broken.checkPvpLoadouts(); err == nil {
			t.Errorf("a bot squad listing %v loaded", squad)
		}
	}
	if err := d.checkPvpLoadouts(); err != nil {
		t.Fatal(err)
	}
}

const pvpTestCycle = int64(6900)

func leadingBanners(tables *pvpTables, elapsed int64) int {
	top := 0
	for bot := range tables.bots {
		top = max(top, tables.botBanners(bot, pvpTestCycle, elapsed))
	}
	return top
}

func TestEventMatchmakingOffersEveryBotInTheBannerWindow(t *testing.T) {
	tables := loadTestData(t).pvp
	elapsed := tables.eventDuration - 1
	for banners := 200; banners <= 2400; banners += 200 {
		want := []int{}
		for bot := range tables.bots {
			distance := absInt(tables.botBanners(bot, pvpTestCycle, elapsed) - banners)
			if int64(distance) <= tables.eventBannerWindow {
				want = append(want, bot)
			}
		}
		if got := tables.eventBotsInReach(banners, pvpTestCycle, elapsed); len(want) == 0 || !slices.Equal(got, want) {
			t.Errorf("%d banners meet bots %v, want %v", banners, got, want)
		}
	}
}

func TestEventLeadersMeetTheNearestBots(t *testing.T) {
	tables := loadTestData(t).pvp
	for elapsed := tables.eventDuration / 4; elapsed < tables.eventDuration; elapsed += tables.eventDuration / 4 {
		top := leadingBanners(tables, elapsed)
		banners := top + int(tables.eventBannerWindow) + 1
		met := tables.eventBotsInReach(banners, pvpTestCycle, elapsed)
		if len(met) < tables.eventNearestBots || len(met) > len(tables.bots)/2 {
			t.Fatalf("a leader meets %d bots, want about %d", len(met), tables.eventNearestBots)
		}
		farthest := 0
		for _, bot := range met {
			farthest = max(farthest, banners-tables.botBanners(bot, pvpTestCycle, elapsed))
		}
		for bot := range tables.bots {
			if lead := banners - tables.botBanners(bot, pvpTestCycle, elapsed); !slices.Contains(met, bot) && lead <= farthest {
				t.Errorf("bot %d is %d banners behind, closer than one that is offered", bot, lead)
			}
		}
	}
}

func TestEventLeadersRarelyMeetTheSameSquadAgain(t *testing.T) {
	d := loadTestData(t)
	const fights, banners = 30, 5000
	for cycle := range int64(len(d.pvp.events)) {
		now := (pvpTestCycle+cycle)*d.pvp.eventDuration + d.pvp.eventDuration/2
		bots, squads := map[int]bool{}, map[int]bool{}
		for seed := uint32(1); seed <= fights; seed++ {
			o := d.PvpEventOpponent(100, banners, now, 0, seed)
			bots[o.Bot], squads[o.Squad] = true, true
		}
		if len(bots) < 8 || len(squads) < 10 {
			t.Errorf("event %d: %d fights met %d bots and %d squads", cycle, fights, len(bots), len(squads))
		}
	}
}

func TestEventBotsDrawMoreSquadsOnlyFromLargePools(t *testing.T) {
	tables := loadTestData(t).pvp
	if got := tables.eventCandidates(make([]int, 64)); got != tables.candidates {
		t.Errorf("a pool of 64 squads offers %d for a bot, want %d", got, tables.candidates)
	}
	if got := tables.eventCandidates(tables.ladder); got <= 3*tables.candidates {
		t.Errorf("the ladder pool of %d squads offers only %d for a bot", len(tables.ladder), got)
	}
}
