package battle

import "testing"

var flooredResistStats = []gearStat{gearStatStunResist, gearStatSlowResist, gearStatDrainResist}

type effectResists struct{ stun, slow, drain int }

func resistGear(pct int, on gearTrigger, to scope) *gearDef {
	item := gearTestItem()
	for _, stat := range flooredResistStats {
		item.effects = append(item.effects, gearTestEffect(stat, pct, on, to))
	}
	return item
}

func resistsUnderCuts(ownPct, runePct, enemyCutPct int) effectResists {
	s := &sim{}
	seatGearTestUnit(s, 0, 2, 10000, resistGear(-enemyCutPct, onBattle, scopeEnemies))
	hero := seatGearTestUnit(s, 1, 2, 10000, resistGear(ownPct, onBattle, scopeSelf))
	s.battleStartPassives()
	s.runeBonus[1] = runeBonus{stunResistPct: runePct, slowResistPct: runePct, drainResistPct: runePct}
	return effectResists{s.stunResistPct(hero), s.slowResistPct(hero), s.drainResistPct(hero)}
}

func TestEnemyAurasStopAtTheResistFloors(t *testing.T) {
	for _, c := range []struct {
		own, rune, enemyCut int
		want                effectResists
	}{
		{0, 0, 40, effectResists{0, -40, -40}},
		{0, 0, 80, effectResists{0, -50, -80}},
		{0, 0, 160, effectResists{0, -50, -100}},
		{30, 0, 50, effectResists{0, -20, -20}},
		{30, 40, 50, effectResists{20, 20, 20}},
	} {
		if got := resistsUnderCuts(c.own, c.rune, c.enemyCut); got != c.want {
			t.Errorf("own %d%%, runes %d%%, enemies -%d%%: resists %+v, want %+v", c.own, c.rune, c.enemyCut, got, c.want)
		}
	}
}

func TestOwnResistDrawbackReachesBelowTheAuraFloors(t *testing.T) {
	for _, c := range []struct {
		own, rune, enemyCut int
		want                effectResists
	}{
		{-25, 0, 0, effectResists{-25, -25, -25}},
		{-25, 0, 50, effectResists{-25, -50, -75}},
		{-25, 40, 50, effectResists{0, -35, -35}},
		{-120, 0, 50, effectResists{-120, -120, -120}},
	} {
		if got := resistsUnderCuts(c.own, c.rune, c.enemyCut); got != c.want {
			t.Errorf("own %d%%, runes %d%%, enemies -%d%%: resists %+v, want %+v", c.own, c.rune, c.enemyCut, got, c.want)
		}
	}
}

type effectsLanded struct{ stuns, slows, drained int }

func effectsLandedUnderEnemyCut(enemyCutPct int) effectsLanded {
	s := &sim{rng: 9}
	seatGearTestUnit(s, 0, 2, 100000, resistGear(-enemyCutPct, onBattle, scopeEnemies))
	hero := seatGearTestUnit(s, 1, 2, 100000)
	s.battleStartPassives()
	hit := &attackRecipe{
		target: recipeTargetOne, stunPct: 30, slowPct: 30, slowAmt: -50, drainPct: 10, drainChance: 30, statusOnly: true,
	}
	var landed effectsLanded
	for range 200 {
		s.attack(2, &abilityRecipe{}, hit, true, false)
		if hero.stunned {
			landed.stuns++
		}
		if hero.curInitiative != 0 {
			landed.slows++
		}
		landed.drained += hero.startPower - hero.power
		hero.stunned, hero.curInitiative, hero.power = false, 0, hero.startPower
	}
	return landed
}

func TestResistFloorsCapHowOftenEffectsLand(t *testing.T) {
	uncut, atSlowFloor, farBelow := effectsLandedUnderEnemyCut(0), effectsLandedUnderEnemyCut(50), effectsLandedUnderEnemyCut(300)
	if uncut.stuns == 0 || uncut.slows == 0 || uncut.drained == 0 {
		t.Fatalf("nothing landed on a hero without resists: %+v", uncut)
	}
	if atSlowFloor.stuns != uncut.stuns || farBelow.stuns != uncut.stuns {
		t.Errorf("enemy auras raised stuns from %d to %d and %d", uncut.stuns, atSlowFloor.stuns, farBelow.stuns)
	}
	if atSlowFloor.slows <= uncut.slows || farBelow.slows != atSlowFloor.slows {
		t.Errorf("slows landed %d times uncut, %d at the floor, %d far below it", uncut.slows, atSlowFloor.slows, farBelow.slows)
	}
	if atSlowFloor.drained != uncut.drained || farBelow.drained != uncut.drained {
		t.Errorf("enemy auras changed the drain from %d to %d and %d", uncut.drained, atSlowFloor.drained, farBelow.drained)
	}
}

func TestResistCutsFromHitsStopAtTheFloor(t *testing.T) {
	s := &sim{rng: 5}
	attacker := seatGearTestUnit(s, 0, 2, 100000)
	seatGearTestUnit(s, 1, 2, 100000, resistGear(-30, onSelfHit, scopeEnemies))
	s.battleStartPassives()
	for hit, want := range []int{-30, slowResistAuraFloorPct, slowResistAuraFloorPct} {
		s.attack(2, &abilityRecipe{}, &attackRecipe{target: recipeTargetOne}, true, false)
		if got := s.slowResistPct(attacker); got != want {
			t.Errorf("slow resist after hit %d = %d%%, want %d%%", hit+1, got, want)
		}
		if got := s.stunResistPct(attacker); got != stunResistAuraFloorPct {
			t.Errorf("stun resist after hit %d = %d%%, want %d%%", hit+1, got, stunResistAuraFloorPct)
		}
	}
}
