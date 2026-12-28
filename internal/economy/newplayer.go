package economy

import (
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
)

const (
	runInitialStep            = 1
	newPlayerLevel            = 1
	releasedClientPityCounter = "champion_since_legendary"
)

var starterRunes = []string{"rune-power-1", "rune-health-1", "rune-knowledge-1", "rune-greed-1"}

func zeros(count int) []any {
	return numberArray(make([]int64, count))
}

func zeroGrid(rows, columns int) []any {
	grid := make([]any, rows)
	for i := range grid {
		grid[i] = zeros(columns)
	}
	return grid
}

func newRunNodes() []any {
	nodes := make([]any, catalog.NexusMaxNodes)
	for i := range nodes {
		nodes[i] = map[string]any{"wins": json.Number("0"), "losses": json.Number("0"), "previous_wins": json.Number("0")}
	}
	return nodes
}

func newPlayerEconomy(c *catalog.Catalog, upload document, now time.Time) document {
	account := document{}
	account.setInt("level", newPlayerLevel)
	account.setInt("experience", 0)
	account.setInt("experience_min", cumulativeXPThroughLevel(newPlayerLevel-1))
	account.setInt("experience_max", cumulativeXPThroughLevel(newPlayerLevel))
	account[levelPaceField] = LevelPaceChoosing
	perks := newRenown(&c.Renown)
	account.setInt("energy", energyMaxWith(newPlayerLevel, perks))
	account.setInt("energy_max", energyMaxWith(newPlayerLevel, perks))
	account.setInt("stamina", staminaMaxWith(perks))
	account.setInt("stamina_max", staminaMaxWith(perks))
	account.setFloat(energyRegenTimer, 0)
	account.setFloat(staminaRegenTimer, 0)
	account.setInt("gold", StartGold)
	account.setInt("gems", StartGems)

	store := document{
		"opened_by_pack":        zeros(catalog.StoreCounterCount),
		"vouchers":              zeros(catalog.VoucherCapacity),
		packsSinceLegendary:     map[string]any{},
		packsSinceStarGuarantee: map[string]any{},
	}
	store.setInt("opened_total", 0)
	store.setInt(releasedClientPityCounter, 0)

	run := document{
		"committed": false, "reset": false, "escrow_units": zeros(int(catalog.RarityMythic) + 1),
		"nodes": newRunNodes(),
	}
	run.setInt("current_node_step", runInitialStep)
	for _, field := range []string{"escrow_gold", "escrow_xp", "escrow_potions"} {
		run.setInt(field, 0)
	}
	nexus := document{
		"keys": zeros(catalog.NexusKeyCount),
		"run":  map[string]any(run),
		"events": map[string]any{
			"completions":    zeroGrid(catalog.NexusMaxEvents, catalog.NexusMaxDifficulties),
			"unlocked_at":    zeros(catalog.NexusMaxEvents),
			"remaining_runs": zeros(catalog.NexusMaxEvents),
		},
	}
	nexus.setInt("potions", StartPotions)
	nexus.setInt("potion_max", StartPotionMax)

	return document{
		"account": map[string]any(account),
		"store":   map[string]any(store),
		"nexus":   map[string]any(nexus),
		"campaign": map[string]any{
			"completions": zeroGrid(catalog.CampaignMaxMaps, catalog.CampaignMaxNodes),
			"node_losses": zeros(catalog.CampaignMaxMaps * catalog.CampaignMaxNodes),
		},
		"missions":     map[string]any{"claimed": []any{}, "counters": map[string]any{}},
		"roster":       map[string]any(starterRoster(c, upload)),
		"gear":         map[string]any{"inventory": map[string]any{}, "heroes": []any{}, "tomes": json.Number("0")},
		"runes":        map[string]any(starterRuneSet(upload, now)),
		renownSection:  map[string]any{renownPerksField: map[string]any{}},
		talentsSection: talentBuilds{}.section(),
	}
}

func starterRoster(c *catalog.Catalog, upload document) document {
	allowed := slices.Clone(c.Tutorial.StarterHeroes)
	roster, _ := upload.optionalSection("roster")
	kept := []any{}
	next := int64(firstInstanceID)
	for _, list := range []string{"starters", "additions"} {
		entries, _ := roster.array(list)
		for _, entry := range entries {
			object, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			id, err := numberValue(object["instance_id"], "instance_id")
			name, _ := object["id"].(string)
			at := slices.Index(allowed, name)
			if err != nil || !instanceIDInRange(id) || at < 0 {
				continue
			}
			allowed = slices.Delete(allowed, at, at+1)
			hero, _ := c.Hero(name)
			kept = append(kept, map[string]any{
				"id": name, "instance_id": object["instance_id"], "tier": hero.InitialTier,
				"level": json.Number(strconv.Itoa(newHeroLevel)), "xp": json.Number("0"), "consume_xp": json.Number("0"),
				"ascended": false,
			})
			next = max(next, id+1)
		}
	}
	result := document{"starters": []any{}, "additions": kept}
	result.setInt("next_instance_id", next)
	return result
}

func starterRuneSet(upload document, now time.Time) document {
	allowed := slices.Clone(starterRunes)
	runes, _ := upload.optionalSection("runes")
	items, _ := runes.array("items")
	kept := []any{}
	next := int64(firstRuneUUID)
	for _, entry := range items {
		object, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		uuid, err := numberValue(object["uuid"], "uuid")
		def, _ := object["def"].(string)
		at := slices.Index(allowed, def)
		if err != nil || uuid < firstRuneUUID || at < 0 {
			continue
		}
		allowed = slices.Delete(allowed, at, at+1)
		kept = append(kept, map[string]any{
			"uuid": object["uuid"], "def": def, "expire_at": json.Number("0"),
			"inventory_expire_at": json.Number(strconv.FormatInt(now.Add(RuneInventoryLifetime).Unix(), 10)),
		})
		next = max(next, uuid+1)
	}
	result := document{"items": kept, "squads": []any{}}
	result.setInt("next_uuid", next)
	return result
}
