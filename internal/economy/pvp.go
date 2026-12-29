package economy

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	pvpLevelSalt           = 0x51ED27
	pvpEventSalt           = 0x4E11A9
	pvpEventSkillJitterPct = 25
	pvpMaxLevel            = 100
	EventClaimCycles       = 8
	mixGolden              = 0x9E3779B1
	mixFirst               = 0x85EBCA77
	mixSecond              = 0xC2B2AE3D
)

func pvpMix(a, b uint32) uint32 {
	h := a ^ (b * mixGolden)
	h ^= h >> 15
	h *= mixFirst
	h ^= h >> 13
	h *= mixSecond
	return h ^ (h >> 16)
}

func pvpRoll(seed, salt uint32, count int) int {
	if count <= 0 {
		return 0
	}
	return int(pvpMix(seed, salt) % uint32(count))
}

func pvpOpponentLevel(rules *catalog.PvpRules, level int, seed uint32) int {
	if seed == 0 {
		seed = 1
	}
	spread := rules.Matchmaking.LevelSpread
	return min(max(level+pvpRoll(seed, pvpLevelSalt, spread*2+1)-spread, 1), pvpMaxLevel)
}

func pvpGold(rules *catalog.PvpRules, opponentLevel int, won bool) int64 {
	gold := int64(rules.Rewards.WinGoldBase + rules.Rewards.WinGoldPerLevel*opponentLevel)
	if won {
		return gold
	}
	return gold * int64(rules.Rewards.LossGoldPct) / 100
}

func pvpXP(rules *catalog.PvpRules, opponentLevel int, won bool) int64 {
	xp := int64(rules.Rewards.WinXPBase + rules.Rewards.WinXPPerLevel*opponentLevel)
	if won {
		return xp
	}
	return xp * int64(rules.Rewards.LossXPPct) / 100
}

func maxBannersPerWin(events *catalog.PvpEvents, banners int) int {
	ladder := events.LadderBanners
	step := max(ladder/events.WinBannersStepsToPeak, 1)
	midpoint := ladder / 2
	if banners <= midpoint {
		return events.WinBannersStart + banners/step
	}
	peak := events.WinBannersStart + events.WinBannersPeakBonus
	full := percent * ladder
	return peak * full / (full + events.WinBannersDeclinePct*(banners-midpoint))
}

func maxBannersFromLeaderboard(events *catalog.PvpEvents, banners int) int {
	climbed := min(max(banners, 0), events.LadderBanners)
	return events.LeaderboardWinBanners * (events.LadderBanners - climbed) / events.LadderBanners
}

func pvpBannerPct(events *catalog.PvpEvents, banners, opponentBanners int) int {
	lead := min(max(banners-opponentBanners, 0), events.WinBannersFloorLead)
	return percent - (percent-events.WinBannersFloorPct)*lead/events.WinBannersFloorLead
}

func bannersWon(events *catalog.PvpEvents, banners, stakePct int, fromLeaderboard bool) int {
	won := maxBannersPerWin(events, banners) * stakePct / percent
	if fromLeaderboard {
		return min(won, maxBannersFromLeaderboard(events, banners))
	}
	return won
}

func botBanners(rules *catalog.PvpRules, bot int, cycle, elapsed int64) int64 {
	bots := int64(len(rules.Bots))
	standing := int64(bot+1) * int64(bot+1)
	full := rules.Events.TopBotBanners * standing / (bots * bots)
	seed := pvpMix(uint32(bot), uint32(cycle))
	full = full * int64(100-pvpEventSkillJitterPct+pvpRoll(seed, pvpEventSalt, pvpEventSkillJitterPct*2+1)) / 100
	return full * elapsed / rules.Events.DurationSeconds
}

func botsAhead(rules *catalog.PvpRules, banners int, cycle, elapsed int64) int {
	ahead := 0
	for bot := range rules.Bots {
		if botBanners(rules, bot, cycle, elapsed) > int64(banners) {
			ahead++
		}
	}
	return ahead
}

func EventRank(rules *catalog.PvpRules, rivals EventStandings, banners int, cycle, elapsed int64) int {
	return 1 + botsAhead(rules, banners, cycle, elapsed) + rivals.RivalsAhead(cycle, banners)
}

func FinalEventRank(rules *catalog.PvpRules, rivals EventStandings, finished profile.PvpEventResult) int {
	return EventRank(rules, rivals, finished.Banners, finished.Cycle, rules.Events.DurationSeconds)
}

func claimWindowEnded(finished, running int64) bool {
	return running-finished > EventClaimCycles
}

func eventResultsAt(server *profile.ServerState, running int64) []profile.PvpEventResult {
	results := slices.Clone(server.PvpResults)
	if state := server.PvpEvent; state.Cycle != running && state.Banners > 0 {
		results = append(results, profile.PvpEventResult{Cycle: state.Cycle, Banners: state.Banners})
	}
	return slices.DeleteFunc(results, func(finished profile.PvpEventResult) bool {
		return claimWindowEnded(finished.Cycle, running)
	})
}

type EventStanding struct {
	Cycle int64 `json:"cycle"`
	Rank  int   `json:"rank"`
}

func UnclaimedEventStandings(
	rules *catalog.PvpRules, server *profile.ServerState, rivals EventStandings, now time.Time,
) []EventStanding {
	standings := []EventStanding{}
	for _, finished := range eventResultsAt(server, now.Unix()/rules.Events.DurationSeconds) {
		if !finished.Claimed {
			standings = append(standings, EventStanding{
				Cycle: finished.Cycle, Rank: FinalEventRank(rules, rivals, finished),
			})
		}
	}
	return standings
}

func (p *player) eventDetails(cycle int64) *catalog.PvpEventDetails {
	return p.catalog.Pvp.Events.ForCycle(cycle)
}

func (p *player) syncPvpEvent() {
	settleFinishedEvents(p.server, p.now.Unix()/p.catalog.Pvp.Events.DurationSeconds)
}

func settleFinishedEvents(server *profile.ServerState, running int64) {
	server.PvpResults = eventResultsAt(server, running)
	if server.PvpEvent.Cycle != running {
		server.PvpEvent = profile.PvpEventState{Cycle: running}
	}
}

func (p *player) payPvpReward(reward catalog.PvpReward, result *BattleResult) error {
	result.Gold = saturatingAdd(result.Gold, int64(reward.Gold))
	result.Gems = saturatingAdd(result.Gems, int64(reward.Gems))
	for _, prize := range reward.Prizes {
		if err := p.grantPrize(prize); err != nil {
			return err
		}
	}
	return nil
}

func (p *player) grantPrize(prize catalog.PvpPrize) error {
	switch prize.Kind {
	case catalog.PrizeUnit:
		return p.grantHeroes(slices.Repeat([]string{prize.ID}, prize.Count))
	case catalog.PrizeGear:
		return p.grantGear(prize.ID, prize.Count)
	case catalog.PrizeRune:
		return p.grantRunes(slices.Repeat([]string{prize.ID}, prize.Count))
	case catalog.PrizeTome:
		return p.grantTomes(prize.Count)
	case catalog.PrizeVoucher:
		p.granted.Vouchers = append(p.granted.Vouchers, slices.Repeat([]int{prize.Index}, prize.Count)...)
		return p.addVoucher(prize.Index, prize.Count)
	}
	return nil
}

func rewardUnits(reward catalog.PvpReward) int {
	units := 0
	for _, prize := range reward.Prizes {
		if prize.Kind == catalog.PrizeUnit {
			units += prize.Count
		}
	}
	return units
}

func (p *player) payMilestones(result *BattleResult) error {
	state := &p.server.PvpEvent
	milestones := p.eventDetails(state.Cycle).Milestones
	room := p.rosterRoom()
	for state.MilestonesPaid < len(milestones) {
		next := milestones[state.MilestonesPaid]
		units := rewardUnits(next.PvpReward)
		if state.Banners < next.Banners || units > room {
			break
		}
		if err := p.payPvpReward(next.PvpReward, result); err != nil {
			return err
		}
		room -= units
		state.MilestonesPaid++
	}
	return nil
}

func (p *player) startPvp(request BattleStartRequest) (battleStart, error) {
	if err := p.refuseWithoutDefence(); err != nil {
		return battleStart{}, err
	}
	if request.Event {
		p.syncPvpEvent()
	}
	stats := readPvpStats(p.doc)
	rival, enemy, changer, err := p.pvpRival(request, &stats)
	if err != nil {
		return battleStart{}, err
	}
	if err := stats.write(p.doc); err != nil {
		return battleStart{}, err
	}
	pending := profile.PendingBattle{PvpEvent: request.Event, Opponent: profile.PendingRival{
		Bot: rival.bot, Squad: rival.squad, Level: rival.level, Trophies: rival.trophies, Seed: rival.seed,
		Name: rival.name, Player: rival.player, Matched: rival.matched,
	}}
	matched := request.Duel == "" && request.RevengeAt == 0
	if request.Event {
		pending.BannerPct = pvpBannerPct(&p.catalog.Pvp.Events, p.server.PvpEvent.Banners, rival.banners)
		pending.FromLeaderboard = !matched || p.server.PvpMatch.Chosen
	}
	if matched {
		pending.Retry = p.server.PvpMatch.Retry
	}
	start := battleStart{pending: pending, enemy: enemy, changer: changer, matched: matched}
	if request.Event {
		start.squadRule = p.eventRuleFor(matched)
		start.pending.Side = start.squadRule.side
	}
	return start, nil
}

func (p *player) eventRuleFor(matched bool) *eventSquadRule {
	data := p.catalog.Battle
	if match := p.server.PvpMatch; matched && match != nil {
		return &eventSquadRule{cycle: data.PvpEventCycle(match.At), side: match.Side}
	}
	return &eventSquadRule{cycle: data.PvpEventCycle(p.now.Unix()), side: battle.AnyEventSide}
}

func (p *player) settlePvp(pending profile.PendingBattle, outcome battle.Outcome) (BattleResult, error) {
	rules := &p.catalog.Pvp
	stats := readPvpStats(p.doc)
	rival := pvpOpponent{
		bot: pending.Opponent.Bot, squad: pending.Opponent.Squad, level: pending.Opponent.Level,
		trophies: pending.Opponent.Trophies, seed: pending.Opponent.Seed, name: pending.Opponent.Name,
		player: pending.Opponent.Player, matched: pending.Opponent.Matched,
	}
	result := BattleResult{}
	gold := pvpGold(rules, rival.level, outcome.Won)
	if pending.PvpEvent {
		p.syncPvpEvent()
		state := &p.server.PvpEvent
		earned := rules.Events.LossBanners
		if outcome.Won {
			earned = bannersWon(&rules.Events, state.Banners, pending.BannerPct, pending.FromLeaderboard)
		}
		state.Banners += earned
		result.Banners = earned
		result.Cycle = state.Cycle
		p.count(statEventBanners, int64(earned))
		if outcome.SquadBuffed && !state.Buffed {
			state.Buffed = true
			p.count(statEventBuffedSquads, 1)
		}
		milestones := BattleResult{}
		if err := p.payMilestones(&milestones); err != nil {
			return BattleResult{}, err
		}
		gold = saturatingAdd(gold, milestones.Gold)
		result.Gems = milestones.Gems
		elapsed := p.now.Unix() % rules.Events.DurationSeconds
		result.EventRank = EventRank(rules, p.rivals, state.Banners, state.Cycle, elapsed)
	}
	attackerTrophies := stats.Trophies
	result.TrophyDelta = p.recordAttack(&stats, rival, outcome.Won, pending.PvpEvent, result.Banners)
	result.Strike = p.strikeOn(rival, attackerTrophies, result.TrophyDelta, outcome.Won, pending.PvpEvent)
	if err := p.simulateDefense(&stats); err != nil {
		return BattleResult{}, err
	}
	if err := stats.write(p.doc); err != nil {
		return BattleResult{}, err
	}
	if !outcome.Won {
		p.rememberLoss(pending)
	}
	xp := pvpXP(rules, rival.level, outcome.Won)
	return result, p.payBattle(&result, gold, xp, outcome.Crits, outcome.Won)
}

func ClaimGuildAward(c *catalog.Catalog, raw json.RawMessage, server *profile.ServerState, reward catalog.PvpReward,
	rank int, now time.Time, luck SeedSource,
) (json.RawMessage, BattleResult, error) {
	p, err := openPlayer(c, raw, server, now, luck)
	if err != nil {
		return nil, BattleResult{}, err
	}
	if rewardUnits(reward) > p.rosterRoom() {
		return nil, BattleResult{}, refuse(InventoryFull, "roster has no room for the guild prizes")
	}
	result := BattleResult{EventRank: rank}
	if err := p.payPvpReward(reward, &result); err != nil {
		return nil, BattleResult{}, err
	}
	p.addGold(result.Gold)
	p.addGems(result.Gems)
	result.Granted = p.granted
	encoded, err := p.close()
	if err != nil {
		return nil, BattleResult{}, err
	}
	return encoded, result, nil
}

type EventClaimRequest struct {
	Cycle int64 `json:"cycle"`
}

func (p *player) ClaimPvpEvent(request EventClaimRequest) (BattleResult, error) {
	p.syncPvpEvent()
	rules := &p.catalog.Pvp
	for i := range p.server.PvpResults {
		entry := &p.server.PvpResults[i]
		if entry.Cycle != request.Cycle {
			continue
		}
		if entry.Claimed {
			return BattleResult{}, refuse(Unavailable, "event %d is already claimed", request.Cycle)
		}
		rank := FinalEventRank(rules, p.rivals, *entry)
		result := BattleResult{EventRank: rank, Banners: entry.Banners}
		if reward, rewarded := p.eventDetails(entry.Cycle).RankReward(rank); rewarded {
			if rewardUnits(reward) > p.rosterRoom() {
				return BattleResult{}, refuse(InventoryFull, "roster has no room for the event prizes")
			}
			if err := p.payPvpReward(reward, &result); err != nil {
				return BattleResult{}, err
			}
		}
		entry.Claimed = true
		p.addGold(result.Gold)
		p.addGems(result.Gems)
		result.Granted = p.granted
		return result, nil
	}
	return BattleResult{}, refuse(Unavailable, "no finished event %d to claim", request.Cycle)
}
