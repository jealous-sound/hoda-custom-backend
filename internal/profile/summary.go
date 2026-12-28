package profile

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

const recordSuffix = ".json"

type Summary struct {
	PlayerID         string
	Revision         int64
	UpdatedAt        time.Time
	ProfileBytes     int
	Name             string
	Level            int
	Experience       int64
	VaultLocked      int64
	VaultInterest    int64
	VaultFees        int64
	Gold             int64
	Gems             int64
	Trophies         int
	BestTrophies     int
	PvpWins          int
	PvpLosses        int
	Heroes           int
	PacksOpened      int
	TutorialComplete bool
	Defenders        []Defender
	Unreadable       bool
	Event            PvpEventState
	EventResults     []PvpEventResult
	MatchedAttacks   []int64
	BattleChecks     BattleChecks
}

func (s Summary) EventBanners(cycle int64) int {
	if s.Event.Cycle == cycle {
		return s.Event.Banners
	}
	for _, finished := range s.EventResults {
		if finished.Cycle == cycle {
			return finished.Banners
		}
	}
	return 0
}

type summarizedSections struct {
	Account struct {
		Name       string  `json:"name"`
		Level      float64 `json:"level"`
		Experience float64 `json:"experience"`
		Gold       float64 `json:"gold"`
		Gems       float64 `json:"gems"`
	} `json:"account"`
	Pvp struct {
		Trophies     float64 `json:"trophies"`
		BestTrophies float64 `json:"best_trophies"`
		Wins         float64 `json:"wins"`
		Losses       float64 `json:"losses"`
	} `json:"pvp"`
	Roster struct {
		Starters  []json.RawMessage `json:"starters"`
		Additions []json.RawMessage `json:"additions"`
	} `json:"roster"`
	Squads      json.RawMessage `json:"squads"`
	Expeditions json.RawMessage `json:"expeditions"`
	Store       struct {
		OpenedTotal float64 `json:"opened_total"`
	} `json:"store"`
	Vault struct {
		Locked       float64 `json:"locked"`
		InterestPaid float64 `json:"interest_paid"`
		FeesPaid     float64 `json:"fees_paid"`
	} `json:"vault"`
	Tutorial *struct {
		Complete json.RawMessage `json:"complete"`
	} `json:"tutorial"`
}

func Summarize(record Record) Summary {
	summary := Summary{
		PlayerID: record.PlayerID, Revision: record.Revision, UpdatedAt: record.UpdatedAt,
		ProfileBytes: len(record.Profile),
	}
	var sections summarizedSections
	if err := json.Unmarshal(record.Profile, &sections); err != nil {
		summary.Unreadable = true
		return summary
	}
	summary.Name = sections.Account.Name
	summary.Level = int(sections.Account.Level)
	summary.Experience = int64(sections.Account.Experience)
	summary.Gold = int64(sections.Account.Gold)
	summary.Gems = int64(sections.Account.Gems)
	summary.VaultLocked = int64(sections.Vault.Locked)
	summary.VaultInterest = int64(sections.Vault.InterestPaid)
	summary.VaultFees = int64(sections.Vault.FeesPaid)
	summary.Trophies = int(sections.Pvp.Trophies)
	summary.BestTrophies = int(sections.Pvp.BestTrophies)
	summary.PvpWins = int(sections.Pvp.Wins)
	summary.PvpLosses = int(sections.Pvp.Losses)
	summary.Heroes = len(sections.Roster.Starters) + len(sections.Roster.Additions)
	summary.readDefence(sections.Squads, sections.Expeditions, sections.Roster.Starters, sections.Roster.Additions)
	summary.PacksOpened = int(sections.Store.OpenedTotal)
	savedBeforeTutorialExisted := sections.Tutorial == nil
	summary.TutorialComplete = savedBeforeTutorialExisted || string(sections.Tutorial.Complete) == "true"
	summary.Event = record.Server.PvpEvent
	summary.EventResults = slices.Clone(record.Server.PvpResults)
	summary.MatchedAttacks = slices.Clone(record.Server.MatchedAttacks)
	summary.BattleChecks = record.Server.BattleChecks
	return summary
}

type summaryCache struct {
	refreshing sync.Mutex
	byPlayer   map[string]Summary
	mutex      sync.Mutex
	following  bool
	changed    map[string]struct{}
}

func (c *summaryCache) markChanged(playerID string) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.following {
		c.changed[playerID] = struct{}{}
	}
}

func (s *Store) Summaries() ([]Summary, error) {
	cache := &s.summaries
	cache.refreshing.Lock()
	defer cache.refreshing.Unlock()
	changed, err := s.takeChanged()
	if err != nil {
		return nil, err
	}
	for _, playerID := range changed {
		record, err := s.Get(playerID)
		switch {
		case errors.Is(err, ErrNotFound):
			delete(cache.byPlayer, playerID)
		case err != nil:
			cache.byPlayer[playerID] = Summary{PlayerID: playerID, Unreadable: true}
		default:
			cache.byPlayer[playerID] = Summarize(record)
		}
	}
	summaries := make([]Summary, 0, len(cache.byPlayer))
	for _, summary := range cache.byPlayer {
		summaries = append(summaries, summary)
	}
	slices.SortFunc(summaries, func(a, b Summary) int { return cmp.Compare(a.PlayerID, b.PlayerID) })
	return summaries, nil
}

func (s *Store) takeChanged() ([]string, error) {
	cache := &s.summaries
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	if !cache.following {
		stored, err := s.storedPlayers()
		if err != nil {
			return nil, err
		}
		cache.byPlayer, cache.following = map[string]Summary{}, true
		return stored, nil
	}
	changed := make([]string, 0, len(cache.changed))
	for playerID := range cache.changed {
		changed = append(changed, playerID)
	}
	clear(cache.changed)
	return changed, nil
}

func (s *Store) storedPlayers() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("list profiles: %w", err)
	}
	var players []string
	for _, entry := range entries {
		playerID, isRecord := strings.CutSuffix(entry.Name(), recordSuffix)
		if isRecord && !entry.IsDir() && ValidPlayerID(playerID) {
			players = append(players, playerID)
		}
	}
	return players, nil
}
