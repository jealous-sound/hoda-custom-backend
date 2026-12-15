package api

import (
	"slices"
	"sync"
)

const networksRememberedPerPlayer = 8

type ownerNetworks struct {
	mutex    sync.Mutex
	byPlayer map[string][]string
}

func newOwnerNetworks() *ownerNetworks {
	return &ownerNetworks{byPlayer: map[string][]string{}}
}

func (o *ownerNetworks) remember(player, network string) {
	o.mutex.Lock()
	defer o.mutex.Unlock()
	networks := slices.DeleteFunc(o.byPlayer[player], func(seen string) bool { return seen == network })
	networks = append(networks, network)
	if extra := len(networks) - networksRememberedPerPlayer; extra > 0 {
		networks = slices.Clone(networks[extra:])
	}
	o.byPlayer[player] = networks
}

func (o *ownerNetworks) playsFrom(player, network string) bool {
	o.mutex.Lock()
	defer o.mutex.Unlock()
	return slices.Contains(o.byPlayer[player], network)
}

func (o *ownerNetworks) forget(player string) {
	o.mutex.Lock()
	defer o.mutex.Unlock()
	delete(o.byPlayer, player)
}
