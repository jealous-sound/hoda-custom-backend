package economy

import (
	"slices"
	"testing"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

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
		run["committed"] = true
		run["event_index"] = monday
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
		run["committed"] = true
		run["event_index"] = saturday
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
			if !slices.Contains(hero.Groups, "Wisp") || hero.OriginalRarity != shown {
				t.Errorf("seed %d: the Wisp daily handed out %s shown at %d, want a wisp shown at %d", seed,
					hero.ID, hero.OriginalRarity, shown)
			}
		}
	}
}

func TestANexusAwardHandsOutHeroesAtTheRarityTheyAreShownAt(t *testing.T) {
	c := mustCatalog(t)
	escrowed := []catalog.Rarity{
		catalog.RarityCommon, catalog.RarityEpic, catalog.RarityLegendary, catalog.RarityLegendary,
		catalog.RarityLegendary,
	}
	raw := gameProfile(t, func(doc map[string]any) {
		run := section(doc, "nexus", "run")
		run["committed"] = true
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
			if hero.OriginalRarity != escrowed[n] || hero.Rarity >= catalog.RarityLegendary {
				t.Errorf("seed %d: %s plays at %d and is shown at %d, want shown at %d below Legendary", seed,
					hero.ID, hero.Rarity, hero.OriginalRarity, escrowed[n])
			}
		}
	}
}
