package guild

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	stateFileName     = "guilds.json"
	bossWeeksDirName  = "guild_boss_weeks"
	bossWeekExtension = ".json"
)

type Store struct {
	path            string
	bossDir         string
	mutex           sync.Mutex
	state           *State
	boss            *BossWeeks
	unsavedPresence bool
}

type storedGuilds struct {
	*State
	BossWeeks []*BossWeek `json:"boss_weeks"`
}

func NewStore(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, stateFileName), bossDir: filepath.Join(dir, bossWeeksDirName)}
	if err := os.MkdirAll(s.bossDir, 0o755); err != nil {
		return nil, fmt.Errorf("create guild directory: %w", err)
	}
	stored, err := s.load()
	if err != nil {
		return nil, err
	}
	s.state = stored.State
	if s.boss, err = s.loadBossWeeks(); err != nil {
		return nil, err
	}
	if stored.BossWeeks != nil {
		if err := s.moveBossWeeksOutOfGuilds(stored.BossWeeks); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) Update(change func(*State) error) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return s.updateLocked(change)
}

func (s *Store) updateLocked(change func(*State) error) error {
	working := s.state.clone()
	if err := change(working); err != nil {
		return err
	}
	if err := s.save(working); err != nil {
		return err
	}
	s.state, s.unsavedPresence = working, false
	return nil
}

func (s *Store) CreditBoss(p Player, hit BossHit, bar BossBar) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	working := s.boss.editable(hit.Week)
	if working == nil {
		return nil
	}
	if levels := working.credit(s.state, p, hit, bar); levels.any() {
		if err := s.updateLocked(func(state *State) error {
			state.announceBoss(levels)
			return nil
		}); err != nil {
			return err
		}
	}
	return s.putBossWeek(working)
}

func (s *Store) ClaimBoss(
	week int64, playerID string, milestones BossReach, tiersOpen bool, bar BossBar, pay func(BossClaim) error,
) (claimed bool, err error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	claim := s.boss.Claimable(week, playerID, milestones, tiersOpen, bar)
	if claim.Empty() {
		return false, nil
	}
	if err := pay(claim); err != nil {
		return false, err
	}
	working := s.boss.week(week).clone()
	working.pay(playerID, claim)
	if err := s.putBossWeek(working); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) Touch(p Player, now int64) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	g := s.state.GuildOf(p.ID)
	if g == nil {
		return nil
	}
	g.see(p, now)
	s.unsavedPresence = true
	if g.leaderInactive(now) {
		return s.updateLocked(func(state *State) error {
			state.Touch(p, now)
			return nil
		})
	}
	return nil
}

func (s *Store) MarkRead(playerID string, through int64) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if g := s.state.GuildOf(playerID); g != nil && g.MarkRead(playerID, through) {
		s.unsavedPresence = true
	}
}

func (s *Store) SavePresence() error {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if !s.unsavedPresence {
		return nil
	}
	if err := s.save(s.state); err != nil {
		return err
	}
	s.unsavedPresence = false
	return nil
}

func (s *Store) View(read func(*State)) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	read(s.state)
}

func (s *Store) ViewBoss(read func(*State, *BossWeeks)) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	read(s.state, s.boss)
}

func (s *Store) load() (storedGuilds, error) {
	stored := storedGuilds{State: newState()}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return stored, nil
	}
	if err != nil {
		return stored, fmt.Errorf("read guilds: %w", err)
	}
	if err := json.Unmarshal(data, &stored); err != nil {
		return stored, fmt.Errorf("decode guilds: %w", err)
	}
	stored.State.normalize()
	return stored, nil
}

func (s *Store) loadBossWeeks() (*BossWeeks, error) {
	files, err := os.ReadDir(s.bossDir)
	if err != nil {
		return nil, fmt.Errorf("read guild boss weeks: %w", err)
	}
	weeks := newBossWeeks()
	for _, file := range files {
		week, isWeek := bossWeekOfFile(file)
		if !isWeek {
			continue
		}
		w, err := s.loadBossWeek(week)
		if err != nil {
			return nil, err
		}
		s.removeBossWeeks(weeks.put(w))
	}
	return weeks, nil
}

func bossWeekOfFile(file os.DirEntry) (int64, bool) {
	name, isJSON := strings.CutSuffix(file.Name(), bossWeekExtension)
	week, err := strconv.ParseInt(name, 10, 64)
	return week, isJSON && err == nil && file.Type().IsRegular()
}

func (s *Store) loadBossWeek(week int64) (*BossWeek, error) {
	data, err := os.ReadFile(s.bossWeekPath(week))
	if err != nil {
		return nil, fmt.Errorf("read guild boss week %d: %w", week, err)
	}
	w := newBossWeek(week)
	if err := json.Unmarshal(data, w); err != nil {
		return nil, fmt.Errorf("decode guild boss week %d: %w", week, err)
	}
	w.Week = week
	w.normalize()
	return w, nil
}

func (s *Store) moveBossWeeksOutOfGuilds(stored []*BossWeek) error {
	for _, w := range stored {
		if w == nil || s.boss.week(w.Week) != nil || s.boss.tooOld(w.Week) {
			continue
		}
		w.normalize()
		if err := s.putBossWeek(w); err != nil {
			return err
		}
	}
	return s.save(s.state)
}

func (s *Store) bossWeekPath(week int64) string {
	return filepath.Join(s.bossDir, strconv.FormatInt(week, 10)+bossWeekExtension)
}

func (s *Store) putBossWeek(w *BossWeek) error {
	if err := writeAtomically(s.bossWeekPath(w.Week), w, fmt.Sprintf("guild boss week %d", w.Week)); err != nil {
		return err
	}
	s.removeBossWeeks(s.boss.put(w))
	return nil
}

func (s *Store) removeBossWeeks(weeks []int64) {
	for _, week := range weeks {
		os.Remove(s.bossWeekPath(week))
	}
}

func (s *Store) save(state *State) error {
	return writeAtomically(s.path, state, "guilds")
}

func writeAtomically(path string, value any, what string) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode %s: %w", what, err)
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", what, err)
	}
	if err := os.Rename(temporary, path); err != nil {
		os.Remove(temporary)
		return fmt.Errorf("commit %s: %w", what, err)
	}
	return nil
}
