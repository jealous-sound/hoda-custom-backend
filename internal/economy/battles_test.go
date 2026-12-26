package economy

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const seedSearchLimit = 4000

func emptyGear() []string { return make([]string, gearSlotsPerHero) }

func fixtureSquad() battle.Side {
	return battle.Side{Units: []battle.Unit{
		{Slot: 0, InstanceID: 1, ID: "UNIT_ELVENMAGE", Tier: "I", Level: 3, Gear: emptyGear()},
		{Slot: 1, InstanceID: 2, ID: "UNIT_ARCANEMARIANHAWKE", Tier: "I", Level: 1, Gear: emptyGear()},
	}, Runes: []string{}}
}

func veteranSquad() battle.Side {
	squad := battle.Side{Runes: []string{}}
	for slot, hero := range []struct {
		id    string
		level int
	}{
		{"UNIT_HEROOFRIVERDANE", 85}, {"UNIT_THEARCHITECT", 85}, {"UNIT_ARCANEGARRETTHAWKE", 85},
		{"UNIT_ARCANEMARIANHAWKE", 85}, {"UNIT_STONEJAW", 65},
	} {
		squad.Units = append(squad.Units, battle.Unit{
			Slot: slot, InstanceID: int64(slot + 1), ID: hero.id, Tier: "IV", Level: hero.level, Gear: emptyGear(),
		})
	}
	return squad
}

func recruitSquad() battle.Side {
	recruit := battle.Unit{
		Slot: 0, InstanceID: int64(len(veteranSquad().Units) + 1), ID: "UNIT_ELVENMAGE", Tier: "I", Level: 1,
		Gear: emptyGear(),
	}
	return battle.Side{Units: []battle.Unit{recruit}, Runes: []string{}}
}

func enlistVeterans(doc map[string]any) battle.Side {
	squad := veteranSquad()
	heroes := []any{}
	for _, unit := range append(squad.Units, recruitSquad().Units...) {
		heroes = append(heroes, map[string]any{
			"id": unit.ID, "instance_id": unit.InstanceID, "tier": unit.Tier, "level": unit.Level, "xp": 0,
			"ascended": false, "consume_xp": 0,
		})
	}
	roster := section(doc, "roster")
	roster["additions"], roster["next_instance_id"] = heroes, len(heroes)+1
	return squad
}

func veteranProfile(t *testing.T) (json.RawMessage, battle.Side) {
	t.Helper()
	var squad battle.Side
	raw := gameProfile(t, func(doc map[string]any) { squad = enlistVeterans(doc) })
	return raw, squad
}

func squadOf(t *testing.T, doc map[string]any) battle.Side {
	t.Helper()
	return squadFrom(t, doc, fixtureSquad())
}

func squadFrom(t *testing.T, doc map[string]any, squad battle.Side) battle.Side {
	t.Helper()
	for i := range squad.Units {
		unit := &squad.Units[i]
		for _, entry := range section(doc, "roster")["additions"].([]any) {
			hero := entry.(map[string]any)
			if int64(hero["instance_id"].(float64)) == unit.InstanceID {
				unit.Tier, unit.Level = hero["tier"].(string), int(hero["level"].(float64))
				consume, _ := hero["consume_xp"].(float64)
				unit.ConsumeXP = int(consume)
			}
		}
	}
	return squad
}

func squadFor(request BattleStartRequest, won bool) BattleStartRequest {
	if !won {
		request.Squad.Units = request.Squad.Units[:1]
	}
	return request
}

func replayOf(t *testing.T, request BattleStartRequest, seed uint32) battle.Replay {
	t.Helper()
	return battle.Replay{
		Seed: seed, Player: request.Squad, Enemy: request.Enemy, Changer: canonicalChanger(request.Changer),
		StatBudget: request.Mode == BattlePvp && mustCatalog(t).Battle.PvpStatBudget(),
	}
}

func seedBeforeFlip(t *testing.T, request BattleStartRequest, wanted bool) uint32 {
	t.Helper()
	c := mustCatalog(t)
	won := func(seed uint32) bool {
		outcome, err := c.Battle.Run(replayOf(t, request, seed))
		if err != nil {
			t.Fatal(err)
		}
		return outcome.Won
	}
	for seed := uint32(1); seed < seedSearchLimit; seed++ {
		if won(seed) != wanted && won(seed+1) == wanted {
			return seed
		}
	}
	t.Fatalf("no seed before a won=%v battle", wanted)
	return 0
}

func campaignStart(t *testing.T, mapIndex, node int) BattleStartRequest {
	t.Helper()
	c := mustCatalog(t)
	enemy, ok := c.Battle.CampaignRoster(c.Campaign[mapIndex].ID, node+1)
	if !ok {
		t.Fatalf("no roster for campaign %d/%d", mapIndex, node)
	}
	return BattleStartRequest{Mode: BattleCampaign, Map: mapIndex, Node: node, Squad: fixtureSquad(), Enemy: enemy}
}

func rotatingNexusEvent(t *testing.T) int {
	t.Helper()
	c := mustCatalog(t)
	for index := range c.Nexus {
		if c.Nexus[index].Rotates() && c.NexusRotationShows(index, ruleNow) {
			return index
		}
	}
	t.Fatal("no Nexus event is in the rotation at ruleNow")
	return 0
}

func nexusStart(t *testing.T, step int) BattleStartRequest {
	t.Helper()
	c := mustCatalog(t)
	event := &c.Nexus[rotatingNexusEvent(t)]
	enemy, changer, err := nexusEnemy(c, event, &event.Difficulties[0], step)
	if err != nil {
		t.Fatal(err)
	}
	return BattleStartRequest{Mode: BattleNexus, Step: step, Squad: fixtureSquad(), Enemy: enemy, Changer: changer}
}

func matchOpponent(t *testing.T, raw json.RawMessage, server *profile.ServerState, request PvpMatchRequest,
	roll uint32,
) (json.RawMessage, profile.PvpMatch) {
	t.Helper()
	next, result, err := ActWith(mustCatalog(t), raw, server, ActionPvpMatch, encodeBody(t, request), ruleNow,
		Env{Luck: steadyLuck, Seeds: fixedSeed(roll)})
	if err != nil {
		t.Fatalf("pvp_match: %v", err)
	}
	if result.Match == nil || server.PvpMatch == nil || *server.PvpMatch != *result.Match {
		t.Fatalf("match = %+v stored = %+v", result.Match, server.PvpMatch)
	}
	return next, *result.Match
}

func pvpStartFor(t *testing.T, match profile.PvpMatch) BattleStartRequest {
	t.Helper()
	c := mustCatalog(t)
	enemy, err := c.Battle.PvpRoster(battle.PvpOpponent{
		Bot: match.Bot, Squad: match.Squad, Level: match.Level, Trophies: match.Trophies, Seed: match.Seed,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := BattleStartRequest{
		Mode: BattlePvp, Event: match.Event, Match: match.ID, Squad: fixtureSquad(), Enemy: enemy,
	}
	if match.Event {
		request.Changer = c.Battle.PvpEventChanger(c.Battle.PvpEventCycle(match.At))
	}
	return request
}

func pvpMatched(t *testing.T, raw json.RawMessage, server *profile.ServerState, event bool, roll uint32,
) BattleStartRequest {
	t.Helper()
	_, match := matchOpponent(t, raw, server, PvpMatchRequest{Event: event}, roll)
	return pvpStartFor(t, match)
}

func seedFor(t *testing.T, request BattleStartRequest, won bool) (uint32, battle.Outcome) {
	t.Helper()
	c := mustCatalog(t)
	for seed := uint32(1); seed < seedSearchLimit; seed++ {
		outcome, err := c.Battle.Run(replayOf(t, request, seed))
		if err != nil {
			t.Fatal(err)
		}
		if outcome.Won == won {
			return seed, outcome
		}
	}
	t.Fatalf("no seed in %d makes the fixture squad win=%v", seedSearchLimit, won)
	return 0, battle.Outcome{}
}

func fixedSeed(seed uint32) SeedSource {
	return func() (uint32, error) { return seed, nil }
}

func encodeBody(t *testing.T, body any) []byte {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func startBattle(t *testing.T, raw json.RawMessage, server *profile.ServerState, request BattleStartRequest,
	seed uint32,
) (json.RawMessage, BattleResult, error) {
	t.Helper()
	return ActWith(mustCatalog(t), raw, server, ActionBattleStart, encodeBody(t, request), ruleNow,
		Env{Luck: steadyLuck, Seeds: fixedSeed(seed)})
}

const longerThanAnyTestBattle = 5 * 60

func letTheBattlePlayOut(server *profile.ServerState) {
	if server.Battle != nil {
		server.Battle.StartedAt -= longerThanAnyTestBattle
	}
}

func finishBattle(t *testing.T, raw json.RawMessage, server *profile.ServerState, claim BattleRequest) (
	json.RawMessage, BattleResult, error,
) {
	t.Helper()
	letTheBattlePlayOut(server)
	return ActWith(mustCatalog(t), raw, server, ActionBattle, encodeBody(t, claim), ruleNow, Env{Luck: steadyLuck})
}

func fight(t *testing.T, raw json.RawMessage, server *profile.ServerState, request BattleStartRequest, won bool) (
	map[string]any, BattleResult, battle.Outcome,
) {
	t.Helper()
	request = squadFor(request, won)
	seed, outcome := seedFor(t, request, won)
	started, start, err := startBattle(t, raw, server, request, seed)
	if err != nil {
		t.Fatalf("battle_start: %v", err)
	}
	if start.Seed != seed || start.BattleID == 0 || server.Battle == nil {
		t.Fatalf("start = %+v pending = %+v", start, server.Battle)
	}
	claim := BattleRequest{BattleID: start.BattleID, Won: outcome.Won, CritGold: battle.CritGoldFor(outcome.Crits)}
	finished, result, err := finishBattle(t, started, server, claim)
	if err != nil {
		t.Fatalf("battle: %v", err)
	}
	if server.Battle != nil || result.Won != won || result.Crits != outcome.Crits {
		t.Fatalf("result = %+v pending = %+v", result, server.Battle)
	}
	return asMap(t, finished), result, outcome
}

func TestCampaignBattlePaysFromTheNodeTable(t *testing.T) {
	c := mustCatalog(t)
	node := c.Campaign[0].Nodes[0]
	server := &profile.ServerState{StoreRNG: 3}
	doc, result, outcome := fight(t, gameProfile(t, nil), server, campaignStart(t, 0, 0), true)
	wantGold := 1000 + int64(node.Gold) + creditedCritGold(outcome.Crits)
	if !result.FirstWin || result.Gems != int64(node.FirstWinGems) ||
		number(t, doc, "account", "gold") != float64(wantGold) ||
		number(t, doc, "account", "energy") != float64(20-node.EnergyCost) {
		t.Errorf("result = %+v account = %v", result, doc["account"])
	}
	if section(doc, "campaign")["completions"].([]any)[0].([]any)[0].(float64) != 1 {
		t.Errorf("completions = %v", section(doc, "campaign")["completions"])
	}
}

func TestCampaignBattleStartChecksTheNodeAndEnergy(t *testing.T) {
	raw := gameProfile(t, nil)
	locked := campaignStart(t, 0, 3)
	if _, _, err := startBattle(t, raw, &profile.ServerState{}, locked, 1); refusalCode(err) != Unavailable {
		t.Errorf("locked node: %v", err)
	}
	otherMap := campaignStart(t, 1, 0)
	if _, _, err := startBattle(t, raw, &profile.ServerState{}, otherMap, 1); refusalCode(err) != Unavailable {
		t.Errorf("locked map: %v", err)
	}
	tired := gameProfile(t, func(doc map[string]any) { section(doc, "account")["energy"] = 0 })
	if _, _, err := startBattle(t, tired, &profile.ServerState{}, campaignStart(t, 0, 0), 1); refusalCode(err) != CantAfford {
		t.Errorf("no energy: %v", err)
	}
}

func TestUnfinishedTutorialRefillsEnergyOnlyOnTheTutorialMaps(t *testing.T) {
	c := mustCatalog(t)
	raw := gameProfile(t, func(doc map[string]any) {
		doc["tutorial"] = map[string]any{"complete": false, "consume_complete": false}
		section(doc, "account")["energy"] = 0
		completions := section(doc, "campaign")["completions"].([]any)
		for m := range tutorialCampaignMaps {
			for node := range c.Campaign[m].Nodes {
				completions[m].([]any)[node] = 1
			}
		}
	})
	started, _, err := startBattle(t, raw, &profile.ServerState{}, campaignStart(t, 0, 0), 1)
	if err != nil {
		t.Fatalf("a tutorial map with no energy: %v", err)
	}
	full := number(t, asMap(t, raw), "account", "energy_max")
	cost := float64(c.Campaign[0].Nodes[0].EnergyCost)
	if energy := number(t, asMap(t, started), "account", "energy"); energy != full-cost {
		t.Errorf("energy after a tutorial battle = %v, want %v refilled less %v", energy, full, cost)
	}
	beyond := campaignStart(t, tutorialCampaignMaps, 0)
	if _, _, err := startBattle(t, raw, &profile.ServerState{}, beyond, 1); refusalCode(err) != CantAfford {
		t.Errorf("map %d refilled energy for an unfinished tutorial: %v", tutorialCampaignMaps, err)
	}
}

func TestCampaignRetryAfterALossIsFree(t *testing.T) {
	raw := gameProfile(t, nil)
	server := &profile.ServerState{StoreRNG: 3}
	request := campaignStart(t, 0, 0)
	lost, _, _ := fight(t, raw, server, request, false)
	section(lost, "account")["energy"] = 0
	started, _, err := startBattle(t, reencode(t, lost), &profile.ServerState{StoreRNG: 3}, squadFor(request, true), 1)
	if err != nil {
		t.Fatalf("retrying a lost node with no energy: %v", err)
	}
	if energy := number(t, asMap(t, started), "account", "energy"); energy != 0 {
		t.Errorf("energy after a free retry = %v", energy)
	}
	won, _, _ := fight(t, reencode(t, lost), server, request, true)
	section(won, "account")["energy"] = 0
	again := &profile.ServerState{StoreRNG: 3}
	if _, _, err := startBattle(t, reencode(t, won), again, squadFor(request, true), 1); refusalCode(err) != CantAfford {
		t.Errorf("a win should end the free retries: %v", err)
	}
}

func TestCampaignMasteryPaysOnce(t *testing.T) {
	c := mustCatalog(t)
	node := c.Campaign[0].Nodes[0]
	raw := gameProfile(t, func(doc map[string]any) {
		section(doc, "campaign")["completions"].([]any)[0].([]any)[0] = node.WinsToMaster - 1
	})
	_, result, _ := fight(t, raw, &profile.ServerState{StoreRNG: 3}, campaignStart(t, 0, 0), true)
	if !result.Mastered || result.Gems != int64(node.MasteryGems) {
		t.Errorf("result = %+v", result)
	}
	doc, result, _ := fight(t, raw, &profile.ServerState{StoreRNG: 3}, campaignStart(t, 0, 0), false)
	if result.Gold != 0 || number(t, doc, "account", "gold") != 1000 {
		t.Errorf("a loss paid %+v", result)
	}
}

func TestEveryBattleIsCheckedAndMismatchesAreCounted(t *testing.T) {
	server := &profile.ServerState{StoreRNG: 3}
	doc, _, _ := fight(t, gameProfile(t, nil), server, campaignStart(t, 0, 0), true)
	if server.BattleChecks != (profile.BattleChecks{Finished: 1}) {
		t.Fatalf("checks after a matching battle = %+v", server.BattleChecks)
	}

	request := squadFor(campaignStart(t, 0, 0), false)
	seed, outcome := seedFor(t, request, false)
	started, start, err := startBattle(t, reencode(t, doc), server, request, seed)
	if err != nil {
		t.Fatal(err)
	}
	claim := BattleRequest{BattleID: start.BattleID, Won: true, CritGold: battle.CritGoldFor(outcome.Crits)}
	finished, _, err := finishBattle(t, started, server, claim)
	if refusalCode(err) != OutcomeMismatch {
		t.Fatalf("a claimed win of a lost battle: %v", err)
	}
	want := profile.BattleChecks{Finished: 2, Mismatched: 1, Recent: 1, LastMismatchAt: ruleNow.Unix()}
	if server.BattleChecks != want {
		t.Fatalf("checks after a mismatch = %+v, want %+v", server.BattleChecks, want)
	}

	left, _, err := startBattle(t, finished, server, request, seed)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := startBattle(t, left, server, request, seed); err != nil {
		t.Fatal(err)
	}
	want.Abandoned, want.Recent = 1, 0b11
	if server.BattleChecks != want {
		t.Fatalf("checks after leaving a battle unfinished = %+v, want %+v", server.BattleChecks, want)
	}
}

func TestBattleRefusesAWinTheReplayLost(t *testing.T) {
	request := squadFor(campaignStart(t, 0, 0), false)
	seed, outcome := seedFor(t, request, false)
	server := &profile.ServerState{StoreRNG: 3}
	started, start, err := startBattle(t, gameProfile(t, nil), server, request, seed)
	if err != nil {
		t.Fatal(err)
	}
	claim := BattleRequest{BattleID: start.BattleID, Won: true, CritGold: battle.CritGoldFor(outcome.Crits + 50)}
	finished, result, err := finishBattle(t, started, server, claim)
	if refusalCode(err) != OutcomeMismatch || !CommittedRefusal(err) || finished == nil {
		t.Fatalf("a claimed win was not refused: %v", err)
	}
	doc := asMap(t, finished)
	if result.Won || result.Gold != 0 || number(t, doc, "account", "gold") != 1000 || server.Battle != nil {
		t.Errorf("result = %+v account = %v", result, doc["account"])
	}
	if losses := section(doc, "campaign")["node_losses"].([]any); losses[0].(float64) != 1 {
		t.Errorf("the replayed loss was not recorded: %v", losses)
	}
}

func TestBattleStartRefusesASquadTheServerDoesNotHave(t *testing.T) {
	raw := gameProfile(t, nil)
	stronger := campaignStart(t, 0, 0)
	stronger.Squad.Units[0].Level = 60
	if _, _, err := startBattle(t, raw, &profile.ServerState{}, stronger, 1); refusalCode(err) != SquadChanged {
		t.Errorf("inflated level: %v", err)
	}
	stranger := campaignStart(t, 0, 0)
	stranger.Squad.Units[1].InstanceID = 99
	if _, _, err := startBattle(t, raw, &profile.ServerState{}, stranger, 1); refusalCode(err) != SquadChanged {
		t.Errorf("unknown hero: %v", err)
	}
	geared := campaignStart(t, 0, 0)
	geared.Squad.Units[0].Gear[0] = "templar_longsword"
	if _, _, err := startBattle(t, raw, &profile.ServerState{}, geared, 1); refusalCode(err) != SquadChanged {
		t.Errorf("gear the hero does not wear: %v", err)
	}
	empty := campaignStart(t, 0, 0)
	empty.Squad = battle.Side{}
	if _, _, err := startBattle(t, raw, &profile.ServerState{}, empty, 1); refusalCode(err) != Unavailable {
		t.Errorf("empty squad: %v", err)
	}
}

func TestBattleStartUsesOnlyActiveRunes(t *testing.T) {
	active := gameProfile(t, func(doc map[string]any) {
		section(doc, "runes")["items"].([]any)[2].(map[string]any)["expire_at"] = ruleNow.Unix() + 600
	})
	request := campaignStart(t, 0, 0)
	request.RuneIDs = []int64{3}
	request.Squad.Runes = []string{"rune-power-1"}
	if _, _, err := startBattle(t, active, &profile.ServerState{}, request, 1); err != nil {
		t.Errorf("active rune: %v", err)
	}
	if _, _, err := startBattle(t, gameProfile(t, nil), &profile.ServerState{}, request, 1); refusalCode(err) != SquadChanged {
		t.Errorf("rune that was never activated: %v", err)
	}
	request.Squad.Runes = []string{"rune-greed-1"}
	if _, _, err := startBattle(t, active, &profile.ServerState{}, request, 1); refusalCode(err) != SquadChanged {
		t.Errorf("rune claimed under another def: %v", err)
	}
}

func TestBattleStartRefusesAnOpponentTheServerDoesNotField(t *testing.T) {
	weaker := campaignStart(t, 0, 0)
	weaker.Enemy.Units = weaker.Enemy.Units[:1]
	if _, _, err := startBattle(t, gameProfile(t, nil), &profile.ServerState{}, weaker, 1); refusalCode(err) != OpponentChanged {
		t.Errorf("fewer enemies: %v", err)
	}
	changed := campaignStart(t, 0, 0)
	changed.Changer = &battle.Changer{Effects: []battle.ChangerEffect{{PowerPct: 100}}}
	if _, _, err := startBattle(t, gameProfile(t, nil), &profile.ServerState{}, changed, 1); refusalCode(err) != OpponentChanged {
		t.Errorf("a game changer the server does not apply: %v", err)
	}
}

func TestBattleFinishNeedsTheStartedBattle(t *testing.T) {
	raw := gameProfile(t, nil)
	if _, _, err := finishBattle(t, raw, &profile.ServerState{}, BattleRequest{Won: true}); refusalCode(err) != Unavailable {
		t.Errorf("a battle without battle_start: %v", err)
	}
	server := &profile.ServerState{}
	started, start, err := startBattle(t, raw, server, campaignStart(t, 0, 0), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := finishBattle(t, started, server, BattleRequest{BattleID: start.BattleID + 1}); refusalCode(err) != Unavailable {
		t.Errorf("another battle id: %v", err)
	}
}

func TestAnUnfinishedBattleSettlesAtTheNextStart(t *testing.T) {
	request := campaignStart(t, 0, 0)
	seed, _ := seedFor(t, request, true)
	server := &profile.ServerState{StoreRNG: 3}
	started, first, err := startBattle(t, gameProfile(t, nil), server, request, seed)
	if err != nil {
		t.Fatal(err)
	}
	_, second, err := startBattle(t, started, server, request, seed)
	if err != nil {
		t.Fatal(err)
	}
	if second.Settled == nil || !second.Settled.Won || !second.Settled.FirstWin ||
		second.Settled.BattleID != first.BattleID || server.Battle.ID != second.BattleID {
		t.Errorf("settled = %+v pending = %+v", second.Settled, server.Battle)
	}
}

func wonUnreportedCampaignBattle(t *testing.T) (json.RawMessage, *profile.ServerState) {
	t.Helper()
	request := campaignStart(t, 0, 0)
	seed, _ := seedFor(t, request, true)
	server := &profile.ServerState{StoreRNG: 3}
	started, _, err := startBattle(t, gameProfile(t, nil), server, request, seed)
	if err != nil {
		t.Fatal(err)
	}
	return started, server
}

func flaggedChecks() profile.BattleChecks {
	var checks profile.BattleChecks
	for range profile.FlaggedRecentMismatches {
		checks.Finish(false, ruleNow.Unix())
	}
	return checks
}

func TestABattleCannotBeReportedBeforeItCouldBePlayed(t *testing.T) {
	started, server := wonUnreportedCampaignBattle(t)
	outcome, err := mustCatalog(t).Battle.Run(server.Battle.Replay)
	if err != nil {
		t.Fatal(err)
	}
	claim := encodeBody(t, BattleRequest{
		BattleID: server.Battle.ID, Won: true, CritGold: battle.CritGoldFor(outcome.Crits),
	})
	reportAfter := func(played time.Duration) error {
		_, _, err := ActWith(mustCatalog(t), started, server, ActionBattle, claim, ruleNow.Add(played),
			Env{Luck: steadyLuck})
		return err
	}
	var stillPlaying *StillPlaying
	if err := reportAfter(0); !errors.As(err, &stillPlaying) || stillPlaying.Wait <= 0 ||
		stillPlaying.Wait > outcome.ShortestPlayback {
		t.Fatalf("a battle of at least %s reported at once: %v", outcome.ShortestPlayback, err)
	}
	if server.Battle == nil || server.BattleChecks != (profile.BattleChecks{}) {
		t.Fatalf("an early report settled the battle: %+v %+v", server.Battle, server.BattleChecks)
	}
	if err := reportAfter(outcome.ShortestPlayback); err != nil {
		t.Fatalf("a battle reported after its shortest playback: %v", err)
	}
}

func TestAFlaggedPlayerIsPaidForCorrectReportsOnly(t *testing.T) {
	report := func(checks profile.BattleChecks, extraCrits int) (BattleResult, error) {
		started, server := wonUnreportedCampaignBattle(t)
		server.BattleChecks = checks
		outcome, err := mustCatalog(t).Battle.Run(server.Battle.Replay)
		if err != nil {
			t.Fatal(err)
		}
		_, result, err := finishBattle(t, started, server, BattleRequest{
			BattleID: server.Battle.ID, Won: true, CritGold: battle.CritGoldFor(outcome.Crits + extraCrits),
		})
		return result, err
	}
	if result, err := report(flaggedChecks(), 0); err != nil || !result.Won || result.Gold == 0 {
		t.Errorf("a correct report from a flagged player = %+v, %v", result, err)
	}
	if result, err := report(flaggedChecks(), 1); refusalCode(err) != OutcomeMismatch || result.Won || result.Gold != 0 {
		t.Errorf("a wrong report from a flagged player = %+v, %v", result, err)
	}
	if result, err := report(profile.BattleChecks{}, 1); refusalCode(err) != OutcomeMismatch || !result.Won ||
		result.Gold == 0 {
		t.Errorf("a wrong report from anyone else = %+v, %v", result, err)
	}
}

func TestAFlaggedPlayersUnfinishedBattleIsADefeat(t *testing.T) {
	for name, player := range map[string]struct {
		checks profile.BattleChecks
		won    bool
	}{"flagged": {flaggedChecks(), false}, "anyone else": {profile.BattleChecks{}, true}} {
		started, server := wonUnreportedCampaignBattle(t)
		server.BattleChecks = player.checks
		_, result, err := startBattle(t, started, server, campaignStart(t, 0, 0), 1)
		if err != nil || result.Settled == nil || result.Settled.Won != player.won {
			t.Errorf("%s: next start = %+v, %v", name, result, err)
		}
	}
}

func TestAModeThatRefusesAStartKeepsTheBattleItSettled(t *testing.T) {
	rules := &mustCatalog(t).GuildBoss
	for _, refused := range []struct {
		mode    string
		request BattleStartRequest
		code    RefusalCode
	}{
		{BattleCampaign, campaignStart(t, 1, 0), Unavailable},
		{BattlePvp, BattleStartRequest{Mode: BattlePvp, Match: 7, Squad: fixtureSquad()}, OpponentChanged},
		{BattleNexus, nexusStart(t, 2), Unavailable},
		{BattleGauntlet, gauntletStart(t, originsMap, 1, fixtureSquad()), Unavailable},
		{BattleGuildBoss, BattleStartRequest{Mode: BattleGuildBoss, Squad: fixtureSquad()}, NoBossAttacks},
	} {
		started, server := wonUnreportedCampaignBattle(t)
		server.BossDay, server.BossAttacks = pvpDay(ruleNow.Unix()), rules.AttacksPerDay
		before := asMap(t, started)
		settled, result, err := startBattle(t, started, server, refused.request, 1)
		if refusalCode(err) != refused.code || !CommittedRefusal(err) || result.Settled == nil || !result.Settled.Won {
			t.Errorf("%s: result = %+v, %v", refused.mode, result, err)
			continue
		}
		after := asMap(t, settled)
		if server.Battle != nil || server.BattleChecks.Abandoned != 1 ||
			number(t, after, "account", "gold") != number(t, before, "account", "gold")+float64(result.Settled.Gold) {
			t.Errorf("%s: battle = %+v checks = %+v account = %v", refused.mode, server.Battle, server.BattleChecks,
				after["account"])
		}
		if again, _, err := startBattle(t, settled, server, refused.request, 1); CommittedRefusal(err) || again != nil {
			t.Errorf("%s: a refusal with nothing to settle was stored: %v", refused.mode, err)
		}
	}
}

func TestAStartRefusedAfterItsModeAcceptedItLeavesTheUnreportedBattlePending(t *testing.T) {
	stranger := campaignStart(t, 0, 0)
	stranger.Squad.Units[1].InstanceID = 99
	weaker := campaignStart(t, 0, 0)
	weaker.Enemy.Units = weaker.Enemy.Units[:1]
	for name, request := range map[string]BattleStartRequest{"squad": stranger, "enemy": weaker} {
		started, server := wonUnreportedCampaignBattle(t)
		if _, _, err := startBattle(t, started, server, request, 1); err == nil || CommittedRefusal(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSettlingAnUnfinishedBattleDoesNotRefuseTheSquadThatFoughtIt(t *testing.T) {
	c := mustCatalog(t)
	def, _ := c.Hero("UNIT_ARCANEMARIANHAWKE")
	raw := gameProfile(t, func(doc map[string]any) {
		section(doc, "roster")["additions"].([]any)[1].(map[string]any)["xp"] = xpForLevel(def.Consume.LevelTable, 2) - 1
	})
	request := campaignStart(t, 0, 0)
	seed, _ := seedFor(t, request, true)
	server := &profile.ServerState{StoreRNG: 3}
	started, _, err := startBattle(t, raw, server, request, seed)
	if err != nil {
		t.Fatal(err)
	}
	restarted, second, err := startBattle(t, started, server, request, seed)
	if err != nil {
		t.Fatalf("the squad the client last saw was refused: %v", err)
	}
	if second.Settled == nil || !second.Settled.Won {
		t.Fatalf("settled = %+v", second.Settled)
	}
	if level := rosterHero(t, asMap(t, restarted), 2)["level"]; level != float64(2) {
		t.Errorf("the settled battle left the hero at level %v", level)
	}
	if replayed := server.Battle.Replay.Player.Units[1]; replayed.InstanceID != 2 || replayed.Level != 1 {
		t.Errorf("the new battle replays %+v, not the squad the client fought with", replayed)
	}
}

func TestTutorialBattlesGetTheScriptedOutcome(t *testing.T) {
	tutorial := gameProfile(t, func(doc map[string]any) {
		doc["tutorial"] = map[string]any{"complete": false, "consume_complete": false}
	})
	c := mustCatalog(t)
	for _, want := range []string{TutorialVictory, TutorialDefeat} {
		victory := want == TutorialVictory
		request := squadFor(campaignStart(t, 0, 0), false)
		request.TutorialOutcome = want
		_, result, err := startBattle(t, tutorial, &profile.ServerState{}, request, seedBeforeFlip(t, request, victory))
		if err != nil {
			t.Fatal(err)
		}
		outcome, _ := c.Battle.Run(battle.Replay{Seed: result.Seed, Player: request.Squad, Enemy: request.Enemy})
		if outcome.Won != victory {
			t.Errorf("%s tutorial battle got seed %d that won=%v", want, result.Seed, outcome.Won)
		}
	}
	request := campaignStart(t, 0, 0)
	request.TutorialOutcome = TutorialVictory
	if _, _, err := startBattle(t, gameProfile(t, nil), &profile.ServerState{}, request, 1); refusalCode(err) != Unavailable {
		t.Errorf("a scripted outcome after the tutorial: %v", err)
	}
}

func tutorialOnClearedMaps(t *testing.T, energy int) json.RawMessage {
	t.Helper()
	c := mustCatalog(t)
	return gameProfile(t, func(doc map[string]any) {
		doc["tutorial"] = map[string]any{"complete": false, "consume_complete": false}
		section(doc, "account")["energy"] = energy
		completions := section(doc, "campaign")["completions"].([]any)
		for m := range tutorialCampaignMaps {
			for node := range c.Campaign[m].Nodes {
				completions[m].([]any)[node] = 1
			}
		}
	})
}

func TestAnUnfinishedTutorialScriptsOnlyAsManyBattlesAsTheTutorialPlays(t *testing.T) {
	c := mustCatalog(t)
	request := squadFor(campaignStart(t, 0, 0), false)
	request.TutorialOutcome = TutorialVictory
	losing := seedBeforeFlip(t, request, true)
	drained := tutorialOnClearedMaps(t, 0)
	server := &profile.ServerState{}
	for played := 1; played <= tutorialBattleAllowance; played++ {
		_, result, err := startBattle(t, drained, server, request, losing)
		if err != nil {
			t.Fatalf("tutorial battle %d: %v", played, err)
		}
		if outcome, _ := c.Battle.Run(replayOf(t, request, result.Seed)); !outcome.Won {
			t.Errorf("tutorial battle %d got seed %d, which loses", played, result.Seed)
		}
		if server.TutorialBattles != int64(played) {
			t.Fatalf("after %d tutorial battles the server counted %d", played, server.TutorialBattles)
		}
	}
	if _, _, err := startBattle(t, drained, server, request, losing); refusalCode(err) != CantAfford {
		t.Errorf("energy was refilled after %d tutorial battles: %v", tutorialBattleAllowance, err)
	}
	_, result, err := startBattle(t, tutorialOnClearedMaps(t, 99), server, request, losing)
	if err != nil || result.Seed != losing || server.TutorialBattles != tutorialBattleAllowance {
		t.Errorf("after %d tutorial battles: seed %d (the drawn seed %d), %d counted, %v", tutorialBattleAllowance,
			result.Seed, losing, server.TutorialBattles, err)
	}
}

func TestTheTutorialBattleAllowanceCoversTheClientTutorial(t *testing.T) {
	client := filepath.Join("..", "..", "..", "hoda-custom-client")
	if dir := os.Getenv("HOD_CLIENT_DIR"); dir != "" {
		client = dir
	}
	raw, err := os.ReadFile(filepath.Join(client, "data", "ftue_script.json"))
	if err != nil {
		t.Skipf("no client checkout at %s", client)
	}
	var script struct {
		Funnels struct {
			Main []struct {
				Highlight string `json:"highlight"`
			} `json:"main"`
		} `json:"funnels"`
	}
	if err := json.Unmarshal(raw, &script); err != nil {
		t.Fatal(err)
	}
	fights := 0
	for _, step := range script.Funnels.Main {
		if step.Highlight == "BattleMatchmakingScreen_FightButton" {
			fights++
		}
	}
	if fights != mainTutorialCampaignBattles {
		t.Errorf("the client's main tutorial fights %d campaign battles, the server allows for %d", fights,
			mainTutorialCampaignBattles)
	}
}

func TestAResetStartsTheTutorialBattleCountOver(t *testing.T) {
	record := profile.Record{
		Profile: gameProfile(t, nil), Revision: 4, Server: profile.ServerState{TutorialBattles: tutorialBattleAllowance},
	}
	if err := ResetProgress(mustCatalog(t), &record, ruleNow); err != nil {
		t.Fatal(err)
	}
	if record.Server.TutorialBattles != 0 {
		t.Errorf("%d tutorial battles survived the reset", record.Server.TutorialBattles)
	}
}

func TestPvpBattleFightsTheOpponentTheServerMatched(t *testing.T) {
	c := mustCatalog(t)
	raw, squad := veteranProfile(t)
	server := &profile.ServerState{StoreRNG: 3}
	_, match := matchOpponent(t, raw, server, PvpMatchRequest{}, 42)
	want := c.Battle.PvpLadderOpponent(5, 0, ruleNow.Unix()/battle.SecondsPerDay, pvpMatchSeed(42, false, -1))
	if match.Bot != want.Bot || match.Squad != want.Squad || match.Level != want.Level ||
		match.Trophies != want.Trophies || match.Seed != want.Seed || match.At != ruleNow.Unix() || match.Chosen {
		t.Fatalf("match = %+v, want %+v", match, want)
	}
	request := pvpStartFor(t, match)
	request.Squad = squad
	doc, result, _ := fight(t, raw, server, request, true)
	if result.Gold < pvpGold(&c.Pvp, match.Level, true) || number(t, doc, "account", "stamina") != 7 {
		t.Errorf("result = %+v level %d", result, match.Level)
	}
	if server.PvpMatch != nil || server.PvpRoll != 0 {
		t.Errorf("a fought match is still offered: %+v roll %d", server.PvpMatch, server.PvpRoll)
	}
	if _, _, err := startBattle(t, raw, server, request, 1); refusalCode(err) != OpponentChanged {
		t.Errorf("fighting a match twice: %v", err)
	}

	tired := gameProfile(t, func(doc map[string]any) { section(doc, "account")["stamina"] = 0 })
	tiredServer := &profile.ServerState{}
	if _, _, err := startBattle(t, tired, tiredServer, pvpMatched(t, tired, tiredServer, false, 42), 1); refusalCode(err) != CantAfford {
		t.Errorf("no stamina: %v", err)
	}
	unmatched := request
	unmatched.Match = 0
	if _, _, err := startBattle(t, raw, &profile.ServerState{}, unmatched, 1); refusalCode(err) != Unavailable {
		t.Errorf("a battle without a match: %v", err)
	}
	stale := &profile.ServerState{}
	request = pvpMatched(t, raw, stale, false, 42)
	request.Match++
	if _, _, err := startBattle(t, raw, stale, request, 1); refusalCode(err) != OpponentChanged {
		t.Errorf("a match the server did not issue: %v", err)
	}
	request.Match--
	request.Event = true
	if _, _, err := startBattle(t, raw, stale, request, 1); refusalCode(err) != OpponentChanged {
		t.Errorf("a ladder match fought as an event battle: %v", err)
	}
}

func TestPvpBattlesReplayUnderTheStatBudgetOnlyWhenTheRuleIsOn(t *testing.T) {
	budgeted := catalogWithPvpStatBudget(t, true)
	raw := gameProfile(t, nil)
	server := &profile.ServerState{StoreRNG: 3}
	request := pvpMatched(t, raw, server, false, 42)
	if _, _, err := ActWith(budgeted, raw, server, ActionBattleStart, encodeBody(t, request), ruleNow,
		Env{Luck: steadyLuck, Seeds: fixedSeed(1)}); err != nil {
		t.Fatal(err)
	}
	if !server.Battle.Replay.StatBudget {
		t.Error("a PvP battle started without the stat budget")
	}
	levelled, err := budgeted.Battle.Run(server.Battle.Replay)
	if err != nil {
		t.Fatal(err)
	}
	plain := server.Battle.Replay
	plain.StatBudget = false
	unlevelled, err := budgeted.Battle.Run(plain)
	if err != nil {
		t.Fatal(err)
	}
	if levelled.Timeline == unlevelled.Timeline {
		t.Error("the stat budget did not change the battle")
	}

	campaign := &profile.ServerState{}
	if _, _, err := ActWith(budgeted, raw, campaign, ActionBattleStart, encodeBody(t, campaignStart(t, 0, 0)),
		ruleNow, Env{Luck: steadyLuck, Seeds: fixedSeed(1)}); err != nil {
		t.Fatal(err)
	}
	if campaign.Battle.Replay.StatBudget {
		t.Error("a campaign battle started under the stat budget")
	}

	shipped, err := catalog.Default()
	if err != nil {
		t.Fatal(err)
	}
	ladder := &profile.ServerState{StoreRNG: 3}
	if _, _, err := ActWith(shipped, raw, ladder, ActionBattleStart,
		encodeBody(t, pvpMatched(t, raw, ladder, false, 42)), ruleNow,
		Env{Luck: steadyLuck, Seeds: fixedSeed(1)}); err != nil {
		t.Fatal(err)
	}
	if ladder.Battle.Replay.StatBudget != shipped.Battle.PvpStatBudget() {
		t.Error("the shipped rule and the started battle disagree about the stat budget")
	}
}

var fullSquadHeroes = []string{
	"UNIT_ELVENMAGE", "UNIT_ARCANEMARIANHAWKE", "UNIT_CARTASMUGGLER", "UNIT_TEMPLARARCHER", "UNIT_BEAR",
}

func fullSquadProfile(t *testing.T) (json.RawMessage, battle.Side) {
	t.Helper()
	squad := battle.Side{Runes: []string{}}
	additions := []any{}
	for slot, id := range fullSquadHeroes {
		instance := int64(slot + 1)
		additions = append(additions, map[string]any{
			"id": id, "instance_id": instance, "tier": "I", "level": 1, "xp": 0, "ascended": false, "consume_xp": 0,
		})
		squad.Units = append(squad.Units, battle.Unit{
			Slot: slot, InstanceID: instance, ID: id, Tier: "I", Level: 1, Gear: emptyGear(),
		})
	}
	raw := gameProfile(t, func(doc map[string]any) {
		roster := section(doc, "roster")
		roster["additions"] = additions
		roster["next_instance_id"] = len(additions) + 1
	})
	return raw, squad
}

func TestAFullSquadOfLowLevelHeroesWinsALevelledLadderBattleAndIsPaid(t *testing.T) {
	levelled := catalogWithPvpStatBudget(t, true)
	raw, squad := fullSquadProfile(t)
	server := &profile.ServerState{StoreRNG: 3}
	_, match := matchOpponent(t, raw, server, PvpMatchRequest{}, 42)
	request := pvpStartFor(t, match)
	request.Squad = squad

	seed, won := uint32(0), battle.Outcome{}
	for candidate := uint32(1); candidate < seedSearchLimit && seed == 0; candidate++ {
		outcome, err := levelled.Battle.Run(battle.Replay{
			Seed: candidate, Player: squad, Enemy: request.Enemy, StatBudget: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if outcome.Won {
			seed, won = candidate, outcome
		}
	}
	if seed == 0 {
		t.Fatal("a full squad never wins a levelled ladder battle")
	}
	started, start, err := ActWith(levelled, raw, server, ActionBattleStart, encodeBody(t, request), ruleNow,
		Env{Luck: steadyLuck, Seeds: fixedSeed(seed)})
	if err != nil {
		t.Fatal(err)
	}
	claim := BattleRequest{BattleID: start.BattleID, Won: true, CritGold: battle.CritGoldFor(won.Crits)}
	letTheBattlePlayOut(server)
	_, result, err := ActWith(levelled, started, server, ActionBattle, encodeBody(t, claim), ruleNow,
		Env{Luck: steadyLuck})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Won || result.Gold < pvpGold(&levelled.Pvp, match.Level, true) {
		t.Errorf("result = %+v", result)
	}
}

func TestPvpMatchesStandUntilFoughtOrSkipped(t *testing.T) {
	c := mustCatalog(t)
	raw := gameProfile(t, nil)
	server := &profile.ServerState{}
	_, first := matchOpponent(t, raw, server, PvpMatchRequest{}, 42)
	matchOpponent(t, raw, server, PvpMatchRequest{Event: true}, 99)
	_, again := matchOpponent(t, raw, server, PvpMatchRequest{}, 99)
	if again.Seed != first.Seed || again.Squad != first.Squad || again.ID == first.ID {
		t.Fatalf("re-entering re-rolled the opponent: %+v then %+v", first, again)
	}
	later := ruleNow.Add(5 * time.Hour)
	if _, _, err := ActWith(c, raw, server, ActionBattleStart, encodeBody(t, pvpStartFor(t, again)), later,
		Env{Luck: steadyLuck, Seeds: fixedSeed(1)}); err != nil {
		t.Errorf("a match fought five hours later: %v", err)
	}

	skipping := &profile.ServerState{}
	_, kept := matchOpponent(t, raw, skipping, PvpMatchRequest{}, 42)
	next, skipped := matchOpponent(t, raw, skipping, PvpMatchRequest{Next: true}, 99)
	if skipped.Seed != pvpMatchSeed(99, false, -1) || skipped.Seed == kept.Seed {
		t.Fatalf("next kept the opponent: %+v then %+v", kept, skipped)
	}
	pvp := section(asMap(t, next), "pvp")
	if pvp["nexts_used"].(float64) != 1 || pvp["nexts_day"].(float64) != float64(ruleNow.Unix()/secondsPerDay) {
		t.Fatalf("next was not counted: %v", pvp)
	}
	for range c.Pvp.Matchmaking.DailyNexts - 1 {
		next, _ = matchOpponent(t, next, skipping, PvpMatchRequest{Next: true}, 7)
	}
	if _, _, err := act(t, next, skipping, ActionPvpMatch, `{"next":true}`); refusalCode(err) != CounterLimit {
		t.Errorf("a next past the daily limit: %v", err)
	}
	forged := asMap(t, next)
	section(forged, "pvp")["nexts_used"] = 0
	uploaded := reencode(t, merge(t, next, reencode(t, forged), skipping))
	if _, _, err := act(t, uploaded, skipping, ActionPvpMatch, `{"next":true}`); refusalCode(err) != CounterLimit {
		t.Errorf("an upload reset the nexts: %v", err)
	}
	tomorrow := ruleNow.Add(24 * time.Hour)
	if _, _, err := ActWith(c, next, skipping, ActionPvpMatch, []byte(`{"next":true}`), tomorrow,
		Env{Luck: steadyLuck}); err != nil {
		t.Errorf("a next on the next day: %v", err)
	}
}

func TestPvpMatchRefusesNextForAChosenBotAndUnknownBots(t *testing.T) {
	raw := gameProfile(t, nil)
	if _, _, err := act(t, raw, &profile.ServerState{}, ActionPvpMatch, `{"bot":3,"next":true}`); refusalCode(err) != Unavailable {
		t.Errorf("next for a chosen bot: %v", err)
	}
	if _, _, err := act(t, raw, &profile.ServerState{}, ActionPvpMatch, `{"bot":-1}`); refusalCode(err) != Unavailable {
		t.Errorf("bot -1: %v", err)
	}
	bots := itoa(int64(mustCatalog(t).Battle.PvpBotCount()))
	if _, _, err := act(t, raw, &profile.ServerState{}, ActionPvpMatch, `{"bot":`+bots+`}`); refusalCode(err) != Unavailable {
		t.Errorf("a bot past the table: %v", err)
	}
}

func TestPvpEventMatchmakingReadsTheServersBannersAndClock(t *testing.T) {
	c := mustCatalog(t)
	raw := gameProfile(t, nil)
	cycle := c.Battle.PvpEventCycle(ruleNow.Unix())
	server := &profile.ServerState{PvpEvent: profile.PvpEventState{Cycle: cycle, Banners: 400}}
	_, match := matchOpponent(t, raw, server, PvpMatchRequest{Event: true}, 7)
	want := c.Battle.PvpEventOpponent(5, 400, ruleNow.Unix(), 0, pvpMatchSeed(7, true, -1))
	if match.Bot != want.Bot || match.Squad != want.Squad || match.Seed != want.Seed || !match.Event {
		t.Fatalf("match = %+v, want %+v", match, want)
	}
	ended := ruleNow.Add(time.Duration(c.Pvp.Events.DurationSeconds) * time.Second)
	if _, _, err := ActWith(c, raw, server, ActionBattleStart, encodeBody(t, pvpStartFor(t, match)), ended,
		Env{Luck: steadyLuck, Seeds: fixedSeed(1)}); refusalCode(err) != OpponentChanged {
		t.Errorf("an event match fought after its event ended: %v", err)
	}
}

func TestPvpChosenBotsKeepTheirTrophiesAndTheServersSeed(t *testing.T) {
	c := mustCatalog(t)
	raw, squad := veteranProfile(t)
	day := ruleNow.Unix() / battle.SecondsPerDay
	for _, event := range []bool{false, true} {
		bot := c.Battle.PvpBotCount() / 2
		server := &profile.ServerState{StoreRNG: 3}
		_, match := matchOpponent(t, raw, server, PvpMatchRequest{Event: event, Bot: &bot}, 5)
		want := c.Battle.PvpOpponentFromBot(bot, 5, day, pvpMatchSeed(5, event, bot))
		if event {
			want = c.Battle.PvpEventOpponentFromBot(bot, 5, ruleNow.Unix(), 0, pvpMatchSeed(5, event, bot))
		}
		if !match.Chosen || match.Bot != bot || match.Seed != want.Seed || match.Squad != want.Squad ||
			match.Trophies != want.Trophies {
			t.Fatalf("event %v match = %+v, want %+v", event, match, want)
		}
		request := pvpStartFor(t, match)
		request.Squad = squad
		doc, result, _ := fight(t, raw, server, request, true)
		entry := section(doc, "pvp")["history"].([]any)[0].(map[string]any)
		if entry["bot"].(float64) != float64(bot) || entry["opponent_trophies"].(float64) != float64(want.Trophies) {
			t.Errorf("event %v history = %v", event, entry)
		}
		if event && result.Banners != c.Pvp.Events.LeaderboardWinBanners {
			t.Errorf("banners = %d for picking bot %d from the leaderboard, want %d", result.Banners, bot,
				c.Pvp.Events.LeaderboardWinBanners)
		}
	}
}

func TestPvpEventBannersComeFromTheServer(t *testing.T) {
	c := mustCatalog(t)
	server := &profile.ServerState{StoreRNG: 3}
	raw, squad := veteranProfile(t)
	_, match := matchOpponent(t, raw, server, PvpMatchRequest{Event: true}, 7)
	request := pvpStartFor(t, match)
	request.Squad = squad
	_, result, _ := fight(t, raw, server, request, true)
	want := c.Pvp.Events.WinBannersStart
	if want <= 0 || result.Banners != want || server.PvpEvent.Banners != want {
		t.Fatalf("banners = %d, want %d", result.Banners, want)
	}
	losing := &profile.ServerState{StoreRNG: 3}
	request = pvpMatched(t, raw, losing, true, 7)
	request.Squad = recruitSquad()
	_, lost, _ := fight(t, raw, losing, request, false)
	if lost.Banners != 0 || losing.PvpEvent.Banners != 0 {
		t.Errorf("loss banners = %d, event total %d, want 0", lost.Banners, losing.PvpEvent.Banners)
	}
}

func TestPvpEventClaimPaysOnceAfterTheEvent(t *testing.T) {
	c := mustCatalog(t)
	raw, squad := veteranProfile(t)
	server := &profile.ServerState{StoreRNG: 3}
	request := pvpMatched(t, raw, server, true, 7)
	request.Squad = squad
	fight(t, raw, server, request, true)
	cycle := server.PvpEvent.Cycle
	if _, _, err := act(t, raw, server, ActionPvpEventClaim, `{"cycle":`+itoa(cycle)+`}`); refusalCode(err) != Unavailable {
		t.Errorf("claiming a running event: %v", err)
	}
	later := server.Clone()
	after := ruleNow.Add(time.Duration(c.Pvp.Events.DurationSeconds) * time.Second)
	next, result, err := Act(c, raw, &later, ActionPvpEventClaim, []byte(`{"cycle":`+itoa(cycle)+`}`), after)
	if err != nil {
		t.Fatal(err)
	}
	if result.EventRank < 1 || len(later.PvpResults) != 1 || !later.PvpResults[0].Claimed {
		t.Errorf("result = %+v server = %+v", result, later.PvpResults)
	}
	if _, _, err := Act(c, next, &later, ActionPvpEventClaim, []byte(`{"cycle":`+itoa(cycle)+`}`), after); refusalCode(err) != Unavailable {
		t.Errorf("second claim: %v", err)
	}
}

type rivalsAhead int

func (ahead rivalsAhead) RivalsAhead(int64, int) int {
	return int(ahead)
}

func TestRealRivalsAheadLowerTheRankAnEventPays(t *testing.T) {
	c := mustCatalog(t)
	raw, _ := veteranProfile(t)
	cycle := ruleNow.Unix()/c.Pvp.Events.DurationSeconds - 1
	finished := profile.PvpEventResult{Cycle: cycle, Banners: int(c.Pvp.Events.TopBotBanners)}
	claim := func(rivals EventStandings) BattleResult {
		t.Helper()
		server := &profile.ServerState{StoreRNG: 3, PvpResults: []profile.PvpEventResult{finished}}
		_, result, err := ActWith(c, raw, server, ActionPvpEventClaim, []byte(`{"cycle":`+itoa(cycle)+`}`), ruleNow,
			Env{Luck: steadyLuck, Rivals: rivals})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	tiers := c.Pvp.Events.ForCycle(cycle).RankRewards
	lastTier := tiers[len(tiers)-1]
	againstBots := claim(nil)
	for _, ahead := range []int{3, lastTier.Last + 1000} {
		crowded := claim(rivalsAhead(ahead))
		want, _ := c.Pvp.Events.ForCycle(cycle).RankReward(againstBots.EventRank + ahead)
		if crowded.EventRank != againstBots.EventRank+ahead || crowded.Gold != int64(want.Gold) {
			t.Errorf("%d rivals ahead of rank %d: rank %d paying %d gold, want %d gold", ahead, againstBots.EventRank,
				crowded.EventRank, crowded.Gold, want.Gold)
		}
		if crowded.Gold <= 0 || crowded.Gold >= againstBots.Gold {
			t.Errorf("%d rivals ahead pay %d gold against %d without them", ahead, crowded.Gold, againstBots.Gold)
		}
	}
}

func strongerProfile(t *testing.T) (json.RawMessage, battle.Side) {
	t.Helper()
	raw := gameProfile(t, func(doc map[string]any) {
		section(doc, "account")["energy"] = 99
		for _, hero := range section(doc, "roster")["additions"].([]any) {
			hero.(map[string]any)["tier"] = "IV"
			hero.(map[string]any)["level"] = 30
		}
	})
	squad := fixtureSquad()
	for i := range squad.Units {
		squad.Units[i].Tier, squad.Units[i].Level = "IV", 30
	}
	return raw, squad
}

func TestNexusRunEscrowsAndAwards(t *testing.T) {
	c := mustCatalog(t)
	difficulty := c.Nexus[rotatingNexusEvent(t)].Difficulties[0]
	raw, squad := veteranProfile(t)
	server := &profile.ServerState{StoreRNG: 3}
	request := nexusStart(t, 1)
	request.Squad = squad
	doc, result, outcome := fight(t, raw, server, request, true)
	run := section(doc, "nexus", "run")
	wantEscrow := float64(int64(difficulty.Nodes[0].Gold) + creditedCritGold(outcome.Crits))
	if !result.Escrowed || run["committed"] != true || run["current_node_step"].(float64) != 2 ||
		run["escrow_gold"].(float64) != wantEscrow || number(t, doc, "account", "gold") != 1000 {
		t.Fatalf("run = %v result = %+v", run, result)
	}
	if _, _, err := startBattle(t, reencode(t, doc), server, request, 1); refusalCode(err) != Unavailable {
		t.Errorf("replayed step: %v", err)
	}
	if _, _, err := act(t, reencode(t, doc), server, ActionNexusAward, `{}`); refusalCode(err) != Unavailable {
		t.Errorf("a run cashed out after step 1 of %d: %v", len(difficulty.Nodes), err)
	}
	for step := 2; step <= len(difficulty.Nodes); step++ {
		request = nexusStart(t, step)
		request.Squad = squadFrom(t, doc, squad)
		doc, result, _ = fight(t, reencode(t, doc), server, request, true)
		wantEscrow += float64(result.Gold)
	}
	escrowedHeroes := 0
	for _, count := range section(doc, "nexus", "run")["escrow_units"].([]any) {
		escrowedHeroes += int(count.(float64))
	}
	awarded, result := mustAct(t, reencode(t, doc), server, ActionNexusAward, `{}`)
	if number(t, awarded, "account", "gold") != 1000+wantEscrow ||
		section(awarded, "nexus", "run")["committed"] != false || len(result.Granted.Heroes) != escrowedHeroes {
		t.Errorf("award = %+v account = %v", result, awarded["account"])
	}
}

func TestNexusLossNeedsAPotionToContinue(t *testing.T) {
	c := mustCatalog(t)
	raw := gameProfile(t, func(doc map[string]any) { section(doc, "account")["energy"] = 99 })
	server := &profile.ServerState{StoreRNG: 3}
	request := nexusStart(t, 1)
	lost, _, _ := fight(t, raw, server, request, false)
	if c.Nexus[rotatingNexusEvent(t)].Difficulties[0].PotionCost == 0 || section(lost, "nexus", "run")["reset"] != true {
		t.Skip("first difficulty costs no potion")
	}
	if _, _, err := startBattle(t, reencode(t, lost), server, request, 1); refusalCode(err) != Unavailable {
		t.Errorf("fought on without a revive: %v", err)
	}
	request.Revive = true
	revived, _, _ := fight(t, reencode(t, lost), server, request, true)
	if number(t, revived, "nexus", "potions") != 1 {
		t.Errorf("potions = %v", section(revived, "nexus")["potions"])
	}
}

func TestRevivePotionsCanBeBoughtForGems(t *testing.T) {
	c := mustCatalog(t)
	withGems := func(gems, potions int) json.RawMessage {
		return gameProfile(t, func(doc map[string]any) {
			section(doc, "account")["gems"] = gems
			section(doc, "nexus")["potions"] = potions
		})
	}
	next, err := Refill(c, withGems(RevivePotionGemCost+1, 0), &profile.ServerState{}, RefillRevive, ruleNow)
	if err != nil {
		t.Fatal(err)
	}
	if doc := asMap(t, next); number(t, doc, "nexus", "potions") != 1 || number(t, doc, "account", "gems") != 1 {
		t.Errorf("nexus = %v account = %v", doc["nexus"], doc["account"])
	}
	poor := withGems(RevivePotionGemCost-1, 0)
	if _, err := Refill(c, poor, &profile.ServerState{}, RefillRevive, ruleNow); refusalCode(err) != CantAfford {
		t.Errorf("poor revive: %v", err)
	}
	full := withGems(RevivePotionGemCost, 10)
	if _, err := Refill(c, full, &profile.ServerState{}, RefillRevive, ruleNow); refusalCode(err) != AlreadyFull {
		t.Errorf("full potions: %v", err)
	}
}

func nexusEnergyAfterStart(t *testing.T, doc map[string]any, request BattleStartRequest) (float64, error) {
	t.Helper()
	started, _, err := startBattle(t, reencode(t, doc), &profile.ServerState{StoreRNG: 3}, request, 1)
	if err != nil {
		return 0, err
	}
	return number(t, asMap(t, started), "account", "energy"), nil
}

func TestNexusEnergyPaysToEnterTheMapOnly(t *testing.T) {
	cost := float64(mustCatalog(t).Nexus[rotatingNexusEvent(t)].Difficulties[0].EnergyCost)
	raw, squad := veteranProfile(t)
	entering := asMap(t, raw)
	section(entering, "account")["energy"] = cost
	first := nexusStart(t, 1)
	first.Squad = squad
	if energy, err := nexusEnergyAfterStart(t, entering, first); err != nil || energy != 0 {
		t.Fatalf("entering the map: energy = %v, %v", energy, err)
	}

	server := &profile.ServerState{StoreRNG: 3}
	won, _, _ := fight(t, reencode(t, entering), server, first, true)
	section(won, "account")["energy"] = 0
	second := nexusStart(t, 2)
	second.Squad = squadFrom(t, won, squad)
	if energy, err := nexusEnergyAfterStart(t, won, second); err != nil || energy != 0 {
		t.Errorf("the next step with no energy: energy = %v, %v", energy, err)
	}
}

func TestNexusRetryAfterLosingTheFirstStepIsFree(t *testing.T) {
	raw := gameProfile(t, func(doc map[string]any) { section(doc, "account")["energy"] = 99 })
	server := &profile.ServerState{StoreRNG: 3}
	request := nexusStart(t, 1)
	lost, _, _ := fight(t, raw, server, request, false)
	section(lost, "account")["energy"] = 0
	request.Revive = section(lost, "nexus", "run")["reset"] == true
	if energy, err := nexusEnergyAfterStart(t, lost, request); err != nil || energy != 0 {
		t.Errorf("retrying the first step with no energy: energy = %v, %v", energy, err)
	}
}

func TestEveryCampaignNodeHasARoster(t *testing.T) {
	c := mustCatalog(t)
	for m, campaignMap := range c.Campaign {
		for node := range campaignMap.Nodes {
			if _, err := campaignEnemy(c, campaignMap, node); err != nil {
				t.Errorf("campaign %d node %d: %v", m, node, err)
			}
		}
	}
	for _, event := range c.Nexus {
		for d := range event.Difficulties {
			for step := 1; step <= len(event.Difficulties[d].Nodes); step++ {
				if _, _, err := nexusEnemy(c, &event, &event.Difficulties[d], step); err != nil {
					t.Errorf("nexus %s: %v", event.ID, err)
				}
			}
		}
	}
}
