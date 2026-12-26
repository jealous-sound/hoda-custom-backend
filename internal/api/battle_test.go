package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/economy"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	guildHeroTier    = "IV"
	battleSeedSearch = 4000
)

var guildHeroes = []struct {
	id    string
	level int
}{
	{"UNIT_HEROOFRIVERDANE", 85}, {"UNIT_THEARCHITECT", 85}, {"UNIT_ARCANEGARRETTHAWKE", 85},
	{"UNIT_ARCANEMARIANHAWKE", 85}, {"UNIT_STONEJAW", 65},
}

func guildSquad() battle.Side {
	squad := battle.Side{Runes: []string{}}
	for slot, hero := range guildHeroes {
		squad.Units = append(squad.Units, battle.Unit{
			Slot: slot, InstanceID: int64(slot + 1), ID: hero.id, Tier: guildHeroTier, Level: hero.level,
			Gear: make([]string, 5),
		})
	}
	return squad
}

func (h *harness) matchedStart(player, token string, revision int64, id string, event bool, roll uint32) (
	economy.BattleStartRequest, int64,
) {
	h.t.Helper()
	*h.seed = roll
	body := fmt.Sprintf(`{"request_id":"%s-match","action":"%s","event":%v}`, id, economy.ActionPvpMatch, event)
	response, reply := h.do("POST", "/v1/players/"+player+"/actions", token, fmt.Sprint(revision), body)
	expectStatus(h.t, response, reply, http.StatusOK)
	var matched struct {
		Revision int64 `json:"revision"`
		Granted  struct {
			Match *profile.PvpMatch `json:"match"`
		} `json:"granted"`
	}
	if err := json.Unmarshal([]byte(reply), &matched); err != nil || matched.Granted.Match == nil {
		h.t.Fatalf("match reply %s", reply)
	}
	match := matched.Granted.Match
	data := h.catalog().Battle
	enemy, err := data.PvpRoster(battle.PvpOpponent{
		Bot: match.Bot, Squad: match.Squad, Level: match.Level, Trophies: match.Trophies, Seed: match.Seed,
	})
	if err != nil {
		h.t.Fatal(err)
	}
	request := economy.BattleStartRequest{
		Mode: economy.BattlePvp, Event: event, Match: match.ID, Squad: guildSquad(), Enemy: enemy,
	}
	if event {
		request.Changer = data.PvpEventChanger(data.PvpEventCycle(match.At))
	}
	return request, matched.Revision
}

func (h *harness) eventBattle(player, token string, revision int64, id string) revisioned {
	h.t.Helper()
	request, revision := h.matchedStart(player, token, revision, id, true, 7)
	return h.battle(player, token, revision, id, request)
}

var (
	pvpStatBudgetRule = regexp.MustCompile(`"stat_budget": (true|false)`)
	unlevelled        *catalog.Catalog
)

func unlevelledCatalog(t *testing.T) *catalog.Catalog {
	t.Helper()
	if unlevelled != nil {
		return unlevelled
	}
	c, err := catalog.Load(func(name string) ([]byte, error) {
		data, err := os.ReadFile(filepath.Join("..", "catalog", "data", name))
		if name == battle.PvpRulesFile {
			data = pvpStatBudgetRule.ReplaceAll(data, []byte(`"stat_budget": false`))
		}
		return data, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.Battle.PvpStatBudget() {
		t.Fatal("the patched rules leave the stat budget on")
	}
	unlevelled = c
	return c
}

func (h *harness) catalog() *catalog.Catalog {
	h.t.Helper()
	return unlevelledCatalog(h.t)
}

func (h *harness) winningSeed(request economy.BattleStartRequest) (uint32, battle.Outcome) {
	h.t.Helper()
	for seed := uint32(1); seed < battleSeedSearch; seed++ {
		changer := request.Changer
		if changer != nil && len(changer.Effects) == 0 {
			changer = nil
		}
		outcome, err := h.catalog().Battle.Run(battle.Replay{
			Seed: seed, Player: request.Squad, Enemy: request.Enemy, Changer: changer,
			StatBudget: request.Mode == economy.BattlePvp && h.catalog().Battle.PvpStatBudget(),
		})
		if err != nil {
			h.t.Fatal(err)
		}
		if outcome.Won {
			return seed, outcome
		}
	}
	h.t.Fatal("no winning seed")
	return 0, battle.Outcome{}
}

func (h *harness) storedSquad(player string) battle.Side {
	h.t.Helper()
	record, err := h.profiles.Get(player)
	if err != nil {
		h.t.Fatal(err)
	}
	var stored struct {
		Roster struct {
			Additions []battle.Unit `json:"additions"`
		} `json:"roster"`
	}
	if err := json.Unmarshal(record.Profile, &stored); err != nil {
		h.t.Fatal(err)
	}
	squad := guildSquad()
	for i := range squad.Units {
		unit := &squad.Units[i]
		for _, hero := range stored.Roster.Additions {
			if hero.InstanceID == unit.InstanceID {
				unit.Tier, unit.Level, unit.ConsumeXP = hero.Tier, hero.Level, hero.ConsumeXP
			}
		}
	}
	return squad
}

func (h *harness) letTheBattlePlayOut(outcome battle.Outcome) {
	*h.now = h.now.Add(outcome.ShortestPlayback)
}

func (h *harness) battle(player, token string, revision int64, id string, request economy.BattleStartRequest) revisioned {
	h.t.Helper()
	request.Squad = h.storedSquad(player)
	seed, outcome := h.winningSeed(request)
	*h.seed = seed
	body := map[string]any{"request_id": id + "-start", "action": economy.ActionBattleStart}
	raw, _ := json.Marshal(request)
	if err := json.Unmarshal(raw, &body); err != nil {
		h.t.Fatal(err)
	}
	body["request_id"], body["action"] = id+"-start", economy.ActionBattleStart
	encoded, _ := json.Marshal(body)
	response, reply := h.do("POST", "/v1/players/"+player+"/actions", token, fmt.Sprint(revision), string(encoded))
	expectStatus(h.t, response, reply, http.StatusOK)
	var started struct {
		Revision int64 `json:"revision"`
		Granted  struct {
			BattleID int64  `json:"battle_id"`
			Seed     uint32 `json:"seed"`
		} `json:"granted"`
	}
	if err := json.Unmarshal([]byte(reply), &started); err != nil || started.Granted.Seed != seed {
		h.t.Fatalf("start reply %s", reply)
	}
	h.letTheBattlePlayOut(outcome)
	finish := fmt.Sprintf(`{"request_id":"%s-finish","action":"battle","battle_id":%d,"won":true,"crit_gold":%d}`,
		id, started.Granted.BattleID, battle.CritGoldFor(outcome.Crits))
	return h.act(player, token, started.Revision, finish)
}

func (h *harness) rotatingNexusEvent() int {
	h.t.Helper()
	for index, event := range h.catalog().Nexus {
		if event.Rotates() && h.catalog().NexusRotationShows(index, *h.now) {
			return index
		}
	}
	h.t.Fatal("no Nexus event is in the rotation")
	return 0
}

func (h *harness) nexusPlayer(player string, event int) string {
	h.t.Helper()
	stored := map[string]any{}
	if err := json.Unmarshal([]byte(guildProfile("Hawke", 9, 10)), &stored); err != nil {
		h.t.Fatal(err)
	}
	stored["account"].(map[string]any)["energy"] = 30
	stored["nexus"] = map[string]any{"run": map[string]any{"event_index": event, "current_node_step": 1}}
	raw, _ := json.Marshal(stored)
	return h.storedAs(player, string(raw))
}

func (h *harness) nexusStart(player string, event, step int) economy.BattleStartRequest {
	h.t.Helper()
	c := h.catalog()
	enemy, ok := c.Battle.NexusRoster(c.Nexus[event].Difficulties[0].ID, step)
	if !ok {
		h.t.Fatalf("no roster for step %d of %s", step, c.Nexus[event].ID)
	}
	return economy.BattleStartRequest{
		Mode: economy.BattleNexus, Step: step, Squad: h.storedSquad(player), Enemy: enemy,
		Changer: c.Battle.NexusChanger(c.Nexus[event].ID),
	}
}

func (h *harness) start(player, token string, revision int64, id string, request economy.BattleStartRequest) (
	*http.Response, string,
) {
	h.t.Helper()
	fields := map[string]any{}
	raw, _ := json.Marshal(request)
	if err := json.Unmarshal(raw, &fields); err != nil {
		h.t.Fatal(err)
	}
	fields["request_id"], fields["action"] = id, economy.ActionBattleStart
	raw, _ = json.Marshal(fields)
	return h.do("POST", "/v1/players/"+player+"/actions", token, fmt.Sprint(revision), string(raw))
}

func TestANexusRunGoesOnAfterABattleThatWasNeverReported(t *testing.T) {
	h := newHarness(t)
	event := h.rotatingNexusEvent()
	token := h.nexusPlayer("local", event)
	first := h.nexusStart("local", event, 1)
	*h.seed, _ = h.winningSeed(first)
	response, body := h.start("local", token, 1, "nexus-unreported", first)
	expectStatus(t, response, body, http.StatusOK)

	stale := h.nexusStart("local", event, 1)
	response, body = h.start("local", token, 2, "nexus-stale", stale)
	expectStatus(t, response, body, http.StatusUnprocessableEntity)
	var refused struct {
		Revision int64 `json:"revision"`
		Profile  struct {
			Nexus struct {
				Run struct {
					Step int   `json:"current_node_step"`
					Gold int64 `json:"escrow_gold"`
				} `json:"run"`
			} `json:"nexus"`
		} `json:"profile"`
	}
	if err := json.Unmarshal([]byte(body), &refused); err != nil {
		t.Fatal(err)
	}
	if run := refused.Profile.Nexus.Run; run.Step != 2 || run.Gold == 0 || refused.Revision != 3 ||
		response.Header.Get(RevisionHeader) != "3" {
		t.Fatalf("the refusal answered revision %d with run %+v", refused.Revision, run)
	}
	response, resent := h.start("local", token, 2, "nexus-stale", stale)
	expectStatus(t, response, resent, http.StatusUnprocessableEntity)
	response, body = h.start("local", token, 3, "nexus-next", h.nexusStart("local", event, refused.Profile.Nexus.Run.Step))
	expectStatus(t, response, body, http.StatusOK)
}

func TestAMismatchedClaimIsRefusedButTheReplaySettles(t *testing.T) {
	h := newHarness(t)
	token := h.guildPlayer("local", "Hawke", 9, 10)
	request, revision := h.matchedStart("local", token, 1, "mismatch", false, 12)
	request.Squad = h.storedSquad("local")
	seed, outcome := h.winningSeed(request)
	*h.seed = seed
	fields := map[string]any{}
	raw, _ := json.Marshal(request)
	_ = json.Unmarshal(raw, &fields)
	fields["request_id"], fields["action"] = "mismatch-start", economy.ActionBattleStart
	raw, _ = json.Marshal(fields)
	response, reply := h.do("POST", "/v1/players/local/actions", token, fmt.Sprint(revision), string(raw))
	expectStatus(t, response, reply, http.StatusOK)
	var started struct {
		Revision int64 `json:"revision"`
		Granted  struct {
			BattleID int64 `json:"battle_id"`
		} `json:"granted"`
	}
	if err := json.Unmarshal([]byte(reply), &started); err != nil {
		t.Fatal(err)
	}
	h.letTheBattlePlayOut(outcome)
	claim := fmt.Sprintf(`{"request_id":"mismatch-finish","action":"battle","battle_id":%d,"won":true,"crit_gold":%d}`,
		started.Granted.BattleID, battle.CritGoldFor(outcome.Crits+3))
	response, reply = h.do("POST", "/v1/players/local/actions", token, fmt.Sprint(started.Revision), claim)
	expectStatus(t, response, reply, http.StatusUnprocessableEntity)
	var refused struct {
		Code     string `json:"code"`
		Revision int64  `json:"revision"`
		Profile  struct {
			Account struct {
				Gold int64 `json:"gold"`
			} `json:"account"`
		} `json:"profile"`
	}
	if err := json.Unmarshal([]byte(reply), &refused); err != nil {
		t.Fatal(err)
	}
	if refused.Code != string(economy.OutcomeMismatch) || refused.Revision != started.Revision+1 ||
		refused.Profile.Account.Gold <= 10 {
		t.Fatalf("refusal = %s", reply)
	}
	response, again := h.do("POST", "/v1/players/local/actions", token, fmt.Sprint(started.Revision), claim)
	expectStatus(t, response, again, http.StatusUnprocessableEntity)
	var retried struct {
		Code     string `json:"code"`
		Revision int64  `json:"revision"`
	}
	if err := json.Unmarshal([]byte(again), &retried); err != nil || retried.Code != refused.Code ||
		retried.Revision != refused.Revision {
		t.Fatalf("retry = %s", again)
	}
}
