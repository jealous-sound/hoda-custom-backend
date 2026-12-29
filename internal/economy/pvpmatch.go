package economy

import (
	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	pvpMatchSalt  = 0x6C2E95
	pvpRetryLimit = 3
)

type PvpMatchRequest struct {
	Event   bool `json:"event"`
	Bot     *int `json:"bot"`
	Next    bool `json:"next"`
	Side    int  `json:"side"`
	Players bool `json:"players"`
	Retry   bool `json:"retry"`
}

func (r PvpMatchRequest) takesPlayers() bool {
	return r.Players && !r.Event && r.Bot == nil
}

func (s *pvpStats) spendNext(limit int, day int64) bool {
	if s.NextsDay != day {
		s.NextsUsed, s.NextsDay = 0, day
	}
	if s.NextsUsed >= limit {
		return false
	}
	s.NextsUsed++
	return true
}

func pvpMatchSeed(roll uint32, event bool, bot int) uint32 {
	choice := uint32(bot+1) * 2
	if event {
		choice++
	}
	return nonZeroSeed(pvpMix(pvpMix(roll, pvpMatchSalt), choice))
}

func (p *player) pvpRollSeed() (uint32, error) {
	if p.server.PvpRoll == 0 {
		roll, err := p.seeds()
		if err != nil {
			return 0, err
		}
		p.server.PvpRoll = nonZeroSeed(roll)
	}
	return p.server.PvpRoll, nil
}

func (p *player) offer(match profile.PvpMatch, rival *DuelOpponent) BattleResult {
	p.server.PvpMatches++
	match.ID = p.server.PvpMatches
	stored := match
	p.server.PvpMatch = &stored
	p.server.PvpLost = nil
	return BattleResult{Match: &match, Rival: rival, Granted: p.granted}
}

func (p *player) inRunningEvent(match *profile.PvpMatch) bool {
	data := p.catalog.Battle
	return data.PvpEventCycle(match.At) == data.PvpEventCycle(p.now.Unix())
}

func (p *player) rememberLoss(pending profile.PendingBattle) {
	rival := pending.Opponent
	p.server.PvpLost = &profile.PvpMatch{
		Event: pending.PvpEvent, Chosen: pending.FromLeaderboard, Bot: rival.Bot, Squad: rival.Squad,
		Level: rival.Level, Trophies: rival.Trophies, Seed: rival.Seed, At: pending.StartedAt, Side: pending.Side,
		Player: rival.Player, Retry: pending.Retry,
	}
}

func (p *player) retryLostDuel(event bool) (BattleResult, error) {
	lost := p.server.PvpLost
	switch {
	case lost == nil || lost.Event != event:
		return BattleResult{}, refuse(Unavailable, "no lost duel to retry")
	case lost.Retry >= pvpRetryLimit:
		return BattleResult{}, refuse(CounterLimit, "this duel was already retried %d times", lost.Retry)
	case event && !p.inRunningEvent(lost):
		return BattleResult{}, refuse(OpponentChanged, "the event of the lost duel ended")
	}
	if event {
		p.syncPvpEvent()
	}
	match := *lost
	match.At = p.now.Unix()
	match.Retry++
	if match.Player == "" {
		return p.offer(match, nil), nil
	}
	defender, _ := p.players.Defender(match.Player, DefenceFor(event))
	rival := defender.Opponent
	if !p.catalog.Battle.Fields(duelSide(p.catalog.Battle, rival)) {
		return BattleResult{}, refuse(OpponentChanged, "%s has no squad left to fight", match.Player)
	}
	match.Level, match.Trophies = duelLevel(rival.Level), max(rival.Trophies, 0)
	return p.offer(match, &rival), nil
}

func (p *player) MatchPvp(request PvpMatchRequest) (BattleResult, error) {
	if request.Retry {
		return p.retryLostDuel(request.Event)
	}
	data := p.catalog.Battle
	bot := -1
	if request.Bot != nil {
		bot = *request.Bot
		if bot < 0 || bot >= data.PvpBotCount() {
			return BattleResult{}, refuse(Unavailable, "no pvp bot %d", bot)
		}
		if request.Next {
			return BattleResult{}, refuse(Unavailable, "a chosen bot has no next opponent")
		}
	}
	now := p.now.Unix()
	sides := 0
	if request.Event {
		sides = data.PvpEventSides(data.PvpEventCycle(now))
	}
	if request.Side < 0 || request.Side >= max(sides, 1) {
		return BattleResult{}, refuse(Unavailable, "this event has no side %d", request.Side)
	}
	stats := readPvpStats(p.doc)
	if request.Next {
		if !stats.spendNext(p.catalog.Pvp.Matchmaking.DailyNexts, pvpDay(now)) {
			return BattleResult{}, refuse(CounterLimit, "no next opponents left today")
		}
		if err := stats.write(p.doc); err != nil {
			return BattleResult{}, err
		}
		if request.takesPlayers() {
			passOver(p.server, p.server.PvpMatch, pvpDay(now))
		}
		p.server.PvpRoll = 0
	}
	roll, err := p.pvpRollSeed()
	if err != nil {
		return BattleResult{}, err
	}
	p.syncPvpEvent()
	seed := pvpMatchSeed(roll, request.Event, bot)
	level, day := p.account.levelForPvp(), pvpDay(now)
	match := profile.PvpMatch{Event: request.Event, Chosen: request.Bot != nil, Seed: seed, At: now, Side: request.Side}
	var rival *DuelOpponent
	if request.takesPlayers() {
		if rival, err = p.drawLadderPlayer(&stats, roll); err != nil {
			return BattleResult{}, err
		}
	}
	var opponent battle.PvpOpponent
	switch {
	case rival != nil:
		match.Player = rival.ID
		opponent.Level, opponent.Trophies = duelLevel(rival.Level), max(rival.Trophies, 0)
	case request.Bot != nil && request.Event:
		opponent = data.PvpEventOpponentFromBot(bot, level, now, request.Side, seed)
	case request.Bot != nil:
		opponent = data.PvpOpponentFromBot(bot, level, day, seed)
	case request.Event:
		opponent = data.PvpEventOpponent(level, p.server.PvpEvent.Banners, now, request.Side, seed)
	default:
		opponent = data.PvpLadderOpponent(level, stats.Trophies, day, seed)
	}
	match.Bot, match.Squad, match.Level, match.Trophies = opponent.Bot, opponent.Squad, opponent.Level, opponent.Trophies
	return p.offer(match, rival), nil
}

func (p *player) matchedRival(request BattleStartRequest, stats *pvpStats) (
	pvpOpponent, battle.Side, *battle.Changer, error,
) {
	if request.Match == 0 {
		return pvpOpponent{}, battle.Side{}, nil, refuse(Unavailable, "match an opponent with pvp_match first")
	}
	match := p.server.PvpMatch
	if match == nil || match.ID != request.Match || match.Event != request.Event {
		return pvpOpponent{}, battle.Side{}, nil, refuse(OpponentChanged, "opponent %d is no longer offered",
			request.Match)
	}
	data := p.catalog.Battle
	cycle := data.PvpEventCycle(match.At)
	if match.Event && !p.inRunningEvent(match) {
		return pvpOpponent{}, battle.Side{}, nil, refuse(OpponentChanged, "opponent %d was matched in an ended event",
			match.ID)
	}
	var changer *battle.Changer
	if match.Event {
		changer = data.PvpEventChanger(cycle)
	}
	if match.Player != "" {
		rival, enemy, err := p.matchedPlayer(match, stats)
		return rival, enemy, changer, err
	}
	opponent := battle.PvpOpponent{
		Bot: match.Bot, Squad: match.Squad, Level: match.Level, Trophies: match.Trophies, Seed: match.Seed,
	}
	enemy, err := data.PvpRoster(opponent)
	if err != nil {
		return pvpOpponent{}, battle.Side{}, nil, refuse(Unavailable, "%v", err)
	}
	rival := rivalOf(opponent)
	if match.Event {
		rules := &p.catalog.Pvp
		rival.banners = int(botBanners(rules, match.Bot, cycle, match.At%rules.Events.DurationSeconds))
	}
	return rival, enemy, changer, nil
}

func (p *player) useUpPvpMatch() {
	p.server.PvpMatch = nil
	p.server.PvpRoll = 0
}
