package account

import (
	"errors"
	"sync"
	"testing"
	"time"
)

const racingPasswordIterations = 20_000

func (w *world) occupyPasswordWork() (release func()) {
	held := 0
	for w.store.passwordWork.enter() {
		held++
	}
	return func() {
		for range held {
			w.store.passwordWork.leave()
		}
	}
}

func TestTakenLoginIsRefusedBeforeAnyPasswordWork(t *testing.T) {
	w := newWorld(t)
	owner := w.registered("Hawke")
	rival := w.guest()
	release := w.occupyPasswordWork()
	defer release()
	if _, err := w.store.SetLogin(rival.PlayerID, "HAWKE", password); !errors.Is(err, ErrLoginTaken) {
		t.Fatalf("taken login: %v, want refused before hashing", err)
	}
	if _, err := w.store.SetLogin(owner.PlayerID, "Champion", password); !errors.Is(err, ErrHasLogin) {
		t.Fatalf("second login: %v, want refused before hashing", err)
	}
	if _, err := w.store.SetLogin(rival.PlayerID, "Varric", password); !errors.Is(err, ErrPasswordWorkBusy) {
		t.Fatalf("free login while every hash slot is taken: %v, want busy", err)
	}
}

func TestBusyPasswordWorkIsRefusedRatherThanQueued(t *testing.T) {
	w := newWorld(t)
	owner := w.registered("Hawke")
	release := w.occupyPasswordWork()
	attempts := map[string]func() error{
		"sign in":       func() error { _, err := w.store.SignIn("Hawke", password); return err },
		"unknown login": func() error { _, err := w.store.SignIn("Varric", password); return err },
		"change password": func() error {
			_, err := w.store.ChangePassword(owner.PlayerID, password, otherPassword, owner.Secret)
			return err
		},
		"confirm owner":  func() error { return w.store.ConfirmOwner(owner.PlayerID, password) },
		"reset password": func() error { _, err := w.store.ResetPassword("Hawke"); return err },
	}
	for name, attempt := range attempts {
		started := time.Now()
		if err := attempt(); !errors.Is(err, ErrPasswordWorkBusy) {
			t.Errorf("%s: %v, want busy", name, err)
		}
		if took := time.Since(started); took > time.Second {
			t.Errorf("%s waited %v for a hash slot", name, took)
		}
	}
	release()
	w.signIn("Hawke", password)
}

func TestPlayersRacingForOneLoginLeaveOneOwner(t *testing.T) {
	const racers = 8
	w := newWorld(t)
	store, err := NewStore(w.dir, func() time.Time { return w.clock },
		WithPasswordIterations(racingPasswordIterations), WithPasswordHashSlots(racers))
	if err != nil {
		t.Fatal(err)
	}
	w.store = store
	guests := make([]Credentials, racers)
	for i := range guests {
		guests[i] = w.guest()
	}
	results := make([]error, racers)
	var start, finished sync.WaitGroup
	start.Add(1)
	for i, guest := range guests {
		finished.Add(1)
		go func() {
			defer finished.Done()
			start.Wait()
			_, results[i] = store.SetLogin(guest.PlayerID, "Hawke", password)
		}()
	}
	start.Done()
	finished.Wait()
	owners := 0
	for i, err := range results {
		switch {
		case err == nil:
			owners++
		case !errors.Is(err, ErrLoginTaken):
			t.Fatalf("racer %d: %v", i, err)
		}
	}
	accounts, err := store.All()
	if err != nil {
		t.Fatal(err)
	}
	withLogin := 0
	for _, record := range accounts {
		if record.HasLogin() {
			withLogin++
		}
	}
	if owners != 1 || withLogin != 1 {
		t.Fatalf("%d racers won and %d accounts hold the login, want one", owners, withLogin)
	}
}
