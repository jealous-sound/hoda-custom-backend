package economy

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	rivalTrophies   = 900
	defenderStart   = 400
	attackerOpening = 300
)

var (
	weakRival   = battle.Unit{Slot: 0, ID: "UNIT_HURLOCKGRUNT", Tier: "I", Level: 1}
	strongRival = battle.Unit{Slot: 0, ID: "UNIT_HEROOFRIVERDANE", Tier: "IV", Level: 85}
)

func rivalDuels(rival battle.Unit) fixedDuels {
	return rivalDuelsAt(rival, rivalTrophies)
}

func rivalDuelsAt(rival battle.Unit, trophies int) fixedDuels {
	return fixedDuels{
		match: DuelMatch{Name: "Rival", Level: 7, Trophies: trophies},
		squad: DuelOpponent{ID: "rival", Units: []DuelUnit{
			{Slot: rival.Slot, ID: rival.ID, Tier: rival.Tier, Level: rival.Level},
		}},
	}
}

func rivalFor(won bool) battle.Unit {
	if won {
		return weakRival
	}
	return strongRival
}

func duelRequest(t *testing.T, event bool) BattleStartRequest {
	t.Helper()
	c := mustCatalog(t).Battle
	request := BattleStartRequest{
		Mode: BattlePvp, Duel: "rival", Event: event, Squad: fixtureSquad(), Opponent: PvpOpponentRequest{Seed: 5},
		Enemy: battle.Side{Units: []battle.Unit{weakRival}, Runes: []string{}},
	}
	if event {
		request.Changer = c.PvpEventChanger(c.PvpEventCycle(ruleNow.Unix()))
	}
	return request
}

func attackerProfile(t *testing.T) json.RawMessage {
	t.Helper()
	return gameProfile(t, func(doc map[string]any) {
		section(doc, "account")["name"] = "Hawke"
		doc["pvp"] = map[string]any{"trophies": attackerOpening, "wins": 1}
	})
}

func duel(t *testing.T, raw json.RawMessage, server *profile.ServerState, request BattleStartRequest, won bool,
	at time.Time,
) (json.RawMessage, BattleResult) {
	t.Helper()
	return duelAt(t, raw, server, request, won, rivalTrophies, at)
}

func duelAt(t *testing.T, raw json.RawMessage, server *profile.ServerState, request BattleStartRequest, won bool,
	trophies int, at time.Time,
) (json.RawMessage, BattleResult) {
	t.Helper()
	rival := rivalFor(won)
	request.Squad = squadOf(t, asMap(t, raw))
	request.Enemy.Units = []battle.Unit{rival}
	seed, outcome := seedFor(t, request, won)
	started, start, err := ActWith(mustCatalog(t), raw, server, ActionBattleStart, encodeBody(t, request), at,
		Env{Luck: steadyLuck, Duels: rivalDuelsAt(rival, trophies), Seeds: fixedSeed(seed)})
	if err != nil {
		t.Fatalf("battle_start: %v", err)
	}
	claim := BattleRequest{BattleID: start.BattleID, Won: outcome.Won, CritGold: battle.CritGoldFor(outcome.Crits)}
	letTheBattlePlayOut(server)
	finished, result, err := ActWith(mustCatalog(t), started, server, ActionBattle, encodeBody(t, claim), at,
		Env{Luck: steadyLuck})
	if err != nil {
		t.Fatalf("battle: %v", err)
	}
	return finished, result
}

func defenderProfile(t *testing.T) json.RawMessage {
	t.Helper()
	return gameProfile(t, func(doc map[string]any) {
		doc["pvp"] = map[string]any{"trophies": rivalTrophies, "wins": 4, "losses": 2}
	})
}

func landed(t *testing.T, strike Strike) map[string]any {
	t.Helper()
	strike.Attacker = "attacker"
	next, err := LandStrike(defenderProfile(t), &profile.ServerState{}, strike)
	if err != nil {
		t.Fatal(err)
	}
	return section(asMap(t, next), "pvp")
}

func defenderWithSquads(t *testing.T, squads []any) json.RawMessage {
	t.Helper()
	worn := ruleNow.Add(time.Hour).Unix()
	return gameProfile(t, func(doc map[string]any) {
		doc["squads"] = squads
		doc["current_squad"] = len(squads) - 1
		runes := section(doc, "runes")
		runes["items"] = []any{
			map[string]any{"uuid": 1, "def": "rune-power-1", "expire_at": worn},
			map[string]any{"uuid": 2, "def": "rune-greed-1", "expire_at": worn},
		}
		runes["squads"] = []any{
			map[string]any{"slots": []any{1, 0, 0}}, map[string]any{"slots": []any{2, 0, 0}},
		}
	})
}

func fieldedBy(t *testing.T, squads []any, defence Defence) (string, string) {
	t.Helper()
	opponent, err := DuelOpponentFrom(mustCatalog(t), "defender", defenderWithSquads(t, squads), ruleNow, defence)
	if err != nil {
		t.Fatal(err)
	}
	units := []string{}
	for _, unit := range opponent.Units {
		units = append(units, unit.ID)
	}
	return strings.Join(units, ","), strings.Join(opponent.Runes, ",")
}

func TestProvingGroundsAreDefendedByTheSecondSquadAndEventsByTheFirst(t *testing.T) {
	squads := []any{[]any{1, nil, nil, nil, nil}, []any{2, nil, nil, nil, nil}}
	for defence, want := range map[Defence][2]string{
		LadderDefence: {"UNIT_ARCANEMARIANHAWKE", "rune-greed-1"},
		EventDefence:  {"UNIT_ELVENMAGE", "rune-power-1"},
	} {
		if units, runes := fieldedBy(t, squads, defence); units != want[0] || runes != want[1] {
			t.Errorf("defence %d fields %s with %s, want %s with %s", defence, units, runes, want[0], want[1])
		}
	}
}

func TestTheFirstSquadDefendsProvingGroundsWhileTheSecondFieldsNobody(t *testing.T) {
	first := []any{1, nil, nil, nil, nil}
	for name, squads := range map[string][]any{
		"no second squad":                   {first},
		"an empty second squad":             {first, []any{nil, nil, nil, nil, nil}},
		"a second squad of missing heroes":  {first, []any{99, nil, nil, nil, nil}},
		"a second squad the battle refuses": {first, []any{nil, nil, nil, nil, 2}},
	} {
		if units, runes := fieldedBy(t, squads, LadderDefence); units != "UNIT_ELVENMAGE" || runes != "rune-power-1" {
			t.Errorf("%s: the ladder defence fields %s with %s", name, units, runes)
		}
	}
}

func TestADefenceLeavesOutHeroesStandingWhereTheBattleRefusesThem(t *testing.T) {
	for defence, squads := range map[Defence][]any{
		EventDefence:  {[]any{1, nil, nil, nil, 2}},
		LadderDefence: {[]any{nil, nil, nil, nil, 2}, []any{1, nil, nil, nil, 2}},
	} {
		if units, _ := fieldedBy(t, squads, defence); units != "UNIT_ELVENMAGE" {
			t.Errorf("defence %d fields %s, want only the hero in a slot the battle takes", defence, units)
		}
	}
}

func TestAWonAttackOnAPlayerTakesWhatTheAttackerGains(t *testing.T) {
	c := mustCatalog(t)
	_, result := duel(t, attackerProfile(t), &profile.ServerState{StoreRNG: 3}, duelRequest(t, false), true, ruleNow)
	strike := result.Strike
	gain := trophyGain(&c.Pvp, attackerOpening, rivalTrophies)
	if result.TrophyDelta != gain || strike == nil || strike.Defender != "rival" || !strike.AttackerWon ||
		strike.Trophies != -gain || strike.AttackerName != "Hawke" || strike.AttackerTrophies != attackerOpening ||
		strike.Event {
		t.Fatalf("result %+v strikes %+v", result, strike)
	}
	pvp := landed(t, *strike)
	line := pvp["history"].([]any)[0].(map[string]any)
	if pvp["trophies"].(float64) != float64(rivalTrophies-gain) || pvp["defense_losses"].(float64) != 1 ||
		line["defense"] != true || line["won"] != false || line["opponent"] != "Hawke" ||
		line["opponent_id"] != "attacker" || line["trophy_delta"].(float64) != float64(-gain) ||
		line["opponent_trophies"].(float64) != attackerOpening ||
		pvp["defense_checked_at"].(float64) != float64(ruleNow.Unix()) {
		t.Errorf("the defender after the attack: %v", pvp)
	}
}

func TestALostAttackOnAPlayerGivesTheDefenderWhatTheAttackerLoses(t *testing.T) {
	c := mustCatalog(t)
	_, result := duel(t, attackerProfile(t), &profile.ServerState{StoreRNG: 3}, duelRequest(t, false), false, ruleNow)
	loss := trophyLoss(&c.Pvp, attackerOpening, rivalTrophies)
	if result.TrophyDelta != -loss || result.Strike == nil || result.Strike.AttackerWon ||
		result.Strike.Trophies != loss {
		t.Fatalf("result %+v strike %+v", result, result.Strike)
	}
	pvp := landed(t, *result.Strike)
	line := pvp["history"].([]any)[0].(map[string]any)
	if pvp["trophies"].(float64) != float64(rivalTrophies+loss) || pvp["defense_wins"].(float64) != 1 ||
		line["won"] != true || line["trophy_delta"].(float64) != float64(loss) {
		t.Errorf("the defender after holding: %v", pvp)
	}
}

func TestHoldingAgainstAFarWeakerPlayerSwapsOneTrophy(t *testing.T) {
	const leader = 7070
	for attackerTrophies, swapped := range map[int]int{801: 1, 1: 1, 0: 0} {
		raw := gameProfile(t, func(doc map[string]any) {
			doc["pvp"] = map[string]any{"trophies": attackerTrophies, "wins": 1}
		})
		finished, result := duelAt(t, raw, &profile.ServerState{StoreRNG: 3}, duelRequest(t, false), false, leader, ruleNow)
		left := section(asMap(t, finished), "pvp")["trophies"].(float64)
		if left != float64(attackerTrophies-swapped) || result.TrophyDelta != -swapped {
			t.Errorf("an attacker with %d trophies kept %v after losing: %+v", attackerTrophies, left, result)
		}
		if pvp := landed(t, *result.Strike); pvp["trophies"].(float64) != float64(rivalTrophies+swapped) {
			t.Errorf("holding against %d trophies left the defender at %v", attackerTrophies, pvp["trophies"])
		}
	}
}

func TestAnEventAttackOnAPlayerLeavesTheDefendersBannersAndTrophies(t *testing.T) {
	server := &profile.ServerState{StoreRNG: 3}
	finished, result := duel(t, attackerProfile(t), server, duelRequest(t, true), true, ruleNow)
	if result.Banners <= 0 || server.PvpEvent.Banners != result.Banners || result.Strike == nil ||
		!result.Strike.Event || result.Strike.Trophies != 0 {
		t.Fatalf("event duel result %+v strike %+v", result, result.Strike)
	}
	attack := section(asMap(t, finished), "pvp")["history"].([]any)[0].(map[string]any)
	if attack["event"] != true || attack["opponent_id"] != "rival" {
		t.Errorf("the attacker's event line %v", attack)
	}
	pvp := landed(t, *result.Strike)
	line := pvp["history"].([]any)[0].(map[string]any)
	if pvp["trophies"].(float64) != rivalTrophies || line["event"] != true || line["defense"] != true ||
		line["banners"].(float64) != 0 || line["trophy_delta"].(float64) != 0 {
		t.Errorf("the defender after an event attack: %v", pvp)
	}
}

func TestTheSamePlayerCanBeAttackedOncePerDay(t *testing.T) {
	server := &profile.ServerState{StoreRNG: 3}
	finished, _ := duel(t, attackerProfile(t), server, duelRequest(t, false), true, ruleNow)
	again := duelRequest(t, true)
	again.Squad = squadOf(t, asMap(t, finished))
	cooling := ruleNow.Add(pvpRepeatAttackSeconds*time.Second - time.Second)
	_, _, err := ActWith(mustCatalog(t), finished, server, ActionBattleStart, encodeBody(t, again), cooling,
		Env{Luck: steadyLuck, Duels: rivalDuels(weakRival), Seeds: fixedSeed(1)})
	if refusalCode(err) != AttackCooldown {
		t.Fatalf("attacked the same player again within a day: %v", err)
	}
	attacked := section(asMap(t, finished), "pvp")["attacked"].(map[string]any)
	if attacked["rival"].(float64) != float64(ruleNow.Unix()) {
		t.Errorf("the attack time on record: %v", attacked)
	}
	duel(t, finished, server, duelRequest(t, false), true, ruleNow.Add(pvpRepeatAttackSeconds*time.Second))
}

func TestOldAttackTimesAreDropped(t *testing.T) {
	stats := pvpStats{Attacked: map[string]int64{"old": 100, "recent": 100 + pvpRepeatAttackSeconds}}
	stats.noteAttack("rival", 100+pvpRepeatAttackSeconds)
	if _, kept := stats.Attacked["old"]; kept || len(stats.Attacked) != 2 {
		t.Errorf("attack times kept: %v", stats.Attacked)
	}
}

func defenceDue(t *testing.T, squads []any) map[string]any {
	t.Helper()
	interval := mustCatalog(t).Pvp.Defense.AttackIntervalSeconds
	raw := gameProfile(t, func(doc map[string]any) {
		enlistVeterans(doc)
		doc["squads"] = squads
		doc["pvp"] = map[string]any{
			"trophies": defenderStart, "wins": 1, "defense_checked_at": ruleNow.Unix() - 3*interval,
		}
	})
	doc, _ := mustAct(t, raw, &profile.ServerState{StoreRNG: 3}, ActionPvpDefend, `{}`)
	return doc
}

func TestBotDefencesAreFoughtByTheProvingGroundsSquad(t *testing.T) {
	c := mustCatalog(t)
	veterans := []any{1, 2, 3, 4, 5}
	recruit := []any{6, nil, nil, nil, nil}
	empty := []any{nil, nil, nil, nil, nil}
	for name, want := range map[string]struct {
		squads []any
		won    bool
	}{
		"veterans in the second squad":                   {[]any{recruit, veterans}, true},
		"a lone recruit in the second squad":             {[]any{veterans, recruit}, false},
		"veterans standing in for an empty second squad": {[]any{veterans, empty}, true},
		"no squad at all":                                {[]any{empty, empty}, false},
	} {
		pvp := section(defenceDue(t, want.squads), "pvp")
		history := pvp["history"].([]any)
		if int64(len(history)) != c.Pvp.Defense.MaxAttacksPerLogin {
			t.Fatalf("%s defended %d times", name, len(history))
		}
		oldest := history[len(history)-1].(map[string]any)
		stake := botDefenseTrophies(&c.Pvp, int(oldest["opponent_trophies"].(float64)), defenderStart, !want.won)
		if oldest["trophy_delta"].(float64) != float64(stake) {
			t.Errorf("%s: first defence moved %v trophies, want %d", name, oldest["trophy_delta"], stake)
		}
		for _, entry := range history {
			if entry := entry.(map[string]any); entry["won"] != want.won {
				t.Errorf("%s: defence %v", name, entry)
			}
		}
	}
}

func TestRevengeIsOfferedOnceOnAWonBotDefence(t *testing.T) {
	c := mustCatalog(t)
	doc := defenceDue(t, []any{[]any{1, 2, 3, 4, 5}})
	held := section(doc, "pvp")["history"].([]any)[0].(map[string]any)
	opponent := battle.PvpOpponent{
		Bot: int(held["bot"].(float64)), Squad: int(held["squad"].(float64)), Level: int(held["level"].(float64)),
		Seed: uint32(held["seed"].(float64)),
	}
	enemy, err := c.Battle.PvpRoster(opponent)
	if err != nil {
		t.Fatal(err)
	}
	revenge := BattleStartRequest{
		Mode: BattlePvp, RevengeAt: int64(held["at"].(float64)), Squad: veteranSquad(), Enemy: enemy,
		Opponent: PvpOpponentRequest{Kind: OpponentRevenge, Seed: opponent.Seed},
	}
	server := &profile.ServerState{StoreRNG: 3}
	revenged, _, _ := fight(t, reencode(t, doc), server, revenge, true)
	if _, _, err := startBattle(t, reencode(t, revenged), server, revenge, 1); refusalCode(err) != Unavailable {
		t.Errorf("revenged a won defence twice: %v", err)
	}
}

func TestRevengeOnAPlayerIsADuelNotABotRevenge(t *testing.T) {
	strike := Strike{Defender: "me", Attacker: "attacker", AttackerName: "Hawke", AttackerWon: true, At: ruleNow.Unix()}
	defended, err := LandStrike(attackerProfile(t), &profile.ServerState{}, strike)
	if err != nil {
		t.Fatal(err)
	}
	revenge := BattleStartRequest{
		Mode: BattlePvp, RevengeAt: ruleNow.Unix(), Squad: fixtureSquad(), Opponent: PvpOpponentRequest{Seed: 0},
	}
	if _, _, err := startBattle(t, defended, &profile.ServerState{StoreRNG: 3}, revenge, 1); refusalCode(err) != Unavailable {
		t.Errorf("a player's attack was revenged as a bot: %v", err)
	}
	both := duelRequest(t, false)
	both.RevengeAt = ruleNow.Unix()
	if _, _, err := startBattle(t, defended, &profile.ServerState{StoreRNG: 3}, both, 1); refusalCode(err) != Unavailable {
		t.Errorf("a duel and a bot revenge at once: %v", err)
	}
}

func awayOnExpedition(instance int) func(doc map[string]any) {
	return func(doc map[string]any) {
		doc[expeditionsSection] = map[string]any{expeditionsActive: []any{map[string]any{
			"id": "lothering", "heroes": []any{instance}, "started_at": ruleNow.Unix(),
			"ends_at": ruleNow.Add(time.Hour).Unix(),
		}}}
	}
}

func TestAPvpBattleNeedsAHeroAtHomeInTheFirstSquad(t *testing.T) {
	c := mustCatalog(t)
	for name, hiding := range map[string]func(doc map[string]any){
		"empty squads 1 and 2": func(doc map[string]any) {
			doc["squads"] = []any{make([]any, squadSlotCount), make([]any, squadSlotCount), []any{1, 2, nil, nil, nil}}
		},
		"squad 1 away": func(doc map[string]any) {
			withSquad(2)(doc)
			awayOnExpedition(2)(doc)
		},
	} {
		raw := gameProfile(t, hiding)
		matched, event := &profile.ServerState{}, &profile.ServerState{}
		for kind, attack := range map[string]struct {
			server  *profile.ServerState
			request BattleStartRequest
		}{
			"matched":    {matched, pvpMatched(t, raw, matched, false, 42)},
			"event":      {event, pvpMatched(t, raw, event, true, 43)},
			"duel":       {&profile.ServerState{}, duelRequest(t, false)},
			"event duel": {&profile.ServerState{}, duelRequest(t, true)},
		} {
			request := attack.request
			request.Squad.Units = request.Squad.Units[:1]
			_, _, err := ActWith(c, raw, attack.server, ActionBattleStart, encodeBody(t, request), ruleNow,
				Env{Luck: steadyLuck, Duels: rivalDuels(weakRival), Seeds: fixedSeed(1)})
			if refusalCode(err) != NoDefence {
				t.Errorf("%s: a %s battle started: %v", name, kind, err)
			}
		}
		campaign := campaignStart(t, 0, 0)
		campaign.Squad.Units = campaign.Squad.Units[:1]
		if _, _, err := startBattle(t, raw, &profile.ServerState{}, campaign, 1); err != nil {
			t.Errorf("%s: a campaign battle was refused: %v", name, err)
		}
	}
}
