package economy

import "github.com/jealous-sound/hoda-custom-backend/internal/catalog"

var nexusEscrowFields = [catalog.NexusLootKinds]string{
	catalog.NexusLootHero: "escrow_units",
	catalog.NexusLootRune: "escrow_runes",
	catalog.NexusLootGear: "escrow_gear",
}

func (n *nexusState) escrowCounts(kind catalog.NexusLootKind) []int64 {
	field := nexusEscrowFields[kind]
	items, _ := n.run.array(field)
	values, err := intArray(items, field)
	if err != nil {
		values = nil
	}
	for len(values) <= int(catalog.RarityMythic) {
		values = append(values, 0)
	}
	return values
}

func (n *nexusState) escrowLoot(loot catalog.NexusLoot) {
	if loot.Rarity < int(catalog.RarityCommon) || loot.Rarity > int(catalog.RarityMythic) {
		return
	}
	counts := n.escrowCounts(loot.Kind)
	counts[loot.Rarity] = saturatingAdd(counts[loot.Rarity], 1)
	n.run[nexusEscrowFields[loot.Kind]] = numberArray(counts)
}

func (n *nexusState) clearEscrowedLoot() {
	for _, field := range nexusEscrowFields {
		n.run[field] = zeros(int(catalog.RarityMythic) + 1)
	}
}

func (p *player) rollEscrowedLoot(n *nexusState, kind catalog.NexusLootKind, pool func(rarity int) []int) []int {
	var picked []int
	for rarity, count := range n.escrowCounts(kind) {
		candidates := pool(rarity)
		for range count {
			if len(candidates) == 0 || len(picked) >= catalog.NexusMaxNodes {
				break
			}
			picked = append(picked, candidates[p.rng.below(len(candidates))])
		}
	}
	return picked
}

func (p *player) awardEscrowedLoot(n *nexusState, event *catalog.NexusEvent) error {
	var heroes, runes []string
	for _, index := range p.rollEscrowedLoot(n, catalog.NexusLootHero, func(rarity int) []int {
		return p.catalog.NexusHighestRewardPool(event, catalog.Rarity(rarity))
	}) {
		heroes = append(heroes, p.catalog.Heroes[index].ID)
	}
	if err := p.grantHeroes(heroes[:min(len(heroes), p.rosterRoom())]); err != nil {
		return err
	}
	if event == nil {
		return nil
	}
	itemPool := func(kind catalog.NexusLootKind) func(rarity int) []int {
		return func(rarity int) []int {
			return p.catalog.NexusLootPool(event, catalog.NexusLoot{Kind: kind, Rarity: rarity})
		}
	}
	for _, index := range p.rollEscrowedLoot(n, catalog.NexusLootRune, itemPool(catalog.NexusLootRune)) {
		runes = append(runes, p.catalog.Runes[index].ID)
	}
	if len(runes) > 0 {
		if err := p.grantRunes(runes); err != nil {
			return err
		}
	}
	for _, index := range p.rollEscrowedLoot(n, catalog.NexusLootGear, itemPool(catalog.NexusLootGear)) {
		if err := p.grantGear(p.catalog.Gear[index].ID, 1); err != nil {
			return err
		}
	}
	return nil
}
