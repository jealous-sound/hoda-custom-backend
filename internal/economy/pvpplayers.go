package economy

import (
	"cmp"
	"hash/fnv"
	"slices"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

type LadderPlayer struct {
	ID             string
	Trophies       int
	MatchedAttacks []int64
}

type LadderDefender struct {
	Opponent       DuelOpponent
	MatchedAttacks []int64
}

type LadderPlayers interface {
	Listed() ([]LadderPlayer, error)
	Defender(playerID string, defence Defence) (defender LadderDefender, standing bool)
}

type nobodyOnLadder struct{}

func (nobodyOnLadder) Listed() ([]LadderPlayer, error) {
	return nil, nil
}

func (nobodyOnLadder) Defender(string, Defence) (LadderDefender, bool) {
	return LadderDefender{}, false
}

func inTrophyWindow(rules *catalog.PvpRules, trophies, rival int) bool {
	gap := rival - trophies
	return gap >= -rules.Matchmaking.WindowBelow && gap <= rules.Matchmaking.WindowAbove
}

func withinADay(attacks []int64, now int64) []int64 {
	return slices.DeleteFunc(slices.Clone(attacks), func(at int64) bool { return at+secondsPerDay <= now })
}

func noteMatchedAttack(defender *profile.ServerState, at int64) {
	defender.MatchedAttacks = append(withinADay(defender.MatchedAttacks, at), at)
}

func passOver(server *profile.ServerState, offered *profile.PvpMatch, day int64) {
	if server.PvpPassed.Day != day {
		server.PvpPassed = profile.PassedPlayers{Day: day}
	}
	if offered != nil && offered.Player != "" {
		server.PvpPassed.Players = append(server.PvpPassed.Players, offered.Player)
	}
}

func passedOver(server *profile.ServerState, playerID string, day int64) bool {
	return server.PvpPassed.Day == day && slices.Contains(server.PvpPassed.Players, playerID)
}

func (p *player) mayMatch(playerID string, matchedAttacks []int64, stats *pvpStats) error {
	now := p.now.Unix()
	if err := stats.mayAttack(playerID, now); err != nil {
		return err
	}
	if len(withinADay(matchedAttacks, now)) >= p.catalog.Pvp.Matchmaking.PlayerAttacksPerDay {
		return refuse(OpponentChanged, "%s has met enough matched attackers today", playerID)
	}
	return nil
}

func drawOrder(roll uint32, playerID string) uint32 {
	id := fnv.New32a()
	id.Write([]byte(playerID))
	return pvpMix(roll, id.Sum32())
}

func (p *player) drawLadderPlayer(stats *pvpStats, roll uint32) (*DuelOpponent, error) {
	listed, err := p.players.Listed()
	if err != nil {
		return nil, err
	}
	day := pvpDay(p.now.Unix())
	candidates := slices.DeleteFunc(slices.Clone(listed), func(rival LadderPlayer) bool {
		return !inTrophyWindow(&p.catalog.Pvp, stats.Trophies, rival.Trophies) ||
			passedOver(p.server, rival.ID, day) || p.mayMatch(rival.ID, rival.MatchedAttacks, stats) != nil
	})
	slices.SortFunc(candidates, func(a, b LadderPlayer) int {
		return cmp.Or(cmp.Compare(drawOrder(roll, a.ID), drawOrder(roll, b.ID)), cmp.Compare(a.ID, b.ID))
	})
	for _, rival := range candidates {
		defender, standing := p.players.Defender(rival.ID, LadderDefence)
		if standing && p.catalog.Battle.Fields(duelSide(p.catalog.Battle, defender.Opponent)) {
			return &defender.Opponent, nil
		}
	}
	return nil, nil
}

func (p *player) matchedPlayer(match *profile.PvpMatch, stats *pvpStats) (pvpOpponent, battle.Side, error) {
	defender, standing := p.players.Defender(match.Player, DefenceFor(match.Event))
	enemy := duelSide(p.catalog.Battle, defender.Opponent)
	firstMeeting := match.Retry == 0
	if firstMeeting && !standing || len(enemy.Units) == 0 {
		return pvpOpponent{}, battle.Side{}, refuse(OpponentChanged, "%s left the ladder", match.Player)
	}
	if firstMeeting {
		if err := p.mayMatch(match.Player, defender.MatchedAttacks, stats); err != nil {
			return pvpOpponent{}, battle.Side{}, err
		}
	}
	stats.noteAttack(match.Player, p.now.Unix())
	return pvpOpponent{
		level: duelLevel(defender.Opponent.Level), trophies: max(defender.Opponent.Trophies, 0),
		banners: defender.Opponent.Banners, seed: match.Seed, name: defender.Opponent.Name, player: match.Player,
		matched: firstMeeting,
	}, enemy, nil
}
