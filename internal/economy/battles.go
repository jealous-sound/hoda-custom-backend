package economy

import (
	"errors"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	BattleCampaign = "campaign"
	BattlePvp      = "pvp"
	BattleNexus    = "nexus"
	pvpStaminaCost = 1

	mainTutorialCampaignBattles = 8
	tutorialRestartBattles      = 4
	tutorialBattleAllowance     = mainTutorialCampaignBattles + tutorialRestartBattles
)

type BattleStartRequest struct {
	Mode            string             `json:"mode"`
	Map             int                `json:"map"`
	Node            int                `json:"node"`
	Step            int                `json:"step"`
	Gauntlet        string             `json:"gauntlet"`
	Revive          bool               `json:"revive"`
	Event           bool               `json:"event"`
	Duel            string             `json:"duel"`
	Opponent        PvpOpponentRequest `json:"opponent"`
	Match           int64              `json:"match"`
	Squad           battle.Side        `json:"squad"`
	RuneIDs         []int64            `json:"rune_ids"`
	Enemy           battle.Side        `json:"enemy"`
	Changer         *battle.Changer    `json:"changer"`
	TutorialOutcome string             `json:"tutorial_outcome"`
	RevengeAt       int64              `json:"revenge_at"`
}

type BattleRequest struct {
	BattleID int64 `json:"battle_id"`
	Won      bool  `json:"won"`
	CritGold int   `json:"crit_gold"`
}

type BattleResult struct {
	Won         bool              `json:"won"`
	Gold        int64             `json:"gold"`
	Gems        int64             `json:"gems"`
	XP          int64             `json:"xp"`
	FirstWin    bool              `json:"first_win,omitempty"`
	Mastered    bool              `json:"mastered,omitempty"`
	Banners     int               `json:"banners,omitempty"`
	Escrowed    bool              `json:"escrowed,omitempty"`
	LevelsUp    int               `json:"levels_up,omitempty"`
	Granted     Granted           `json:"granted"`
	NodeWins    int64             `json:"node_wins,omitempty"`
	RunStep     int64             `json:"run_step,omitempty"`
	EventRank   int               `json:"event_rank,omitempty"`
	LadderRank  int               `json:"ladder_rank,omitempty"`
	Cycle       int64             `json:"event_cycle,omitempty"`
	BattleID    int64             `json:"battle_id,omitempty"`
	Seed        uint32            `json:"seed,omitempty"`
	Crits       int               `json:"crits,omitempty"`
	Settled     *BattleResult     `json:"settled,omitempty"`
	TrophyDelta int               `json:"trophy_delta,omitempty"`
	Match       *profile.PvpMatch `json:"match,omitempty"`
	Rival       *DuelOpponent     `json:"rival,omitempty"`
	Boss        *BossHit          `json:"boss,omitempty"`
	Strike      *Strike           `json:"-"`
}

type eventSquadRule struct {
	cycle int64
	side  int
}

type battleStart struct {
	pending   profile.PendingBattle
	enemy     battle.Side
	changer   *battle.Changer
	matched   bool
	squadRule *eventSquadRule
	tutorial  bool
}

func (p *player) StartBattle(request BattleStartRequest) (BattleResult, error) {
	squad, squadRefusal := p.battleSquad(request.Squad, request.RuneIDs)
	var result BattleResult
	if p.server.Battle != nil {
		settled, err := p.settleAbandoned()
		if err != nil {
			return BattleResult{}, err
		}
		result.Settled = &settled
	}
	var start battleStart
	var err error
	switch request.Mode {
	case BattleCampaign:
		start, err = p.startCampaign(request)
	case BattlePvp:
		start, err = p.startPvp(request)
	case BattleNexus:
		start, err = p.startNexus(request)
	case BattleGauntlet:
		start, err = p.startGauntlet(request)
	case BattleGuildBoss:
		start, err = p.startGuildBoss()
	default:
		return BattleResult{}, refuse(Unavailable, "no battle mode %q", request.Mode)
	}
	if err != nil && result.Settled != nil {
		return result, keepingTheSettledBattle(err)
	}
	if err != nil {
		return BattleResult{}, err
	}
	if squadRefusal != nil {
		return BattleResult{}, squadRefusal
	}
	if rule := start.squadRule; rule != nil {
		if err := p.catalog.Battle.CheckPvpEventSquad(rule.cycle, rule.side, squad); err != nil {
			return BattleResult{}, refuse(SquadNotAllowed, "%v", err)
		}
	}
	if err := p.checkEnemy(request, start.enemy, start.changer); err != nil {
		return BattleResult{}, err
	}
	replay := battle.Replay{
		Player: squad, Enemy: start.enemy, Changer: canonicalChanger(start.changer),
		StatBudget: request.Mode == BattlePvp && p.catalog.Battle.PvpStatBudget(),
	}
	if _, err := p.catalog.Battle.Run(replay); err != nil {
		return BattleResult{}, refuse(Unavailable, "%v", err)
	}
	if replay.Seed, start.tutorial, err = p.battleSeed(request, replay); err != nil {
		return BattleResult{}, err
	}
	if err := p.spendForBattle(request, &start); err != nil {
		return BattleResult{}, err
	}
	if start.tutorial {
		p.server.TutorialBattles++
	}
	if start.matched {
		p.useUpPvpMatch()
	}
	p.server.Battles++
	start.pending.ID = p.server.Battles
	start.pending.Mode = request.Mode
	start.pending.StartedAt = p.now.Unix()
	start.pending.Replay = replay
	p.server.Battle = &start.pending
	result.BattleID = start.pending.ID
	result.Seed = replay.Seed
	result.Granted = p.granted
	return result, nil
}

func keepingTheSettledBattle(err error) error {
	var refusal *Refusal
	if !errors.As(err, &refusal) || refusal.Code == BadProfile {
		return err
	}
	return &Refusal{Code: refusal.Code, Message: refusal.Message, Committed: true}
}

func (p *player) spendForBattle(request BattleStartRequest, start *battleStart) error {
	switch request.Mode {
	case BattleCampaign:
		progress, err := p.loadCampaign()
		if err != nil {
			return err
		}
		node := p.catalog.Campaign[request.Map].Nodes[request.Node]
		cost := campaignEnergyCost(node, progress.losses[request.Map*catalog.CampaignMaxNodes+request.Node])
		if p.tutorialRefillsEnergy(request.Map, cost) {
			p.account.Energy = p.account.EnergyMax
			start.tutorial = true
		}
		return p.account.spendEnergy(cost)
	case BattlePvp:
		return p.account.spendStamina(pvpStaminaCost)
	case BattleGuildBoss:
		p.spendBossAttack()
		return nil
	case BattleGauntlet:
		return p.commitGauntletNode(request)
	}
	return p.commitNexusStep(request, start)
}

func (p *player) tutorialBattlesLeft() bool {
	return p.server.TutorialBattles < tutorialBattleAllowance
}

func (p *player) tutorialRefillsEnergy(mapIndex int, cost int64) bool {
	finished, _ := tutorialFinished(p.doc)
	return !finished && p.tutorialBattlesLeft() && mapIndex < tutorialCampaignMaps && p.account.Energy < cost
}

func (p *player) FinishBattle(request BattleRequest) (BattleResult, error) {
	if request.BattleID == 0 {
		return BattleResult{}, refuse(Unavailable, "battles start with battle_start; update the client")
	}
	if p.server.Battle == nil || p.server.Battle.ID != request.BattleID {
		return BattleResult{}, refuse(Unavailable, "battle %d is not in progress", request.BattleID)
	}
	outcome := p.replayPending()
	matched := request.Won == outcome.Won && request.CritGold == battle.CritGoldFor(outcome.Crits)
	p.server.BattleChecks.Finish(matched, p.now.Unix())
	if !matched {
		outcome = p.unconfirmed(outcome)
	}
	result, err := p.settlePending(outcome)
	if err != nil {
		return BattleResult{}, err
	}
	if !matched {
		return result, &Refusal{
			Code:      OutcomeMismatch,
			Message:   "the replayed battle has a different outcome; the server settled it",
			Committed: true,
		}
	}
	return result, nil
}

func (p *player) settleUnreportedBattle(mode string) (*BattleResult, error) {
	if p.server.Battle == nil || p.server.Battle.Mode != mode {
		return nil, nil
	}
	settled, err := p.settleAbandoned()
	if err != nil {
		return nil, err
	}
	return &settled, nil
}

func (p *player) settleAbandoned() (BattleResult, error) {
	p.server.BattleChecks.Abandon()
	return p.settlePending(p.unconfirmed(p.replayPending()))
}

func (p *player) unconfirmed(outcome battle.Outcome) battle.Outcome {
	if p.server.BattleChecks.Flagged() {
		return battle.Outcome{}
	}
	return outcome
}

func (p *player) replayPending() battle.Outcome {
	outcome, err := p.catalog.Battle.Run(p.server.Battle.Replay)
	if err != nil {
		return battle.Outcome{}
	}
	return outcome
}

func (p *player) settlePending(outcome battle.Outcome) (BattleResult, error) {
	pending := *p.server.Battle
	p.server.Battle = nil
	p.fighters = nil
	p.fieldedRunes = pending.Replay.Player.Runes
	for _, unit := range pending.Replay.Player.Units {
		p.fighters = append(p.fighters, unit.InstanceID)
	}
	levelBefore := p.account.Level
	var result BattleResult
	var err error
	switch pending.Mode {
	case BattleCampaign:
		result, err = p.settleCampaign(pending, outcome)
	case BattlePvp:
		result, err = p.settlePvp(pending, outcome)
	case BattleNexus:
		result, err = p.settleNexus(pending, outcome)
	case BattleGauntlet:
		result, err = p.settleGauntlet(pending, outcome)
	case BattleGuildBoss:
		result = p.settleGuildBoss(pending, outcome)
	}
	if err != nil {
		return BattleResult{}, err
	}
	p.recordBattleFacts(outcome, pending.Mode != BattleGuildBoss)
	questWon := outcome.Won && pending.Mode != BattleGuildBoss
	if err := p.recordQuestBattle(pending.Mode, questWon, outcome.Crits, outcome.FactionHit); err != nil {
		return BattleResult{}, err
	}
	result.Won = outcome.Won
	result.Crits = outcome.Crits
	result.BattleID = pending.ID
	result.LevelsUp = p.account.Level - levelBefore
	result.Granted = p.granted
	return result, nil
}

func (p *player) payBattle(result *BattleResult, gold, xp int64, crits int, won bool) error {
	goldPct, xpPct := p.payoutBonus()
	gold = applyPct(saturatingAdd(gold, creditedCritGold(crits)), goldPct)
	xp = applyPct(xp, xpPct)
	result.Gold = saturatingAdd(result.Gold, gold)
	result.XP = xp
	if won {
		if err := p.awardWinDrops(); err != nil {
			return err
		}
	}
	p.addGold(gold)
	p.addGems(result.Gems)
	if err := p.awardAccountXP(xp); err != nil {
		return err
	}
	return p.awardSquadXP(p.squadXPFor(xp))
}

func (p *player) awardAccountXP(xp int64) error {
	levelBefore := p.account.Level
	p.account.awardBattleXP(xp)
	reward := p.catalog.AccountLevels.RewardBetween(levelBefore, p.account.Level)
	p.addGold(int64(reward.Gold))
	for _, prize := range reward.Prizes {
		if err := p.addVoucher(prize.Index, prize.Count); err != nil {
			return err
		}
	}
	return nil
}

type campaignProgress struct {
	section     document
	completions [][]int64
	losses      []int64
}

func (p *player) loadCampaign() (*campaignProgress, error) {
	section, err := p.doc.section("campaign")
	if err != nil {
		return nil, refuse(BadProfile, "%v", err)
	}
	progress := &campaignProgress{section: section}
	rows, _ := section.array("completions")
	for m := range catalog.CampaignMaxMaps {
		row := make([]int64, catalog.CampaignMaxNodes)
		if m < len(rows) {
			if items, ok := rows[m].([]any); ok {
				values, err := intArray(items, "completions")
				if err != nil {
					return nil, refuse(BadProfile, "%v", err)
				}
				copy(row, values)
			}
		}
		progress.completions = append(progress.completions, row)
	}
	progress.losses = make([]int64, catalog.CampaignMaxMaps*catalog.CampaignMaxNodes)
	if items, _ := section.array("node_losses"); items != nil {
		values, err := intArray(items, "node_losses")
		if err != nil {
			return nil, refuse(BadProfile, "%v", err)
		}
		copy(progress.losses, values)
	}
	return progress, nil
}

func (c *campaignProgress) store() {
	rows := make([]any, len(c.completions))
	for i, row := range c.completions {
		rows[i] = numberArray(row)
	}
	c.section["completions"] = rows
	c.section["node_losses"] = numberArray(c.losses)
}

func (c *campaignProgress) frontier(m catalog.CampaignMap, index int) int {
	boss := m.BossNode()
	for node := 0; node <= boss; node++ {
		if c.completions[index][node] <= 0 {
			return node
		}
	}
	if grind := m.GrindNode(); grind >= 0 {
		return grind
	}
	return boss
}

func (c *campaignProgress) mapUnlocked(maps []catalog.CampaignMap, index int) bool {
	if index <= 0 {
		return index == 0
	}
	if index >= len(maps) {
		return false
	}
	for previous := range index {
		boss := maps[previous].BossNode()
		if boss < 0 || c.completions[previous][boss] <= 0 {
			return false
		}
	}
	return true
}

func campaignEnergyCost(node catalog.CampaignNode, losses int64) int64 {
	if losses > 0 {
		return 0
	}
	return int64(node.EnergyCost)
}

func masteryWin(node catalog.CampaignNode, wins int64) bool {
	return wins > 0 && !node.Grind && node.WinsToMaster > 0 && wins == int64(node.WinsToMaster-1)
}

func (p *player) startCampaign(request BattleStartRequest) (battleStart, error) {
	maps := p.catalog.Campaign
	if request.Map < 0 || request.Map >= len(maps) || request.Node < 0 ||
		request.Node >= len(maps[request.Map].Nodes) {
		return battleStart{}, refuse(Unavailable, "no campaign node %d/%d", request.Map, request.Node)
	}
	progress, err := p.loadCampaign()
	if err != nil {
		return battleStart{}, err
	}
	m := maps[request.Map]
	if !progress.mapUnlocked(maps, request.Map) || request.Node > progress.frontier(m, request.Map) {
		return battleStart{}, refuse(Unavailable, "campaign node %d/%d is locked", request.Map, request.Node)
	}
	enemy, err := campaignEnemy(p.catalog, m, request.Node)
	if err != nil {
		return battleStart{}, err
	}
	return battleStart{pending: profile.PendingBattle{Map: request.Map, Node: request.Node}, enemy: enemy}, nil
}

func (p *player) settleCampaign(pending profile.PendingBattle, outcome battle.Outcome) (BattleResult, error) {
	maps := p.catalog.Campaign
	if pending.Map < 0 || pending.Map >= len(maps) || pending.Node < 0 || pending.Node >= len(maps[pending.Map].Nodes) {
		return BattleResult{}, nil
	}
	progress, err := p.loadCampaign()
	if err != nil {
		return BattleResult{}, err
	}
	node := maps[pending.Map].Nodes[pending.Node]
	if node.Grind {
		p.count(statChallenges, 1)
	}
	lossIndex := pending.Map*catalog.CampaignMaxNodes + pending.Node
	result := BattleResult{}
	if !outcome.Won {
		progress.losses[lossIndex] = saturatingAdd(progress.losses[lossIndex], 1)
		progress.store()
		return result, nil
	}
	progress.losses[lossIndex] = 0
	wins := progress.completions[pending.Map][pending.Node]
	result.FirstWin = wins == 0
	result.Mastered = masteryWin(node, wins)
	progress.completions[pending.Map][pending.Node] = saturatingAdd(wins, 1)
	result.NodeWins = progress.completions[pending.Map][pending.Node]
	progress.store()

	gold, xp, gems := int64(node.Gold), int64(node.XP), int64(0)
	switch {
	case node.Grind && result.FirstWin:
		gold, xp, gems = gold+int64(node.ChallengeGold), xp+int64(node.ChallengeXP), int64(node.ChallengeGems)
	case node.Grind:
		gold, xp, gems = gold+int64(node.GrindGold), xp+int64(node.GrindXP), int64(node.GrindGems)
	case result.FirstWin:
		xp, gems = xp+int64(node.FirstWinXP), int64(node.FirstWinGems)
	case result.Mastered:
		gems = int64(node.MasteryGems)
	}
	result.Gems = max(gems, 0)
	if err := p.payBattle(&result, max(gold, 0), max(xp, 0), outcome.Crits, true); err != nil || !node.Grind {
		return result, err
	}
	return result, p.awardChallengeDrop(maps[pending.Map].ID)
}
