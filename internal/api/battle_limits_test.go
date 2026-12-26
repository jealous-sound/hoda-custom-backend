package api

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/economy"
	"github.com/jealous-sound/hoda-custom-backend/internal/ratelimit"
	"github.com/jealous-sound/hoda-custom-backend/internal/traffic"
)

func oneBattleStartAnHour() Limits {
	return Limits{BattleStartsPerPlayer: ratelimit.Rule{Burst: 1, Every: time.Hour}}
}

func (h *harness) battleStart(player, token string, revision int64, id string) (*http.Response, string) {
	h.t.Helper()
	body := fmt.Sprintf(`{"request_id":"%s","action":"%s","mode":"%s"}`,
		id, economy.ActionBattleStart, economy.BattleCampaign)
	return h.do("POST", "/v1/players/"+player+"/actions", token, fmt.Sprint(revision), body)
}

func TestBattleStartsAreLimitedPerPlayer(t *testing.T) {
	h := newHarnessWith(t, Config{OpenUnregistered: true, AdminToken: testAdminToken, Limits: oneBattleStartAnHour()})
	token := h.guildPlayer("local", "Hawke", 9, 10)
	request, revision := h.matchedStart("local", token, 1, "first", false, 12)
	fought := h.battle("local", token, revision, "first", request)

	_, revision = h.matchedStart("local", token, fought.Revision, "second", false, 12)
	response, body := h.battleStart("local", token, revision, "second-start")
	expectTooMany(t, response, body)
	if stored := h.storedRecord("local"); stored.Revision != revision || stored.Server.Battle != nil {
		t.Fatalf("a limited start changed the profile: revision %d, battle %+v", stored.Revision, stored.Server.Battle)
	}

	response, body = h.battleStart("local", token, revision, "first-start")
	expectStatus(t, response, body, http.StatusOK)

	other := h.guildPlayer("other", "Varric", 9, 10)
	response, body = h.battleStart("other", other, 1, "other-start")
	if response.StatusCode == http.StatusTooManyRequests {
		t.Fatalf("another player was limited by local's battles: %s", body)
	}

	var seen traffic.Snapshot
	h.adminRead(adminTrafficPath, &seen)
	limited := traffic.Refusal{PlayerID: "local", Action: economy.ActionBattleStart, Code: rateLimitedCode}
	if !slices.ContainsFunc(seen.Refusals, func(r traffic.Refusal) bool { r.Time = 0; return r == limited }) {
		t.Fatalf("limited start missing from the refusals: %+v", seen.Refusals)
	}
}

func TestRetriedBattleStartsDoNotUseUpTheLimit(t *testing.T) {
	h := newHarnessWith(t, Config{OpenUnregistered: true, Limits: oneBattleStartAnHour()})
	token := h.guildPlayer("local", "Hawke", 9, 10)
	request, revision := h.matchedStart("local", token, 1, "only", false, 12)
	response, body := h.battleStart("local", token, revision+5, "stale-start")
	expectStatus(t, response, body, http.StatusConflict)
	h.battle("local", token, revision, "only", request)
}

func TestAReportSentBeforeTheBattleCouldBePlayedIsToldToWait(t *testing.T) {
	h := newHarness(t)
	token := h.guildPlayer("local", "Hawke", 9, 10)
	request, revision := h.matchedStart("local", token, 1, "hasty", false, 12)
	request.Squad = h.storedSquad("local")
	seed, outcome := h.winningSeed(request)
	*h.seed = seed
	started := h.act("local", token, revision, battleStartBody(t, "hasty-start", request))
	finish := fmt.Sprintf(`{"request_id":"hasty-finish","action":"battle","battle_id":1,"won":true,"crit_gold":%d}`,
		battle.CritGoldFor(outcome.Crits))

	response, body := h.do("POST", "/v1/players/local/actions", token, fmt.Sprint(started.Revision), finish)
	expectTooMany(t, response, body)
	if stored := h.storedRecord("local"); stored.Revision != started.Revision || stored.Server.Battle == nil {
		t.Fatalf("an early report changed the profile: %d, battle %+v", stored.Revision, stored.Server.Battle)
	}
	h.letTheBattlePlayOut(outcome)
	h.act("local", token, started.Revision, finish)
}
