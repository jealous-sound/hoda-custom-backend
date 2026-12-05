package ladder

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const fileName = "ladder_week.json"

type Standings struct {
	Week  int64          `json:"week"`
	Ranks map[string]int `json:"ranks"`
}

type Weeks struct {
	mutex  sync.Mutex
	path   string
	closed *Standings
}

func InMemory() *Weeks {
	return &Weeks{}
}

func Open(dir string) (*Weeks, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create ladder directory: %w", err)
	}
	weeks := &Weeks{path: filepath.Join(dir, fileName)}
	data, err := os.ReadFile(weeks.path)
	if errors.Is(err, os.ErrNotExist) {
		return weeks, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read ladder week: %w", err)
	}
	var closed Standings
	if err := json.Unmarshal(data, &closed); err != nil {
		return nil, fmt.Errorf("decode ladder week: %w", err)
	}
	weeks.closed = &closed
	return weeks, nil
}

func (w *Weeks) Rank(week int64, player string) (int, bool) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	if w.closed == nil || w.closed.Week != week {
		return 0, false
	}
	rank, ranked := w.closed.Ranks[player]
	return rank, ranked
}

func (w *Weeks) Close(finished int64, rank func() (map[string]int, error)) (bool, error) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	if w.closed != nil && w.closed.Week >= finished {
		return false, nil
	}
	closing := &Standings{Week: finished, Ranks: map[string]int{}}
	if weeksWereFollowedBefore := w.closed != nil; weeksWereFollowedBefore {
		ranks, err := rank()
		if err != nil {
			return false, err
		}
		closing.Ranks = ranks
	}
	if err := w.save(closing); err != nil {
		return false, err
	}
	w.closed = closing
	return true, nil
}

func (w *Weeks) save(standings *Standings) error {
	if w.path == "" {
		return nil
	}
	data, err := json.Marshal(standings)
	if err != nil {
		return fmt.Errorf("encode ladder week: %w", err)
	}
	temporary := w.path + ".tmp"
	if err := os.WriteFile(temporary, data, 0o644); err != nil {
		return fmt.Errorf("write ladder week: %w", err)
	}
	if err := os.Rename(temporary, w.path); err != nil {
		os.Remove(temporary)
		return fmt.Errorf("commit ladder week: %w", err)
	}
	return nil
}
