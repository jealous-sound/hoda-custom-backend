package economy

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	knownStoredState  = uint32(908718843)
	luckDrawsCompared = 8
)

func steadyLuck() (uint32, error) {
	return 0, nil
}

func Act(c *catalog.Catalog, raw json.RawMessage, server *profile.ServerState, action string, body []byte,
	now time.Time,
) (json.RawMessage, BattleResult, error) {
	return ActWith(c, raw, server, action, body, now, Env{Luck: steadyLuck})
}

func Purchase(
	c *catalog.Catalog, raw json.RawMessage, server *profile.ServerState, request PurchaseRequest, now time.Time,
) (json.RawMessage, Granted, error) {
	return PurchaseWith(c, raw, server, request, now, steadyLuck)
}

func grantedIDs(granted Granted) []string {
	ids := make([]string, len(granted.Heroes))
	for i, hero := range granted.Heroes {
		ids[i] = hero.ID
	}
	return ids
}

func distinctRolls(t *testing.T, roll func(luck SeedSource) []string) int {
	t.Helper()
	if first, again := roll(fixedSeed(1)), roll(fixedSeed(1)); !slices.Equal(first, again) {
		t.Fatalf("the same fresh bits rolled %v and then %v", first, again)
	}
	var seen [][]string
	for draw := uint32(1); draw <= luckDrawsCompared; draw++ {
		heroes := roll(fixedSeed(draw * 0x9E3779B1))
		if !slices.ContainsFunc(seen, func(earlier []string) bool { return slices.Equal(earlier, heroes) }) {
			seen = append(seen, heroes)
		}
	}
	return len(seen)
}

func TestFreshLuckNotTheStoredStateDecidesAPack(t *testing.T) {
	c := mustCatalog(t)
	raw := fixture{gold: 100_000, gems: 1000}.profile(t)
	request := PurchaseRequest{Pack: "training", Currency: catalog.CurrencyGold, Price: 300}
	distinct := distinctRolls(t, func(luck SeedSource) []string {
		_, granted, err := PurchaseWith(c, raw, &profile.ServerState{StoreRNG: knownStoredState}, request, springDay,
			luck)
		if err != nil {
			t.Fatal(err)
		}
		return grantedIDs(granted)
	})
	if distinct < 2 {
		t.Fatalf("%d fresh draws on one stored state opened the same pack every time", luckDrawsCompared)
	}
}

func TestFreshLuckNotTheStoredStateDecidesAnAction(t *testing.T) {
	c := mustCatalog(t)
	raw := gameProfile(t, func(doc map[string]any) {
		run := section(doc, "nexus", "run")
		run["committed"] = true
		run["event_index"] = 0
		units := make([]any, catalog.RarityMythic+1)
		for rarity := range units {
			units[rarity] = 0
		}
		for rarity := catalog.RarityCommon; rarity <= catalog.RarityLegendary; rarity++ {
			units[rarity] = 1
		}
		run["escrow_units"] = units
	})
	distinct := distinctRolls(t, func(luck SeedSource) []string {
		_, result, err := ActWith(c, raw, &profile.ServerState{StoreRNG: knownStoredState}, ActionNexusAward, nil,
			ruleNow, Env{Luck: luck})
		if err != nil {
			t.Fatal(err)
		}
		return grantedIDs(result.Granted)
	})
	if distinct < 2 {
		t.Fatalf("%d fresh draws on one stored state awarded the same Nexus heroes every time", luckDrawsCompared)
	}
}

func TestAnEntryPointWithoutInjectedLuckDrawsItFresh(t *testing.T) {
	c := mustCatalog(t)
	raw := fixture{gold: 100_000}.profile(t)
	request := PurchaseRequest{Pack: "training", Currency: catalog.CurrencyGold, Price: 300}
	states := map[uint32]bool{}
	for range luckDrawsCompared {
		server := &profile.ServerState{StoreRNG: knownStoredState}
		if _, _, err := PurchaseWith(c, raw, server, request, springDay, nil); err != nil {
			t.Fatal(err)
		}
		states[server.StoreRNG] = true
	}
	if len(states) < 2 {
		t.Fatalf("%d purchases from one stored state without injected luck all left state %v", luckDrawsCompared,
			states)
	}
}
