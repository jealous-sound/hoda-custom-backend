package economy

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

type closedWeek struct {
	week int64
	rank int
}

func (c closedWeek) WeeklyRank(week int64) (int, bool) {
	return c.rank, c.rank > 0 && week == c.week
}

func claimLadder(t *testing.T, raw json.RawMessage, server *profile.ServerState, week int64, standings LadderStandings) (
	map[string]any, BattleResult, error,
) {
	t.Helper()
	next, result, err := ActWith(mustCatalog(t), raw, server, ActionPvpLadderClaim, []byte(`{"week":`+itoa(week)+`}`),
		ruleNow, Env{Luck: steadyLuck, Ladder: standings})
	if err != nil {
		return nil, result, err
	}
	return asMap(t, next), result, nil
}

func TestAFinishedLadderWeekPaysItsBracketOnce(t *testing.T) {
	c := mustCatalog(t)
	finished := FinishedLadderWeek(&c.Pvp, ruleNow.Unix())
	raw := gameProfile(t, nil)
	gemsBefore := number(t, asMap(t, raw), "account", "gems")
	server := &profile.ServerState{StoreRNG: 3}
	standings := closedWeek{week: finished, rank: 51}

	doc, result, err := claimLadder(t, raw, server, finished, standings)
	if err != nil {
		t.Fatal(err)
	}
	want := c.Pvp.LadderRewards.Gems(51)
	if result.Gems != int64(want) || result.LadderRank != 51 || server.LadderWeekPaid != finished {
		t.Fatalf("claim = %+v with week %d paid, want %d gems for rank 51 of week %d", result, server.LadderWeekPaid,
			want, finished)
	}
	if got := number(t, doc, "account", "gems"); got != gemsBefore+float64(want) {
		t.Fatalf("gems = %v, want %v", got, gemsBefore+float64(want))
	}
	_, again, err := claimLadder(t, reencode(t, doc), server, finished, standings)
	if refusalCode(err) != Unavailable || again.Gems != 0 {
		t.Fatalf("second claim of week %d: %+v, %v", finished, again, err)
	}
}

func TestAPaidLadderWeekStaysAStandingWithoutAReward(t *testing.T) {
	c := mustCatalog(t)
	finished := FinishedLadderWeek(&c.Pvp, ruleNow.Unix())
	standings := closedWeek{week: finished, rank: 51}
	server := &profile.ServerState{}
	want := LadderWeekReward{Week: finished, Rank: 51, Gems: c.Pvp.LadderRewards.Gems(51)}

	standing, placed := FinishedLadderStanding(&c.Pvp, server, standings, finished)
	if !placed || standing != (LadderWeekStanding{LadderWeekReward: want}) {
		t.Fatalf("unpaid week %d stands at %+v (placed %v), want %+v", finished, standing, placed, want)
	}
	server.LadderWeekPaid = finished
	standing, placed = FinishedLadderStanding(&c.Pvp, server, standings, finished)
	if !placed || standing != (LadderWeekStanding{LadderWeekReward: want, Claimed: true}) {
		t.Fatalf("paid week %d stands at %+v (placed %v), want %+v claimed", finished, standing, placed, want)
	}
	if reward, pending := PendingLadderReward(&c.Pvp, server, standings, finished); pending {
		t.Fatalf("paid week %d still pays %+v", finished, reward)
	}
	if standing, placed := FinishedLadderStanding(&c.Pvp, server, closedWeek{}, finished); placed {
		t.Fatalf("an unranked player stands at %+v", standing)
	}
}

func TestEveryLadderBracketEdgePaysItsOwnGems(t *testing.T) {
	c := mustCatalog(t)
	finished := FinishedLadderWeek(&c.Pvp, ruleNow.Unix())
	raw := gameProfile(t, nil)
	for _, bracket := range c.Pvp.LadderRewards.Brackets {
		for _, rank := range []int{bracket.First, bracket.Last} {
			_, result, err := claimLadder(t, raw, &profile.ServerState{StoreRNG: 3}, finished,
				closedWeek{week: finished, rank: rank})
			if err != nil || result.Gems != int64(bracket.Gems) {
				t.Errorf("rank %d paid %d gems (%v), want %d", rank, result.Gems, err, bracket.Gems)
			}
		}
	}
	brackets := c.Pvp.LadderRewards.Brackets
	belowTheTable := brackets[len(brackets)-1].Last + 1
	_, result, err := claimLadder(t, raw, &profile.ServerState{StoreRNG: 3}, finished,
		closedWeek{week: finished, rank: belowTheTable})
	if refusalCode(err) != Unavailable || result.Gems != 0 {
		t.Errorf("rank %d below the table: %+v, %v", belowTheTable, result, err)
	}
}

func TestOnlyTheWeekThatJustFinishedCanBeClaimed(t *testing.T) {
	c := mustCatalog(t)
	finished := FinishedLadderWeek(&c.Pvp, ruleNow.Unix())
	raw := gameProfile(t, nil)
	for name, week := range map[string]int64{"running": finished + 1, "older": finished - 1, "unknown": 0} {
		server := &profile.ServerState{StoreRNG: 3}
		_, result, err := claimLadder(t, raw, server, week, closedWeek{week: week, rank: 1})
		if refusalCode(err) != Unavailable || result.Gems != 0 || server.LadderWeekPaid != 0 {
			t.Errorf("claiming the %s week %d: %+v, %v", name, week, result, err)
		}
	}
}

func TestAnUnrankedPlayerHasNoLadderReward(t *testing.T) {
	c := mustCatalog(t)
	finished := FinishedLadderWeek(&c.Pvp, ruleNow.Unix())
	raw := gameProfile(t, nil)
	server := &profile.ServerState{StoreRNG: 3}
	if _, _, err := act(t, raw, server, ActionPvpLadderClaim, `{"week":`+itoa(finished)+`}`); refusalCode(err) != Unavailable {
		t.Fatalf("claim without standings: %v", err)
	}
	if _, pending := PendingLadderReward(&c.Pvp, server, noLadder{}, finished); pending {
		t.Fatal("an unranked player has a pending reward")
	}
	if _, pending := PendingLadderReward(&c.Pvp, &profile.ServerState{LadderWeekPaid: finished},
		closedWeek{week: finished, rank: 1}, finished); pending {
		t.Fatal("a paid week is still pending")
	}
	reward, pending := PendingLadderReward(&c.Pvp, &profile.ServerState{LadderWeekPaid: finished - 1},
		closedWeek{week: finished, rank: 1}, finished)
	if want := (LadderWeekReward{Week: finished, Rank: 1, Gems: c.Pvp.LadderRewards.Gems(1)}); !pending || reward != want {
		t.Fatalf("pending = %+v (%v), want %+v", reward, pending, want)
	}
}

func botsByTrophies(rules *catalog.PvpRules, day int64) []int {
	trophies := make([]int, len(rules.Bots))
	for bot := range rules.Bots {
		trophies[bot] = botTrophies(rules, bot, day)
	}
	slices.SortFunc(trophies, func(a, b int) int { return b - a })
	return trophies
}

func TestLadderRankCountsBotsAndRivalsWithMoreTrophies(t *testing.T) {
	c := mustCatalog(t)
	rules := &c.Pvp
	at := ruleNow.Unix()
	bots := botsByTrophies(rules, pvpDay(at))
	if rank := LadderRank(rules, bots[0], 0, at); rank != 1 {
		t.Fatalf("level with the top bot = rank %d, want 1", rank)
	}
	if rank := LadderRank(rules, bots[0]+1, 4, at); rank != 5 {
		t.Fatalf("above every bot behind 4 rivals = rank %d, want 5", rank)
	}
	fiftieth := bots[49]
	strictlyAhead := 0
	for _, trophies := range bots {
		if trophies > fiftieth {
			strictlyAhead++
		}
	}
	if rank := LadderRank(rules, fiftieth, 0, at); rank != strictlyAhead+1 {
		t.Fatalf("level with the fiftieth bot = rank %d, want %d", rank, strictlyAhead+1)
	}
	if rank := LadderRank(rules, 0, 0, at); rank > len(bots)+1 || rank < len(bots)/2 {
		t.Fatalf("no trophies = rank %d among %d bots", rank, len(bots))
	}
	nextDay := at + secondsPerDay
	if slices.Equal(bots, botsByTrophies(rules, pvpDay(nextDay))) {
		t.Fatal("bots hold the same trophies on the next day, so the closing day would not matter")
	}
}

func TestAWeekClosesOnItsLastSecond(t *testing.T) {
	c := mustCatalog(t)
	rules := &c.Pvp
	finished := FinishedLadderWeek(rules, ruleNow.Unix())
	last := LadderWeekLastSecond(rules, finished)
	if rules.LadderRewards.Week(last) != finished || rules.LadderRewards.Week(last+1) != finished+1 {
		t.Fatalf("week %d ends at %d, which falls in week %d", finished, last, rules.LadderRewards.Week(last))
	}
}
