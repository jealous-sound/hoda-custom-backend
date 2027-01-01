package catalog

import (
	"fmt"
	"slices"
)

type NexusLootKind int

const (
	NexusLootHero NexusLootKind = iota
	NexusLootRune
	NexusLootGear
	NexusLootKinds
)

type NexusLoot struct {
	Kind   NexusLootKind
	Rarity int
}

func nexusNodeLoot(heroes, runes, gear []int) []NexusLoot {
	var loot []NexusLoot
	for kind, rarities := range [NexusLootKinds][]int{heroes, runes, gear} {
		for _, rarity := range rarities {
			loot = append(loot, NexusLoot{Kind: NexusLootKind(kind), Rarity: rarity})
		}
	}
	return loot
}

func (c *Catalog) checkNexusLoot(event *NexusEvent, difficulty, heroWords string, loot []NexusLoot) error {
	words := [NexusLootKinds]string{heroWords, "rune of its families", "gear"}
	for _, entry := range loot {
		if len(c.NexusLootPool(event, entry)) == 0 {
			return fmt.Errorf("nexus %s rolls rarity %d, which no %s has", difficulty, entry.Rarity, words[entry.Kind])
		}
	}
	return nil
}

func (c *Catalog) NexusLootPool(event *NexusEvent, loot NexusLoot) []int {
	switch loot.Kind {
	case NexusLootRune:
		return c.RunePool(RuneSlot{Families: event.RewardRuneFamilies, MinRarity: loot.Rarity, MaxRarity: loot.Rarity})
	case NexusLootGear:
		return c.GearPool(loot.Rarity)
	default:
		return c.NexusEventRewardPool(event, Rarity(loot.Rarity))
	}
}

func (c *Catalog) RunePool(slot RuneSlot) []int {
	var pool []int
	for index, rune := range c.Runes {
		if rune.Rollable() && rune.Rarity >= slot.MinRarity && rune.Rarity <= slot.MaxRarity &&
			(len(slot.Families) == 0 || slices.Contains(slot.Families, rune.Family)) {
			pool = append(pool, index)
		}
	}
	return pool
}

func (c *Catalog) GearPool(rarity int) []int {
	var pool []int
	for index, item := range c.Gear {
		if item.Rarity == rarity {
			pool = append(pool, index)
		}
	}
	return pool
}
