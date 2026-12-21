package battle

import "testing"

func mitigatedDamageAgainst(universalPct, versusMagePct, runePct int, attackerGroups ...string) int {
	s := &sim{}
	wards := gearTestEffect(gearStatDamageResist, versusMagePct, onBattle, scopeSelf)
	wards.versus = filter{hasMatch: true, terms: []matchTerm{{kind: termGroup, value: "Mage"}}}
	attacker := seatGearTestUnit(s, 0, 2, 10000)
	attacker.hero.def.groups = attackerGroups
	target := seatGearTestUnit(s, 1, 2, 10000,
		gearTestItem(gearTestEffect(gearStatDamageResist, universalPct, onBattle, scopeSelf)),
		gearTestItem(wards))
	s.battleStartPassives()
	s.runeBonus[1].damageResistPct = runePct
	return s.mitigatedDamage(attacker, target, 1000)
}

func TestUniversalDamageResistStopsAt75Pct(t *testing.T) {
	for _, c := range []struct{ universal, rune, want int }{
		{50, 0, 500}, {75, 0, 250}, {100, 0, 250}, {50, 75, 250},
	} {
		if got := mitigatedDamageAgainst(c.universal, 0, c.rune); got != c.want {
			t.Errorf("%d%% from gear and %d%% from a rune let %d of 1000 through, want %d", c.universal, c.rune, got, c.want)
		}
	}
}

func TestDamageResistVersusAGroupHasNoCap(t *testing.T) {
	for _, c := range []struct{ universal, versusMage, want int }{
		{0, 90, 100}, {100, 15, 100}, {75, 50, runeShieldedHitMinDamage},
	} {
		if got := mitigatedDamageAgainst(c.universal, c.versusMage, 0, "Mage"); got != c.want {
			t.Errorf("%d%% plus %d%% versus Mages let %d of 1000 through from a Mage, want %d", c.universal, c.versusMage, got, c.want)
		}
	}
	if got := mitigatedDamageAgainst(100, 15, 0); got != 250 {
		t.Errorf("resist versus Mages counted against another hero: %d of 1000 came through", got)
	}
}
