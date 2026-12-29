package economy

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

func sameOpponent(a, b profile.PvpMatch) bool {
	return a.Bot == b.Bot && a.Squad == b.Squad && a.Level == b.Level && a.Trophies == b.Trophies && a.Seed == b.Seed &&
		a.Event == b.Event && a.Chosen == b.Chosen && a.Side == b.Side && a.Player == b.Player
}

func retryOf(t *testing.T, raw json.RawMessage, server *profile.ServerState, event bool, ladder LadderPlayers,
	at time.Time,
) (BattleResult, error) {
	t.Helper()
	_, result, err := ActWith(mustCatalog(t), raw, server, ActionPvpMatch,
		encodeBody(t, PvpMatchRequest{Retry: true, Event: event}), at,
		Env{Luck: steadyLuck, Seeds: fixedSeed(99), Players: ladder})
	return result, err
}

func loseTo(t *testing.T, raw json.RawMessage, server *profile.ServerState, match profile.PvpMatch) json.RawMessage {
	t.Helper()
	doc, _, _ := fight(t, raw, server, pvpStartFor(t, match), false)
	return reencode(t, doc)
}

func TestALostDuelIsRetriedAgainstTheSameBotThreeTimes(t *testing.T) {
	for _, event := range []bool{false, true} {
		raw, server := gameProfile(t, nil), &profile.ServerState{StoreRNG: 3}
		raw, first := matchOpponent(t, raw, server, PvpMatchRequest{Event: event}, 42)
		raw = loseTo(t, raw, server, first)
		last := first
		for retry := 1; retry <= pvpRetryLimit; retry++ {
			result, err := retryOf(t, raw, server, event, nobodyOnLadder{}, ruleNow)
			if err != nil {
				t.Fatalf("retry %d with event=%v: %v", retry, event, err)
			}
			again := *result.Match
			if !sameOpponent(again, first) || again.ID == last.ID || again.Retry != retry || *server.PvpMatch != again {
				t.Fatalf("retry %d offered %+v after %+v", retry, again, first)
			}
			raw, last = loseTo(t, raw, server, again), again
		}
		if _, err := retryOf(t, raw, server, event, nobodyOnLadder{}, ruleNow); refusalCode(err) != CounterLimit {
			t.Errorf("a retry past the limit with event=%v: %v", event, err)
		}
	}
}

func TestOnlyTheDuelJustLostCanBeRetried(t *testing.T) {
	afterALoss := func() (json.RawMessage, *profile.ServerState) {
		server := &profile.ServerState{StoreRNG: 3}
		raw, match := matchOpponent(t, gameProfile(t, nil), server, PvpMatchRequest{}, 42)
		return loseTo(t, raw, server, match), server
	}
	refused := func(when string, raw json.RawMessage, server *profile.ServerState, event bool) {
		t.Helper()
		if _, err := retryOf(t, raw, server, event, nobodyOnLadder{}, ruleNow); refusalCode(err) != Unavailable {
			t.Errorf("a retry %s: %v", when, err)
		}
	}
	refused("before any duel", gameProfile(t, nil), &profile.ServerState{}, false)

	raw, server := afterALoss()
	refused("in the event after a ladder duel", raw, server, true)

	raw, _ = matchOpponent(t, raw, server, PvpMatchRequest{}, 43)
	refused("after asking for a new opponent", raw, server, false)

	raw, server = afterALoss()
	fight(t, gameProfile(t, nil), server, campaignStart(t, 0, 0), true)
	refused("after another battle", raw, server, false)

	raw, server = afterALoss()
	retried, err := retryOf(t, raw, server, false, nobodyOnLadder{}, ruleNow)
	if err != nil {
		t.Fatal(err)
	}
	refused("while a retry is already offered", raw, server, false)
	fight(t, gameProfile(t, nil), server, pvpStartFor(t, *retried.Match), true)
	refused("after a victory", raw, server, false)
}

func TestARetryEndsWithTheEvent(t *testing.T) {
	raw, server := gameProfile(t, nil), &profile.ServerState{StoreRNG: 3}
	raw, match := matchOpponent(t, raw, server, PvpMatchRequest{Event: true}, 42)
	raw = loseTo(t, raw, server, match)
	nextEvent := ruleNow.Add(time.Duration(mustCatalog(t).Pvp.Events.DurationSeconds) * time.Second)
	if _, err := retryOf(t, raw, server, true, nobodyOnLadder{}, nextEvent); refusalCode(err) != OpponentChanged {
		t.Errorf("a retry in the next event: %v", err)
	}
}

func TestAMatchedPlayerCanBeRetriedInsideTheAttackCooldown(t *testing.T) {
	raw, server := topPlayer(t), &profile.ServerState{StoreRNG: 3}
	ladder := fakeLadder{"rival": defenderFielding("rival", topTrophies, strongRival)}
	raw, offer := askForMatch(t, raw, server, ladder, PvpMatchRequest{Players: true}, 42, ruleNow)
	for retry := range 2 {
		request := matchedStart(t, offer)
		request.Squad = squadFrom(t, asMap(t, raw), recruitSquad())
		seed, outcome := seedFor(t, request, false)
		started, start, err := startMatched(t, raw, server, ladder, request, seed, ruleNow)
		if err != nil {
			t.Fatalf("battle_start of retry %d: %v", retry, err)
		}
		claim := BattleRequest{BattleID: start.BattleID, CritGold: battle.CritGoldFor(outcome.Crits)}
		lost, result, err := finishBattle(t, started, server, claim)
		if err != nil {
			t.Fatal(err)
		}
		if firstMeeting := retry == 0; result.Strike == nil || result.Strike.Defender != "rival" ||
			result.Strike.Matched != firstMeeting || result.TrophyDelta >= 0 {
			t.Fatalf("retry %d settled as %+v with strike %+v", retry, result, result.Strike)
		}
		raw = lost
		if offer, err = retryOf(t, raw, server, false, ladder, ruleNow); err != nil {
			t.Fatal(err)
		}
		if offer.Match.Player != "rival" || offer.Rival == nil || offer.Rival.ID != "rival" ||
			offer.Match.Retry != retry+1 {
			t.Fatalf("offered %+v with rival %+v", offer.Match, offer.Rival)
		}
	}
	server.PvpLost = &profile.PvpMatch{Player: "gone", At: ruleNow.Unix()}
	if _, err := retryOf(t, raw, server, false, ladder, ruleNow); refusalCode(err) != OpponentChanged {
		t.Errorf("a retry against a player without a squad: %v", err)
	}
}

func TestAnEventDuelFromTheLeaderboardIsRetriedOnTheSameTerms(t *testing.T) {
	c := mustCatalog(t)
	raw := gameProfile(t, func(doc map[string]any) { enlistVeterans(doc) })
	server := &profile.ServerState{StoreRNG: 3}
	request := duelRequest(t, true)
	recruits := recruitSquad()
	request.Enemy.Units, request.Squad = []battle.Unit{strongRival}, recruits
	seed, outcome := seedFor(t, request, false)
	started, start, err := ActWith(c, raw, server, ActionBattleStart, encodeBody(t, request), ruleNow,
		Env{Luck: steadyLuck, Duels: rivalDuels(strongRival), Seeds: fixedSeed(seed)})
	if err != nil {
		t.Fatal(err)
	}
	claim := BattleRequest{BattleID: start.BattleID, CritGold: battle.CritGoldFor(outcome.Crits)}
	raw, _, err = finishBattle(t, started, server, claim)
	if err != nil {
		t.Fatal(err)
	}
	const banners = 640
	rival := defenderFielding("rival", 900, strongRival)
	rival.Opponent.Banners = banners
	ladder := fakeLadder{"rival": rival}
	offer, err := retryOf(t, raw, server, true, ladder, ruleNow)
	if err != nil {
		t.Fatal(err)
	}
	if !offer.Match.Chosen || offer.Match.Side != battle.AnyEventSide || offer.Match.Player != "rival" {
		t.Fatalf("offered %+v", offer.Match)
	}
	request.Duel, request.Match, request.Enemy = "", offer.Match.ID, sideOnTheWire(t, *offer.Rival)
	request.Squad = squadFrom(t, asMap(t, raw), recruits)
	server.PvpEvent.Banners = banners + 1
	if _, _, err := startMatched(t, raw, server, ladder, request, seed, ruleNow); err != nil {
		t.Fatalf("battle_start: %v", err)
	}
	pending := server.Battle
	if !pending.FromLeaderboard || pending.Retry != 1 || pending.Replay.Changer == nil ||
		pending.BannerPct != pvpBannerPct(&c.Pvp.Events, banners+1, banners) {
		t.Errorf("pending battle %+v", pending)
	}
}
