package api

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/economy"
	"github.com/jealous-sound/hoda-custom-backend/internal/ladder"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	ladderPlayerLimit      = 100
	eventLadderPlayerLimit = 250
	ladderMaxAge           = 10 * time.Second
	rereadBeforeAClaim     = time.Duration(0)
	rereadToCloseAWeek     = time.Duration(0)
)

type ladderPlayer struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Level      int    `json:"level"`
	Trophies   int    `json:"trophies"`
	RenownRank int    `json:"renown_rank,omitempty"`
	VaultTier  int    `json:"vault_tier,omitempty"`
}

type ladderWeek struct {
	Week        int64                       `json:"week"`
	SecondsLeft int64                       `json:"seconds_left"`
	Rank        int                         `json:"rank"`
	Reward      *economy.LadderWeekReward   `json:"reward,omitempty"`
	Finished    *economy.LadderWeekStanding `json:"finished,omitempty"`
}

type ladderResponse struct {
	Players []ladderPlayer `json:"players"`
	Weekly  ladderWeek     `json:"weekly"`
}

type eventLadderPlayer struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Banners    int    `json:"banners"`
	RenownRank int    `json:"renown_rank,omitempty"`
	VaultTier  int    `json:"vault_tier,omitempty"`
}

type eventLadderResponse struct {
	Cycle   int64                   `json:"cycle"`
	Players []eventLadderPlayer     `json:"players"`
	Results []economy.EventStanding `json:"results"`
}

type summaryCache struct {
	mutex       sync.Mutex
	readAt      time.Time
	players     []profile.Summary
	everWasRead bool
}

func ranked(summary profile.Summary, fits profile.SlotRule) bool {
	foughtPvp := summary.PvpWins+summary.PvpLosses > 0
	return !summary.Unreadable && summary.Name != "" && foughtPvp && summary.DefendsLadder(fits)
}

func challengeableBanners(rival profile.Summary, cycle int64, fits profile.SlotRule) int {
	if !rival.DefendsEvents(fits) {
		return 0
	}
	return rival.EventBanners(cycle)
}

func (s *Server) readRankedPlayers() ([]profile.Summary, error) {
	summaries, err := s.profiles.Summaries()
	if err != nil {
		return nil, err
	}
	players := slices.DeleteFunc(summaries, func(summary profile.Summary) bool { return !ranked(summary, s.catalog.Battle.FitsSlot) })
	slices.SortFunc(players, func(a, b profile.Summary) int {
		return cmp.Or(cmp.Compare(b.Trophies, a.Trophies), cmp.Compare(a.PlayerID, b.PlayerID))
	})
	return players, nil
}

func (c *summaryCache) noOlderThan(
	maxAge time.Duration, now time.Time, read func() ([]profile.Summary, error),
) ([]profile.Summary, error) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if age := now.Sub(c.readAt); !c.everWasRead || age >= maxAge || age < 0 {
		players, err := read()
		if err != nil {
			return nil, err
		}
		c.players, c.readAt, c.everWasRead = players, now, true
	}
	return c.players, nil
}

func (s *Server) rankedByTrophies(maxAge time.Duration) ([]profile.Summary, error) {
	return s.rankedPlayers.noOlderThan(maxAge, s.now(), s.readRankedPlayers)
}

func (s *Server) everyStoredPlayer(maxAge time.Duration) ([]profile.Summary, error) {
	return s.storedSummaries.noOlderThan(maxAge, s.now(), s.profiles.Summaries)
}

func (s *Server) ladder(w http.ResponseWriter, _ *http.Request, player string) {
	players, err := s.rankedByTrophies(ladderMaxAge)
	if err != nil {
		s.log.Error("read ladder", "player", player, "error", err)
		writeError(w, http.StatusInternalServerError, "could not read the ladder")
		return
	}
	rivals := []ladderPlayer{}
	for _, listed := range players {
		if listed.PlayerID != player && len(rivals) < ladderPlayerLimit {
			rivals = append(rivals, ladderPlayer{
				ID: listed.PlayerID, Name: listed.Name, Level: max(listed.Level, 1), Trophies: listed.Trophies,
				RenownRank: economy.RenownRank(&s.catalog.Renown, listed.Experience),
				VaultTier:  economy.VaultTier(s.catalog, listed.VaultLocked),
			})
		}
	}
	weekly, err := s.ladderWeekOf(player, players)
	if err != nil {
		s.log.Error("read ladder week", "player", player, "error", err)
		writeError(w, http.StatusInternalServerError, "could not read the ladder")
		return
	}
	writeJSON(w, http.StatusOK, ladderResponse{Players: rivals, Weekly: weekly})
}

func rivalsWithMoreTrophies(byTrophies []profile.Summary, index int) int {
	first := index
	for first > 0 && byTrophies[first-1].Trophies == byTrophies[index].Trophies {
		first--
	}
	return first
}

func ladderRankOf(rules *catalog.PvpRules, byTrophies []profile.Summary, player string, at int64) int {
	for index, listed := range byTrophies {
		if listed.PlayerID == player {
			return economy.LadderRank(rules, listed.Trophies, rivalsWithMoreTrophies(byTrophies, index), at)
		}
	}
	return 0
}

func paidLadderRanks(rules *catalog.PvpRules, byTrophies []profile.Summary, at int64) map[string]int {
	ranks := map[string]int{}
	for index, listed := range byTrophies {
		rank := economy.LadderRank(rules, listed.Trophies, rivalsWithMoreTrophies(byTrophies, index), at)
		if rules.LadderRewards.Gems(rank) > 0 {
			ranks[listed.PlayerID] = rank
		}
	}
	return ranks
}

type weeklyLadder struct {
	weeks  *ladder.Weeks
	player string
}

func (l weeklyLadder) WeeklyRank(week int64) (int, bool) {
	return l.weeks.Rank(week, l.player)
}

func (s *Server) closeFinishedLadderWeek() {
	rules := &s.catalog.Pvp
	finished := economy.FinishedLadderWeek(rules, s.now().Unix())
	closed, err := s.ladderWeeks.Close(finished, func() (map[string]int, error) {
		players, err := s.rankedByTrophies(rereadToCloseAWeek)
		if err != nil {
			return nil, err
		}
		return paidLadderRanks(rules, players, economy.LadderWeekLastSecond(rules, finished)), nil
	})
	switch {
	case err != nil:
		s.log.Error("close ladder week", "week", finished, "error", err)
	case closed:
		s.log.Info("closed ladder week", "week", finished)
	}
}

func (s *Server) ladderWeekOf(player string, byTrophies []profile.Summary) (ladderWeek, error) {
	rules := &s.catalog.Pvp
	now := s.now().Unix()
	week := ladderWeek{
		Week: rules.LadderRewards.Week(now), SecondsLeft: rules.LadderRewards.SecondsLeft(now),
		Rank: ladderRankOf(rules, byTrophies, player, now),
	}
	record, err := s.profiles.Get(player)
	if errors.Is(err, profile.ErrNotFound) {
		return week, nil
	}
	if err != nil {
		return week, err
	}
	standings := weeklyLadder{weeks: s.ladderWeeks, player: player}
	finished := economy.FinishedLadderWeek(rules, now)
	standing, placed := economy.FinishedLadderStanding(rules, &record.Server, standings, finished)
	if !placed {
		return week, nil
	}
	week.Finished = &standing
	if !standing.Claimed {
		week.Reward = &standing.LadderWeekReward
	}
	return week, nil
}

type eventRivals struct {
	player string
	ranked []profile.Summary
	fits   profile.SlotRule
}

func (r eventRivals) RivalsAhead(cycle int64, banners int) int {
	ahead := 0
	for _, rival := range r.ranked {
		if rival.PlayerID != r.player && challengeableBanners(rival, cycle, r.fits) > banners {
			ahead++
		}
	}
	return ahead
}

type finalEventRivals struct {
	player   string
	entrants []profile.Summary
}

func (r finalEventRivals) RivalsAhead(cycle int64, banners int) int {
	ahead := 0
	for _, rival := range r.entrants {
		if rival.PlayerID != r.player && rival.EventBanners(cycle) > banners {
			ahead++
		}
	}
	return ahead
}

func (r eventRivals) top(cycle int64, c *catalog.Catalog) []eventLadderPlayer {
	players := []eventLadderPlayer{}
	for _, rival := range r.ranked {
		if banners := challengeableBanners(rival, cycle, r.fits); banners > 0 && rival.PlayerID != r.player {
			players = append(players, eventLadderPlayer{
				ID: rival.PlayerID, Name: rival.Name, Banners: banners,
				RenownRank: economy.RenownRank(&c.Renown, rival.Experience),
				VaultTier:  economy.VaultTier(c, rival.VaultLocked),
			})
		}
	}
	slices.SortFunc(players, func(a, b eventLadderPlayer) int {
		return cmp.Or(cmp.Compare(b.Banners, a.Banners), cmp.Compare(a.ID, b.ID))
	})
	return players[:min(len(players), eventLadderPlayerLimit)]
}

func (s *Server) finalEventRivals(player string, maxAge time.Duration) (finalEventRivals, error) {
	entrants, err := s.everyStoredPlayer(maxAge)
	return finalEventRivals{player: player, entrants: entrants}, err
}

func (s *Server) eventRivalsFor(player, action string) (economy.EventStandings, error) {
	switch action {
	case economy.ActionPvpEventClaim:
		return s.finalEventRivals(player, rereadBeforeAClaim)
	case economy.ActionBattle, economy.ActionBattleStart:
		ranked, err := s.rankedByTrophies(ladderMaxAge)
		return eventRivals{player: player, ranked: ranked, fits: s.catalog.Battle.FitsSlot}, err
	}
	return nil, nil
}

func (s *Server) eventLadder(w http.ResponseWriter, _ *http.Request, player string) {
	ranked, err := s.rankedByTrophies(ladderMaxAge)
	if err != nil {
		s.log.Error("read event ladder", "player", player, "error", err)
		writeError(w, http.StatusInternalServerError, "could not read the event ladder")
		return
	}
	rivals := eventRivals{player: player, ranked: ranked, fits: s.catalog.Battle.FitsSlot}
	running := s.currentCycle()
	reply := eventLadderResponse{
		Cycle: running, Players: rivals.top(running, s.catalog), Results: []economy.EventStanding{},
	}
	finished, err := s.finalEventRivals(player, ladderMaxAge)
	if err != nil {
		s.log.Error("read final event standings", "player", player, "error", err)
		writeError(w, http.StatusInternalServerError, "could not read the event ladder")
		return
	}
	record, err := s.profiles.Get(player)
	switch {
	case err == nil:
		reply.Results = economy.UnclaimedEventStandings(&s.catalog.Pvp, &record.Server, finished, s.now())
	case !errors.Is(err, profile.ErrNotFound):
		s.log.Error("read event standings", "player", player, "error", err)
		writeError(w, http.StatusInternalServerError, "could not read the event ladder")
		return
	}
	writeJSON(w, http.StatusOK, reply)
}

type duelRival struct {
	opponent       economy.DuelOpponent
	ranked         bool
	matchedAttacks []int64
}

func (s *Server) duelRival(playerID string, defence economy.Defence) (duelRival, error) {
	record, err := s.profiles.Get(playerID)
	if err != nil {
		return duelRival{}, err
	}
	opponent, err := economy.DuelOpponentFrom(s.catalog, playerID, record.Profile, s.now(), defence)
	if err != nil {
		return duelRival{}, err
	}
	summary, fits := profile.Summarize(record), s.catalog.Battle.FitsSlot
	if defence == economy.EventDefence {
		opponent.Banners = challengeableBanners(summary, s.currentCycle(), fits)
	}
	return duelRival{
		opponent: opponent, ranked: ranked(summary, fits), matchedAttacks: summary.MatchedAttacks,
	}, nil
}

type ladderPlayers struct {
	server *Server
	player string
}

func (l ladderPlayers) Listed() ([]economy.LadderPlayer, error) {
	ranked, err := l.server.rankedByTrophies(ladderMaxAge)
	if err != nil {
		return nil, err
	}
	others := []economy.LadderPlayer{}
	for _, listed := range ranked {
		if listed.PlayerID != l.player {
			others = append(others, economy.LadderPlayer{
				ID: listed.PlayerID, Trophies: listed.Trophies, MatchedAttacks: listed.MatchedAttacks,
			})
		}
	}
	return others, nil
}

func (l ladderPlayers) Defender(playerID string, defence economy.Defence) (economy.LadderDefender, bool) {
	rival, err := l.server.duelRival(playerID, defence)
	if err != nil && !noSuchRival(err) {
		l.server.log.Error("read matched player", "player", l.player, "rival", playerID, "error", err)
	}
	return economy.LadderDefender{Opponent: rival.opponent, MatchedAttacks: rival.matchedAttacks},
		err == nil && rival.ranked && playerID != l.player
}

func noSuchRival(err error) bool {
	var unreadable *economy.Refusal
	return errors.Is(err, profile.ErrNotFound) || errors.Is(err, profile.ErrInvalidPlayerID) ||
		errors.As(err, &unreadable)
}

func (s *Server) ladderRival(w http.ResponseWriter, r *http.Request, player string) {
	s.writeRival(w, r, player, economy.LadderDefence)
}

func (s *Server) eventLadderRival(w http.ResponseWriter, r *http.Request, player string) {
	s.writeRival(w, r, player, economy.EventDefence)
}

func (s *Server) writeRival(w http.ResponseWriter, r *http.Request, player string, defence economy.Defence) {
	rivalID := r.PathValue("rival")
	rival, err := s.duelRival(rivalID, defence)
	if err != nil && !noSuchRival(err) {
		s.log.Error("read ladder rival", "player", player, "rival", rivalID, "error", err)
		writeError(w, http.StatusInternalServerError, "could not read the rival")
		return
	}
	if err != nil || rivalID == player || !rival.ranked || len(rival.opponent.Units) == 0 {
		writeError(w, http.StatusNotFound, "no such rival on the ladder")
		return
	}
	writeJSON(w, http.StatusOK, rival.opponent)
}
