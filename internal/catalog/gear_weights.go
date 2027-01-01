package catalog

import (
	"fmt"
	"strconv"
)

type GearWeights [RarityMythic + 1]int

func HalvingGearWeights(minRarity, maxRarity int) GearWeights {
	var weights GearWeights
	for rarity := max(minRarity, int(RarityCommon)); rarity <= min(maxRarity, int(RarityMythic)); rarity++ {
		weights[rarity] = 1 << (maxRarity - rarity)
	}
	return weights
}

func (w GearWeights) Total() int {
	total := 0
	for _, weight := range w {
		total += weight
	}
	return total
}

func (w GearWeights) from(minRarity int) GearWeights {
	for rarity := range min(minRarity, len(w)) {
		w[rarity] = 0
	}
	return w
}

func parseGearWeights(raw rawPack) (GearWeights, error) {
	if len(raw.RarityWeights) == 0 {
		return HalvingGearWeights(raw.MinRarity, raw.MaxRarity), nil
	}
	var weights GearWeights
	for name, weight := range raw.RarityWeights {
		rarity, err := strconv.Atoi(name)
		if err != nil || rarity < raw.MinRarity || rarity > raw.MaxRarity || rarity < int(RarityCommon) ||
			rarity > int(RarityMythic) || weight < 0 {
			return weights, fmt.Errorf("gear pack weight %s: %d is outside the rarities it rolls", name, weight)
		}
		weights[rarity] = weight
	}
	return weights, nil
}
