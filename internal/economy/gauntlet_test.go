package economy

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const originsMap = "origins"

func gauntletStart(t *testing.T, mapID string, step int, squad battle.Side) BattleStartRequest {
	t.Helper()
	enemy, ok := mustCatalog(t).Battle.GauntletRoster(mapID, step)
	if !ok {
		t.Fatalf("no roster for gauntlet %s/%d", mapID, step)
	}
	return BattleStartRequest{Mode: BattleGauntlet, Gauntlet: mapID, Step: step, Squad: squad, Enemy: enemy}
}

func gauntletSave(unlockedAt time.Time, runs int, mapID string, step int, best map[string]any) map[string]any {
	return map[string]any{
		"unlocked_at": unlockedAt.Unix(), "remaining_runs": runs, "map_id": mapID, "step": step, "best": best,
		"completions": map[string]any{},
	}
}

func gauntletProfile(t *testing.T, save map[string]any) (json.RawMessage, battle.Side) {
	t.Helper()
	var squad battle.Side
	raw := gameProfile(t, func(doc map[string]any) {
		squad = enlistVeterans(doc)
		account := section(doc, "account")
		account["energy"], account["level"] = 99, MaxPlayerLevel
		if save != nil {
			doc["gauntlet"] = save
		}
	})
	return raw, squad
}

func originsNode(t *testing.T, step int) catalog.GauntletNode {
	t.Helper()
	m, ok := mustCatalog(t).Gauntlets.Map(originsMap)
	if !ok {
		t.Fatal("no Origins gauntlet")
	}
	return m.Nodes[step-1]
}

func TestAnUnlockedGauntletPaysEveryNodeRightAway(t *testing.T) {
	raw, squad := gauntletProfile(t, nil)
	server := &profile.ServerState{StoreRNG: 3}
	first := gauntletStart(t, originsMap, 1, squad)
	if _, _, err := startBattle(t, raw, server, first, 1); refusalCode(err) != Unavailable {
		t.Fatalf("fought in a locked gauntlet: %v", err)
	}
	opened, _ := mustAct(t, raw, server, ActionGauntletUnlock, "")
	if number(t, opened, "gauntlet", "remaining_runs") != 3 ||
		number(t, opened, "gauntlet", "unlocked_at") != float64(ruleNow.Unix()) {
		t.Fatalf("unlocked = %v", opened["gauntlet"])
	}
	if _, _, err := act(t, reencode(t, opened), server, ActionGauntletUnlock, ""); refusalCode(err) != Unavailable {
		t.Errorf("unlocked an open gauntlet: %v", err)
	}
	heroes := len(section(opened, "roster")["additions"].([]any))
	won, result, outcome := fight(t, reencode(t, opened), server, first, true)
	node := originsNode(t, 1)
	wantGold := int64(node.Gold) + creditedCritGold(outcome.Crits)
	if result.Escrowed || !result.FirstWin || result.Gold != wantGold || result.XP != int64(node.XP) ||
		result.RunStep != 2 || len(result.Granted.Heroes) != 1 {
		t.Errorf("result = %+v, want %d gold", result, wantGold)
	}
	if number(t, won, "account", "gold") != float64(1000+wantGold) || number(t, won, "account", "energy") != 94 ||
		len(section(won, "roster")["additions"].([]any)) != heroes+1 {
		t.Errorf("account = %v", won["account"])
	}
	state := section(won, "gauntlet")
	if state["map_id"] != originsMap || number(t, won, "gauntlet", "step") != 2 ||
		number(t, won, "gauntlet", "remaining_runs") != 2 || number(t, won, "gauntlet", "best", originsMap) != 1 {
		t.Errorf("gauntlet = %v", state)
	}
	replayed := gauntletStart(t, originsMap, 1, squadFrom(t, won, squad))
	if _, _, err := startBattle(t, reencode(t, won), server, replayed, 1); refusalCode(err) != Unavailable {
		t.Errorf("replayed a won node: %v", err)
	}
	other := gauntletStart(t, "civil_war", 1, squadFrom(t, won, squad))
	if _, _, err := startBattle(t, reencode(t, won), server, other, 1); refusalCode(err) != Unavailable {
		t.Errorf("entered a second map during a run: %v", err)
	}
}

func TestALostGauntletNodeIsRetriedForEnergy(t *testing.T) {
	raw, squad := gauntletProfile(t, gauntletSave(ruleNow, 3, "", 0, map[string]any{}))
	server := &profile.ServerState{StoreRNG: 3}
	request := gauntletStart(t, originsMap, 1, squad)
	request.Squad = recruitSquad()
	lost, result, _ := fight(t, raw, server, request, false)
	if result.Gold != 0 || len(result.Granted.Heroes) != 0 || number(t, lost, "gauntlet", "step") != 1 ||
		number(t, lost, "gauntlet", "remaining_runs") != 2 || number(t, lost, "account", "energy") != 94 {
		t.Fatalf("result = %+v gauntlet = %v", result, lost["gauntlet"])
	}
	retried, _, _ := fight(t, reencode(t, lost), server, gauntletStart(t, originsMap, 1, squad), true)
	if number(t, retried, "account", "energy") != 89 || number(t, retried, "gauntlet", "remaining_runs") != 2 ||
		number(t, retried, "gauntlet", "step") != 2 {
		t.Errorf("gauntlet = %v account = %v", retried["gauntlet"], retried["account"])
	}
	section(lost, "account")["energy"] = 4
	if _, _, err := startBattle(t, reencode(t, lost), server, gauntletStart(t, originsMap, 1, squad), 1); refusalCode(err) != CantAfford {
		t.Errorf("retried without energy: %v", err)
	}
}

func TestAGauntletFirstClearPaysOnce(t *testing.T) {
	c := mustCatalog(t)
	node := originsNode(t, 3)
	prize := node.FirstClear.Prizes[0]
	for _, run := range []struct {
		best, vouchers, xp int
		first              bool
	}{{2, prize.Count, node.XP + node.FirstClearXP, true}, {3, 0, node.XP, false}} {
		raw, squad := gauntletProfile(t, gauntletSave(ruleNow, 2, originsMap, 3, map[string]any{originsMap: run.best}))
		seed := uint32(3)
		for contractWinDrops(seed, len(c.Vouchers), 0, 0).voucher >= 0 {
			seed++
		}
		won, result, _ := fight(t, raw, &profile.ServerState{StoreRNG: seed}, gauntletStart(t, originsMap, 3, squad), true)
		if result.FirstWin != run.first || len(result.Granted.Vouchers) != run.vouchers || result.XP != int64(run.xp) ||
			number(t, won, "gauntlet", "best", originsMap) != 3 {
			t.Errorf("best %d: result = %+v gauntlet = %v", run.best, result, won["gauntlet"])
		}
		if held, _ := section(won, "store")["vouchers"].([]any); run.first && held[prize.Index].(float64) != float64(run.vouchers) {
			t.Errorf("vouchers = %v, want %d of %s", held, run.vouchers, prize.ID)
		}
	}
}

func TestTheGauntletClosesWithItsTimer(t *testing.T) {
	rules := mustCatalog(t).Gauntlets
	lapsed := ruleNow.Add(-rules.UnlockDuration - nexusWindowGrace - time.Second)
	raw, squad := gauntletProfile(t, gauntletSave(lapsed, 2, originsMap, 2, map[string]any{originsMap: 1}))
	server := &profile.ServerState{StoreRNG: 3}
	if _, _, err := startBattle(t, raw, server, gauntletStart(t, originsMap, 2, squad), 1); refusalCode(err) != Unavailable {
		t.Errorf("fought on after the timer: %v", err)
	}
	reopened, _ := mustAct(t, raw, server, ActionGauntletUnlock, "")
	if section(reopened, "gauntlet")["map_id"] != "" || number(t, reopened, "gauntlet", "best", originsMap) != 1 {
		t.Errorf("reopened = %v", reopened["gauntlet"])
	}
	if _, _, err := startBattle(t, reencode(t, reopened), server, gauntletStart(t, originsMap, 1, squad), 1); err != nil {
		t.Errorf("a new run: %v", err)
	}
}

func TestAGauntletBattleStartedInTimeStillPaysAfterTheTimer(t *testing.T) {
	c := mustCatalog(t)
	raw, squad := gauntletProfile(t, gauntletSave(ruleNow, 3, "", 0, map[string]any{}))
	server := &profile.ServerState{StoreRNG: 3}
	request := gauntletStart(t, originsMap, 1, squad)
	seed, outcome := seedFor(t, request, true)
	started, start, err := startBattle(t, raw, server, request, seed)
	if err != nil {
		t.Fatal(err)
	}
	claim := encodeBody(t, BattleRequest{BattleID: start.BattleID, Won: true, CritGold: battle.CritGoldFor(outcome.Crits)})
	_, result, err := ActWith(c, started, server, ActionBattle, claim, ruleNow.Add(2*c.Gauntlets.UnlockDuration),
		Env{Luck: steadyLuck})
	if err != nil || result.Gold == 0 || result.RunStep != 2 {
		t.Errorf("result = %+v, %v", result, err)
	}
}

func TestTheLastGauntletNodeCompletesTheRunAndTheNextOneNeedsARun(t *testing.T) {
	c := mustCatalog(t)
	last := len(func() []catalog.GauntletNode { m, _ := c.Gauntlets.Map(originsMap); return m.Nodes }())
	raw, squad := gauntletProfile(t, gauntletSave(ruleNow, 0, originsMap, last+1, map[string]any{originsMap: last}))
	server := &profile.ServerState{}
	if _, _, err := startBattle(t, raw, server, gauntletStart(t, originsMap, 1, squad), 1); refusalCode(err) != Unavailable {
		t.Errorf("started a run without any left: %v", err)
	}
	if opened, _ := mustAct(t, raw, server, ActionGauntletUnlock, ""); number(t, opened, "gauntlet", "remaining_runs") != 3 {
		t.Errorf("a spent gauntlet did not open again: %v", opened["gauntlet"])
	}
	p, err := openPlayer(c, raw, server, ruleNow, steadyLuck)
	if err != nil {
		t.Fatal(err)
	}
	g, err := p.loadGauntlet()
	if err != nil {
		t.Fatal(err)
	}
	g.step = last
	g.store()
	pending := profile.PendingBattle{Mode: BattleGauntlet, Gauntlet: originsMap, Step: last}
	result, err := p.settleGauntlet(pending, battle.Outcome{Won: true})
	if err != nil || result.RunStep != int64(last+1) || result.FirstWin {
		t.Errorf("result = %+v, %v", result, err)
	}
	if done, _ := g.completions.optionalInt(originsMap); done != 1 {
		t.Errorf("completions = %v", g.completions)
	}
}

func heroCount(doc map[string]any) int {
	return len(section(doc, "roster")["additions"].([]any))
}

func wonUnreportedGauntletBattle(t *testing.T, save map[string]any, step int) (json.RawMessage, battle.Side, *profile.ServerState) {
	t.Helper()
	raw, squad := gauntletProfile(t, save)
	server := &profile.ServerState{StoreRNG: 3}
	request := gauntletStart(t, originsMap, step, squad)
	seed, _ := seedFor(t, request, true)
	started, _, err := startBattle(t, raw, server, request, seed)
	if err != nil {
		t.Fatal(err)
	}
	return started, squad, server
}

func TestQuittingAGauntletRunPaysItsUnreportedWin(t *testing.T) {
	started, _, server := wonUnreportedGauntletBattle(t, gauntletSave(ruleNow, 3, "", 0, map[string]any{}), 1)
	gold, heroes := number(t, asMap(t, started), "account", "gold"), heroCount(asMap(t, started))
	quit, _ := mustAct(t, started, server, ActionGauntletReset, "")
	if server.Battle != nil || section(quit, "gauntlet")["map_id"] != "" || number(t, quit, "gauntlet", "remaining_runs") != 2 {
		t.Errorf("battle = %+v gauntlet = %v", server.Battle, quit["gauntlet"])
	}
	if number(t, quit, "account", "gold") <= gold || heroCount(quit) != heroes+1 {
		t.Errorf("gold = %v, heroes = %d after quitting", number(t, quit, "account", "gold"), heroCount(quit))
	}
}

func TestOpeningTheGauntletAgainPaysAnUnreportedWin(t *testing.T) {
	started, _, server := wonUnreportedGauntletBattle(t, gauntletSave(ruleNow, 3, "", 0, map[string]any{}), 1)
	encoded, result, err := ActWith(mustCatalog(t), started, server, ActionGauntletUnlock, nil,
		ruleNow.Add(mustCatalog(t).Gauntlets.UnlockDuration+time.Second), Env{Luck: steadyLuck})
	if err != nil || result.Settled == nil || !result.Settled.Won {
		t.Fatalf("result = %+v, %v", result, err)
	}
	doc := asMap(t, encoded)
	if number(t, doc, "gauntlet", "remaining_runs") != 3 || number(t, doc, "gauntlet", "best", originsMap) != 1 {
		t.Errorf("gauntlet = %v", doc["gauntlet"])
	}
}

func TestAStaleGauntletStartKeepsTheWinItSettled(t *testing.T) {
	started, squad, server := wonUnreportedGauntletBattle(t, gauntletSave(ruleNow, 3, "", 0, map[string]any{}), 1)
	moved, result, err := startBattle(t, started, server, gauntletStart(t, originsMap, 1, squad), 1)
	if refusalCode(err) != Unavailable || !CommittedRefusal(err) || result.Settled == nil {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if server.Battle != nil || number(t, asMap(t, moved), "gauntlet", "step") != 2 {
		t.Errorf("battle = %+v gauntlet = %v", server.Battle, asMap(t, moved)["gauntlet"])
	}
	if _, _, err := startBattle(t, moved, server, gauntletStart(t, originsMap, 2, squad), 1); refusalCode(err) == Unavailable {
		t.Errorf("the next node: %v", err)
	}
}

func TestTheGauntletOpensAgainAsSoonAsItsTimeIsUp(t *testing.T) {
	duration := mustCatalog(t).Gauntlets.UnlockDuration
	for _, spent := range []struct {
		time time.Duration
		open bool
	}{{duration, true}, {duration + time.Second, false}} {
		raw, _ := gauntletProfile(t, gauntletSave(ruleNow.Add(-spent.time), 2, originsMap, 2, map[string]any{originsMap: 1}))
		_, _, err := ActWith(mustCatalog(t), raw, &profile.ServerState{}, ActionGauntletUnlock, nil, ruleNow,
			Env{Luck: steadyLuck})
		if (refusalCode(err) == Unavailable) != spent.open {
			t.Errorf("after %v: %v", spent.time, err)
		}
	}
}

func fillRoster(t *testing.T, raw json.RawMessage, room int) json.RawMessage {
	t.Helper()
	doc := asMap(t, raw)
	section(doc, "roster")["starter_count"] = RosterCapacity - room - heroCount(doc)
	return reencode(t, doc)
}

func TestOnlyADueFirstClearHeroNeedsItsOwnRoom(t *testing.T) {
	const wispNode = 9
	for _, run := range []struct {
		best int
		code RefusalCode
	}{{wispNode - 1, InventoryFull}, {wispNode, ""}} {
		raw, squad := gauntletProfile(t, gauntletSave(ruleNow, 2, originsMap, wispNode, map[string]any{originsMap: run.best}))
		_, _, err := startBattle(t, fillRoster(t, raw, 1), &profile.ServerState{},
			gauntletStart(t, originsMap, wispNode, squad), 1)
		if refusalCode(err) != run.code {
			t.Errorf("best %d: %v", run.best, err)
		}
	}
}

func TestAFirstClearHeroWithoutRoomComesWithALaterWin(t *testing.T) {
	const wispNode = 9
	c := mustCatalog(t)
	hero := originsNode(t, wispNode).FirstClear.Prizes[0].ID
	raw, _ := gauntletProfile(t, gauntletSave(ruleNow, 2, originsMap, wispNode, map[string]any{originsMap: wispNode - 1}))
	server := &profile.ServerState{StoreRNG: 3}
	settle := func(raw json.RawMessage, step int) (json.RawMessage, BattleResult) {
		p, err := openPlayer(c, raw, server, ruleNow, steadyLuck)
		if err != nil {
			t.Fatal(err)
		}
		pending := profile.PendingBattle{Mode: BattleGauntlet, Gauntlet: originsMap, Step: step}
		result, err := p.settleGauntlet(pending, battle.Outcome{Won: true})
		if err != nil {
			t.Fatal(err)
		}
		result.Granted = p.granted
		encoded, err := p.close()
		if err != nil {
			t.Fatal(err)
		}
		return encoded, result
	}
	full, result := settle(fillRoster(t, raw, 0), wispNode)
	if result.FirstWin || result.XP != int64(originsNode(t, wispNode).XP) ||
		number(t, asMap(t, full), "gauntlet", "best", originsMap) != wispNode-1 {
		t.Errorf("full roster: %+v %v", result, asMap(t, full)["gauntlet"])
	}
	roomy, result := settle(fillRoster(t, full, 5), wispNode+1)
	laterXP := originsNode(t, wispNode+1).XP + originsNode(t, wispNode).FirstClearXP
	if !result.FirstWin || result.XP != int64(laterXP) || len(result.Granted.Heroes) != 2 ||
		number(t, asMap(t, roomy), "gauntlet", "best", originsMap) != wispNode+1 ||
		result.Granted.Heroes[0].ID != hero {
		t.Errorf("with room: %+v %v", result.Granted, asMap(t, roomy)["gauntlet"])
	}
}

func TestAFullRosterCannotStartAGauntletNode(t *testing.T) {
	raw, squad := gauntletProfile(t, gauntletSave(ruleNow, 3, "", 0, map[string]any{}))
	_, _, err := startBattle(t, fillRoster(t, raw, 0), &profile.ServerState{}, gauntletStart(t, originsMap, 1, squad), 1)
	if refusalCode(err) != InventoryFull {
		t.Errorf("started with no room for the drop: %v", err)
	}
}

func TestAnUploadCannotEditTheGauntlet(t *testing.T) {
	stored, _ := gauntletProfile(t, gauntletSave(ruleNow, 1, originsMap, 2, map[string]any{originsMap: 1}))
	forged, _ := gauntletProfile(t, gauntletSave(ruleNow, 9, originsMap, 15, map[string]any{}))
	merged, err := MergeUpload(mustCatalog(t), profile.Record{Profile: stored, Revision: 1}, &profile.ServerState{}, forged,
		ruleNow)
	if err != nil {
		t.Fatal(err)
	}
	doc := asMap(t, merged)
	if number(t, doc, "gauntlet", "remaining_runs") != 1 || number(t, doc, "gauntlet", "step") != 2 ||
		number(t, doc, "gauntlet", "best", originsMap) != 1 {
		t.Errorf("gauntlet = %v", doc["gauntlet"])
	}
}

func TestEachGauntletMapChargesItsOwnEnergy(t *testing.T) {
	for mapID, energy := range map[string]float64{originsMap: 5, "civil_war": 5, "lonely_path": 10, "metas_ii": 20, "metas": 6} {
		raw, squad := gauntletProfile(t, gauntletSave(ruleNow, 3, "", 0, map[string]any{}))
		started, _, err := startBattle(t, raw, &profile.ServerState{}, gauntletStart(t, mapID, 1, squad), 1)
		if err != nil {
			t.Fatalf("%s: %v", mapID, err)
		}
		if left := number(t, asMap(t, started), "account", "energy"); left != 99-energy {
			t.Errorf("%s left %v energy of 99, want it to cost %v", mapID, left, energy)
		}
	}
}

func TestAGauntletRuneDropReachesTheInventory(t *testing.T) {
	c := mustCatalog(t)
	raw, _ := gauntletProfile(t, nil)
	p, err := openPlayer(c, raw, &profile.ServerState{}, ruleNow, steadyLuck)
	if err != nil {
		t.Fatal(err)
	}
	const dropped = "rune-power-3"
	if err := p.grantGauntletDrops(catalog.GauntletDrops{
		Hero: "UNIT_ARIANE", Item: oneItem(catalog.PrizeRune, dropped),
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.granted.Runes, []string{dropped}) || len(p.granted.Gear) != 0 || len(p.granted.Heroes) != 1 {
		t.Errorf("granted %+v", p.granted)
	}
}

func oneItem(kind, id string) catalog.PvpPrize {
	return catalog.PvpPrize{Kind: kind, ID: id, Count: 1}
}

func TestGauntletDropsRollTheClientsPinnedStream(t *testing.T) {
	c := mustCatalog(t)
	for _, pinned := range []struct {
		mapID string
		step  int
		seed  uint32
		drops catalog.GauntletDrops
		after uint32
	}{
		{"origins", 3, 1, catalog.GauntletDrops{Hero: "UNIT_SANDAL"}, 307599695},
		{"origins", 15, 32, catalog.GauntletDrops{
			Hero: "UNIT_PRIDEDEMON", Item: oneItem(catalog.PrizeGear, "earnest_reprisal_staff"), Tome: true,
		}, 1058741401},
		{"civil_war", 1, 2, catalog.GauntletDrops{Hero: "UNIT_UNCOMMONWHITEWISP"}, 1670953222},
		{"civil_war", 40, 359, catalog.GauntletDrops{
			Hero: "UNIT_EPICREDWISP", Item: oneItem(catalog.PrizeGear, "studded_leather_pauldron"), Tome: true,
		}, 3526284400},
		{"lonely_path", 1, 681, catalog.GauntletDrops{
			Hero: "UNIT_ARIANE", Item: oneItem(catalog.PrizeRune, "rune-power-3"), Tome: true,
		}, 2548211301},
		{"lonely_path", 20, 32, catalog.GauntletDrops{
			Hero: "UNIT_KEEPERZATHRIAN", Item: oneItem(catalog.PrizeRune, "rune-knowledge-4"), Tome: true,
		}, 1058741401},
		{"metas_ii", 20, 8908, catalog.GauntletDrops{
			Hero: "UNIT_EPICBLACKWISP", Item: oneItem(catalog.PrizeGear, "first_enchanters_robes"), Tome: true,
		}, 3957147900},
		{"metas", 30, 943, catalog.GauntletDrops{
			Hero: "UNIT_PHANTASMALWARRIOR", Item: oneItem(catalog.PrizeGear, "prowler_mail"), Tome: true,
		}, 693327000},
	} {
		m, _ := c.Gauntlets.Map(pinned.mapID)
		r := rng{state: pinned.seed}
		if drops := c.Gauntlets.Roll(m, pinned.step, r.below); drops != pinned.drops || r.state != pinned.after {
			t.Errorf("%s/%d seed %d dropped %+v and left the stream at %d", pinned.mapID, pinned.step, pinned.seed, drops,
				r.state)
		}
	}
}
