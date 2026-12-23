package economy

import (
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	BattleGauntlet = "gauntlet"

	gauntletSection     = "gauntlet"
	gauntletUnlockedAt  = "unlocked_at"
	gauntletRuns        = "remaining_runs"
	gauntletMapID       = "map_id"
	gauntletStep        = "step"
	gauntletBest        = "best"
	gauntletCompletions = "completions"

	gauntletNodeHeroes = 1
)

var gauntletFields = []string{
	gauntletUnlockedAt, gauntletRuns, gauntletMapID, gauntletStep, gauntletBest, gauntletCompletions,
}

type gauntletState struct {
	section     document
	best        document
	completions document
	unlockedAt  int64
	runs        int64
	mapID       string
	step        int
}

func (p *player) loadGauntlet() (*gauntletState, error) {
	section, err := p.doc.section(gauntletSection)
	if err != nil {
		return nil, refuse(BadProfile, "%v", err)
	}
	g := &gauntletState{section: section}
	g.mapID, _ = section[gauntletMapID].(string)
	if g.unlockedAt, err = section.optionalInt64(gauntletUnlockedAt); err != nil {
		return nil, refuse(BadProfile, "%v", err)
	}
	if g.runs, err = section.optionalInt64(gauntletRuns); err != nil {
		return nil, refuse(BadProfile, "%v", err)
	}
	if g.step, err = section.optionalInt(gauntletStep); err != nil {
		return nil, refuse(BadProfile, "%v", err)
	}
	if g.best, err = section.section(gauntletBest); err != nil {
		return nil, refuse(BadProfile, "%v", err)
	}
	if g.completions, err = section.section(gauntletCompletions); err != nil {
		return nil, refuse(BadProfile, "%v", err)
	}
	return g, nil
}

func (g *gauntletState) store() {
	g.section.setInt(gauntletUnlockedAt, g.unlockedAt)
	g.section.setInt(gauntletRuns, g.runs)
	g.section[gauntletMapID] = g.mapID
	g.section.setInt(gauntletStep, int64(g.step))
}

func (g *gauntletState) timeUp(rules *catalog.Gauntlets, now time.Time) bool {
	return g.unlockedAt == 0 || now.After(time.Unix(g.unlockedAt, 0).Add(rules.UnlockDuration))
}

func (g *gauntletState) closedForBattles(rules *catalog.Gauntlets, now time.Time) bool {
	return g.timeUp(rules, now.Add(-nexusWindowGrace))
}

func (g *gauntletState) running(rules *catalog.Gauntlets) bool {
	m, known := rules.Map(g.mapID)
	return known && g.step >= runInitialStep && g.step <= len(m.Nodes)
}

func (p *player) gauntletBattle(request BattleStartRequest) (*gauntletState, error) {
	rules := &p.catalog.Gauntlets
	m, known := rules.Map(request.Gauntlet)
	if !known || request.Step < runInitialStep || request.Step > len(m.Nodes) {
		return nil, refuse(Unavailable, "no gauntlet node %s/%d", request.Gauntlet, request.Step)
	}
	g, err := p.loadGauntlet()
	if err != nil {
		return nil, err
	}
	switch {
	case g.closedForBattles(rules, p.now):
		return nil, refuse(Unavailable, "the gauntlet is locked")
	case g.running(rules) && (g.mapID != request.Gauntlet || g.step != request.Step):
		return nil, refuse(Unavailable, "gauntlet node %s/%d is not the next battle", request.Gauntlet, request.Step)
	case !g.running(rules) && request.Step != runInitialStep:
		return nil, refuse(Unavailable, "a gauntlet run starts at its first node")
	case !g.running(rules) && g.runs <= 0:
		return nil, refuse(Unavailable, "no gauntlet runs left")
	}
	best, err := g.best.optionalInt(m.ID)
	if err != nil {
		return nil, refuse(BadProfile, "%v", err)
	}
	heroes := gauntletNodeHeroes
	if request.Step > best {
		heroes += rewardUnits(m.Nodes[request.Step-1].FirstClear)
	}
	if p.rosterRoom() < heroes {
		return nil, refuse(InventoryFull, "roster has no room for %d heroes", heroes)
	}
	return g, nil
}

func (p *player) startGauntlet(request BattleStartRequest) (battleStart, error) {
	if _, err := p.gauntletBattle(request); err != nil {
		return battleStart{}, err
	}
	enemy, ok := p.catalog.Battle.GauntletRoster(request.Gauntlet, request.Step)
	if !ok {
		return battleStart{}, refuse(Unavailable, "no roster for %s step %d", request.Gauntlet, request.Step)
	}
	return battleStart{
		pending: profile.PendingBattle{Gauntlet: request.Gauntlet, Step: request.Step}, enemy: enemy,
	}, nil
}

func (p *player) commitGauntletNode(request BattleStartRequest) error {
	g, err := p.gauntletBattle(request)
	if err != nil {
		return err
	}
	if err := p.account.spendEnergy(int64(p.catalog.Gauntlets.NodeEnergy)); err != nil {
		return err
	}
	if !g.running(&p.catalog.Gauntlets) {
		g.runs--
		g.mapID, g.step = request.Gauntlet, runInitialStep
		g.store()
	}
	return nil
}

func (p *player) settleGauntlet(pending profile.PendingBattle, outcome battle.Outcome) (BattleResult, error) {
	rules := &p.catalog.Gauntlets
	g, err := p.loadGauntlet()
	if err != nil {
		return BattleResult{}, err
	}
	result := BattleResult{RunStep: int64(g.step)}
	if !outcome.Won || !g.running(rules) || g.mapID != pending.Gauntlet || g.step != pending.Step {
		return result, nil
	}
	m, _ := rules.Map(g.mapID)
	node := &m.Nodes[g.step-1]
	best, err := g.best.optionalInt(m.ID)
	if err != nil {
		return BattleResult{}, refuse(BadProfile, "%v", err)
	}
	cleared := p.payableFirstClears(m, best, g.step)
	xp := int64(node.XP)
	for _, first := range cleared {
		xp = saturatingAdd(xp, int64(first.FirstClearXP))
	}
	if err := p.payBattle(&result, int64(node.Gold), xp, outcome.Crits, true); err != nil {
		return BattleResult{}, err
	}
	drops := rules.Roll(m, g.step, p.rng.below)
	for _, first := range cleared {
		if err := p.payGauntletFirstClear(first.FirstClear); err != nil {
			return BattleResult{}, err
		}
	}
	if len(cleared) > 0 {
		best += len(cleared)
		g.best.setInt(m.ID, int64(best))
		result.FirstWin = best == g.step
	}
	if err := p.grantGauntletDrops(drops); err != nil {
		return BattleResult{}, err
	}
	if g.step == len(m.Nodes) {
		completions, err := g.completions.optionalInt64(m.ID)
		if err != nil {
			return BattleResult{}, refuse(BadProfile, "%v", err)
		}
		g.completions.setInt(m.ID, saturatingAdd(completions, 1))
	}
	g.step++
	g.store()
	result.RunStep = int64(g.step)
	return result, nil
}

func (p *player) payableFirstClears(m *catalog.GauntletMap, best, step int) []catalog.GauntletNode {
	if best < 0 || best >= step {
		return nil
	}
	due, room := m.Nodes[best:step], p.rosterRoom()
	for index, node := range due {
		room -= rewardUnits(node.FirstClear)
		if room < 0 {
			return due[:index]
		}
	}
	return due
}

func (p *player) payGauntletFirstClear(reward catalog.PvpReward) error {
	var paid BattleResult
	if err := p.payPvpReward(reward, &paid); err != nil {
		return err
	}
	p.addGold(paid.Gold)
	p.addGems(paid.Gems)
	p.granted.Gold = saturatingAdd(p.granted.Gold, paid.Gold)
	p.granted.Gems = saturatingAdd(p.granted.Gems, paid.Gems)
	return nil
}

func (p *player) grantGauntletDrops(drops catalog.GauntletDrops) error {
	if p.rosterRoom() > 0 {
		if err := p.grantHeroes([]string{drops.Hero}); err != nil {
			return err
		}
	}
	if drops.Gear != "" {
		if err := p.grantGear(drops.Gear, 1); err != nil {
			return err
		}
	}
	if drops.Tome {
		return p.grantTomes(1)
	}
	return nil
}

func (p *player) settleUnreportedGauntletBattle() (*BattleResult, error) {
	if p.server.Battle == nil || p.server.Battle.Mode != BattleGauntlet {
		return nil, nil
	}
	settled, err := p.settlePending()
	if err != nil {
		return nil, err
	}
	p.server.BattleChecks.Abandon()
	return &settled, nil
}

func (g *gauntletState) endRun() {
	g.mapID, g.step = "", 0
}

func (p *player) UnlockGauntlet() (BattleResult, error) {
	rules := &p.catalog.Gauntlets
	settled, err := p.settleUnreportedGauntletBattle()
	if err != nil {
		return BattleResult{}, err
	}
	g, err := p.loadGauntlet()
	if err != nil {
		return BattleResult{}, err
	}
	if !g.timeUp(rules, p.now) && (g.runs > 0 || g.running(rules)) {
		return BattleResult{}, refuse(Unavailable, "the gauntlet is already open")
	}
	g.endRun()
	g.unlockedAt, g.runs = p.now.Unix(), int64(rules.MaxRuns)
	g.store()
	return BattleResult{Settled: settled}, nil
}

func (p *player) ResetGauntletRun() (BattleResult, error) {
	settled, err := p.settleUnreportedGauntletBattle()
	if err != nil {
		return BattleResult{}, err
	}
	g, err := p.loadGauntlet()
	if err != nil {
		return BattleResult{}, err
	}
	g.endRun()
	g.store()
	return BattleResult{Settled: settled}, nil
}
