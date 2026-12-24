package profile

import (
	"encoding/json"
	"slices"
)

const (
	SquadCells         = 5
	EventDefenceSquad  = 0
	LadderDefenceSquad = 1
)

func SquadFields(squads [][]*int64, squad int, stands func(slot int, instance int64) bool) bool {
	if squad >= len(squads) {
		return false
	}
	for slot, cell := range squads[squad] {
		if slot >= SquadCells || cell == nil {
			continue
		}
		if stands(slot, *cell) {
			return true
		}
	}
	return false
}

type Defender struct {
	Squad, Slot int
	Hero        string
}

type SlotRule func(hero string, slot int) bool

func (s Summary) DefendsEvents(fits SlotRule) bool {
	return s.fields(EventDefenceSquad, fits)
}

func (s Summary) DefendsLadder(fits SlotRule) bool {
	return s.fields(EventDefenceSquad, fits) || s.fields(LadderDefenceSquad, fits)
}

func (s Summary) fields(squad int, fits SlotRule) bool {
	return slices.ContainsFunc(s.Defenders, func(d Defender) bool { return d.Squad == squad && fits(d.Hero, d.Slot) })
}

type rosterInstance struct {
	InstanceID int64  `json:"instance_id"`
	ID         string `json:"id"`
}

func rosterInstances(lists ...[]json.RawMessage) map[int64]string {
	instances := map[int64]string{}
	for _, list := range lists {
		for _, raw := range list {
			var hero rosterInstance
			if json.Unmarshal(raw, &hero) == nil {
				instances[hero.InstanceID] = hero.ID
			}
		}
	}
	return instances
}

type activeExpeditions struct {
	Active []struct {
		Heroes []int64 `json:"heroes"`
	} `json:"active"`
}

func heroesAway(expeditionsRaw json.RawMessage) (map[int64]bool, bool) {
	away := map[int64]bool{}
	if len(expeditionsRaw) == 0 {
		return away, true
	}
	var expeditions activeExpeditions
	if json.Unmarshal(expeditionsRaw, &expeditions) != nil {
		return nil, false
	}
	for _, expedition := range expeditions.Active {
		for _, instance := range expedition.Heroes {
			away[instance] = true
		}
	}
	return away, true
}

func (s *Summary) readDefence(squadsRaw, expeditionsRaw json.RawMessage, starters, additions []json.RawMessage) {
	var squads [][]*int64
	if json.Unmarshal(squadsRaw, &squads) != nil {
		return
	}
	away, readable := heroesAway(expeditionsRaw)
	if !readable {
		return
	}
	heroes := rosterInstances(starters, additions)
	for _, squad := range []int{EventDefenceSquad, LadderDefenceSquad} {
		if squad >= len(squads) {
			continue
		}
		for slot, cell := range squads[squad] {
			if slot >= SquadCells || cell == nil {
				continue
			}
			if hero, owned := heroes[*cell]; owned && !away[*cell] {
				s.Defenders = append(s.Defenders, Defender{Squad: squad, Slot: slot, Hero: hero})
			}
		}
	}
}
