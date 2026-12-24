package battle

import (
	"math"
	"slices"
	"testing"
)

func assassinationsPerTurn(t *testing.T, id string, foeCount int) float64 {
	t.Helper()
	s := &sim{rng: 41}
	seatAuraHero(t, s, 0, 0, id).power = 1
	for slot := range foeCount {
		seatGroupedTestUnit(s, 1, slot)
	}
	fresh := s.units
	const turns = 40000
	kills := 0
	for range turns {
		s.units = fresh
		s.actions = s.actions[:0]
		s.takeTurn(0)
		for slot := range foeCount {
			if !s.unitAt(1, slot).alive {
				kills++
			}
		}
	}
	return float64(kills) / turns
}

func TestAssassinationChancesMatchTheirAbilityKeys(t *testing.T) {
	const tolerance = 0.008
	mariusKillsPerFoe := 1 - 0.95*0.95
	for _, c := range []struct {
		id       string
		foeCount int
		want     float64
	}{
		{"UNIT_ARGENT", GiantSlot, 0.10},
		{"UNIT_ARCHONRADONIS", GiantSlot, 3 * 0.07},
		{"UNIT_MARIUS", 1, mariusKillsPerFoe},
		{"UNIT_MARIUS", GiantSlot, 2 * mariusKillsPerFoe},
	} {
		if got := assassinationsPerTurn(t, c.id, c.foeCount); math.Abs(got-c.want) > tolerance {
			t.Errorf("%s assassinates %.3f of %d foes a turn, want %.3f", c.id, got, c.foeCount, c.want)
		}
	}
}

func TestAssassinateEachRollsForEveryTargetButTheGiant(t *testing.T) {
	s := &sim{rng: 5}
	assassin := seatGroupedTestUnit(s, 0, 0)
	var picked, everyoneButTheGiant []int
	for slot := range SlotCount {
		foe := seatGroupedTestUnit(s, 1, slot)
		foe.hero.def.giant = slot == GiantSlot
		picked = append(picked, SlotCount+slot)
		if !foe.giant() {
			everyoneButTheGiant = append(everyoneButTheGiant, SlotCount+slot)
		}
	}
	hit := &attackRecipe{assassinatePct: 100, assassinateEach: true}
	if got := s.rollAssassinations(assassin, hit, picked); !slices.Equal(got, everyoneButTheGiant) {
		t.Errorf("assassinate each took %v, want %v", got, everyoneButTheGiant)
	}
	hit.assassinateEach = false
	got := s.rollAssassinations(assassin, hit, picked)
	if len(got) != 1 || !slices.Contains(everyoneButTheGiant, got[0]) {
		t.Errorf("a plain assassination took %v, want one of %v", got, everyoneButTheGiant)
	}
}
