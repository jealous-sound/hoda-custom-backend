package profile

import "encoding/json"

const (
	SquadCells         = 5
	EventDefenceSquad  = 0
	LadderDefenceSquad = 1
)

func SquadFields(squads [][]*int64, squad int, owned func(instance int64) bool) bool {
	if squad >= len(squads) {
		return false
	}
	for slot, cell := range squads[squad] {
		if slot >= SquadCells || cell == nil {
			continue
		}
		if owned(*cell) {
			return true
		}
	}
	return false
}

type rosterInstance struct {
	InstanceID int64 `json:"instance_id"`
}

func rosterInstances(lists ...[]json.RawMessage) map[int64]bool {
	instances := map[int64]bool{}
	for _, list := range lists {
		for _, raw := range list {
			var hero rosterInstance
			if json.Unmarshal(raw, &hero) == nil {
				instances[hero.InstanceID] = true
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
	instances := rosterInstances(starters, additions)
	owned := func(instance int64) bool { return instances[instance] && !away[instance] }
	s.EventDefence = SquadFields(squads, EventDefenceSquad, owned)
	s.LadderDefence = s.EventDefence || SquadFields(squads, LadderDefenceSquad, owned)
}
