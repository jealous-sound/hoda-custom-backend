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

func (s *Summary) readDefence(squadsRaw json.RawMessage, starters, additions []json.RawMessage) {
	var squads [][]*int64
	if json.Unmarshal(squadsRaw, &squads) != nil {
		return
	}
	instances := rosterInstances(starters, additions)
	owned := func(instance int64) bool { return instances[instance] }
	s.EventDefence = SquadFields(squads, EventDefenceSquad, owned)
	s.LadderDefence = s.EventDefence || SquadFields(squads, LadderDefenceSquad, owned)
}
