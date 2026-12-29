package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/economy"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const topOfTheLadder = 6500

type offeredMatch struct {
	Revision int64 `json:"revision"`
	Granted  struct {
		Match profile.PvpMatch `json:"match"`
		Rival json.RawMessage  `json:"rival"`
	} `json:"granted"`
}

func (h *harness) askForMatch(player, token, id, fields string) offeredMatch {
	h.t.Helper()
	record, err := h.profiles.Get(player)
	if err != nil {
		h.t.Fatal(err)
	}
	body := fmt.Sprintf(`{"request_id":"%s-match","action":%q%s}`, id, economy.ActionPvpMatch, fields)
	response, reply := h.do("POST", "/v1/players/"+player+"/actions", token, fmt.Sprint(record.Revision), body)
	expectStatus(h.t, response, reply, http.StatusOK)
	var offered offeredMatch
	if err := json.Unmarshal([]byte(reply), &offered); err != nil || offered.Granted.Match.ID == 0 {
		h.t.Fatalf("match reply %s", reply)
	}
	return offered
}

func (h *harness) attackerWith(id string, trophies, pvpWins int) string {
	h.t.Helper()
	token := h.open(id)
	raw := strings.Replace(guildProfile("Name of "+id, 60, 12000), `"squads":`,
		fmt.Sprintf(`"pvp":{"trophies":%d,"wins":%d},"squads":`, trophies, pvpWins), 1)
	if _, err := h.profiles.Put(id, 0, json.RawMessage(raw)); err != nil {
		h.t.Fatal(err)
	}
	return token
}

func (h *harness) trophiesOf(player string) int {
	h.t.Helper()
	record, err := h.profiles.Get(player)
	if err != nil {
		h.t.Fatal(err)
	}
	return profile.Summarize(record).Trophies
}

func (h *harness) fightMatched(player, token, id string, offered offeredMatch) revisioned {
	h.t.Helper()
	return h.battle(player, token, offered.Revision, id, economy.BattleStartRequest{
		Mode: economy.BattlePvp, Match: offered.Granted.Match.ID, Enemy: duelSide(h.t, string(offered.Granted.Rival)),
	})
}

func TestAPlayerAboveEveryBotFightsARealOne(t *testing.T) {
	h := newHarness(t)
	top := h.attackerWith("top", topOfTheLadder, 9)
	h.storedPlayer("near", "Isabela", topOfTheLadder+80, 4)
	h.storedPlayer("far", "Varric", topOfTheLadder-900, 4)
	h.storedPlayer("unnamed", "", topOfTheLadder, 4)
	h.storedPlayer("newcomer", "Merrill", topOfTheLadder, 0)
	h.storedAs("squadless", strings.Replace(rankedProfile("Fenris", topOfTheLadder, 4), `[[7,null,null,null,null]]`,
		`[[null,null,null,null,null]]`, 1))

	offered := h.askForMatch("top", top, "real", `,"players":true`)
	if match := offered.Granted.Match; match.Player != "near" || match.Trophies != topOfTheLadder+80 ||
		match.Level != rivalLevel {
		t.Fatalf("offered %+v, want the one named player nearby with a defence", match)
	}
	before, err := h.profiles.Get("near")
	if err != nil {
		t.Fatal(err)
	}
	fought := h.fightMatched("top", top, "real", offered)
	swing := fought.Granted.TrophyDelta
	if swing <= 0 || h.trophiesOf("top") != topOfTheLadder+swing || h.trophiesOf("near") != topOfTheLadder+80-swing {
		t.Fatalf("a win moved %d trophies: the attacker holds %d and the defender %d", swing, h.trophiesOf("top"),
			h.trophiesOf("near"))
	}
	after, err := h.profiles.Get("near")
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != before.Revision || len(after.Server.MatchedAttacks) != 1 ||
		after.Server.MatchedAttacks[0] != h.now.Unix() {
		t.Errorf("the defender went from revision %d to %d with matched attacks %v", before.Revision, after.Revision,
			after.Server.MatchedAttacks)
	}
	if again := h.askForMatch("top", top, "again", `,"players":true`); again.Granted.Match.Player != "" {
		t.Errorf("offered %s twice in a day", again.Granted.Match.Player)
	}
}

func TestAnOlderClientIsStillMatchedWithBots(t *testing.T) {
	h := newHarness(t)
	top := h.attackerWith("top", topOfTheLadder, 9)
	h.storedPlayer("near", "Isabela", topOfTheLadder, 4)
	offered := h.askForMatch("top", top, "older", "")
	match := offered.Granted.Match
	if match.Player != "" || len(offered.Granted.Rival) != 0 {
		t.Fatalf("a client that did not ask for players was offered %+v", match)
	}
	enemy, err := h.catalog().Battle.PvpRoster(battle.PvpOpponent{Bot: match.Bot, Squad: match.Squad})
	if err != nil {
		t.Fatal(err)
	}
	response, body := h.start("top", top, offered.Revision, "older-start", economy.BattleStartRequest{
		Mode: economy.BattlePvp, Match: match.ID, Squad: h.storedSquad("top"), Enemy: enemy,
	})
	expectStatus(t, response, body, http.StatusOK)
}

func TestOnePopularDefenderIsNotOfferedToEveryone(t *testing.T) {
	h := newHarness(t)
	h.storedPlayer("popular", "Isabela", topOfTheLadder, 4)
	limit := h.catalog().Pvp.Matchmaking.PlayerAttacksPerDay
	offerTo := func(attacker string) (string, offeredMatch) {
		h.holdTrophies("popular", topOfTheLadder)
		h.pass(ladderMaxAge)
		token := h.attackerWith(attacker, topOfTheLadder, 0)
		return token, h.askForMatch(attacker, token, attacker, `,"players":true`)
	}
	for i := range limit {
		attacker := fmt.Sprintf("attacker-%d", i)
		token, offered := offerTo(attacker)
		if offered.Granted.Match.Player != "popular" {
			t.Fatalf("attacker %d of %d was offered %+v", i+1, limit, offered.Granted.Match)
		}
		h.fightMatched(attacker, token, attacker, offered)
		h.holdTrophies(attacker, 0)
	}
	if _, offered := offerTo("one-too-many"); offered.Granted.Match.Player != "" {
		t.Errorf("attacker %d was sent at %s too", limit+1, offered.Granted.Match.Player)
	}
}

func TestARetriedEventDuelMeetsTheRivalsEventDefence(t *testing.T) {
	const banners = 900
	h := newHarness(t)
	token := h.attackerWith("loser", topOfTheLadder, 9)
	h.eventPlayer("rival", "Isabela", profile.PvpEventState{Cycle: h.currentEvent(), Banners: banners})
	_, err := h.profiles.Transact("loser", func(record *profile.Record) error {
		record.Server.PvpLost = &profile.PvpMatch{
			Event: true, Chosen: true, Player: "rival", Side: battle.AnyEventSide, At: h.now.Unix(),
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	offered := h.askForMatch("loser", token, "retry", `,"event":true,"retry":true`)
	var rival economy.DuelOpponent
	if err := json.Unmarshal(offered.Granted.Rival, &rival); err != nil {
		t.Fatal(err)
	}
	if match := offered.Granted.Match; match.Player != "rival" || match.Retry != 1 || !match.Event ||
		rival.Banners != banners || len(rival.Units) == 0 {
		t.Fatalf("offered %+v with rival %+v", match, rival)
	}
}
