package economy

import (
	"slices"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
)

type StarMergeRequest struct {
	Target int64   `json:"target"`
	Copies []int64 `json:"copies"`
}

func investedInGear(doc document, instance int64) bool {
	gear, _ := doc.optionalSection("gear")
	heroes, _ := gear.array("heroes")
	for _, entry := range heroes {
		object, _ := entry.(map[string]any)
		if id, err := numberValue(object["instance_id"], "instance_id"); err != nil || id != instance {
			continue
		}
		ascended, _ := object["ascended"].(bool)
		prestige, _ := object["prestige_unlocked"].(bool)
		slots, _ := object["slots"].([]any)
		worn := slices.ContainsFunc(slots, func(slot any) bool {
			id, _ := slot.(string)
			return id != ""
		})
		if ascended || prestige || worn {
			return true
		}
	}
	return false
}

func fortified(h *hero) bool {
	children, _ := h.entry[fortifyField].([]any)
	return len(children) > 0
}

func (h *hero) earnsStars() bool {
	return h.def.Tiers[h.def.MaxTier].MaxLevel > newHeroLevel
}

func (p *player) spareStarCopy(target, candidate *hero) bool {
	return candidate.def.ID == target.def.ID && candidate.starRank == 0 && !candidate.ascended &&
		!investedInGear(p.doc, candidate.instance) && !fortified(candidate) && !inAnySquad(p.doc, candidate.instance)
}

func (p *player) MergeStars(request StarMergeRequest) (BattleResult, error) {
	r, err := loadRoster(p.catalog, p.doc)
	if err != nil {
		return BattleResult{}, err
	}
	target := r.find(request.Target)
	if target == nil {
		return BattleResult{}, refuse(Unavailable, "no hero %d", request.Target)
	}
	if err := refuseAway(p.doc, append([]int64{request.Target}, request.Copies...)...); err != nil {
		return BattleResult{}, err
	}
	if !target.earnsStars() {
		return BattleResult{}, refuse(Unavailable, "hero %d cannot earn stars", request.Target)
	}
	if target.tier != target.def.MaxTier {
		return BattleResult{}, refuse(Unavailable, "hero %d is not at its top tier", request.Target)
	}
	needed := battle.StarCopiesNeeded(target.starRank)
	if needed == 0 {
		return BattleResult{}, refuse(Unavailable, "hero %d has every star", request.Target)
	}
	if len(request.Copies) != needed {
		return BattleResult{}, refuse(Unavailable, "star rank %d takes %d copies", target.starRank+1, needed)
	}
	copies := make([]*hero, 0, needed)
	for index, instance := range request.Copies {
		candidate := r.find(instance)
		if candidate == nil || instance == request.Target || slices.Contains(request.Copies[:index], instance) ||
			!p.spareStarCopy(target, candidate) {
			return BattleResult{}, refuse(Unavailable, "hero %d cannot be merged into hero %d", instance,
				request.Target)
		}
		copies = append(copies, candidate)
	}
	target.starRank++
	return BattleResult{}, p.feedHeroes(r, target, copies)
}
