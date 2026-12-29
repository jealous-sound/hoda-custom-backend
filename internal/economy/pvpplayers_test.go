package economy

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const topTrophies = 6500

var defendingHero = battle.Unit{Slot: 0, ID: "UNIT_VIVIENNE", Tier: "II", Level: 9}

type fakeLadder map[string]LadderDefender

func (f fakeLadder) Listed() ([]LadderPlayer, error) {
	players := []LadderPlayer{}
	for id, rival := range f {
		players = append(players, LadderPlayer{
			ID: id, Trophies: rival.Opponent.Trophies, MatchedAttacks: rival.MatchedAttacks,
		})
	}
	return players, nil
}

func (f fakeLadder) Defender(playerID string, _ Defence) (LadderDefender, bool) {
	defender, standing := f[playerID]
	return defender, standing
}

type closedLadder struct{ fakeLadder }

func (closedLadder) Listed() ([]LadderPlayer, error) {
	return nil, errors.New("the disk is gone")
}

func defenderFielding(id string, trophies int, hero battle.Unit) LadderDefender {
	return LadderDefender{Opponent: DuelOpponent{
		ID: id, Name: "Name of " + id, Level: 30, Trophies: trophies, HeroBuilds: true, Runes: []string{},
		Units: []DuelUnit{{Slot: hero.Slot, ID: hero.ID, Tier: hero.Tier, Level: hero.Level, Gear: emptyGear()}},
	}}
}

func ladderAt(trophies ...int) fakeLadder {
	ladder := fakeLadder{}
	for i, held := range trophies {
		id := fmt.Sprintf("rival-%d", i)
		ladder[id] = defenderFielding(id, held, defendingHero)
	}
	return ladder
}

func topPlayer(t *testing.T) json.RawMessage {
	t.Helper()
	return gameProfile(t, func(doc map[string]any) {
		enlistVeterans(doc)
		section(doc, "account")["name"] = "Hawke"
		doc["pvp"] = map[string]any{"trophies": topTrophies, "wins": 1}
	})
}

func askForMatch(t *testing.T, raw json.RawMessage, server *profile.ServerState, ladder LadderPlayers,
	request PvpMatchRequest, roll uint32, at time.Time,
) (json.RawMessage, BattleResult) {
	t.Helper()
	next, result, err := ActWith(mustCatalog(t), raw, server, ActionPvpMatch, encodeBody(t, request), at,
		Env{Luck: steadyLuck, Seeds: fixedSeed(roll), Players: ladder})
	if err != nil {
		t.Fatalf("pvp_match: %v", err)
	}
	return next, result
}

func offeredTo(t *testing.T, raw json.RawMessage, ladder LadderPlayers, request PvpMatchRequest) string {
	t.Helper()
	_, result := askForMatch(t, raw, &profile.ServerState{}, ladder, request, 42, ruleNow)
	return result.Match.Player
}

func TestAPlayerAboveEveryBotIsOfferedARealOpponent(t *testing.T) {
	c := mustCatalog(t)
	raw, ladder := topPlayer(t), ladderAt(topTrophies+100)
	server := &profile.ServerState{}
	_, result := askForMatch(t, raw, server, ladder, PvpMatchRequest{Players: true}, 42, ruleNow)
	match, rival := result.Match, result.Rival
	if rival == nil || match.Player != "rival-0" || rival.ID != "rival-0" || len(rival.Units) != 1 ||
		match.Trophies != topTrophies+100 || match.Level != 30 || match.Chosen || match.Event ||
		*server.PvpMatch != *match {
		t.Fatalf("match %+v with rival %+v, stored %+v", match, rival, server.PvpMatch)
	}
	if gain := trophyGain(&c.Pvp, topTrophies, match.Trophies); gain <= c.Pvp.Trophies.Pot/2 {
		t.Errorf("the opponent is worth only %d trophies", gain)
	}

	_, result = askForMatch(t, raw, &profile.ServerState{}, ladder, PvpMatchRequest{}, 42, ruleNow)
	if result.Match.Player != "" || result.Rival != nil || result.Match.Bot != c.Battle.PvpBotCount()-1 {
		t.Errorf("a client that cannot field players was offered %+v", result.Match)
	}
}

func TestOnlyProvingGroundsMatchmakingOffersPlayers(t *testing.T) {
	raw, ladder := topPlayer(t), ladderAt(topTrophies)
	bot := 3
	for name, request := range map[string]PvpMatchRequest{
		"an event":     {Players: true, Event: true},
		"a chosen bot": {Players: true, Bot: &bot},
	} {
		if player := offeredTo(t, raw, ladder, request); player != "" {
			t.Errorf("%s was matched with %s", name, player)
		}
	}
}

func TestPlayersAreOfferedInsideTheTrophyWindowOnly(t *testing.T) {
	window := mustCatalog(t).Pvp.Matchmaking
	raw := topPlayer(t)
	for gap, inside := range map[int]bool{
		-window.WindowBelow: true, window.WindowAbove: true,
		-window.WindowBelow - 1: false, window.WindowAbove + 1: false,
	} {
		player := offeredTo(t, raw, ladderAt(topTrophies+gap), PvpMatchRequest{Players: true})
		if (player != "") != inside {
			t.Errorf("a rival %+d trophies away was offered as %q, want inside=%v", gap, player, inside)
		}
	}
}

func TestReenteringKeepsThePlayerAndNextPassesThemOverForTheDay(t *testing.T) {
	raw, server, ladder := topPlayer(t), &profile.ServerState{}, ladderAt(topTrophies, topTrophies+50, topTrophies-50)
	ask := func(request PvpMatchRequest, roll uint32, at time.Time) string {
		t.Helper()
		next, result := askForMatch(t, raw, server, ladder, request, roll, at)
		raw = next
		return result.Match.Player
	}
	first := ask(PvpMatchRequest{Players: true}, 42, ruleNow)
	ask(PvpMatchRequest{Event: true}, 99, ruleNow)
	if again := ask(PvpMatchRequest{Players: true}, 99, ruleNow); first == "" || again != first {
		t.Fatalf("re-entering changed the opponent from %q to %q", first, again)
	}
	offered := []string{first}
	for len(offered) < len(ladder) {
		next := ask(PvpMatchRequest{Players: true, Next: true}, uint32(len(offered)), ruleNow)
		if next == "" || slices.Contains(offered, next) {
			t.Fatalf("next offered %q after %v", next, offered)
		}
		offered = append(offered, next)
	}
	if player := ask(PvpMatchRequest{Players: true, Next: true}, 7, ruleNow); player != "" {
		t.Errorf("%s came back on the day they were passed over", player)
	}
	if player := ask(PvpMatchRequest{Players: true}, 7, ruleNow); player != "" {
		t.Errorf("%s came back by re-entering", player)
	}
	if player := ask(PvpMatchRequest{Players: true}, 7, ruleNow.Add(24*time.Hour)); player == "" {
		t.Error("nobody was offered on the next day")
	}
}

func TestEveryPlayerInTheWindowGetsTheirTurn(t *testing.T) {
	raw, ladder := topPlayer(t), ladderAt(topTrophies, topTrophies+50, topTrophies-50, topTrophies+200)
	offered := map[string]int{}
	const draws = 400
	for roll := range uint32(draws) {
		_, result := askForMatch(t, raw, &profile.ServerState{}, ladder, PvpMatchRequest{Players: true}, roll*7919+1,
			ruleNow)
		offered[result.Match.Player]++
	}
	fair := draws / len(ladder)
	for id := range ladder {
		if offered[id] < fair/2 || offered[id] > fair*2 {
			t.Errorf("%s was offered %d times in %d draws: %v", id, offered[id], draws, offered)
		}
	}
}

func matchedStart(t *testing.T, result BattleResult) BattleStartRequest {
	t.Helper()
	return BattleStartRequest{
		Mode: BattlePvp, Match: result.Match.ID, Squad: veteranSquad(), Enemy: sideOnTheWire(t, *result.Rival),
	}
}

func startMatched(t *testing.T, raw json.RawMessage, server *profile.ServerState, ladder LadderPlayers,
	request BattleStartRequest, seed uint32, at time.Time,
) (json.RawMessage, BattleResult, error) {
	t.Helper()
	return ActWith(mustCatalog(t), raw, server, ActionBattleStart, encodeBody(t, request), at,
		Env{Luck: steadyLuck, Seeds: fixedSeed(seed), Players: ladder})
}

func TestAMatchedPlayerLosesWhatTheAttackerGains(t *testing.T) {
	c := mustCatalog(t)
	const held = topTrophies + 100
	raw, server, ladder := topPlayer(t), &profile.ServerState{StoreRNG: 3}, ladderAt(held)
	raw, offer := askForMatch(t, raw, server, ladder, PvpMatchRequest{Players: true}, 42, ruleNow)
	request := matchedStart(t, offer)
	seed, outcome := seedFor(t, request, true)
	started, start, err := startMatched(t, raw, server, ladder, request, seed, ruleNow)
	if err != nil {
		t.Fatalf("battle_start: %v", err)
	}
	if server.PvpMatch != nil || server.Battle.FromLeaderboard || server.Battle.Opponent.Player != "rival-0" {
		t.Fatalf("pending battle %+v, match %+v", server.Battle, server.PvpMatch)
	}
	claim := BattleRequest{BattleID: start.BattleID, Won: true, CritGold: battle.CritGoldFor(outcome.Crits)}
	finished, result, err := finishBattle(t, started, server, claim)
	if err != nil {
		t.Fatalf("battle: %v", err)
	}
	gain := trophyGain(&c.Pvp, topTrophies, held)
	if result.TrophyDelta != gain || result.Strike == nil || result.Strike.Trophies != -gain ||
		result.Strike.Defender != "rival-0" || !result.Strike.Matched || result.Strike.Event {
		t.Fatalf("result %+v strike %+v, want %d trophies", result, result.Strike, gain)
	}
	line := section(asMap(t, finished), "pvp")["history"].([]any)[0].(map[string]any)
	if line["opponent_id"] != "rival-0" || line["opponent"] != "Name of rival-0" ||
		line["opponent_trophies"].(float64) != held {
		t.Errorf("the attacker's history line %v", line)
	}
	for hours, offered := range map[int]bool{0: false, 23: false, 24: true} {
		at := ruleNow.Add(time.Duration(hours) * time.Hour)
		_, again := askForMatch(t, finished, &profile.ServerState{}, ladder, PvpMatchRequest{Players: true}, 42, at)
		if (again.Match.Player != "") != offered {
			t.Errorf("%d hours after the attack the match is %+v, want offered=%v", hours, again.Match, offered)
		}
	}
}

func TestMatchmakingSendsAPlayerOnlySoManyAttackersADay(t *testing.T) {
	limit := mustCatalog(t).Pvp.Matchmaking.PlayerAttacksPerDay
	defender := &profile.ServerState{}
	attack := func(matched bool, at time.Time) {
		t.Helper()
		strike := Strike{Attacker: "someone", AttackerName: "Someone", Matched: matched, At: at.Unix()}
		if _, err := LandStrike(defenderProfile(t), defender, strike); err != nil {
			t.Fatal(err)
		}
	}
	offeredAt := func(at time.Time) bool {
		t.Helper()
		ladder := ladderAt(topTrophies)
		popular := ladder["rival-0"]
		popular.MatchedAttacks = defender.MatchedAttacks
		ladder["rival-0"] = popular
		_, result := askForMatch(t, topPlayer(t), &profile.ServerState{}, ladder, PvpMatchRequest{Players: true}, 42, at)
		return result.Match.Player != ""
	}
	first := ruleNow.Add(-time.Duration(limit) * time.Hour)
	for range limit {
		attack(false, first)
	}
	if len(defender.MatchedAttacks) != 0 || !offeredAt(ruleNow) {
		t.Fatalf("attacks chosen from the leaderboard count towards matchmaking: %v", defender.MatchedAttacks)
	}
	for i := range limit {
		if !offeredAt(ruleNow) {
			t.Fatalf("out of matchmaking after %d attacks, want %d", i, limit)
		}
		attack(true, first.Add(time.Duration(i)*time.Hour))
	}
	if offeredAt(ruleNow) {
		t.Errorf("still offered after %d attacks in a day", limit)
	}
	if !offeredAt(first.Add(24 * time.Hour)) {
		t.Error("not offered again a day after the first attack")
	}
	attack(true, first.Add(24*time.Hour))
	if len(defender.MatchedAttacks) != limit {
		t.Errorf("%d attacks on record, want the last day's %d", len(defender.MatchedAttacks), limit)
	}
}

func TestAnOfferedPlayerIsCheckedAgainWhenTheBattleStarts(t *testing.T) {
	limit := mustCatalog(t).Pvp.Matchmaking.PlayerAttacksPerDay
	for name, change := range map[string]struct {
		ladder func(fakeLadder)
		code   RefusalCode
	}{
		"left the ladder": {func(ladder fakeLadder) { delete(ladder, "rival-0") }, OpponentChanged},
		"met enough attackers": {func(ladder fakeLadder) {
			busy := ladder["rival-0"]
			busy.MatchedAttacks = slices.Repeat([]int64{ruleNow.Unix() - 60}, limit)
			ladder["rival-0"] = busy
		}, OpponentChanged},
		"changed the defence": {func(ladder fakeLadder) {
			ladder["rival-0"] = defenderFielding("rival-0", topTrophies, strongRival)
		}, OpponentChanged},
	} {
		raw, server, ladder := topPlayer(t), &profile.ServerState{StoreRNG: 3}, ladderAt(topTrophies)
		raw, offer := askForMatch(t, raw, server, ladder, PvpMatchRequest{Players: true}, 42, ruleNow)
		change.ladder(ladder)
		if _, _, err := startMatched(t, raw, server, ladder, matchedStart(t, offer), 1, ruleNow); refusalCode(err) != change.code {
			t.Errorf("a rival who %s: %v", name, err)
		}
	}
}

func TestPlayersNobodyCouldFightAreSkipped(t *testing.T) {
	raw := topPlayer(t)
	misplaced, unknown := defendingHero, defendingHero
	misplaced.Slot, unknown.ID = battle.SlotCount-1, "UNIT_NOT_IN_THE_CATALOG"
	ladder := fakeLadder{
		"misplaced": defenderFielding("misplaced", topTrophies, misplaced),
		"unknown":   defenderFielding("unknown", topTrophies, unknown),
		"empty":     {Opponent: DuelOpponent{ID: "empty", Trophies: topTrophies}},
	}
	if player := offeredTo(t, raw, ladder, PvpMatchRequest{Players: true}); player != "" {
		t.Fatalf("%s was offered without a squad to fight", player)
	}
	ladder["standing"] = defenderFielding("standing", topTrophies, defendingHero)
	if player := offeredTo(t, raw, ladder, PvpMatchRequest{Players: true}); player != "standing" {
		t.Errorf("offered %q, want the one player with a squad", player)
	}
}

func TestAnUnreadableLadderIsAnErrorNotABot(t *testing.T) {
	_, _, err := ActWith(mustCatalog(t), topPlayer(t), &profile.ServerState{}, ActionPvpMatch,
		encodeBody(t, PvpMatchRequest{Players: true}), ruleNow, Env{Luck: steadyLuck, Players: closedLadder{}})
	if err == nil || refusalCode(err) != "" {
		t.Errorf("matched without a ladder: %v", err)
	}
}

func TestASquadSavedOutsideTheLimitsIsStillTheOneTheClientFights(t *testing.T) {
	data := mustCatalog(t).Battle
	outdated := defendingHero
	outdated.Level = 1000
	fielded := data.WithinLimits(outdated)
	if fielded.Level >= outdated.Level || fielded.Level < defendingHero.Level || fielded.ConsumeXP == 0 {
		t.Fatalf("the client fights %+v", fielded)
	}

	raw := topPlayer(t)
	server, ladder := &profile.ServerState{}, fakeLadder{"rival-0": defenderFielding("rival-0", topTrophies, outdated)}
	raw, result := askForMatch(t, raw, server, ladder, PvpMatchRequest{Players: true}, 42, ruleNow)
	request := matchedStart(t, result)
	request.Enemy.Units[0].Level, request.Enemy.Units[0].ConsumeXP = fielded.Level, fielded.ConsumeXP
	if _, _, err := startMatched(t, raw, server, ladder, request, 1, ruleNow); err != nil {
		t.Errorf("the squad the client fields was refused: %v", err)
	}
}
