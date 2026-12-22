package profile

import "sync"

type playerLocks struct {
	mutex sync.Mutex
	held  map[string]*playerLock
}

type playerLock struct {
	sync.Mutex
	users int
}

func (l *playerLocks) lock(playerID string) (unlock func()) {
	l.mutex.Lock()
	if l.held == nil {
		l.held = map[string]*playerLock{}
	}
	entry, found := l.held[playerID]
	if !found {
		entry = &playerLock{}
		l.held[playerID] = entry
	}
	entry.users++
	l.mutex.Unlock()
	entry.Lock()
	return func() {
		entry.Unlock()
		l.mutex.Lock()
		defer l.mutex.Unlock()
		entry.users--
		if entry.users == 0 {
			delete(l.held, playerID)
		}
	}
}
