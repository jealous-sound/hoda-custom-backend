package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/economy"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	aboveEveryBot   = 100000
	storedGems      = 7
	sinceTheWeekEnd = 90 * time.Second
)

func (h *harness) ladderRules() *catalog.PvpRules {
	return &h.catalog().Pvp
}

func (h *harness) ladderWeek(player, token string) ladderWeek {
	h.t.Helper()
	response, body := h.do("GET", "/v1/players/"+player+"/pvp/ladder", token, "", "")
	expectStatus(h.t, response, body, http.StatusOK)
	var reply ladderResponse
	if err := json.Unmarshal([]byte(body), &reply); err != nil {
		h.t.Fatalf("ladder reply %s", body)
	}
	return reply.Weekly
}

func (h *harness) finishTheLadderWeek() int64 {
	h.t.Helper()
	rewards := &h.ladderRules().LadderRewards
	finished := rewards.Week(h.now.Unix())
	h.pass(time.Duration(rewards.SecondsLeft(h.now.Unix()))*time.Second + sinceTheWeekEnd)
	return finished
}

func (h *harness) claimLadderWeek(player, token string, week int64, attempt string) (*http.Response, string) {
	h.t.Helper()
	record, err := h.profiles.Get(player)
	if err != nil {
		h.t.Fatal(err)
	}
	return h.do("POST", "/v1/players/"+player+"/actions", token, fmt.Sprint(record.Revision), fmt.Sprintf(
		`{"request_id":"claim-ladder-%d-%s","action":%q,"week":%d}`, week, attempt, economy.ActionPvpLadderClaim, week))
}

func (h *harness) holdTrophies(player string, trophies int) {
	h.t.Helper()
	_, err := h.profiles.Transact(player, func(record *profile.Record) error {
		var doc map[string]any
		if err := json.Unmarshal(record.Profile, &doc); err != nil {
			return err
		}
		doc["pvp"].(map[string]any)["trophies"] = trophies
		next, err := json.Marshal(doc)
		record.Profile = next
		return err
	})
	if err != nil {
		h.t.Fatal(err)
	}
}

type ladderClaim struct {
	Profile struct {
		Account struct {
			Gems int64 `json:"gems"`
		} `json:"account"`
	} `json:"profile"`
	Granted struct {
		Gems       int64 `json:"gems"`
		LadderRank int   `json:"ladder_rank"`
	} `json:"granted"`
}

func TestTheLadderTellsTheTimeLeftInTheWeekAndTheCallersRank(t *testing.T) {
	h := newHarness(t)
	viewer := h.storedPlayer("viewer", "Hawke", 400, 3)
	h.storedPlayer("ahead", "Varric", 500, 2)
	h.storedPlayer("level", "Isabela", 400, 1)
	h.storedPlayer("unnamed", "", 900, 5)
	newcomer := h.storedPlayer("newcomer", "Merrill", 0, 0)

	rules := h.ladderRules()
	now := h.now.Unix()
	weekly := h.ladderWeek("viewer", viewer)
	want := ladderWeek{
		Week: rules.LadderRewards.Week(now), SecondsLeft: rules.LadderRewards.SecondsLeft(now),
		Rank: economy.LadderRank(rules, 400, 1, now),
	}
	if weekly != want || weekly.SecondsLeft <= 0 || weekly.SecondsLeft > rules.LadderRewards.PeriodSeconds {
		t.Fatalf("weekly = %+v, want %+v", weekly, want)
	}
	if unranked := h.ladderWeek("newcomer", newcomer); unranked.Rank != 0 || unranked.Reward != nil {
		t.Fatalf("a player who never fought PvP stands at %+v", unranked)
	}
}

func TestAWeekThatEndsPaysEachRankedPlayerItsBracketOnce(t *testing.T) {
	h := newHarness(t)
	viewer := h.storedPlayer("viewer", "Hawke", aboveEveryBot, 3)
	h.storedPlayer("first", "Varric", aboveEveryBot+1, 2)
	level := h.storedPlayer("level", "Isabela", aboveEveryBot, 1)
	low := h.storedPlayer("low", "Fenris", 0, 1)
	newcomer := h.storedPlayer("newcomer", "Merrill", aboveEveryBot+5, 0)
	h.storedPlayer("unnamed", "", aboveEveryBot+9, 5)
	rules := h.ladderRules()

	if running := h.ladderWeek("viewer", viewer); running.Reward != nil {
		t.Fatalf("a running week already pays %+v", running.Reward)
	}
	finished := h.finishTheLadderWeek()
	closing := h.ladderWeek("viewer", viewer)
	h.holdTrophies("viewer", aboveEveryBot+50)
	h.holdTrophies("low", aboveEveryBot+60)
	h.pass(ladderMaxAge)

	top := rules.LadderRewards.Gems(2)
	want := economy.LadderWeekReward{Week: finished, Rank: 2, Gems: top}
	if closing.Week != finished+1 || closing.Reward == nil || *closing.Reward != want {
		t.Fatalf("after week %d the ladder says %+v with reward %+v, want %+v", finished, closing, closing.Reward, want)
	}
	if later := h.ladderWeek("viewer", viewer); later.Reward == nil || *later.Reward != want || later.Rank != 2 {
		t.Fatalf("trophies won after the week ended moved its reward to %+v at rank %d", later.Reward, later.Rank)
	}

	response, body := h.claimLadderWeek("viewer", viewer, finished, "first")
	expectStatus(t, response, body, http.StatusOK)
	var claimed ladderClaim
	if err := json.Unmarshal([]byte(body), &claimed); err != nil {
		t.Fatal(err)
	}
	if claimed.Granted.Gems != int64(top) || claimed.Granted.LadderRank != 2 ||
		claimed.Profile.Account.Gems != storedGems+int64(top) {
		t.Fatalf("claim = %+v, want %d gems for rank 2 on top of %d", claimed, top, storedGems)
	}
	if paid := h.ladderWeek("viewer", viewer); paid.Reward != nil {
		t.Fatalf("a claimed week still pays %+v", paid.Reward)
	}
	response, body = h.claimLadderWeek("viewer", viewer, finished, "second")
	expectStatus(t, response, body, http.StatusUnprocessableEntity)
	if !strings.Contains(body, "already claimed") {
		t.Fatalf("second claim was refused with %s", body)
	}
	if record, _ := h.profiles.Get("viewer"); !strings.Contains(string(record.Profile),
		fmt.Sprintf(`"gems":%d`, storedGems+top)) {
		t.Fatalf("a refused claim changed the gems: %s", record.Profile)
	}

	if tied := h.ladderWeek("level", level); tied.Reward == nil || *tied.Reward != want {
		t.Fatalf("a player level with the viewer earns %+v, want %+v", tied.Reward, want)
	}
	lowRank := economy.LadderRank(rules, 0, 3, economy.LadderWeekLastSecond(rules, finished))
	lowWant := economy.LadderWeekReward{Week: finished, Rank: lowRank, Gems: rules.LadderRewards.Gems(lowRank)}
	if lowWant.Gems <= 0 || lowWant.Gems >= top {
		t.Fatalf("rank %d pays %d gems, which does not tell it from rank 2", lowRank, lowWant.Gems)
	}
	if behind := h.ladderWeek("low", low); behind.Reward == nil || *behind.Reward != lowWant {
		t.Fatalf("the player behind every bot earns %+v, want %+v", behind.Reward, lowWant)
	}

	if unranked := h.ladderWeek("newcomer", newcomer); unranked.Reward != nil {
		t.Fatalf("a player who never fought PvP earns %+v", unranked.Reward)
	}
	response, body = h.claimLadderWeek("newcomer", newcomer, finished, "first")
	expectStatus(t, response, body, http.StatusUnprocessableEntity)
}

func TestTheFinishedWeekStaysListedAsClaimedAfterItsClaim(t *testing.T) {
	h := newHarness(t)
	viewer := h.storedPlayer("viewer", "Hawke", aboveEveryBot, 3)
	if running := h.ladderWeek("viewer", viewer); running.Finished != nil {
		t.Fatalf("a running week already lists %+v", running.Finished)
	}
	finished := h.finishTheLadderWeek()
	rules := h.ladderRules()
	reward := economy.LadderWeekReward{Week: finished, Rank: 1, Gems: rules.LadderRewards.Gems(1)}

	unclaimed := h.ladderWeek("viewer", viewer)
	want := economy.LadderWeekStanding{LadderWeekReward: reward}
	if unclaimed.Finished == nil || *unclaimed.Finished != want {
		t.Fatalf("the week that just ended lists %+v, want %+v", unclaimed.Finished, want)
	}
	if unclaimed.Reward == nil || *unclaimed.Reward != reward {
		t.Fatalf("clients that read only the reward see %+v, want %+v", unclaimed.Reward, reward)
	}
	response, body := h.do("GET", "/v1/players/viewer/pvp/ladder", viewer, "", "")
	expectStatus(t, response, body, http.StatusOK)
	wire := fmt.Sprintf(`"finished":{"week":%d,"rank":1,"gems":%d,"claimed":false}`, finished, reward.Gems)
	if !strings.Contains(body, wire) {
		t.Fatalf("the client reads %s from the ladder, got %s", wire, body)
	}

	response, body = h.claimLadderWeek("viewer", viewer, finished, "first")
	expectStatus(t, response, body, http.StatusOK)
	claimed := h.ladderWeek("viewer", viewer)
	want.Claimed = true
	if claimed.Finished == nil || *claimed.Finished != want {
		t.Fatalf("the claimed week lists %+v, want %+v", claimed.Finished, want)
	}
	if claimed.Reward != nil {
		t.Fatalf("clients that read only the reward would pay the claimed week again: %+v", claimed.Reward)
	}

	h.finishTheLadderWeek()
	if lapsed := h.ladderWeek("viewer", viewer); lapsed.Finished == nil || lapsed.Finished.Claimed {
		t.Fatalf("the next week to end lists %+v, want its own unclaimed standing", lapsed.Finished)
	}
}

func TestAnUnclaimedWeekLapsesWhenTheNextOneEnds(t *testing.T) {
	h := newHarness(t)
	viewer := h.storedPlayer("viewer", "Hawke", aboveEveryBot, 3)
	h.ladderWeek("viewer", viewer)
	first := h.finishTheLadderWeek()
	if skipped := h.ladderWeek("viewer", viewer); skipped.Reward == nil || skipped.Reward.Week != first {
		t.Fatalf("week %d pays %+v", first, skipped.Reward)
	}
	h.storedPlayer("climber", "Varric", aboveEveryBot+1, 2)
	second := h.finishTheLadderWeek()

	rules := h.ladderRules()
	want := economy.LadderWeekReward{Week: second, Rank: 2, Gems: rules.LadderRewards.Gems(2)}
	if latest := h.ladderWeek("viewer", viewer); latest.Reward == nil || *latest.Reward != want {
		t.Fatalf("after week %d the ladder pays %+v, want %+v", second, latest.Reward, want)
	}
	response, body := h.claimLadderWeek("viewer", viewer, first, "late")
	expectStatus(t, response, body, http.StatusUnprocessableEntity)
	response, body = h.claimLadderWeek("viewer", viewer, second, "first")
	expectStatus(t, response, body, http.StatusOK)
	response, body = h.claimLadderWeek("viewer", viewer, second+1, "early")
	expectStatus(t, response, body, http.StatusUnprocessableEntity)
}

func TestTheWeekRunningWhenTheServerFirstStartsPaysFromItsOwnEnd(t *testing.T) {
	h := newHarness(t)
	viewer := h.storedPlayer("viewer", "Hawke", aboveEveryBot, 3)
	h.finishTheLadderWeek()
	if unfollowed := h.ladderWeek("viewer", viewer); unfollowed.Reward != nil {
		t.Fatalf("a week that ended before any request was served pays %+v", unfollowed.Reward)
	}
	followed := h.finishTheLadderWeek()
	if paid := h.ladderWeek("viewer", viewer); paid.Reward == nil || paid.Reward.Week != followed {
		t.Fatalf("the first week followed to its end pays %+v, want week %d", paid.Reward, followed)
	}
}

func rankedAbove(count int) []profile.Summary {
	players := make([]profile.Summary, count)
	for i := range players {
		players[i] = profile.Summary{PlayerID: fmt.Sprintf("player-%04d", i+1), Trophies: aboveEveryBot - i}
	}
	return players
}

func TestClosingAWeekRanksEveryBracketEdge(t *testing.T) {
	h := newHarness(t)
	rules := h.ladderRules()
	brackets := rules.LadderRewards.Brackets
	lastPaid := brackets[len(brackets)-1].Last
	players := rankedAbove(lastPaid + 200)
	ranks := paidLadderRanks(rules, players, h.now.Unix())
	if len(ranks) != lastPaid {
		t.Fatalf("%d players hold a paid rank, want %d", len(ranks), lastPaid)
	}
	for _, bracket := range brackets {
		for _, rank := range []int{bracket.First, bracket.Last} {
			id := players[rank-1].PlayerID
			if ranks[id] != rank || rules.LadderRewards.Gems(ranks[id]) != bracket.Gems {
				t.Errorf("%s closed at rank %d paying %d gems, want rank %d paying %d", id, ranks[id],
					rules.LadderRewards.Gems(ranks[id]), rank, bracket.Gems)
			}
		}
	}
	if rank, paid := ranks[players[lastPaid].PlayerID]; paid {
		t.Errorf("the player just below the table closed at paid rank %d", rank)
	}
}

func TestPlayersLevelOnTrophiesCloseAtTheSameRank(t *testing.T) {
	h := newHarness(t)
	rules := h.ladderRules()
	edge := rules.LadderRewards.Brackets[0].Last
	players := rankedAbove(edge + 2)
	players[edge].Trophies = players[edge-1].Trophies
	ranks := paidLadderRanks(rules, players, h.now.Unix())
	if ranks[players[edge-1].PlayerID] != edge || ranks[players[edge].PlayerID] != edge {
		t.Fatalf("two players level at the bracket edge closed at ranks %d and %d, want both at %d",
			ranks[players[edge-1].PlayerID], ranks[players[edge].PlayerID], edge)
	}
	if ranks[players[edge+1].PlayerID] != edge+2 {
		t.Fatalf("the player behind the tie closed at rank %d, want %d", ranks[players[edge+1].PlayerID], edge+2)
	}
	if got := ladderRankOf(rules, players, players[edge].PlayerID, h.now.Unix()); got != edge {
		t.Fatalf("the ladder shows the tied player at rank %d, want %d", got, edge)
	}
	if got := ladderRankOf(rules, players, "nobody", h.now.Unix()); got != 0 {
		t.Fatalf("a player off the ladder is shown at rank %d", got)
	}
}
