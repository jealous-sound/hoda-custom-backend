package economy

import (
	"testing"

	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const originalLadderBanners = 4000

func TestTrophyStakesMatchOffersFilmedInTheOriginal(t *testing.T) {
	rules := &mustCatalog(t).Pvp
	offered := map[[2]int]bool{}
	for opponent := range 4001 {
		offered[[2]int{trophyGain(rules, 2000, opponent), trophyLoss(rules, 2000, opponent)}] = true
	}
	filmedBelow1900Trophies := [][2]int{
		{28, 11}, {23, 16}, {10, 29}, {26, 13}, {11, 28}, {13, 26}, {22, 17}, {7, 32}, {2, 37},
	}
	for _, offer := range filmedBelow1900Trophies {
		if !offered[offer] {
			t.Errorf("no opponent offers +%d/-%d", offer[0], offer[1])
		}
	}
}

func TestTrophyStakesDependOnlyOnTheTrophyGap(t *testing.T) {
	rules := &mustCatalog(t).Pvp
	for gap, want := range map[int][2]int{
		-1000: {1, 39}, -400: {3, 36}, -200: {9, 30}, 0: {20, 20}, 200: {30, 9}, 400: {36, 3}, 1000: {39, 1},
	} {
		for trophies := 1000; trophies <= 7000; trophies += 1500 {
			got := [2]int{trophyGain(rules, trophies, trophies+gap), trophyLoss(rules, trophies, trophies+gap)}
			if got != want {
				t.Errorf("%d trophies against %d: +%d/-%d, want +%d/-%d", trophies, trophies+gap, got[0], got[1],
					want[0], want[1])
			}
		}
	}
}

func TestAHeldBotDefenceAlwaysPaysATrophy(t *testing.T) {
	rules := &mustCatalog(t).Pvp
	const defender = 7070
	if rules.Trophies.MinLoss <= 0 {
		t.Fatalf("a lost attack can cost %d trophies", rules.Trophies.MinLoss)
	}
	for bot := 0; bot <= defender; bot += 70 {
		want := trophyLoss(rules, bot, defender) * rules.Defense.LossSharePct / percent
		if want == 0 {
			want = rules.Trophies.MinLoss
		}
		if got := botDefenseTrophies(rules, bot, defender, false); got != want {
			t.Errorf("holding against a bot with %d trophies pays %d, want %d", bot, got, want)
		}
	}
}

func TestTheBannerMaximumFallsAsItDidInTheOriginal(t *testing.T) {
	events := &mustCatalog(t).Pvp.Events
	for original, want := range map[int]int{0: 25, 2000: 30, 3557: 20, 3984: 18, 5203: 14, 10000: 8, 17000: 4} {
		banners := original * events.LadderBanners / originalLadderBanners
		if got := maxBannersPerWin(events, banners); got < want-1 || got > want+1 {
			t.Errorf("%d banners win at most %d, want about %d", banners, got, want)
		}
	}
}

func TestTheBannerStakeShrinksWithTheLeadOverTheOpponent(t *testing.T) {
	events := &mustCatalog(t).Pvp.Events
	lead := events.WinBannersFloorLead
	for opponent, want := range map[int]int{
		5000: 100, 1000: 100, 1000 - lead/2: (100 + events.WinBannersFloorPct) / 2,
		1000 - lead: events.WinBannersFloorPct, 0: events.WinBannersFloorPct,
	} {
		if got := pvpBannerPct(events, 1000, opponent); got != want {
			t.Errorf("1000 banners against %d stake %d%%, want %d%%", opponent, got, want)
		}
	}
}

func TestLeaderboardAttacksWinFewerBannersUntilNone(t *testing.T) {
	events := &mustCatalog(t).Pvp.Events
	for banners, want := range map[int]int{
		0: 10, events.LadderBanners / 2: 5, events.LadderBanners: 0, events.LadderBanners * 3: 0,
	} {
		if got := bannersWon(events, banners, 100, true); got != want {
			t.Errorf("a leaderboard attack at %d banners wins %d, want %d", banners, got, want)
		}
	}
}

func TestAMatchedEventBattleStakesBannersAgainstTheBotsBanners(t *testing.T) {
	c := mustCatalog(t)
	raw, squad := veteranProfile(t)
	cycle := c.Battle.PvpEventCycle(ruleNow.Unix())
	const banners = 700
	server := &profile.ServerState{StoreRNG: 3, PvpEvent: profile.PvpEventState{Cycle: cycle, Banners: banners}}
	_, match := matchOpponent(t, raw, server, PvpMatchRequest{Event: true}, 7)
	request := pvpStartFor(t, match)
	request.Squad = squad
	_, result, _ := fight(t, raw, server, request, true)
	rival := int(botBanners(&c.Pvp, match.Bot, cycle, ruleNow.Unix()%c.Pvp.Events.DurationSeconds))
	want := maxBannersPerWin(&c.Pvp.Events, banners) * pvpBannerPct(&c.Pvp.Events, banners, rival) / percent
	if result.Banners != want || server.PvpEvent.Banners != banners+want {
		t.Errorf("won %d banners against a bot with %d, want %d", result.Banners, rival, want)
	}
}
