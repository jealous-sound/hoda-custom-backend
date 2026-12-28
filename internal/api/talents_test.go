package api

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/economy"
)

const tenTalentPointsXP = 15390

func arcaneTalents() battle.TalentBuild {
	return battle.TalentBuild{"arcane_might": 5, "fade_shield": 5, "fist_of_the_maker": 1}
}

func guardianTalents() battle.TalentBuild {
	return battle.TalentBuild{"thick_plate": 5, "shield_wall": 5, "riposte": 1}
}

type talentSave struct {
	Talents struct {
		Squads []battle.TalentBuild `json:"squads"`
	} `json:"talents"`
}

func (s talentSave) holds(builds ...battle.TalentBuild) bool {
	if len(s.Talents.Squads) != economy.PlayerMaxSquads {
		return false
	}
	for squad, build := range s.Talents.Squads {
		want := battle.TalentBuild{}
		if squad < len(builds) && builds[squad] != nil {
			want = builds[squad]
		}
		if !maps.Equal(build, want) {
			return false
		}
	}
	return true
}

func withTalentPoints(builds ...battle.TalentBuild) func(doc map[string]any) {
	return func(doc map[string]any) {
		doc["account"].(map[string]any)["experience"] = tenTalentPointsXP
		squads := make([]battle.TalentBuild, economy.PlayerMaxSquads)
		for squad := range squads {
			squads[squad] = battle.TalentBuild{}
			if squad < len(builds) {
				squads[squad] = builds[squad]
			}
		}
		doc["talents"] = map[string]any{"squads": squads}
	}
}

func (h *harness) storedTalents(player, token string) (talentSave, string) {
	h.t.Helper()
	response, body := h.do("GET", "/v1/players/"+player+"/profile", token, "", "")
	expectStatus(h.t, response, body, http.StatusOK)
	var stored talentSave
	if err := json.Unmarshal([]byte(body), &stored); err != nil {
		h.t.Fatal(err)
	}
	return stored, body
}

func talentsSet(id string, squad int, build battle.TalentBuild) string {
	body, _ := json.Marshal(map[string]any{
		"request_id": id, "action": economy.ActionTalentsSet, "squad": squad, "talents": build,
	})
	return string(body)
}

func TestTalentsSetIsAnActionThatReturnsTheProfile(t *testing.T) {
	h := newHarness(t)
	token := h.storedAs("local", editedProfile(t, guildProfile("Hawke", 60, 10), func(doc map[string]any) {
		doc["account"].(map[string]any)["experience"] = tenTalentPointsXP
	}))
	const route = "/v1/players/local/actions"
	response, body := h.do("POST", route, token, "1", talentsSet("talents-1", 1, arcaneTalents()))
	expectStatus(t, response, body, http.StatusOK)
	var reply struct {
		Revision int64      `json:"revision"`
		Profile  talentSave `json:"profile"`
	}
	if err := json.Unmarshal([]byte(body), &reply); err != nil {
		t.Fatal(err)
	}
	if reply.Revision != 2 || !reply.Profile.holds(nil, arcaneTalents()) {
		t.Fatalf("reply = %s", body)
	}
	stored, before := h.storedTalents("local", token)
	if !stored.holds(nil, arcaneTalents()) {
		t.Fatalf("stored profile = %s", before)
	}

	crowded, twoPerks, closed := arcaneTalents(), arcaneTalents(), arcaneTalents()
	crowded["thick_plate"], twoPerks["tevinter_dominion"], closed["melt_armor"] = 1, 1, 1
	refused := map[string]struct{ request, code, reason string }{
		"a squad past the last": {talentsSet("talents-2", economy.PlayerMaxSquads, arcaneTalents()), "unavailable", "squad"},
		"an unknown talent": {talentsSet("talents-3", 0, battle.TalentBuild{"luck": 1}), "unavailable",
			"unknown talent"},
		"a point too many": {talentsSet("talents-4", 0, crowded), "cant_afford", "11 of 10 points"},
		"two perks":        {talentsSet("talents-5", 0, twoPerks), "unavailable", "one perk"},
		"a closed row":     {talentsSet("talents-6", 0, closed), "unavailable", "needs 15 points"},
	}
	for name, c := range refused {
		response, body = h.do("POST", route, token, "2", c.request)
		expectStatus(t, response, body, http.StatusUnprocessableEntity)
		if !strings.Contains(body, `"code":"`+c.code+`"`) || !strings.Contains(body, c.reason) ||
			response.Header.Get(RevisionHeader) != "2" {
			t.Errorf("%s was answered %s", name, body)
		}
	}
	malformed := map[string]string{
		"ranks in words": `{"request_id":"talents-7","action":"talents_set","squad":0,"talents":{"arcane_might":"five"}}`,
		"a listed build": `{"request_id":"talents-8","action":"talents_set","squad":0,"talents":["arcane_might"]}`,
		"an endless id":  talentsSet("talents-9", 0, battle.TalentBuild{strings.Repeat("a", maxActionBodyBytes): 1}),
	}
	for name, request := range malformed {
		response, body = h.do("POST", route, token, "2", request)
		if response.StatusCode != http.StatusBadRequest {
			t.Errorf("%s was answered %d %s", name, response.StatusCode, body)
		}
	}
	if _, after := h.storedTalents("local", token); after != before {
		t.Errorf("refused actions changed the profile from %s to %s", before, after)
	}

	response, body = h.do("POST", route, token, "2", talentsSet("talents-10", 1, arcaneTalents()))
	expectStatus(t, response, body, http.StatusOK)
	response, body = h.do("POST", route, token, "3", talentsSet("talents-11", 1, battle.TalentBuild{}))
	expectStatus(t, response, body, http.StatusOK)
	if cleared, text := h.storedTalents("local", token); !cleared.holds() {
		t.Errorf("after clearing the build the profile is %s", text)
	}
}

func TestAnUploadNeverChangesTalents(t *testing.T) {
	h := newHarness(t)
	profile := guildProfile("Hawke", 60, 10)
	token := h.storedAs("local", editedProfile(t, profile, withTalentPoints(arcaneTalents())))
	uploads := map[string]func(doc map[string]any){
		"forged builds": withTalentPoints(slices.Repeat([]battle.TalentBuild{guardianTalents()}, economy.PlayerMaxSquads)...),
		"no section":    func(map[string]any) {},
		"null":          func(doc map[string]any) { doc["talents"] = nil },
		"text":          func(doc map[string]any) { doc["talents"] = "max" },
	}
	revision := 1
	for name, forge := range uploads {
		response, body := h.do("PUT", "/v1/players/local/profile", token, fmt.Sprint(revision),
			editedProfile(t, profile, forge))
		expectStatus(t, response, body, http.StatusOK)
		revision++
		if kept, text := h.storedTalents("local", token); !kept.holds(arcaneTalents()) {
			t.Errorf("an upload with %s left %s", name, text)
		}
	}
	lookAlike := editedProfile(t, profile, func(doc map[string]any) {
		doc["talentſ"] = map[string]any{"squads": []any{guardianTalents()}}
	})
	response, body := h.do("PUT", "/v1/players/local/profile", token, fmt.Sprint(revision), lookAlike)
	expectStatus(t, response, body, http.StatusUnprocessableEntity)
}

func TestABattleWithTalentsIsFoughtAndPaidOverHTTP(t *testing.T) {
	h := newHarness(t)
	token := h.storedAs("local", editedProfile(t, guildProfile("Hawke", 60, 10),
		withTalentPoints(guardianTalents(), arcaneTalents())))
	c := h.catalog()
	enemy, _ := c.Battle.CampaignRoster(c.Campaign[0].ID, 1)
	request := economy.BattleStartRequest{
		Mode: economy.BattleCampaign, Squad: h.storedSquad("local"), SquadIndex: 1, Enemy: enemy,
	}
	response, body := h.start("local", token, 1, "talents-hidden", request)
	expectStatus(t, response, body, http.StatusUnprocessableEntity)
	if !strings.Contains(body, `"code":"squad_changed"`) {
		t.Fatalf("a squad hiding its talents was answered %s", body)
	}
	request.Squad.Talents = arcaneTalents()
	seed, outcome := h.winningSeed(request)
	*h.seed = seed
	response, body = h.start("local", token, 1, "talents-start", request)
	expectStatus(t, response, body, http.StatusOK)
	var started struct {
		Granted struct {
			BattleID int64 `json:"battle_id"`
		} `json:"granted"`
	}
	if err := json.Unmarshal([]byte(body), &started); err != nil {
		t.Fatal(err)
	}
	h.act("local", token, 2, talentsSet("talents-meanwhile", 1, battle.TalentBuild{}))
	won := h.act("local", token, 3, fmt.Sprintf(
		`{"request_id":"talents-finish","action":"battle","battle_id":%d,"won":true,"crit_gold":%d}`,
		started.Granted.BattleID, battle.CritGoldFor(outcome.Crits)))
	if won.Granted.Gold <= 0 {
		t.Errorf("a win with the build it started with paid %+v", won.Granted)
	}
}

func TestARivalPayloadCarriesTheTalentsOfTheSquadThatDefends(t *testing.T) {
	h := newHarness(t)
	leader, ally, _ := h.guildWithAlly(t)
	if _, err := h.profiles.Put("ally", 1, json.RawMessage(twoSquadRival)); err != nil {
		t.Fatal(err)
	}
	h.guilds(t, "ally", ally)
	const (
		memberRoute = "/v1/players/local/guild/members/ally/duel"
		ladderRoute = "/v1/players/local/pvp/ladder/ally"
		eventRoute  = "/v1/players/local/pvp/event/ladder/ally"
	)
	for _, route := range []string{memberRoute, ladderRoute, eventRoute} {
		response, body := h.do("GET", route, leader, "", "")
		expectStatus(t, response, body, http.StatusOK)
		if strings.Contains(body, "talents") {
			t.Fatalf("%s sends a rival without talents as %s", route, body)
		}
	}

	talented := editedProfile(t, twoSquadRival, withTalentPoints(arcaneTalents(), guardianTalents()))
	if _, err := h.profiles.Put("ally", 2, json.RawMessage(talented)); err != nil {
		t.Fatal(err)
	}
	for route, want := range map[string]battle.TalentBuild{
		memberRoute: guardianTalents(), ladderRoute: guardianTalents(), eventRoute: arcaneTalents(),
	} {
		if side := h.rivalSide(leader, route); !maps.Equal(side.Talents, want) {
			t.Errorf("%s sends talents %v, want %v", route, side.Talents, want)
		}
	}

	duel := economy.BattleStartRequest{
		Mode: economy.BattlePvp, Duel: "ally", Squad: h.storedSquad("local"), Enemy: h.rivalSide(leader, ladderRoute),
	}
	weakened := duel
	weakened.Enemy.Talents = nil
	response, body := h.start("local", leader, 2, "talents-stripped", weakened)
	expectStatus(t, response, body, http.StatusUnprocessableEntity)
	if !strings.Contains(body, `"code":"opponent_changed"`) {
		t.Fatalf("a defender stripped of its talents was answered %s", body)
	}
	if fought := h.battle("local", leader, 2, "talents-duel", duel); fought.Granted.Gold <= 0 {
		t.Errorf("a duel against a talented defender paid %+v", fought.Granted)
	}

	forged := editedProfile(t, twoSquadRival, withTalentPoints(arcaneTalents(), battle.TalentBuild{
		"thick_plate": 5, "shield_wall": 5, "second_wind": 5, "not_a_talent": 99,
	}))
	if _, err := h.profiles.Put("ally", 3, json.RawMessage(forged)); err != nil {
		t.Fatal(err)
	}
	if side := h.rivalSide(leader, ladderRoute); side.Talents != nil || len(side.Units) == 0 {
		t.Errorf("a forged build reaches the attacker as %+v", side)
	}
}
