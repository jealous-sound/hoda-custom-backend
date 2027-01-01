package economy

import (
	"fmt"
	"slices"
	"testing"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

func escrowOf(counts map[int]int) []any {
	escrow := make([]any, catalog.RarityMythic+1)
	for rarity := range escrow {
		escrow[rarity] = counts[rarity]
	}
	return escrow
}

func TestTheFridayDailyAwardHandsOutTheEscrowedRunesAndGear(t *testing.T) {
	c := mustCatalog(t)
	friday := nexusEventNamed(t, "DailyFriday")
	raw := gameProfile(t, func(doc map[string]any) {
		run := section(doc, "nexus", "run")
		completeNexusRun(t, run, friday)
		run["escrow_runes"] = escrowOf(map[int]int{3: 1, 5: 2})
		run["escrow_gear"] = escrowOf(map[int]int{2: 1, 4: 1})
	})
	families := map[string]bool{}
	for seed := uint32(1); seed <= 40; seed++ {
		server := &profile.ServerState{StoreRNG: seed}
		next, result, err := ActWith(c, raw, server, ActionNexusAward, nil, ruleNow, Env{Luck: steadyLuck})
		if err != nil {
			t.Fatalf("seed %d: nexus_award: %v", seed, err)
		}
		var runeRarities, gearRarities []int
		for _, id := range result.Granted.Runes {
			for _, rune := range c.Runes {
				if rune.ID == id {
					runeRarities = append(runeRarities, rune.Rarity)
					families[rune.Family] = true
				}
			}
		}
		for _, id := range result.Granted.Gear {
			index, _ := c.GearIndex(id)
			gearRarities = append(gearRarities, c.Gear[index].Rarity)
		}
		if !slices.Equal(runeRarities, []int{3, 5, 5}) || !slices.Equal(gearRarities, []int{2, 4}) ||
			len(result.Granted.Heroes) != 0 {
			t.Fatalf("seed %d: granted runes of %v, gear of %v and %d heroes", seed, runeRarities, gearRarities,
				len(result.Granted.Heroes))
		}
		run := section(asMap(t, next), "nexus", "run")
		if empty := fmt.Sprint(escrowOf(nil)); fmt.Sprint(run["escrow_runes"]) != empty ||
			fmt.Sprint(run["escrow_gear"]) != empty {
			t.Fatalf("seed %d: the next run starts with %v and %v", seed, run["escrow_runes"], run["escrow_gear"])
		}
	}
	for family := range families {
		if !slices.Contains(c.Nexus[friday].RewardRuneFamilies, family) {
			t.Errorf("the Friday daily handed out a %s", family)
		}
	}
	if !families["rune-greed"] {
		t.Error("no seed handed out a Greed rune")
	}
}

func TestAFridayWinEscrowsOneRuneOrOnePieceOfGear(t *testing.T) {
	c := mustCatalog(t)
	friday := nexusEventNamed(t, "DailyFriday")
	raw := gameProfile(t, func(doc map[string]any) {
		run := section(doc, "nexus", "run")
		run["committed"], run["event_index"], run["difficulty_index"] = true, friday, 0
	})
	seen := map[string]bool{}
	for seed := uint32(1); seed <= 40; seed++ {
		p, err := openPlayer(c, raw, &profile.ServerState{StoreRNG: seed}, ruleNow, steadyLuck)
		if err != nil {
			t.Fatal(err)
		}
		pending := profile.PendingBattle{Event: friday, Step: runInitialStep}
		if _, err := p.settleNexus(pending, battle.Outcome{Won: true}); err != nil {
			t.Fatal(err)
		}
		n, err := p.loadNexus()
		if err != nil {
			t.Fatal(err)
		}
		total := int64(0)
		for kind, field := range nexusEscrowFields {
			for _, count := range n.escrowCounts(catalog.NexusLootKind(kind)) {
				total += count
				seen[field] = seen[field] || count > 0
			}
		}
		if total != 1 {
			t.Fatalf("seed %d: one win escrowed %d rewards", seed, total)
		}
	}
	if !seen["escrow_runes"] || !seen["escrow_gear"] || seen["escrow_units"] {
		t.Errorf("Friday wins escrowed %v, want runes and gear only", seen)
	}
}

func TestAnUploadCannotEscrowItsOwnRunesOrGear(t *testing.T) {
	c := mustCatalog(t)
	stored := gameProfile(t, func(doc map[string]any) {
		section(doc, "nexus", "run")["escrow_runes"] = escrowOf(map[int]int{2: 1})
	})
	forged := asMap(t, stored)
	forgedRun := section(forged, "nexus", "run")
	forgedRun["escrow_runes"], forgedRun["escrow_gear"] = escrowOf(map[int]int{6: 8}), escrowOf(map[int]int{6: 8})
	record := profile.Record{Profile: stored, Revision: 1}
	merged, err := MergeUpload(c, record, &profile.ServerState{}, reencode(t, forged), ruleNow)
	if err != nil {
		t.Fatal(err)
	}
	run := section(asMap(t, merged), "nexus", "run")
	if want := fmt.Sprint(escrowOf(map[int]int{2: 1})); fmt.Sprint(run["escrow_runes"]) != want {
		t.Errorf("escrowed runes = %v, want %v", run["escrow_runes"], want)
	}
	if gear, kept := run["escrow_gear"]; kept && fmt.Sprint(gear) != fmt.Sprint(escrowOf(nil)) {
		t.Errorf("an upload escrowed gear %v", gear)
	}
}
