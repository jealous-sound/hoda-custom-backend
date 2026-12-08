package economy

import (
	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

type LadderStandings interface {
	WeeklyRank(week int64) (rank int, ranked bool)
}

type noLadder struct{}

func (noLadder) WeeklyRank(int64) (int, bool) {
	return 0, false
}

type LadderWeekReward struct {
	Week int64 `json:"week"`
	Rank int   `json:"rank"`
	Gems int   `json:"gems"`
}

func ladderBotsAhead(rules *catalog.PvpRules, trophies int, day int64) int {
	ahead := 0
	for bot := range rules.Bots {
		if botTrophies(rules, bot, day) > trophies {
			ahead++
		}
	}
	return ahead
}

func LadderRank(rules *catalog.PvpRules, trophies, rivalsAhead int, at int64) int {
	return 1 + ladderBotsAhead(rules, trophies, pvpDay(at)) + rivalsAhead
}

func FinishedLadderWeek(rules *catalog.PvpRules, at int64) int64 {
	return rules.LadderRewards.Week(at) - 1
}

func LadderWeekLastSecond(rules *catalog.PvpRules, week int64) int64 {
	return rules.LadderRewards.WeekStart(week+1) - 1
}

type LadderWeekStanding struct {
	LadderWeekReward
	Claimed bool `json:"claimed"`
}

func FinishedLadderStanding(
	rules *catalog.PvpRules, server *profile.ServerState, standings LadderStandings, week int64,
) (LadderWeekStanding, bool) {
	rank, ranked := standings.WeeklyRank(week)
	gems := rules.LadderRewards.Gems(rank)
	if !ranked || gems == 0 {
		return LadderWeekStanding{}, false
	}
	reward := LadderWeekReward{Week: week, Rank: rank, Gems: gems}
	return LadderWeekStanding{LadderWeekReward: reward, Claimed: server.LadderWeekPaid >= week}, true
}

func PendingLadderReward(
	rules *catalog.PvpRules, server *profile.ServerState, standings LadderStandings, week int64,
) (LadderWeekReward, bool) {
	standing, placed := FinishedLadderStanding(rules, server, standings, week)
	if !placed || standing.Claimed {
		return LadderWeekReward{}, false
	}
	return standing.LadderWeekReward, true
}

type LadderClaimRequest struct {
	Week int64 `json:"week"`
}

func (p *player) ClaimPvpLadder(request LadderClaimRequest) (BattleResult, error) {
	rules := &p.catalog.Pvp
	if request.Week != FinishedLadderWeek(rules, p.now.Unix()) {
		return BattleResult{}, refuse(Unavailable, "ladder week %d is not the one that just finished", request.Week)
	}
	if p.server.LadderWeekPaid >= request.Week {
		return BattleResult{}, refuse(Unavailable, "ladder week %d is already claimed", request.Week)
	}
	reward, pending := PendingLadderReward(rules, p.server, p.ladder, request.Week)
	if !pending {
		return BattleResult{}, refuse(Unavailable, "no ladder reward for week %d", request.Week)
	}
	p.server.LadderWeekPaid = reward.Week
	p.addGems(int64(reward.Gems))
	return BattleResult{Gems: int64(reward.Gems), LadderRank: reward.Rank, Granted: p.granted}, nil
}
