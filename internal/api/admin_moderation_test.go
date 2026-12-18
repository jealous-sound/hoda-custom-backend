package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/activity"
	"github.com/jealous-sound/hoda-custom-backend/internal/economy"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const grantedHero = "UNIT_MYTHICPRESTIGEWISP"

func newModeratedHarness(t *testing.T) *harness {
	return newHarnessWith(t, Config{OpenUnregistered: true, AdminToken: testAdminToken})
}

func (h *harness) adminPost(path, body string, want int) string {
	h.t.Helper()
	response, reply := h.do("POST", path, testAdminToken, "", body)
	expectStatus(h.t, response, reply, want)
	return reply
}

func (h *harness) storedRecord(player string) profile.Record {
	h.t.Helper()
	record, err := h.profiles.Get(player)
	if err != nil {
		h.t.Fatal(err)
	}
	return record
}

func TestAVoidedEventWinnerDropsOutAndTheRunnerUpClaimsFirst(t *testing.T) {
	h := newModeratedHarness(t)
	finished := h.currentEvent() - 1
	top := int(h.catalog().Pvp.Events.TopBotBanners)
	cheater := h.eventPlayer("cheater", "Krypto", profile.PvpEventState{Cycle: finished, Banners: top + 9000})
	runnerUp := h.eventPlayer("runner-up", "Faraon", profile.PvpEventState{Cycle: finished, Banners: top + 7000})
	h.eventPlayer("third", "Varric", profile.PvpEventState{Cycle: finished, Banners: top + 5})
	revision := h.storedRecord("cheater").Revision

	reply := h.adminPost(fmt.Sprintf("%s/cheater/events/%d/void", adminPlayersPath, finished), "", http.StatusOK)
	var voided voidedEventReply
	if err := json.Unmarshal([]byte(reply), &voided); err != nil {
		t.Fatal(err)
	}
	want := economy.VoidedEvent{Cycle: finished, Banners: top + 9000}
	if voided.PlayerID != "cheater" || voided.VoidedEvent != want {
		t.Fatalf("void reply = %+v, want %+v", voided, want)
	}
	if after := h.storedRecord("cheater").Revision; after != revision {
		t.Errorf("voiding moved the revision from %d to %d", revision, after)
	}
	if standings := h.eventLadder("cheater", cheater).Results; len(standings) != 0 {
		t.Errorf("the voided winner can still claim %+v", standings)
	}
	response, body := h.do("POST", "/v1/players/cheater/actions", cheater, fmt.Sprint(revision), fmt.Sprintf(
		`{"request_id":"claim-voided","action":%q,"cycle":%d}`, economy.ActionPvpEventClaim, finished))
	expectStatus(t, response, body, http.StatusUnprocessableEntity)

	if standings := h.eventLadder("runner-up", runnerUp).Results; !slices.Equal(standings,
		[]economy.EventStanding{{Cycle: finished, Rank: 1}}) {
		t.Fatalf("runner-up standings after the void = %+v, want first place", standings)
	}
	claimed := h.claimEvent("runner-up", runnerUp, 2, finished)
	first, _ := h.catalog().Pvp.Events.ForCycle(finished).RankReward(1)
	if claimed.Granted.EventRank != 1 || claimed.Granted.Gems != int64(first.Gems) {
		t.Fatalf("runner-up claim = %+v, want first place paying %d gems", claimed.Granted, first.Gems)
	}
}

func TestVoidingNeedsAKnownPlayerAndAnEventTheyPlayed(t *testing.T) {
	h := newModeratedHarness(t)
	finished := h.currentEvent() - 1
	h.eventPlayer("idle", "Merrill", profile.PvpEventState{Cycle: finished + 1})
	for path, want := range map[string]int{
		fmt.Sprintf("%s/nobody/events/%d/void", adminPlayersPath, finished): http.StatusNotFound,
		fmt.Sprintf("%s/idle/events/%d/void", adminPlayersPath, finished):   http.StatusNotFound,
		adminPlayersPath + "/idle/events/last/void":                         http.StatusBadRequest,
	} {
		h.adminPost(path, "", want)
	}
	response, body := h.do("POST", fmt.Sprintf("%s/idle/events/%d/void", adminPlayersPath, finished), "", "", "")
	if response.StatusCode == http.StatusOK {
		t.Fatalf("a void without the admin token was accepted: %s", body)
	}
}

func TestAGrantLandsWithoutMovingTheRevisionAndSurvivesTheNextUpload(t *testing.T) {
	h := newModeratedHarness(t)
	token := h.storedPlayer("runner-up", "Faraon", rivalTrophies, 1)
	revision := h.storedRecord("runner-up").Revision

	reply := h.adminPost(adminPlayersPath+"/runner-up/grants", fmt.Sprintf(
		`{"reason":"event 6931 first place after a void","gold":2000,"gems":15,`+
			`"prizes":[{"kind":"unit","id":%q,"count":1}]}`, grantedHero), http.StatusOK)
	var granted grantReply
	if err := json.Unmarshal([]byte(reply), &granted); err != nil {
		t.Fatal(err)
	}
	if granted.Gold != 2000 || granted.Gems != 15 || len(granted.Granted.Heroes) != 1 ||
		granted.Granted.Heroes[0].ID != grantedHero {
		t.Fatalf("grant reply = %+v", granted)
	}
	record := h.storedRecord("runner-up")
	if record.Revision != revision {
		t.Errorf("the grant moved the revision from %d to %d", revision, record.Revision)
	}

	response, body := h.do("PUT", "/v1/players/runner-up/profile", token, fmt.Sprint(revision),
		rankedProfile("Faraon", rivalTrophies, 1))
	expectStatus(t, response, body, http.StatusOK)
	var stored struct {
		Account struct {
			Gold int64 `json:"gold"`
			Gems int64 `json:"gems"`
		} `json:"account"`
		Roster struct {
			Additions []struct {
				ID string `json:"id"`
			} `json:"additions"`
		} `json:"roster"`
	}
	if err := json.Unmarshal(h.storedRecord("runner-up").Profile, &stored); err != nil {
		t.Fatal(err)
	}
	heroes := []string{}
	for _, hero := range stored.Roster.Additions {
		heroes = append(heroes, hero.ID)
	}
	if stored.Account.Gold != 2010 || stored.Account.Gems != 22 || !slices.Contains(heroes, grantedHero) {
		t.Fatalf("after an upload the player holds %d gold, %d gems and %v", stored.Account.Gold,
			stored.Account.Gems, heroes)
	}
}

func TestAGrantRefusesWhatCannotBePaid(t *testing.T) {
	h := newModeratedHarness(t)
	h.storedPlayer("runner-up", "Faraon", rivalTrophies, 1)
	for body, want := range map[string]int{
		`{"gold":5}`:                                 http.StatusBadRequest,
		`{"reason":"fix","gold":0}`:                  http.StatusBadRequest,
		`{"reason":"fix","gold":-5}`:                 http.StatusBadRequest,
		`{"reason":"fix","units":["UNIT_VIVIENNE"]}`: http.StatusBadRequest,
		`{"reason":"fix","prizes":[{"kind":"unit","id":"UNIT_NOBODY","count":1}]}`:      http.StatusBadRequest,
		`{"reason":"fix","prizes":[{"kind":"unit","id":"UNIT_VIVIENNE","count":0}]}`:    http.StatusBadRequest,
		`{"reason":"fix","prizes":[{"kind":"unit","id":"UNIT_VIVIENNE","count":5000}]}`: http.StatusUnprocessableEntity,
	} {
		if reply := h.adminPost(adminPlayersPath+"/runner-up/grants", body, want); !strings.Contains(reply, "error") {
			t.Errorf("%s answered %s without an error", body, reply)
		}
	}
	h.adminPost(adminPlayersPath+"/nobody/grants", `{"reason":"fix","gold":5}`, http.StatusNotFound)
	if gold := h.storedRecord("runner-up"); !strings.Contains(string(gold.Profile), `"gold":10`) {
		t.Errorf("a refused grant changed the profile: %s", gold.Profile)
	}
}

func (h *harness) guestSession(guest createPlayerResponse) (*http.Response, string) {
	h.t.Helper()
	return h.do("POST", "/v1/sessions", "", "", `{"player_id":"`+guest.PlayerID+`","secret":"`+guest.Secret+`"}`)
}

func expectActivityForgotten(t *testing.T, tracker *activity.Tracker, player string) {
	t.Helper()
	if _, played := tracker.Played()[player]; played {
		t.Errorf("%s still has play time", player)
	}
	if slices.ContainsFunc(tracker.Sightings(), func(p activity.Presence) bool { return p.PlayerID == player }) {
		t.Errorf("%s is still seen", player)
	}
}

func TestAnOperatorRemovesAPlayerAndTheirLadderPlace(t *testing.T) {
	var h *harness
	tracker := activity.NewTracker(func() time.Time { return *h.now })
	h = newHarnessWith(t, Config{AdminToken: testAdminToken, Activity: tracker})
	viewer, cheater := h.createGuest(), h.createGuest()
	var tokens []string
	for i, guest := range []createPlayerResponse{viewer, cheater} {
		response, body := h.guestSession(guest)
		expectStatus(t, response, body, http.StatusOK)
		var opened sessionResponse
		if err := json.Unmarshal([]byte(body), &opened); err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, opened.Token)
		name := []string{"Hawke", "Foldy"}[i]
		if _, err := h.profiles.Put(guest.PlayerID, 0, json.RawMessage(rankedProfile(name, 100+i, 1))); err != nil {
			t.Fatal(err)
		}
	}
	removal := adminPlayersPath + "/" + cheater.PlayerID + "/removal"
	h.adminPost(removal, `{}`, http.StatusBadRequest)
	h.adminPost(removal, `{"reason":"forged trophies","ban":true}`, http.StatusBadRequest)
	h.adminPost(adminPlayersPath+"/guest-nobody/removal", `{"reason":"forged trophies"}`, http.StatusNotFound)
	if response, body := h.do("POST", removal, "", "", `{"reason":"forged trophies"}`); response.StatusCode == http.StatusOK {
		t.Fatalf("a removal without the admin token was accepted: %s", body)
	}

	h.playOn(cheater.PlayerID, tokens[1], "")
	h.pass(time.Minute)
	h.playOn(cheater.PlayerID, tokens[1], "")
	if _, played := tracker.Played()[cheater.PlayerID]; !played {
		t.Fatal("the cheater's play was not tracked before the removal")
	}

	h.adminPost(removal, `{"reason":"forged trophies"}`, http.StatusOK)
	expectActivityForgotten(t, tracker, cheater.PlayerID)
	if _, listed := h.listedPlayers()[cheater.PlayerID]; listed {
		t.Fatal("the removed player is still listed")
	}
	if _, err := h.profiles.Get(cheater.PlayerID); !errors.Is(err, profile.ErrNotFound) {
		t.Fatalf("the removed player's profile is still stored: %v", err)
	}
	response, body := h.do("GET", "/v1/players/"+cheater.PlayerID+"/profile", tokens[1], "", "")
	expectStatus(t, response, body, http.StatusUnauthorized)
	response, body = h.guestSession(cheater)
	expectStatus(t, response, body, http.StatusNotFound)
	if listed := h.ladder(viewer.PlayerID, tokens[0]); len(listed) != 0 {
		t.Fatalf("the ladder still lists %+v", listed)
	}
	h.adminPost(removal, `{"reason":"forged trophies"}`, http.StatusNotFound)
}

func farmedProfile(starter string) string {
	return fmt.Sprintf(`{"version":8,"account":{"name":"Warden","level":100,"experience":900000,"energy":5,`+
		`"energy_max":30,"stamina":8,"stamina_max":8,"gold":604582,"gems":193},"squads":[[1,2,null,null,null]],`+
		`"roster":{"next_instance_id":3,"starters":[{"id":%q,"instance_id":1,"tier":"I","level":2}],`+
		`"additions":[{"id":"UNIT_VIVIENNE","instance_id":2,"tier":"IV","level":95,"ascended":true}],`+
		`"additionſ":[{"id":"UNIT_VIVIENNE","instance_id":900001,"tier":"IV","level":95,"ascended":true}]},`+
		`"pvp":{"trophies":174,"best_trophies":180,"wins":164,"losses":98,"trophieſ":9999},`+
		`"gear":{"inventory":{},"heroes":[],"tomes":3},"settings":{"fast_battles":true}}`, starter)
}

func TestAnOperatorResetsAPlayerToAFreshStartKeepingTheirName(t *testing.T) {
	h := newModeratedHarness(t)
	starters := h.catalog().Tutorial.StarterHeroes
	if slices.Contains(starters, "UNIT_VIVIENNE") {
		t.Fatalf("the farmed hero is a starter: %v", starters)
	}
	h.storedAs("warden", farmedProfile(starters[0]))
	_, err := h.profiles.Transact("warden", func(record *profile.Record) error {
		record.Server.TutorialRewards = []string{"first_battle"}
		record.Server.PvpEvent = profile.PvpEventState{Cycle: h.currentEvent(), Banners: 900}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	before := h.storedRecord("warden").Revision
	h.adminPost(adminPlayersPath+"/warden/reset", `{}`, http.StatusBadRequest)
	h.adminPost(adminPlayersPath+"/nobody/reset", `{"reason":"forged heroes"}`, http.StatusNotFound)

	h.adminPost(adminPlayersPath+"/warden/reset", `{"reason":"forged heroes"}`, http.StatusOK)
	record := h.storedRecord("warden")
	if _, err := profile.Validate(record.Profile); err != nil {
		t.Fatalf("the reset save still holds a forged key: %v", err)
	}
	got := profile.Summarize(record)
	want := profile.Summary{Name: "Warden", Level: 1, Gold: economy.StartGold, Gems: economy.StartGems, Heroes: 1}
	if record.Revision != before+1 || got.Name != want.Name || got.Level != want.Level || got.Gold != want.Gold ||
		got.Gems != want.Gems || got.Heroes != want.Heroes || got.Trophies != 0 || got.PvpWins+got.PvpLosses != 0 {
		t.Fatalf("after the reset: revision %d (was %d), summary %+v, want %+v", record.Revision, before, got, want)
	}
	if !slices.Equal(record.Server.TutorialRewards, []string{"first_battle"}) || record.Server.PvpEvent.Banners != 0 {
		t.Fatalf("the reset server state = %+v, want the tutorial rewards kept and the event banners gone", record.Server)
	}
}
