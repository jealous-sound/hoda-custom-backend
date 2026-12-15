package account

import (
	"errors"
	"runtime"
)

var ErrPasswordWorkBusy = errors.New("the server is checking too many passwords at once")

type passwordGate chan struct{}

func defaultPasswordHashSlots() int {
	return max(runtime.GOMAXPROCS(0)/2, 1)
}

func newPasswordGate(slots int) passwordGate {
	return make(passwordGate, max(slots, 1))
}

func (g passwordGate) enter() bool {
	select {
	case g <- struct{}{}:
		return true
	default:
		return false
	}
}

func (g passwordGate) leave() {
	<-g
}

func (s *Store) hashed(password string) (string, error) {
	if !s.passwordWork.enter() {
		return "", ErrPasswordWorkBusy
	}
	defer s.passwordWork.leave()
	return hashPassword(password, s.passwordIterations)
}

func (s *Store) passwordHolds(stored, password string) (bool, error) {
	if !s.passwordWork.enter() {
		return false, ErrPasswordWorkBusy
	}
	defer s.passwordWork.leave()
	return passwordMatches(stored, password), nil
}
