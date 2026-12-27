package economy

import (
	"math"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
)

const (
	talentsSection    = "talents"
	talentSquadsField = "squads"
	TalentSquads      = 4
	noPointLimit      = math.MaxInt
)

type talentBuilds [TalentSquads]battle.TalentBuild

func hasTalentBuild(squad int) bool {
	return squad >= 0 && squad < TalentSquads
}

func readTalentBuild(rules *battle.TalentRules, stored any, points int) battle.TalentBuild {
	ranks, _ := stored.(map[string]any)
	build := battle.TalentBuild{}
	for id := range ranks {
		rank, err := document(ranks).intField(id)
		if err != nil {
			return nil
		}
		build[id] = rank
	}
	if rules.Check(build, points) != nil {
		return nil
	}
	return build.Canonical()
}

func readTalents(rules *battle.TalentRules, section document, xp int64) talentBuilds {
	var builds talentBuilds
	points := rules.PointsEarned(xp)
	squads, _ := section.array(talentSquadsField)
	for squad := range min(len(squads), TalentSquads) {
		builds[squad] = readTalentBuild(rules, squads[squad], points)
	}
	return builds
}

func loadTalents(rules *battle.TalentRules, doc document, xp int64) talentBuilds {
	section, _ := doc.optionalSection(talentsSection)
	return readTalents(rules, section, xp)
}

func (b talentBuilds) section() map[string]any {
	squads := make([]any, TalentSquads)
	for squad, build := range b {
		ranks := document{}
		for id, rank := range build {
			ranks.setInt(id, int64(rank))
		}
		squads[squad] = map[string]any(ranks)
	}
	return map[string]any{talentSquadsField: squads}
}

func (p *player) talents() talentBuilds {
	return loadTalents(p.catalog.Battle.Talents(), p.doc, p.account.Experience)
}

type TalentsRequest struct {
	Squad   *int               `json:"squad"`
	Talents battle.TalentBuild `json:"talents"`
}

func (p *player) SetTalents(request TalentsRequest) (BattleResult, error) {
	if request.Squad == nil || !hasTalentBuild(*request.Squad) {
		return BattleResult{}, refuse(Unavailable, "talents need a squad from 0 to %d", TalentSquads-1)
	}
	if request.Talents == nil {
		return BattleResult{}, refuse(Unavailable, "talents need the squad's whole build")
	}
	rules := p.catalog.Battle.Talents()
	if err := rules.Check(request.Talents, noPointLimit); err != nil {
		return BattleResult{}, refuse(Unavailable, "%v", err)
	}
	if err := rules.Check(request.Talents, rules.PointsEarned(p.account.Experience)); err != nil {
		return BattleResult{}, refuse(CantAfford, "%v", err)
	}
	builds := p.talents()
	builds[*request.Squad] = request.Talents.Canonical()
	p.doc[talentsSection] = builds.section()
	return BattleResult{}, nil
}
