package economy

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

func completeNexusRun(t *testing.T, run map[string]any, event int) {
	t.Helper()
	steps := len(mustCatalog(t).Nexus[event].Difficulties[0].Nodes)
	run["committed"] = true
	run["event_index"] = event
	run["difficulty_index"] = 0
	run["current_node_step"] = steps
	run["nodes"].([]any)[steps-1].(map[string]any)["wins"] = 1
}

func TestAFactionDailyAwardHandsOutOnlyHeroesOfItsFaction(t *testing.T) {
	c := mustCatalog(t)
	monday := -1
	for index, event := range c.Nexus {
		if event.ID == "DailyMonday" {
			monday = index
		}
	}
	if monday < 0 || c.Nexus[monday].RewardFactions != catalog.FactionRed {
		t.Fatalf("DailyMonday is event %d, want a Red faction daily", monday)
	}
	raw := gameProfile(t, func(doc map[string]any) {
		run := section(doc, "nexus", "run")
		completeNexusRun(t, run, monday)
		units := make([]any, catalog.RarityMythic+1)
		for rarity := range units {
			units[rarity] = 0
		}
		for rarity := catalog.RarityCommon; rarity <= catalog.RarityLegendary; rarity++ {
			units[rarity] = 1
		}
		run["escrow_units"] = units
	})
	for seed := uint32(1); seed <= 20; seed++ {
		server := &profile.ServerState{StoreRNG: seed}
		_, result, err := ActWith(c, raw, server, ActionNexusAward, nil, ruleNow, Env{Luck: steadyLuck})
		if err != nil {
			t.Fatalf("seed %d: nexus_award: %v", seed, err)
		}
		if len(result.Granted.Heroes) != int(catalog.RarityLegendary-catalog.RarityCommon+1) {
			t.Fatalf("seed %d: granted %v, want one hero per rarity", seed, result.Granted.Heroes)
		}
		for _, granted := range result.Granted.Heroes {
			if hero, _ := c.Hero(granted.ID); hero.Factions&catalog.FactionRed == 0 {
				t.Errorf("seed %d: the Red daily handed out %s of factions %b", seed, hero.ID, hero.Factions)
			}
		}
	}
}

func TestTheWispDailyAwardHandsOutOnlyWispsLegendaryIncluded(t *testing.T) {
	c := mustCatalog(t)
	saturday := -1
	for index, event := range c.Nexus {
		if event.ID == "DailySaturday" {
			saturday = index
		}
	}
	if saturday < 0 || !c.Nexus[saturday].RewardsWisps {
		t.Fatalf("DailySaturday is event %d, want a wisp daily", saturday)
	}
	raw := gameProfile(t, func(doc map[string]any) {
		run := section(doc, "nexus", "run")
		completeNexusRun(t, run, saturday)
		units := make([]any, catalog.RarityMythic+1)
		for rarity := range units {
			units[rarity] = 0
		}
		for rarity := catalog.RarityCommon; rarity <= catalog.RarityLegendary; rarity++ {
			units[rarity] = 1
		}
		run["escrow_units"] = units
	})
	for seed := uint32(1); seed <= 20; seed++ {
		server := &profile.ServerState{StoreRNG: seed}
		_, result, err := ActWith(c, raw, server, ActionNexusAward, nil, ruleNow, Env{Luck: steadyLuck})
		if err != nil {
			t.Fatalf("seed %d: nexus_award: %v", seed, err)
		}
		if len(result.Granted.Heroes) != int(catalog.RarityLegendary-catalog.RarityCommon+1) {
			t.Fatalf("seed %d: granted %v, want one wisp per rarity", seed, result.Granted.Heroes)
		}
		for n, granted := range result.Granted.Heroes {
			hero, _ := c.Hero(granted.ID)
			shown := catalog.RarityCommon + catalog.Rarity(n)
			if !slices.Contains(hero.Groups, "Wisp") || hero.Rarity != shown {
				t.Errorf("seed %d: the Wisp daily handed out %s shown at %d, want a wisp shown at %d", seed,
					hero.ID, hero.Rarity, shown)
			}
		}
	}
}

func TestTheBanishedPlaneAwardHandsOutOnlyItsListedHeroes(t *testing.T) {
	c := mustCatalog(t)
	plane := nexusEventNamed(t, "BanishedPlane")
	listed := c.Nexus[plane].RewardHeroes
	raw := gameProfile(t, func(doc map[string]any) {
		run := section(doc, "nexus", "run")
		completeNexusRun(t, run, plane)
		units := make([]any, catalog.RarityMythic+1)
		for rarity := range units {
			units[rarity] = 0
		}
		for rarity := catalog.RarityCommon; rarity <= catalog.RarityLegendary; rarity++ {
			units[rarity] = 1
		}
		run["escrow_units"] = units
	})
	for seed := uint32(1); seed <= 20; seed++ {
		server := &profile.ServerState{StoreRNG: seed}
		_, result, err := ActWith(c, raw, server, ActionNexusAward, nil, ruleNow, Env{Luck: steadyLuck})
		if err != nil {
			t.Fatalf("seed %d: nexus_award: %v", seed, err)
		}
		if len(result.Granted.Heroes) != int(catalog.RarityLegendary-catalog.RarityCommon+1) {
			t.Fatalf("seed %d: granted %v, want one hero per rarity", seed, result.Granted.Heroes)
		}
		for n, granted := range result.Granted.Heroes {
			index := slices.IndexFunc(listed, func(hero int) bool { return c.Heroes[hero].ID == granted.ID })
			if shown := catalog.RarityCommon + catalog.Rarity(n); index < 0 || c.Heroes[listed[index]].Rarity != shown {
				t.Errorf("seed %d: the Banished Plane handed out %s for a rarity %d roll", seed, granted.ID, shown)
			}
		}
	}
}

func TestANexusAwardHandsOutHeroesAtTheRarityTheyPlayAt(t *testing.T) {
	c := mustCatalog(t)
	escrowed := []catalog.Rarity{
		catalog.RarityCommon, catalog.RarityUncommon, catalog.RarityRare, catalog.RarityEpic, catalog.RarityLegendary,
	}
	handedOut := []catalog.Rarity{
		catalog.RarityCommon, catalog.RarityUncommon, catalog.RarityRare, catalog.RarityEpic, catalog.RarityEpic,
	}
	raw := gameProfile(t, func(doc map[string]any) {
		run := section(doc, "nexus", "run")
		completeNexusRun(t, run, rotatingNexusEvent(t))
		units := make([]any, catalog.RarityMythic+1)
		for rarity := range units {
			units[rarity] = 0
		}
		for _, rarity := range escrowed {
			units[rarity] = units[rarity].(int) + 1
		}
		run["escrow_units"] = units
	})
	for seed := uint32(1); seed <= 20; seed++ {
		server := &profile.ServerState{StoreRNG: seed}
		_, result, err := ActWith(c, raw, server, ActionNexusAward, nil, ruleNow, Env{Luck: steadyLuck})
		if err != nil {
			t.Fatalf("seed %d: nexus_award: %v", seed, err)
		}
		if len(result.Granted.Heroes) != len(escrowed) {
			t.Fatalf("seed %d: granted %v, want %d heroes", seed, result.Granted.Heroes, len(escrowed))
		}
		for n, granted := range result.Granted.Heroes {
			hero, _ := c.Hero(granted.ID)
			if hero.Rarity != handedOut[n] {
				t.Errorf("seed %d: a rarity %d roll handed out %s, which plays at %d, want %d", seed, escrowed[n],
					hero.ID, hero.Rarity, handedOut[n])
			}
		}
	}
}

func nexusEventNamed(t *testing.T, id string) int {
	t.Helper()
	for index, event := range mustCatalog(t).Nexus {
		if event.ID == id {
			return index
		}
	}
	t.Fatalf("no Nexus event %s", id)
	return 0
}

func TestAWeekdayNexusEventIsHeldWhereverThatDayIsToday(t *testing.T) {
	c := mustCatalog(t)
	wednesday := time.Date(2030, time.March, 13, 0, 0, 0, 0, time.UTC)
	for _, check := range []struct {
		at   time.Duration
		held []string
	}{
		{11*time.Hour + 59*time.Minute, []string{"DailyTuesday", "DailyWednesday", "DailyThursday"}},
		{12 * time.Hour, []string{"DailyWednesday", "DailyThursday"}},
		{9*time.Hour + 59*time.Minute, []string{"DailyTuesday", "DailyWednesday"}},
	} {
		var held []string
		for index := range c.Nexus {
			if event := &c.Nexus[index]; event.Weekly && heldTodaySomewhere(event, wednesday.Add(check.at)) {
				held = append(held, event.ID)
			}
		}
		if !slices.Equal(held, check.held) {
			t.Errorf("Wednesday %v UTC holds %v, want %v", check.at, held, check.held)
		}
	}
}

func startNexusEvent(t *testing.T, event int, edit func(nexus map[string]any)) error {
	t.Helper()
	c := mustCatalog(t)
	raw, squad := veteranProfile(t)
	doc := asMap(t, raw)
	section(doc, "account")["energy"] = 99
	section(doc, "nexus", "run")["event_index"] = event
	if edit != nil {
		edit(section(doc, "nexus"))
	}
	difficulty := &c.Nexus[event].Difficulties[0]
	enemy, changer, err := nexusEnemy(c, &c.Nexus[event], difficulty, runInitialStep)
	if err != nil {
		t.Fatal(err)
	}
	request := BattleStartRequest{Mode: BattleNexus, Step: runInitialStep, Squad: squad, Enemy: enemy, Changer: changer}
	_, _, err = startBattle(t, reencode(t, doc), &profile.ServerState{StoreRNG: 3}, request, 1)
	return err
}

func unlockedAt(event int, at time.Time) func(nexus map[string]any) {
	return func(nexus map[string]any) {
		unlocked := make([]any, catalog.NexusMaxEvents)
		for index := range unlocked {
			unlocked[index] = 0
		}
		unlocked[event] = at.Unix()
		section(nexus, "events")["unlocked_at"] = unlocked
	}
}

func committed(nexus map[string]any) {
	section(nexus, "run")["committed"] = true
}

func TestANexusRunStartsOnlyWhereTheClientOffersIt(t *testing.T) {
	c := mustCatalog(t)
	outOfRotation := -1
	for index := range c.Nexus {
		if c.Nexus[index].Rotates() && !c.NexusRotationShows(index, ruleNow) &&
			!c.NexusRotationShows(index, ruleNow.Add(-nexusWindowGrace)) {
			outOfRotation = index
			break
		}
	}
	giants := nexusEventNamed(t, "Giants2302")
	window := c.Nexus[giants].UnlockDuration
	for _, check := range []struct {
		name  string
		event int
		edit  func(nexus map[string]any)
		open  bool
	}{
		{"the event in rotation", rotatingNexusEvent(t), nil, true},
		{"an event out of rotation", outOfRotation, nil, false},
		{"a run kept after its event rotated out", outOfRotation, committed, true},
		{"the daily of a weekday that is today somewhere", nexusEventNamed(t, "DailySunday"), nil, true},
		{"the daily of a weekday that is today nowhere", nexusEventNamed(t, "DailyMonday"), nil, false},
		{"a run kept past its weekday", nexusEventNamed(t, "DailyMonday"), committed, false},
		{"a key event never unlocked", giants, nil, false},
		{"a key event inside its unlock window", giants, unlockedAt(giants, ruleNow.Add(-window/2)), true},
		{"a key event past its unlock window", giants, unlockedAt(giants, ruleNow.Add(-2*window)), false},
		{"a run kept past its unlock window", giants, func(nexus map[string]any) {
			unlockedAt(giants, ruleNow.Add(-2*window))(nexus)
			committed(nexus)
		}, false},
	} {
		err := startNexusEvent(t, check.event, check.edit)
		if check.open && err != nil {
			t.Errorf("%s (%s): %v", check.name, c.Nexus[check.event].ID, err)
		}
		if !check.open && refusalCode(err) != Unavailable {
			t.Errorf("%s (%s) started: %v", check.name, c.Nexus[check.event].ID, err)
		}
	}
}

func startedNexusBattle(t *testing.T) (map[string]any, *profile.ServerState, BattleRequest) {
	t.Helper()
	raw := gameProfile(t, func(doc map[string]any) { section(doc, "account")["energy"] = 99 })
	server := &profile.ServerState{StoreRNG: 3}
	request := squadFor(nexusStart(t, runInitialStep), true)
	seed, outcome := seedFor(t, request, true)
	started, start, err := startBattle(t, raw, server, request, seed)
	if err != nil {
		t.Fatal(err)
	}
	claim := BattleRequest{BattleID: start.BattleID, Won: true, CritGold: battle.CritGoldFor(outcome.Crits)}
	return asMap(t, started), server, claim
}

func TestAStaleNexusStartKeepsTheWinItSettled(t *testing.T) {
	started, server, _ := startedNexusBattle(t)
	stale := squadFor(nexusStart(t, runInitialStep), true)
	moved, result, err := startBattle(t, reencode(t, started), server, stale, 1)
	if refusalCode(err) != Unavailable || !CommittedRefusal(err) || result.Settled == nil || !result.Settled.Won {
		t.Fatalf("result = %+v, %v", result, err)
	}
	doc := asMap(t, moved)
	if run := section(doc, "nexus", "run"); server.Battle != nil || run["current_node_step"] != float64(2) ||
		run["escrow_gold"] != float64(result.Settled.Gold) {
		t.Fatalf("battle = %+v run = %v", server.Battle, run)
	}
	next := nexusStart(t, 2)
	next.Squad = squadOf(t, doc)
	if _, _, err := startBattle(t, moved, server, next, 1); err != nil {
		t.Errorf("the next step: %v", err)
	}
}

func TestANexusStartRefusedForAnUnreportedLossAsksForTheRevive(t *testing.T) {
	raw := gameProfile(t, func(doc map[string]any) { section(doc, "account")["energy"] = 99 })
	server := &profile.ServerState{StoreRNG: 3}
	request := squadFor(nexusStart(t, runInitialStep), false)
	seed, _ := seedFor(t, request, false)
	started, _, err := startBattle(t, raw, server, request, seed)
	if err != nil {
		t.Fatal(err)
	}
	lost, result, err := startBattle(t, started, server, request, seed)
	if refusalCode(err) != Unavailable || !CommittedRefusal(err) || result.Settled == nil || result.Settled.Won {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if doc := asMap(t, lost); section(doc, "nexus", "run")["reset"] != true || number(t, doc, "nexus", "potions") != 2 {
		t.Fatalf("nexus = %v", doc["nexus"])
	}
	request.Revive = true
	if _, _, err := startBattle(t, lost, server, request, seed); err != nil {
		t.Errorf("reviving after the settled loss: %v", err)
	}
}

func TestANexusResetPaysTheUnreportedWinBeforeItEndsTheRun(t *testing.T) {
	started, server, claim := startedNexusBattle(t)
	xp := number(t, started, "account", "experience")
	reset, result := mustAct(t, reencode(t, started), server, ActionNexusReset, "{}")
	if server.Battle != nil {
		t.Fatalf("battle %d is still pending after the reset", server.Battle.ID)
	}
	if result.Settled == nil || !result.Settled.Won || result.Settled.XP == 0 ||
		number(t, reset, "account", "experience") != xp+float64(result.Settled.XP) {
		t.Errorf("settled = %+v account = %v", result.Settled, reset["account"])
	}
	if run := section(reset, "nexus", "run"); run["committed"] != false || run["escrow_gold"] != float64(0) ||
		run["current_node_step"] != float64(runInitialStep) {
		t.Errorf("run = %v", run)
	}
	if _, _, err := finishBattle(t, reencode(t, reset), server, claim); refusalCode(err) != Unavailable {
		t.Fatalf("finishing the battle the reset settled: %v", err)
	}
}

func TestANexusAwardCountsTheUnreportedWinOfTheLastStep(t *testing.T) {
	event := rotatingNexusEvent(t)
	last := len(mustCatalog(t).Nexus[event].Difficulties[0].Nodes)
	raw, squad := veteranProfile(t)
	doc := asMap(t, raw)
	run := section(doc, "nexus", "run")
	completeNexusRun(t, run, event)
	run["nodes"].([]any)[last-1].(map[string]any)["wins"] = 0
	server := &profile.ServerState{StoreRNG: 3}
	request := nexusStart(t, last)
	request.Squad = squad
	seed, _ := seedFor(t, request, true)
	started, _, err := startBattle(t, reencode(t, doc), server, request, seed)
	if err != nil {
		t.Fatal(err)
	}
	gold := number(t, asMap(t, started), "account", "gold")
	awarded, result := mustAct(t, started, server, ActionNexusAward, "{}")
	if result.Settled == nil || !result.Settled.Won || result.Gold != result.Settled.Gold ||
		number(t, awarded, "account", "gold") != gold+float64(result.Gold) {
		t.Errorf("result = %+v settled = %+v account = %v", result, result.Settled, awarded["account"])
	}
	if server.Battle != nil || section(awarded, "nexus", "run")["committed"] != false {
		t.Errorf("battle = %+v run = %v", server.Battle, section(awarded, "nexus", "run"))
	}
}

func TestANexusAwardBeforeTheRunIsCompleteLeavesTheUnreportedBattlePending(t *testing.T) {
	started, server, _ := startedNexusBattle(t)
	_, _, err := act(t, reencode(t, started), server, ActionNexusAward, "{}")
	if refusalCode(err) != Unavailable || CommittedRefusal(err) {
		t.Errorf("awarded a run after its first step: %v", err)
	}
}

func TestANexusUnlockLeavesTheUnreportedBattleToTheNextStart(t *testing.T) {
	started, server, _ := startedNexusBattle(t)
	section(started, "nexus")["keys"] = []any{0, 0, 0, 1}
	body := fmt.Sprintf(`{"event":%d}`, nexusEventNamed(t, "SecretCowLevel"))
	unlocked, _ := mustAct(t, reencode(t, started), server, ActionNexusUnlock, body)
	if server.Battle == nil {
		t.Fatal("the unlock dropped the battle in progress")
	}
	stale := squadFor(nexusStart(t, runInitialStep), true)
	_, result, err := startBattle(t, reencode(t, unlocked), server, stale, 1)
	if !CommittedRefusal(err) || result.Settled == nil || !result.Settled.Won || result.Settled.RunStep != 2 {
		t.Errorf("settled = %+v, %v", result.Settled, err)
	}
}

func TestANexusBattleSettlesOnlyIntoACommittedRun(t *testing.T) {
	started, server, claim := startedNexusBattle(t)
	section(started, "nexus", "run")["committed"] = false
	finished, _, err := finishBattle(t, reencode(t, started), server, claim)
	if err != nil {
		t.Fatal(err)
	}
	run := section(asMap(t, finished), "nexus", "run")
	if run["current_node_step"] != float64(runInitialStep) || run["escrow_gold"] != float64(0) {
		t.Errorf("a battle settled into an uncommitted run: step %v escrow gold %v", run["current_node_step"],
			run["escrow_gold"])
	}
}

func TestAKeyedNexusEventUnlocksAgainOnlyOnceItsRunsAreSpent(t *testing.T) {
	cows := nexusEventNamed(t, "SecretCowLevel")
	raw := gameProfile(t, func(doc map[string]any) { section(doc, "nexus")["keys"] = []any{0, 0, 0, 2} })
	server := &profile.ServerState{}
	body := fmt.Sprintf(`{"event":%d}`, cows)
	unlocked, _ := mustAct(t, raw, server, ActionNexusUnlock, body)
	if _, _, err := act(t, reencode(t, unlocked), server, ActionNexusUnlock, body); refusalCode(err) != Unavailable {
		t.Fatalf("a second unlock with a run left: %v", err)
	}
	if keys := section(unlocked, "nexus")["keys"].([]any); keys[3] != float64(1) {
		t.Errorf("keys = %v, want one purple key left", keys)
	}
	section(unlocked, "nexus", "events")["remaining_runs"].([]any)[cows] = 0
	if _, _, err := act(t, reencode(t, unlocked), server, ActionNexusUnlock, body); err != nil {
		t.Errorf("unlocking again once the run is spent: %v", err)
	}
}
