package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const otherPlayersPatience = 5 * time.Second

func (l *playerLocks) inUse() int {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	return len(l.held)
}

func holdTransaction(t *testing.T, store *Store, playerID string) (release func()) {
	t.Helper()
	held := make(chan struct{})
	letGo := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		store.Transact(playerID, func(*Record) error {
			close(held)
			<-letGo
			return ErrNoChange
		})
	}()
	var once sync.Once
	release = func() {
		once.Do(func() {
			close(letGo)
			<-finished
		})
	}
	t.Cleanup(release)
	<-held
	return release
}

func levelled(level int) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"account":{"name":"Hawke","level":%d}}`, level))
}

func anotherPlayersRound(store *Store, held string) error {
	if _, err := store.Get("other"); err != nil {
		return fmt.Errorf("get: %w", err)
	}
	if _, err := store.Put("other", 1, levelled(2)); err != nil {
		return fmt.Errorf("put: %w", err)
	}
	if _, err := store.Transact("other", func(record *Record) error {
		record.Server.Battles++
		return nil
	}); err != nil {
		return fmt.Errorf("transact: %w", err)
	}
	if _, err := store.AmendKeepingRevision("other", func(record *Record) error {
		record.Profile = levelled(3)
		return nil
	}); err != nil {
		return fmt.Errorf("amend: %w", err)
	}
	if listed, err := store.Summaries(); err != nil || len(listed) != 2 || listed[0].Level != 3 {
		return fmt.Errorf("summaries = %+v, %v", listed, err)
	}
	if committed, err := store.Get(held); err != nil || committed.Revision != 1 {
		return fmt.Errorf("the held player's committed record = revision %d, %v", committed.Revision, err)
	}
	if err := store.Delete("other"); err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	return nil
}

func TestAPlayerHeldInATransactionHoldsUpNoOtherPlayer(t *testing.T) {
	store := newSummaryStore(t)
	put(t, store, "slow", 0, summarizedProfile)
	put(t, store, "other", 0, summarizedProfile)
	summaries(t, store)
	release := holdTransaction(t, store, "slow")
	finished := make(chan error, 1)
	go func() { finished <- anotherPlayersRound(store, "slow") }()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(otherPlayersPatience):
		release()
		<-finished
		t.Fatalf("another player's calls waited %v for the held transaction", otherPlayersPatience)
	}
}

func TestALadderReadInProgressHoldsUpNoWriter(t *testing.T) {
	store := newSummaryStore(t)
	put(t, store, "hawke", 0, summarizedProfile)
	summaries(t, store)
	store.summaries.refreshing.Lock()
	defer store.summaries.refreshing.Unlock()
	finished := make(chan error, 1)
	go func() {
		_, err := store.Put("hawke", 1, levelled(4))
		finished <- err
	}()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(otherPlayersPatience):
		t.Fatalf("a save waited %v for the ladder read", otherPlayersPatience)
	}
}

func TestWritesToOnePlayerStillTakeTurns(t *testing.T) {
	store := newSummaryStore(t)
	put(t, store, "hawke", 0, summarizedProfile)
	const writers = 32
	var wg sync.WaitGroup
	for range writers {
		wg.Go(func() {
			if _, err := store.Transact("hawke", func(record *Record) error {
				record.Server.Battles++
				return nil
			}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	record, err := store.Get("hawke")
	if err != nil || record.Revision != writers+1 || record.Server.Battles != writers {
		t.Fatalf("after %d transactions: revision %d battles %d, %v", writers, record.Revision,
			record.Server.Battles, err)
	}
	var accepted atomic.Int32
	for range writers {
		wg.Go(func() {
			_, err := store.Put("hawke", writers+1, levelled(5))
			switch {
			case err == nil:
				accepted.Add(1)
			case !errors.Is(err, ErrRevisionMismatch):
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if accepted.Load() != 1 {
		t.Fatalf("%d uploads at the same revision were accepted, want 1", accepted.Load())
	}
}

func TestPlayersWritingToEachOtherAtOnceBothFinish(t *testing.T) {
	store := newSummaryStore(t)
	put(t, store, "hawke", 0, summarizedProfile)
	put(t, store, "varric", 0, summarizedProfile)
	const rounds = 50
	attack := func(attacker, defender string) {
		for range rounds {
			if _, err := store.Transact(attacker, func(record *Record) error {
				record.Server.PvpMatches++
				return nil
			}); err != nil {
				t.Error(err)
			}
			if _, err := store.AmendKeepingRevision(defender, func(record *Record) error {
				record.Server.Battles++
				return nil
			}); err != nil {
				t.Error(err)
			}
		}
	}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		var wg sync.WaitGroup
		wg.Go(func() { attack("hawke", "varric") })
		wg.Go(func() { attack("varric", "hawke") })
		wg.Wait()
	}()
	select {
	case <-finished:
	case <-time.After(otherPlayersPatience):
		t.Fatalf("two players writing to each other did not finish in %v", otherPlayersPatience)
	}
	for _, playerID := range []string{"hawke", "varric"} {
		record, err := store.Get(playerID)
		if err != nil || record.Revision != rounds+1 || record.Server.PvpMatches != rounds ||
			record.Server.Battles != rounds {
			t.Errorf("%s: revision %d matches %d defences %d, %v", playerID, record.Revision,
				record.Server.PvpMatches, record.Server.Battles, err)
		}
	}
}

func TestThePlayerLockMapEmptiesOnceWritesFinish(t *testing.T) {
	store := newSummaryStore(t)
	var wg sync.WaitGroup
	for guest := range 64 {
		playerID := fmt.Sprintf("guest-%d", guest)
		wg.Go(func() {
			store.Put(playerID, 0, levelled(1))
			store.Put(playerID, 0, levelled(1))
			store.Transact(playerID, func(*Record) error { return ErrNoChange })
			store.Delete(playerID)
			store.Transact(playerID, func(*Record) error { return nil })
		})
	}
	wg.Wait()
	if held := store.writers.inUse(); held != 0 {
		t.Fatalf("%d player locks are kept after every write finished", held)
	}
}

func TestSummariesReadDuringWritesCatchUpWithTheLastWrite(t *testing.T) {
	store := newSummaryStore(t)
	players := []string{"aveline", "bethany", "carver", "isabela"}
	for _, playerID := range players {
		put(t, store, playerID, 0, string(levelled(0)))
	}
	summaries(t, store)
	const levels = 40
	stop := make(chan struct{})
	var readers sync.WaitGroup
	readers.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := store.Summaries(); err != nil {
				t.Error(err)
			}
		}
	})
	var writers sync.WaitGroup
	for _, playerID := range players {
		writers.Go(func() {
			for level := 1; level <= levels; level++ {
				if _, err := store.Transact(playerID, func(record *Record) error {
					record.Profile = levelled(level)
					return nil
				}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	writers.Wait()
	close(stop)
	readers.Wait()
	for _, listed := range summaries(t, store) {
		if listed.Level != levels || listed.Revision != levels+1 {
			t.Errorf("%s is listed at level %d revision %d, want %d and %d", listed.PlayerID, listed.Level,
				listed.Revision, levels, levels+1)
		}
	}
}
