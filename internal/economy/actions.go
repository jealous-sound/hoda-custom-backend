package economy

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	ActionBattle         = "battle"
	ActionBattleStart    = "battle_start"
	ActionNexusAward     = "nexus_award"
	ActionNexusReset     = "nexus_reset"
	ActionNexusUnlock    = "nexus_unlock"
	ActionGauntletUnlock = "gauntlet_unlock"
	ActionGauntletReset  = "gauntlet_reset"
	ActionMissionClaim   = "mission_claim"
	ActionPvpEventClaim  = "pvp_event_claim"
	ActionPvpLadderClaim = "pvp_ladder_claim"
	ActionGearSell       = "gear_sell"
	ActionGearPrestige   = "gear_prestige"
	ActionAscend         = "ascend"
	ActionRunePrestige   = "rune_prestige"
	ActionRuneCraft      = "rune_craft"
	ActionTutorialReward = "tutorial_reward"
	ActionConsume        = "consume"
	ActionPvpDefend      = "pvp_defend"
	ActionPvpMatch       = "pvp_match"
	ActionFortify        = "fortify"
	ActionRemoveFortify  = "remove_fortify"
	ActionStarMerge      = "star_merge"

	ActionExpeditionStart  = "expedition_start"
	ActionExpeditionClaim  = "expedition_claim"
	ActionExpeditionRecall = "expedition_recall"

	ActionQuestClaim = "quest_claim"
	ActionQuestSwap  = "quest_swap"
	ActionQuestChest = "quest_chest"

	ActionRenownUpgrade = "renown_upgrade"
	ActionTalentsSet    = "talents_set"
	ActionLevelPace     = "level_pace_choose"

	ActionVaultDeposit  = "vault_deposit"
	ActionVaultWithdraw = "vault_withdraw"
	ActionVaultClaim    = "vault_claim"
)

func decodeInto[T any](body []byte, run func(T) (BattleResult, error)) (BattleResult, error) {
	var request T
	if err := json.Unmarshal(body, &request); err != nil {
		return BattleResult{}, &BadRequest{Message: err.Error()}
	}
	return run(request)
}

type BadRequest struct {
	Message string
}

func (b *BadRequest) Error() string {
	return b.Message
}

type actionHandler func(p *player, body []byte) (BattleResult, error)

func withBody[T any](run func(*player, T) (BattleResult, error)) actionHandler {
	return func(p *player, body []byte) (BattleResult, error) {
		return decodeInto(body, func(request T) (BattleResult, error) { return run(p, request) })
	}
}

func withoutBody(run func(*player) (BattleResult, error)) actionHandler {
	return func(p *player, _ []byte) (BattleResult, error) { return run(p) }
}

var actionHandlers = map[string]actionHandler{
	ActionBattleStart:      withBody((*player).StartBattle),
	ActionBattle:           withBody((*player).FinishBattle),
	ActionNexusAward:       withoutBody((*player).AwardNexusRun),
	ActionNexusReset:       withoutBody((*player).ResetNexusRun),
	ActionNexusUnlock:      withBody((*player).UnlockNexusEvent),
	ActionGauntletUnlock:   withoutBody((*player).UnlockGauntlet),
	ActionGauntletReset:    withoutBody((*player).ResetGauntletRun),
	ActionMissionClaim:     withBody((*player).ClaimMission),
	ActionPvpEventClaim:    withBody((*player).ClaimPvpEvent),
	ActionPvpLadderClaim:   withBody((*player).ClaimPvpLadder),
	ActionGearSell:         withBody((*player).SellGear),
	ActionGearPrestige:     withBody((*player).UnlockGearPrestige),
	ActionAscend:           withBody((*player).AscendHero),
	ActionRunePrestige:     withBody((*player).UnlockRunePrestige),
	ActionRuneCraft:        withBody((*player).CraftRunes),
	ActionTutorialReward:   withBody((*player).ClaimTutorialReward),
	ActionConsume:          withBody((*player).ConsumeHeroes),
	ActionPvpDefend:        withoutBody((*player).DefendPvp),
	ActionPvpMatch:         withBody((*player).MatchPvp),
	ActionFortify:          withBody((*player).FortifyHero),
	ActionRemoveFortify:    withBody((*player).RemoveFortify),
	ActionStarMerge:        withBody((*player).MergeStars),
	ActionExpeditionStart:  withBody((*player).StartExpedition),
	ActionExpeditionClaim:  withBody((*player).ClaimExpeditions),
	ActionExpeditionRecall: withBody((*player).RecallExpedition),
	ActionQuestClaim:       withBody((*player).ClaimQuest),
	ActionQuestSwap:        withBody((*player).SwapQuest),
	ActionQuestChest:       withBody((*player).OpenQuestChest),
	ActionRenownUpgrade:    withBody((*player).UpgradeRenown),
	ActionTalentsSet:       withBody((*player).SetTalents),
	ActionLevelPace:        withBody((*player).ChooseLevelPace),
	ActionVaultDeposit:     withBody((*player).DepositInVault),
	ActionVaultWithdraw:    withBody((*player).WithdrawFromVault),
	ActionVaultClaim:       withoutBody((*player).ClaimVaultInterest),
}

func KnownAction(action string) bool {
	_, known := actionHandlers[action]
	return known
}

func (p *player) dispatch(action string, body []byte) (BattleResult, error) {
	if handle, known := actionHandlers[action]; known {
		return handle(p, body)
	}
	return BattleResult{}, &BadRequest{Message: fmt.Sprintf("no action %q", action)}
}

type DuelMatch struct {
	Name     string
	Level    int
	Trophies int
	Banners  int
}

type Duels interface {
	DuelOpponent(memberID string) (DuelMatch, error)
	DuelSquad(memberID string) (DuelOpponent, error)
}

type noDuels struct{}

func (noDuels) DuelOpponent(memberID string) (DuelMatch, error) {
	return DuelMatch{}, refuse(Unavailable, "no guild to duel %q in", memberID)
}

func (noDuels) DuelSquad(memberID string) (DuelOpponent, error) {
	return DuelOpponent{}, refuse(Unavailable, "no guild to duel %q in", memberID)
}

type EventStandings interface {
	RivalsAhead(cycle int64, banners int) int
}

type noRivals struct{}

func (noRivals) RivalsAhead(int64, int) int {
	return 0
}

type Env struct {
	Duels   Duels
	Seeds   SeedSource
	Luck    SeedSource
	Rivals  EventStandings
	Ladder  LadderStandings
	Players LadderPlayers
}

func CommittedRefusal(err error) bool {
	var refusal *Refusal
	return errors.As(err, &refusal) && refusal.Committed
}

func ActWith(c *catalog.Catalog, raw json.RawMessage, server *profile.ServerState, action string, body []byte,
	now time.Time, env Env,
) (json.RawMessage, BattleResult, error) {
	p, err := openPlayer(c, raw, server, now, env.Luck)
	if err != nil {
		return nil, BattleResult{}, err
	}
	if env.Duels != nil {
		p.duels = env.Duels
	}
	if env.Seeds != nil {
		p.seeds = env.Seeds
	}
	if env.Rivals != nil {
		p.rivals = env.Rivals
	}
	if env.Ladder != nil {
		p.ladder = env.Ladder
	}
	if env.Players != nil {
		p.players = env.Players
	}
	result, err := p.dispatch(action, body)
	if err != nil && !CommittedRefusal(err) {
		return nil, BattleResult{}, err
	}
	encoded, closeErr := p.close()
	if closeErr != nil {
		return nil, BattleResult{}, closeErr
	}
	return encoded, result, err
}
