package battle

import "testing"

func TestAnAttackerKilledByReflectedDamageStaysDown(t *testing.T) {
	const attackerIdx, allyIdx = 2, 3
	reflect := gearTestEffect(gearStatDamage, 100, onSelfHit, scopeEnemies)
	reflect.damageBasis = true
	s := &sim{rng: 5}
	attacker := seatGearTestUnit(s, 0, attackerIdx, 100000)
	ally := seatGearTestUnit(s, 0, allyIdx, 100000)
	seatGearTestUnit(s, 1, 2, 100000, gearTestItem(reflect))
	attacker.health, ally.health = 1, 50000

	recipe := &abilityRecipe{fx: secondaryEffects{selfPowerPct: 20, selfHealPct: 30, allyHealPct: 10}}
	s.attack(attackerIdx, recipe, &attackRecipe{target: recipeTargetOne}, true, true)

	if attacker.alive || attacker.health != 0 || attacker.power != 1000 {
		t.Errorf("the fallen attacker has %d health and %d power, alive %t", attacker.health, attacker.power, attacker.alive)
	}
	secondary := s.actions[len(s.actions)-1]
	if len(secondary.Targets) != 1 || secondary.Targets[0].Unit != allyIdx || secondary.Targets[0].HealthDelta != 100 {
		t.Errorf("the ability still helps the ally: %+v", secondary.Targets)
	}
}
