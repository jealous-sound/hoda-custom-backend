package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/economy"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	rivalLevel    = 14
	rivalTrophies = 120

	gainAgainstRivalTrophies = 26
)

func rankedProfile(name string, trophies, pvpWins int) string {
	return fmt.Sprintf(`{"version":9,"account":{"name":%q,"level":%d,"experience":10,"energy":5,`+
		`"energy_max":30,"stamina":8,"stamina_max":8,"gold":10,"gems":7},"current_squad":0,`+
		`"squads":[[7,null,null,null,null]],"roster":{"starters":[],"additions":[{"id":"UNIT_VIVIENNE",`+
		`"instance_id":7,"tier":"II","level":9}]},"pvp":{"trophies":%d,"wins":%d}}`,
		name, rivalLevel, trophies, pvpWins)
}

func (h *harness) storedPlayer(id, name string, trophies, pvpWins int) string {
	h.t.Helper()
	token := h.open(id)
	if _, err := h.profiles.Put(id, 0, json.RawMessage(rankedProfile(name, trophies, pvpWins))); err != nil {
		h.t.Fatal(err)
	}
	return token
}

func (h *harness) ladder(player, token string) []ladderPlayer {
	h.t.Helper()
	response, body := h.do("GET", "/v1/players/"+player+"/pvp/ladder", token, "", "")
	expectStatus(h.t, response, body, http.StatusOK)
	var reply ladderResponse
	if err := json.Unmarshal([]byte(body), &reply); err != nil || reply.Players == nil {
		h.t.Fatalf("ladder reply %s", body)
	}
	return reply.Players
}

func TestLadderListsNamedPlayersWhoFoughtPvpByTrophies(t *testing.T) {
	h := newHarness(t)
	viewer := h.storedPlayer("viewer", "Hawke", 400, 3)
	h.storedPlayer("second", "Isabela", 300, 1)
	h.storedPlayer("first", "Varric", 500, 2)
	h.storedPlayer("unnamed", "", 900, 5)
	h.storedPlayer("newcomer", "Merrill", 0, 0)

	want := []ladderPlayer{
		{ID: "first", Name: "Varric", Level: rivalLevel, Trophies: 500},
		{ID: "second", Name: "Isabela", Level: rivalLevel, Trophies: 300},
	}
	if got := h.ladder("viewer", viewer); !slices.Equal(got, want) {
		t.Fatalf("ladder = %+v, want %+v", got, want)
	}
}

func TestLadderOfAServerWithoutRivalsIsAnEmptyList(t *testing.T) {
	h := newHarness(t)
	viewer := h.storedPlayer("viewer", "Hawke", 400, 3)
	if got := h.ladder("viewer", viewer); len(got) != 0 {
		t.Fatalf("ladder = %+v, want no rivals", got)
	}
}

func TestLadderShowsANewlyRankedPlayerOnceItsListAges(t *testing.T) {
	h := newHarness(t)
	viewer := h.storedPlayer("viewer", "Hawke", 400, 3)
	h.ladder("viewer", viewer)
	h.storedPlayer("late", "Fenris", 700, 1)
	if got := h.ladder("viewer", viewer); len(got) != 0 {
		t.Fatalf("ladder re-read every profile within %v: %+v", ladderMaxAge, got)
	}
	h.pass(ladderMaxAge)
	if got := h.ladder("viewer", viewer); len(got) != 1 || got[0].ID != "late" {
		t.Fatalf("ladder = %+v, want the late player", got)
	}
}

func TestLadderStopsAtItsLimitKeepingTheTop(t *testing.T) {
	h := newHarness(t)
	viewer := h.storedPlayer("viewer", "Hawke", 0, 1)
	extra := 5
	for i := range ladderPlayerLimit + extra {
		h.storedPlayer(fmt.Sprintf("rival-%03d", i), fmt.Sprintf("Rival %d", i), i+1, 1)
	}
	got := h.ladder("viewer", viewer)
	if len(got) != ladderPlayerLimit || got[0].Trophies != ladderPlayerLimit+extra ||
		got[ladderPlayerLimit-1].Trophies != extra+1 {
		t.Fatalf("ladder holds %d players from %d to %d trophies", len(got), got[0].Trophies,
			got[len(got)-1].Trophies)
	}
}

func TestALadderRivalIsFoughtWithoutSharingAGuild(t *testing.T) {
	h := newHarness(t)
	challenger := h.guildPlayer("local", "Hawke", 9, 12000)
	h.storedPlayer("rival", "Isabela", rivalTrophies, 4)
	h.storedPlayer("newcomer", "Merrill", 0, 0)

	response, body := h.do("GET", "/v1/players/local/pvp/ladder/rival", challenger, "", "")
	expectStatus(t, response, body, http.StatusOK)
	rivalSquad := body
	var opponent economy.DuelOpponent
	if err := json.Unmarshal([]byte(body), &opponent); err != nil {
		t.Fatal(err)
	}
	if opponent.ID != "rival" || opponent.Name != "Isabela" || opponent.Level != rivalLevel ||
		opponent.Trophies != rivalTrophies || len(opponent.Units) != 1 || opponent.Units[0].ID != "UNIT_VIVIENNE" {
		t.Fatalf("opponent = %+v", opponent)
	}
	for _, notARival := range []string{"newcomer", "local", "nobody", "not%20an%20id"} {
		response, body = h.do("GET", "/v1/players/local/pvp/ladder/"+notARival, challenger, "", "")
		expectStatus(t, response, body, http.StatusNotFound)
	}

	enemy := duelSide(t, rivalSquad)
	if !enemy.HeroBuilds || len(enemy.Units) != 1 || len(enemy.Units[0].Gear) != 5 {
		t.Fatalf("the rival fields %+v", enemy)
	}
	fought := h.battle("local", challenger, 1, "ladder-duel", economy.BattleStartRequest{
		Mode: economy.BattlePvp, Duel: "rival", Enemy: enemy,
	})
	if want := gainAgainstRivalTrophies; fought.Granted.TrophyDelta != want {
		t.Fatalf("beating a rival with %d trophies gained %d, want %d", rivalTrophies, fought.Granted.TrophyDelta, want)
	}

	for i, notARival := range []string{"newcomer", "local"} {
		start, _ := json.Marshal(map[string]any{
			"request_id": fmt.Sprintf("unranked-duel-%d", i), "action": economy.ActionBattleStart, "mode": "pvp",
			"duel": notARival, "squad": h.storedSquad("local"), "enemy": enemy,
		})
		response, body = h.do("POST", "/v1/players/local/actions", challenger, fmt.Sprint(fought.Revision), string(start))
		expectStatus(t, response, body, http.StatusUnprocessableEntity)
		if !strings.Contains(body, "not on the ladder") {
			t.Fatalf("refusal of %s = %s", notARival, body)
		}
	}
}

const twoSquadRival = `{"version":9,"account":{"name":"Isabela","level":14,"experience":10,"energy":5,` +
	`"energy_max":30,"stamina":8,"stamina_max":8,"gold":10,"gems":7},"current_squad":0,` +
	`"squads":[[7,null,null,null,null],[8,null,null,null,null]],"roster":{"starters":[],"additions":[` +
	`{"id":"UNIT_VIVIENNE","instance_id":7,"tier":"II","level":9},` +
	`{"id":"UNIT_ELVENMAGE","instance_id":8,"tier":"I","level":5}]},"pvp":{"trophies":120,"wins":4}}`

func (h *harness) rivalSide(token, route string) battle.Side {
	h.t.Helper()
	response, body := h.do("GET", route, token, "", "")
	expectStatus(h.t, response, body, http.StatusOK)
	return duelSide(h.t, body)
}

func (h *harness) rivalDuel(event bool, enemy battle.Side) economy.BattleStartRequest {
	request := economy.BattleStartRequest{Mode: economy.BattlePvp, Duel: "rival", Event: event, Enemy: enemy}
	if event {
		data := h.catalog().Battle
		request.Changer = data.PvpEventChanger(data.PvpEventCycle(h.now.Unix()))
	}
	return request
}

func (h *harness) startRivalDuel(player, token, id string, request economy.BattleStartRequest) (*http.Response, string) {
	h.t.Helper()
	request.Squad = h.storedSquad(player)
	body := map[string]any{}
	raw, _ := json.Marshal(request)
	if err := json.Unmarshal(raw, &body); err != nil {
		h.t.Fatal(err)
	}
	body["request_id"], body["action"] = id, economy.ActionBattleStart
	encoded, _ := json.Marshal(body)
	return h.do("POST", "/v1/players/"+player+"/actions", token, "1", string(encoded))
}

func TestEventRivalsDefendWithTheFirstSquadAndLadderRivalsWithTheSecond(t *testing.T) {
	h := newHarness(t)
	challenger := h.guildPlayer("local", "Hawke", 9, 12000)
	h.storedAs("rival", twoSquadRival)

	ladder := h.rivalSide(challenger, "/v1/players/local/pvp/ladder/rival")
	event := h.rivalSide(challenger, "/v1/players/local/pvp/event/ladder/rival")
	if len(ladder.Units) != 1 || ladder.Units[0].ID != "UNIT_ELVENMAGE" ||
		len(event.Units) != 1 || event.Units[0].ID != "UNIT_VIVIENNE" {
		t.Fatalf("the ladder rival fields %+v and the event rival %+v", ladder.Units, event.Units)
	}
	for i, crossed := range []economy.BattleStartRequest{h.rivalDuel(false, event), h.rivalDuel(true, ladder)} {
		response, body := h.startRivalDuel("local", challenger, fmt.Sprintf("crossed-duel-%d", i), crossed)
		expectStatus(t, response, body, http.StatusUnprocessableEntity)
		if !strings.Contains(body, `"code":"opponent_changed"`) {
			t.Fatalf("a duel against the other squad was accepted: %s", body)
		}
	}
	h.battle("local", challenger, 1, "event-duel", h.rivalDuel(true, event))
	second := h.guildPlayer("second", "Anders", 9, 12000)
	h.battle("second", second, 1, "ladder-duel", h.rivalDuel(false, ladder))
}

func TestAnEventRivalShowsTheBannersOfTheRunningEvent(t *testing.T) {
	h := newHarness(t)
	challenger := h.guildPlayer("local", "Hawke", 9, 12000)
	h.eventPlayer("rival", "Isabela", profile.PvpEventState{Cycle: h.currentEvent(), Banners: 640})
	h.eventPlayer("absent", "Merrill", profile.PvpEventState{Cycle: h.currentEvent() - 1, Banners: 900})
	for route, want := range map[string]int{
		"pvp/event/ladder/rival": 640, "pvp/event/ladder/absent": 0, "pvp/ladder/rival": 0,
	} {
		response, body := h.do("GET", "/v1/players/local/"+route, challenger, "", "")
		expectStatus(t, response, body, http.StatusOK)
		var opponent economy.DuelOpponent
		if err := json.Unmarshal([]byte(body), &opponent); err != nil || opponent.Banners != want {
			t.Errorf("%s shows %d banners (%v), want %d", route, opponent.Banners, err, want)
		}
	}
	event := h.rivalDuel(true, h.rivalSide(challenger, "/v1/players/local/pvp/event/ladder/rival"))
	fought := h.battle("local", challenger, 1, "event-duel", event)
	if want := h.catalog().Pvp.Events.LeaderboardWinBanners; fought.Granted.Banners != want {
		t.Errorf("a leaderboard attack won %d banners, want %d", fought.Granted.Banners, want)
	}
}

type nobodyAhead struct{}

func (nobodyAhead) RivalsAhead(int64, int) int {
	return 0
}

func (h *harness) currentEvent() int64 {
	return h.now.Unix() / h.catalog().Pvp.Events.DurationSeconds
}

func (h *harness) eventPlayer(id, name string, state profile.PvpEventState, finished ...profile.PvpEventResult) string {
	h.t.Helper()
	token := h.storedPlayer(id, name, rivalTrophies, 1)
	_, err := h.profiles.Transact(id, func(record *profile.Record) error {
		record.Server.PvpEvent, record.Server.PvpResults = state, finished
		return nil
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return token
}

func (h *harness) eventLadder(player, token string) eventLadderResponse {
	h.t.Helper()
	response, body := h.do("GET", "/v1/players/"+player+"/pvp/event/ladder", token, "", "")
	expectStatus(h.t, response, body, http.StatusOK)
	var reply eventLadderResponse
	if err := json.Unmarshal([]byte(body), &reply); err != nil || reply.Players == nil || reply.Results == nil {
		h.t.Fatalf("event ladder reply %s", body)
	}
	return reply
}

func (h *harness) claimEvent(player, token string, revision, cycle int64) revisioned {
	h.t.Helper()
	return h.act(player, token, revision, fmt.Sprintf(
		`{"request_id":"claim-event-%d","action":%q,"cycle":%d}`, cycle, economy.ActionPvpEventClaim, cycle))
}

func TestEventLadderListsRivalsByTheBannersTheyHoldThisEvent(t *testing.T) {
	h := newHarness(t)
	running := h.currentEvent()
	viewer := h.eventPlayer("viewer", "Hawke", profile.PvpEventState{Cycle: running, Banners: 300})
	h.eventPlayer("second", "Isabela", profile.PvpEventState{Cycle: running, Banners: 200})
	h.eventPlayer("first", "Varric", profile.PvpEventState{Cycle: running, Banners: 900})
	h.eventPlayer("unnamed", "", profile.PvpEventState{Cycle: running, Banners: 950})
	h.eventPlayer("idle", "Merrill", profile.PvpEventState{Cycle: running})
	h.eventPlayer("last-event", "Fenris", profile.PvpEventState{Cycle: running - 1, Banners: 800})

	reply := h.eventLadder("viewer", viewer)
	want := []eventLadderPlayer{
		{ID: "first", Name: "Varric", Banners: 900}, {ID: "second", Name: "Isabela", Banners: 200},
	}
	if reply.Cycle != running || !slices.Equal(reply.Players, want) || len(reply.Results) != 0 {
		t.Fatalf("event ladder = %+v, want event %d with %+v", reply, running, want)
	}
}

func TestRivalsWithMoreBannersLowerTheRankAFinishedEventPays(t *testing.T) {
	h := newHarness(t)
	finished := h.currentEvent() - 1
	banners := int(h.catalog().Pvp.Events.TopBotBanners)
	viewer := h.eventPlayer("viewer", "Hawke", profile.PvpEventState{Cycle: finished, Banners: banners})
	h.eventPlayer("ahead", "Varric", profile.PvpEventState{Cycle: finished, Banners: banners + 1})
	h.eventPlayer("ahead-and-playing-on", "Isabela", profile.PvpEventState{Cycle: finished + 1, Banners: 5},
		profile.PvpEventResult{Cycle: finished, Banners: banners + 500, Claimed: true})
	h.eventPlayer("level", "Merrill", profile.PvpEventState{Cycle: finished, Banners: banners})
	h.eventPlayer("behind", "Fenris", profile.PvpEventState{Cycle: finished, Banners: banners - 1})
	h.eventPlayer("unnamed", "", profile.PvpEventState{Cycle: finished, Banners: banners + 9})

	result := profile.PvpEventResult{Cycle: finished, Banners: banners}
	want := economy.FinalEventRank(&h.catalog().Pvp, nobodyAhead{}, result) + 3
	standings := h.eventLadder("viewer", viewer).Results
	if !slices.Equal(standings, []economy.EventStanding{{Cycle: finished, Rank: want}}) {
		t.Fatalf("standings = %+v, want rank %d in event %d", standings, want, finished)
	}
	claimed := h.claimEvent("viewer", viewer, 2, finished)
	reward, _ := h.catalog().Pvp.Events.ForCycle(finished).RankReward(want)
	if claimed.Granted.EventRank != want || claimed.Granted.Gold != int64(reward.Gold) {
		t.Fatalf("claim = %+v, want rank %d paying %d gold", claimed.Granted, want, reward.Gold)
	}
	if standings := h.eventLadder("viewer", viewer).Results; len(standings) != 0 {
		t.Fatalf("standings after the claim = %+v", standings)
	}
}

func TestAClaimCountsARivalTheLadderHasNotListedYet(t *testing.T) {
	h := newHarness(t)
	finished := h.currentEvent() - 1
	viewer := h.eventPlayer("viewer", "Hawke", profile.PvpEventState{Cycle: finished, Banners: 400})
	before := h.eventLadder("viewer", viewer).Results
	h.eventPlayer("late", "Varric", profile.PvpEventState{Cycle: finished, Banners: 401})
	if unchanged := h.eventLadder("viewer", viewer).Results; !slices.Equal(unchanged, before) {
		t.Fatalf("standings re-read every profile within %v: %+v", ladderMaxAge, unchanged)
	}
	claimed := h.claimEvent("viewer", viewer, 2, finished)
	if want := before[0].Rank + 1; claimed.Granted.EventRank != want {
		t.Fatalf("claimed rank %d, want %d", claimed.Granted.EventRank, want)
	}
}

func rivalFielding(name, squads string) string {
	return fmt.Sprintf(`{"version":9,"account":{"name":%q,"level":%d,"experience":10,"energy":5,`+
		`"energy_max":30,"stamina":8,"stamina_max":8,"gold":10,"gems":7},"current_squad":0,"squads":%s,`+
		`"roster":{"starters":[],"additions":[{"id":"UNIT_VIVIENNE","instance_id":7,"tier":"II","level":9}]},`+
		`"pvp":{"trophies":%d,"wins":4}}`, name, rivalLevel, squads, rivalTrophies)
}

func (h *harness) holdingBanners(player string, banners int) {
	h.t.Helper()
	_, err := h.profiles.Transact(player, func(record *profile.Record) error {
		record.Server.PvpEvent = profile.PvpEventState{Cycle: h.currentEvent(), Banners: banners}
		return nil
	})
	if err != nil {
		h.t.Fatal(err)
	}
}

func TestOnlyRivalsWhoCanBeAttackedAreListed(t *testing.T) {
	h := newHarness(t)
	token := h.storedPlayer("local", "Hawke", rivalTrophies, 1)
	for id, squads := range map[string]string{
		"Isabela": `[[7,null,null,null,null]]`,
		"Fenris":  `[[null,null,null,null,null],[7,null,null,null,null]]`,
		"Foldy":   `[]`,
		"Merrill": `[[9,null,null,null,null]]`,
		"Probe":   `[{"count":5,"value":[7,null,null,null,null]}]`,
		"Shade":   `[[null,null,null,null,7],[null,null,null,null,7]]`,
	} {
		h.storedAs(strings.ToLower(id), rivalFielding(id, squads))
		h.holdingBanners(strings.ToLower(id), 40)
	}
	h.storedAs("sebastian", strings.Replace(rivalFielding("Sebastian", `[[7,null,null,null,null]]`), `"pvp":`,
		`"expeditions":{"active":[{"id":"lothering","heroes":[7],"started_at":1,"ends_at":2}]},"pvp":`, 1))
	h.holdingBanners("sebastian", 40)

	var ladder, event []string
	for _, rival := range h.ladder("local", token) {
		ladder = append(ladder, rival.Name)
	}
	for _, rival := range h.eventLadder("local", token).Players {
		event = append(event, rival.Name)
	}
	slices.Sort(ladder)
	if !slices.Equal(ladder, []string{"Fenris", "Isabela"}) || !slices.Equal(event, []string{"Isabela"}) {
		t.Fatalf("the ladder lists %v and the event ladder %v, want only rivals who can defend there", ladder, event)
	}
	for _, rival := range []string{"foldy", "merrill", "probe", "sebastian", "shade"} {
		response, body := h.do("GET", "/v1/players/local/pvp/ladder/"+rival, token, "", "")
		expectStatus(t, response, body, http.StatusNotFound)
	}
}

func TestAnUploadCannotHideTheDefenceBehindAHeroTheBattleRefuses(t *testing.T) {
	for name, squads := range map[string]string{
		"a hero in the giant slot":  `[[null,null,null,null,7]]`,
		"a hero in both squads":     `[[null,null,null,null,7],[null,null,null,null,7]]`,
		"a refused second squad":    `[[7,null,null,null,null],[null,null,null,null,7]]`,
		"an honest defence to boot": `[[7,null,null,null,null]]`,
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			attacker := h.guildPlayer("local", "Hawke", 9, 12000)
			defender := h.storedPlayer("rival", "Shade", rivalTrophies, 4)
			stored, err := h.profiles.Get("rival")
			if err != nil {
				t.Fatal(err)
			}
			upload := strings.Replace(rankedProfile("Shade", rivalTrophies, 4), `"squads":[[7,null,null,null,null]]`,
				`"squads":`+squads, 1)
			response, body := h.do("PUT", "/v1/players/rival/profile", defender, fmt.Sprint(stored.Revision), upload)
			expectStatus(t, response, body, http.StatusOK)

			response, body = h.do("GET", "/v1/players/local/pvp/ladder/rival", attacker, "", "")
			expectStatus(t, response, body, http.StatusOK)
			enemy := duelSide(t, body)
			if len(enemy.Units) != 1 || enemy.Units[0].Slot != 0 {
				t.Fatalf("the ladder rival fields %+v, want the hero back in a slot the battle takes", enemy.Units)
			}
			response, body = h.startRivalDuel("local", attacker, "strike-shade", h.rivalDuel(false, enemy))
			expectStatus(t, response, body, http.StatusOK)
		})
	}
}

func (h *harness) eventRival(id, profileJSON string, state profile.PvpEventState, finished ...profile.PvpEventResult) {
	h.t.Helper()
	h.storedAs(id, profileJSON)
	_, err := h.profiles.Transact(id, func(record *profile.Record) error {
		record.Server.PvpEvent, record.Server.PvpResults = state, finished
		return nil
	})
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) finalRank(player, token string, cycle int64) int {
	h.t.Helper()
	for _, standing := range h.eventLadder(player, token).Results {
		if standing.Cycle == cycle {
			return standing.Rank
		}
	}
	h.t.Fatalf("%s holds no unclaimed result for event %d", player, cycle)
	return 0
}

func TestAFinishedEventCountsEveryRivalWhateverTheyFieldOrAreCalledNow(t *testing.T) {
	h := newHarness(t)
	finished := h.currentEvent() - 1
	viewer := h.eventPlayer("viewer", "Hawke", profile.PvpEventState{Cycle: finished, Banners: 400})
	h.eventRival("benched", rivalFielding("Fenris", `[[null,null,null,null,null],[7,null,null,null,null]]`),
		profile.PvpEventState{Cycle: finished, Banners: 401})
	h.eventRival("squadless", rivalFielding("Merrill", `[]`), profile.PvpEventState{Cycle: finished, Banners: 402})
	h.eventRival("leaving", rivalFielding("Varric", `[[7,null,null,null,null]]`),
		profile.PvpEventState{Cycle: finished + 1, Banners: 3},
		profile.PvpEventResult{Cycle: finished, Banners: 403})

	result := profile.PvpEventResult{Cycle: finished, Banners: 400}
	want := economy.FinalEventRank(&h.catalog().Pvp, nobodyAhead{}, result) + 3
	if rank := h.finalRank("viewer", viewer, finished); rank != want {
		t.Fatalf("the finished event ranks the viewer %d, want %d", rank, want)
	}
	_, err := h.profiles.Transact("leaving", func(record *profile.Record) error {
		record.Profile = json.RawMessage(rivalFielding("", `[]`))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	h.pass(ladderMaxAge)
	if rank := h.finalRank("viewer", viewer, finished); rank != want {
		t.Fatalf("a rival who emptied their squads and name moved the viewer to %d, want %d", rank, want)
	}
	if claimed := h.claimEvent("viewer", viewer, 2, finished); claimed.Granted.EventRank != want {
		t.Fatalf("the claim ranks %d, want %d", claimed.Granted.EventRank, want)
	}
}

func TestALateClaimCannotOutrankTheRivalsWhoPlayedOn(t *testing.T) {
	h := newHarness(t)
	running := h.currentEvent()
	lapsed := running - economy.EventClaimCycles - 1
	viewer := h.eventPlayer("viewer", "Hawke", profile.PvpEventState{Cycle: lapsed, Banners: 400})
	var playedOn []profile.PvpEventResult
	for cycle := lapsed + 1; cycle < running; cycle++ {
		playedOn = append(playedOn, profile.PvpEventResult{Cycle: cycle, Banners: 50})
	}
	h.eventPlayer("regular", "Varric", profile.PvpEventState{Cycle: running, Banners: 5}, playedOn...)

	if results := h.eventLadder("viewer", viewer).Results; len(results) != 0 {
		t.Fatalf("event %d still ranks %+v once its claim window ended", lapsed, results)
	}
	response, body := h.do("POST", "/v1/players/viewer/actions", viewer, "2", fmt.Sprintf(
		`{"request_id":"late-claim","action":%q,"cycle":%d}`, economy.ActionPvpEventClaim, lapsed))
	expectStatus(t, response, body, http.StatusUnprocessableEntity)
}

const (
	emptyDefenceSquads   = `[[null,null,null,null,null],[null,null,null,null,null],[1,2,null,null,null]]`
	fieldedDefenceSquads = `[[1,null,null,null,null],[null,null,null,null,null],[1,2,null,null,null]]`
)

func hidingProfile(squads string) string {
	return strings.Replace(guildProfile("Fenris", 9, 12000), `"squads":[[1,null,null,null,null]]`,
		`"squads":`+squads+`,"pvp":{"trophies":500,"wins":3}`, 1)
}

func (h *harness) listedOnLadder(viewer, token, player string) bool {
	h.t.Helper()
	h.pass(ladderMaxAge)
	return slices.ContainsFunc(h.ladder(viewer, token), func(listed ladderPlayer) bool { return listed.ID == player })
}

func TestEmptyDefenceSquadsNeitherHideAnAttackerNorComeBack(t *testing.T) {
	h := newHarness(t)
	hider := h.storedAs("hider", hidingProfile(emptyDefenceSquads))
	viewer := h.storedPlayer("rival", "Isabela", rivalTrophies, 4)

	enemy := h.rivalSide(hider, "/v1/players/hider/pvp/ladder/rival")
	response, body := h.startRivalDuel("hider", hider, "hidden-duel", h.rivalDuel(false, enemy))
	expectStatus(t, response, body, http.StatusUnprocessableEntity)
	if !strings.Contains(body, `"code":"no_defence"`) {
		t.Fatalf("a player off the ladder attacked from it: %s", body)
	}

	for revision, squads := range []string{fieldedDefenceSquads, emptyDefenceSquads} {
		response, body = h.do("PUT", "/v1/players/hider/profile", hider, fmt.Sprint(revision+1), hidingProfile(squads))
		expectStatus(t, response, body, http.StatusOK)
	}
	if !h.listedOnLadder("rival", viewer, "hider") {
		t.Fatal("an upload emptying squads 1 and 2 took the player off the ladder")
	}
	response, body = h.do("GET", "/v1/players/rival/pvp/ladder/hider", viewer, "", "")
	expectStatus(t, response, body, http.StatusOK)
	h.battle("hider", hider, 3, "defended-duel", h.rivalDuel(false, enemy))
}
