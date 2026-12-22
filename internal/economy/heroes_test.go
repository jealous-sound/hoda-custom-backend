package economy

import "testing"

func TestEveryHeroLevelsToItsAscendedCap(t *testing.T) {
	c := mustCatalog(t)
	checked := 0
	for _, def := range c.Heroes {
		if def.Consume == nil {
			continue
		}
		h := &hero{def: def, ascended: true}
		for tier, stats := range def.Tiers {
			if !stats.Present || stats.MaxLevel <= 1 {
				continue
			}
			want := int64(stats.MaxLevel) + ascensionBonusLevels
			if got := h.levelCap(tier); got != want {
				t.Errorf("%s tier %d caps at %d, want %d", def.ID, tier+1, got, want)
			}
			levels := def.Consume.LevelTable
			if xpForLevel(levels, want) <= xpForLevel(levels, want-1) {
				t.Errorf("%s tier %d has no XP step up to level %d", def.ID, tier+1, want)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no hero tiers checked")
	}
}
