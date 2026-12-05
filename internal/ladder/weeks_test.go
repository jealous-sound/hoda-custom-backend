package ladder

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func ranks(standings map[string]int) func() (map[string]int, error) {
	return func() (map[string]int, error) { return standings, nil }
}

func mustClose(t *testing.T, weeks *Weeks, finished int64, standings map[string]int) bool {
	t.Helper()
	closed, err := weeks.Close(finished, ranks(standings))
	if err != nil {
		t.Fatal(err)
	}
	return closed
}

func TestTheWeekBeforeTheFirstOneFollowedPaysNobody(t *testing.T) {
	weeks := InMemory()
	if !mustClose(t, weeks, 10, map[string]int{"hawke": 1}) {
		t.Fatal("the first week seen was not recorded")
	}
	if rank, ranked := weeks.Rank(10, "hawke"); ranked {
		t.Fatalf("hawke holds rank %d in a week that ended before weeks were followed", rank)
	}
}

func TestAClosedWeekKeepsTheRanksItClosedWith(t *testing.T) {
	weeks := InMemory()
	mustClose(t, weeks, 10, nil)
	if !mustClose(t, weeks, 11, map[string]int{"hawke": 3, "varric": 60}) {
		t.Fatal("week 11 did not close")
	}
	if mustClose(t, weeks, 11, map[string]int{"hawke": 1}) {
		t.Fatal("week 11 closed twice")
	}
	if rank, ranked := weeks.Rank(11, "hawke"); !ranked || rank != 3 {
		t.Fatalf("hawke = rank %d (ranked %v), want 3", rank, ranked)
	}
	if _, ranked := weeks.Rank(11, "merrill"); ranked {
		t.Fatal("a player outside the standings is ranked")
	}
	if _, ranked := weeks.Rank(10, "hawke"); ranked {
		t.Fatal("an older week still ranks players")
	}
	if mustClose(t, weeks, 10, map[string]int{"hawke": 1}) {
		t.Fatal("an older week closed after a newer one")
	}
}

func TestOnlyTheLatestClosedWeekRanksPlayers(t *testing.T) {
	weeks := InMemory()
	mustClose(t, weeks, 10, nil)
	mustClose(t, weeks, 11, map[string]int{"hawke": 3})
	mustClose(t, weeks, 12, map[string]int{"varric": 9})
	if _, ranked := weeks.Rank(11, "hawke"); ranked {
		t.Fatal("week 11 still pays after week 12 closed")
	}
	if rank, ranked := weeks.Rank(12, "varric"); !ranked || rank != 9 {
		t.Fatalf("varric = rank %d (ranked %v), want 9", rank, ranked)
	}
}

func TestAWeekThatCouldNotBeRankedStaysOpen(t *testing.T) {
	weeks := InMemory()
	mustClose(t, weeks, 10, nil)
	unreadable := errors.New("profiles are unreadable")
	closed, err := weeks.Close(11, func() (map[string]int, error) { return nil, unreadable })
	if closed || !errors.Is(err, unreadable) {
		t.Fatalf("closed %v with %v, want the read error", closed, err)
	}
	if !mustClose(t, weeks, 11, map[string]int{"hawke": 3}) {
		t.Fatal("week 11 did not close on the next try")
	}
}

func TestClosedStandingsSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	weeks, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	mustClose(t, weeks, 10, nil)
	mustClose(t, weeks, 11, map[string]int{"hawke": 3})

	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if rank, ranked := reopened.Rank(11, "hawke"); !ranked || rank != 3 {
		t.Fatalf("after a restart hawke = rank %d (ranked %v), want 3", rank, ranked)
	}
	if mustClose(t, reopened, 11, map[string]int{"hawke": 1}) {
		t.Fatal("week 11 closed again after a restart")
	}
}

func TestUnreadableStandingsStopTheServerFromStarting(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("a torn standings file was opened")
	}
}
