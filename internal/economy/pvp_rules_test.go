package economy

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const ruleEventSearchCycles = 200

func ruleEventTime(t *testing.T, wanted func(cycle int64) bool) (time.Time, int64) {
	t.Helper()
	c := mustCatalog(t)
	start := c.Battle.PvpEventCycle(ruleNow.Unix())
	for cycle := start; cycle < start+ruleEventSearchCycles; cycle++ {
		if wanted(cycle) {
			return time.Unix(c.Pvp.Events.CycleStart(cycle)+60, 0), cycle
		}
	}
	t.Fatal("no such event comes up")
	return time.Time{}, 0
}

func violationKind(err error) string {
	var v *battle.SquadViolation
	if errors.As(err, &v) {
		return v.Kind
	}
	return ""
}

func matchAt(t *testing.T, raw []byte, server *profile.ServerState, request PvpMatchRequest, at time.Time) (
	profile.PvpMatch, error,
) {
	t.Helper()
	_, result, err := ActWith(mustCatalog(t), raw, server, ActionPvpMatch, encodeBody(t, request), at,
		Env{Luck: steadyLuck, Seeds: fixedSeed(7)})
	if err != nil {
		return profile.PvpMatch{}, err
	}
	return *result.Match, nil
}

func startAt(t *testing.T, raw []byte, server *profile.ServerState, request BattleStartRequest, at time.Time) (
	BattleResult, error,
) {
	t.Helper()
	_, result, err := ActWith(mustCatalog(t), raw, server, ActionBattleStart, encodeBody(t, request), at,
		Env{Luck: steadyLuck, Seeds: fixedSeed(1)})
	return result, err
}

func TestARuleEventRefusesASquadThatBreaksItsRuleAndFightsALegalOne(t *testing.T) {
	c := mustCatalog(t)
	mageOnly := fixtureSquad()
	mageOnly.Units = mageOnly.Units[:1]
	at, _ := ruleEventTime(t, func(cycle int64) bool {
		return violationKind(c.Battle.CheckPvpEventSquad(cycle, 0, fixtureSquad())) == battle.ViolationRarity &&
			c.Battle.CheckPvpEventSquad(cycle, 0, mageOnly) == nil
	})
	raw := gameProfile(t, nil)
	server := &profile.ServerState{}
	match, err := matchAt(t, raw, server, PvpMatchRequest{Event: true}, at)
	if err != nil {
		t.Fatal(err)
	}
	request := pvpStartFor(t, match)
	if _, err := startAt(t, raw, server, request, at); refusalCode(err) != SquadNotAllowed {
		t.Fatalf("a legendary in a rarity-capped event: %v", err)
	}
	if server.Battle != nil || server.PvpMatch == nil || server.PvpMatch.ID != match.ID {
		t.Fatalf("the refusal used up the match: battle %+v, match %+v", server.Battle, server.PvpMatch)
	}
	request.Squad = mageOnly
	start, err := startAt(t, raw, server, request, at)
	if err != nil || start.BattleID == 0 {
		t.Fatalf("a legal squad: %+v, %v", start, err)
	}
}

func TestARuleEventLeavesLadderBattlesAlone(t *testing.T) {
	c := mustCatalog(t)
	at, _ := ruleEventTime(t, func(cycle int64) bool {
		return violationKind(c.Battle.CheckPvpEventSquad(cycle, 0, fixtureSquad())) != ""
	})
	raw := gameProfile(t, nil)
	server := &profile.ServerState{}
	match, err := matchAt(t, raw, server, PvpMatchRequest{}, at)
	if err != nil {
		t.Fatal(err)
	}
	if start, err := startAt(t, raw, server, pvpStartFor(t, match), at); err != nil || start.BattleID == 0 {
		t.Fatalf("a ladder battle during a rule event: %+v, %v", start, err)
	}
}

func TestFactionWarsMatchesYourSideAgainstAnother(t *testing.T) {
	c := mustCatalog(t)
	at, cycle := ruleEventTime(t, func(cycle int64) bool { return c.Battle.PvpEventSides(cycle) > 1 })
	sides := c.Battle.PvpEventSides(cycle)
	mine := -1
	for side := 0; side < sides && mine < 0; side++ {
		if c.Battle.CheckPvpEventSquad(cycle, side, fixtureSquad()) == nil {
			mine = side
		}
	}
	if mine < 0 {
		t.Fatal("the fixture squad fits no side")
	}
	raw := gameProfile(t, nil)
	for _, bad := range []PvpMatchRequest{{Event: true, Side: sides}, {Event: true, Side: -1}, {Side: 1}} {
		if _, err := matchAt(t, raw, &profile.ServerState{}, bad, at); refusalCode(err) != Unavailable {
			t.Errorf("match %+v: %v", bad, err)
		}
	}

	server := &profile.ServerState{}
	match, err := matchAt(t, raw, server, PvpMatchRequest{Event: true, Side: mine}, at)
	if err != nil || match.Side != mine {
		t.Fatalf("match %+v, %v", match, err)
	}
	enemy, err := c.Battle.PvpRoster(battle.PvpOpponent{Bot: match.Bot, Squad: match.Squad, Level: match.Level,
		Trophies: match.Trophies, Seed: match.Seed})
	if err != nil {
		t.Fatal(err)
	}
	if violationKind(c.Battle.CheckPvpEventSquad(cycle, mine, enemy)) != battle.ViolationSide {
		t.Fatalf("the opponent squad fits the player's own side %d", mine)
	}
	if start, err := startAt(t, raw, server, pvpStartFor(t, match), at); err != nil || start.BattleID == 0 {
		t.Fatalf("a squad on its matched side: %+v, %v", start, err)
	}

	other := (mine + 1) % sides
	server = &profile.ServerState{}
	match, err = matchAt(t, raw, server, PvpMatchRequest{Event: true, Side: other}, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := startAt(t, raw, server, pvpStartFor(t, match), at); refusalCode(err) != SquadNotAllowed {
		t.Fatalf("a squad fighting a match made for another side: %v", err)
	}
}

func eventDuelAt(t *testing.T, raw []byte, server *profile.ServerState, squad battle.Side, at time.Time) error {
	t.Helper()
	c := mustCatalog(t)
	opponent := duelOpponent(t, grownDefender(t))
	request := BattleStartRequest{
		Mode: BattlePvp, Duel: opponent.ID, Event: true, Squad: squad, Enemy: sideOnTheWire(t, opponent),
		Changer: c.Battle.PvpEventChanger(c.Battle.PvpEventCycle(at.Unix())), Opponent: PvpOpponentRequest{Seed: 5},
	}
	duels := fixedDuels{match: DuelMatch{Name: "Rival", Level: 7, Trophies: 900}, squad: opponent}
	_, _, err := ActWith(c, raw, server, ActionBattleStart, encodeBody(t, request), at,
		Env{Luck: steadyLuck, Duels: duels, Seeds: fixedSeed(duelSeed)})
	return err
}

func sidesFitting(c *catalog.Catalog, cycle int64, squad battle.Side) []int {
	var sides []int
	for side := range c.Battle.PvpEventSides(cycle) {
		if c.Battle.CheckPvpEventSquad(cycle, side, squad) == nil {
			sides = append(sides, side)
		}
	}
	return sides
}

func heroOfAnotherSide(t *testing.T, cycle int64, side []int) catalog.Hero {
	t.Helper()
	c := mustCatalog(t)
	for _, hero := range c.Heroes {
		alone := battle.Side{Units: []battle.Unit{{Slot: 1, InstanceID: 2, ID: hero.ID, Tier: hero.InitialTier,
			Level: 1, Gear: emptyGear()}}, Runes: []string{}}
		fits := sidesFitting(c, cycle, alone)
		if hero.Obtainable && len(fits) > 0 && !slices.ContainsFunc(fits, func(s int) bool {
			return slices.Contains(side, s)
		}) {
			return hero
		}
	}
	t.Fatalf("every hero shares a side with %v in event %d", side, cycle)
	return catalog.Hero{}
}

func TestAnEventDuelMeetsTheEventsSquadRule(t *testing.T) {
	c := mustCatalog(t)
	mageOnly := fixtureSquad()
	mageOnly.Units = mageOnly.Units[:1]
	at, _ := ruleEventTime(t, func(cycle int64) bool {
		return violationKind(c.Battle.CheckPvpEventSquad(cycle, battle.AnyEventSide, fixtureSquad())) ==
			battle.ViolationRarity && c.Battle.CheckPvpEventSquad(cycle, battle.AnyEventSide, mageOnly) == nil
	})
	raw := gameProfile(t, nil)
	server := &profile.ServerState{}
	if err := eventDuelAt(t, raw, server, fixtureSquad(), at); refusalCode(err) != SquadNotAllowed {
		t.Fatalf("an event duel with a legendary in a rarity-capped event: %v", err)
	}
	if server.Battle != nil {
		t.Fatalf("the refused duel started battle %+v", server.Battle)
	}
	if err := eventDuelAt(t, raw, server, mageOnly, at); err != nil {
		t.Fatalf("an event duel with a legal squad: %v", err)
	}
}

func TestAnEventDuelInAFactionWarFieldsOneWholeSide(t *testing.T) {
	c := mustCatalog(t)
	at, cycle := ruleEventTime(t, func(cycle int64) bool { return c.Battle.PvpEventSides(cycle) > 1 })
	mageOnly := fixtureSquad()
	mageOnly.Units = mageOnly.Units[:1]
	mageSides := sidesFitting(c, cycle, mageOnly)
	if len(mageSides) == 0 || len(mageSides) == c.Battle.PvpEventSides(cycle) {
		t.Fatalf("the mage fits sides %v of event %d", mageSides, cycle)
	}
	stranger := heroOfAnotherSide(t, cycle, mageSides)
	raw := gameProfile(t, func(doc map[string]any) {
		second := section(doc, "roster")["additions"].([]any)[1].(map[string]any)
		second["id"], second["tier"] = stranger.ID, stranger.InitialTier
	})
	mixed := squadFrom(t, asMap(t, raw), fixtureSquad())
	mixed.Units[1].ID = stranger.ID
	err := eventDuelAt(t, raw, &profile.ServerState{}, mixed, at)
	if refusalCode(err) != SquadNotAllowed || !strings.Contains(err.Error(), battle.ViolationSide) {
		t.Fatalf("an event duel fielding %s beside a hero of side %v: %v", stranger.ID, mageSides, err)
	}

	server := &profile.ServerState{}
	otherSide := 0
	for side := range c.Battle.PvpEventSides(cycle) {
		if !slices.Contains(mageSides, side) {
			otherSide = side
		}
	}
	if _, err := matchAt(t, raw, server, PvpMatchRequest{Event: true, Side: otherSide}, at); err != nil {
		t.Fatal(err)
	}
	if err := eventDuelAt(t, raw, server, mageOnly, at); err != nil {
		t.Fatalf("an event duel judged by the side of an unrelated match: %v", err)
	}
}
