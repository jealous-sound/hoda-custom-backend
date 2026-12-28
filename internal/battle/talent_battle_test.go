package battle

import (
	"encoding/json"
	"strings"
	"testing"
)

const (
	talentHeroPower   = 1000
	talentHeroHealth  = 10000
	unyieldingHealth  = talentHeroHealth * 20 / 100
	nineLivesHealth   = talentHeroHealth * 40 / 100
	riposteDamage     = talentHeroPower * 150 / 100
	certainPct        = 100
	giantWispID       = "UNIT_COMMONGIANTWISP"
	talentReplaySeeds = 10
)

func seatTalentHero(t *testing.T, s *sim, side, slot int, build TalentBuild, groups ...string) *unit {
	t.Helper()
	u := seatGearTestUnit(s, side, slot, talentHeroHealth)
	u.hero.def.groups = groups
	u.recipe = &abilityRecipe{hit: attackRecipe{target: recipeTargetAll}}
	teachTalents(t, s, u, build)
	return u
}

func seatGuardian(t *testing.T, s *sim, side, slot int, build TalentBuild) *unit {
	t.Helper()
	u := seatTalentHero(t, s, side, slot, nil)
	u.hero.def.specialties = []specialty{specTaunt}
	teachTalents(t, s, u, build)
	return u
}

func teachTalents(t *testing.T, s *sim, u *unit, build TalentBuild) {
	t.Helper()
	learned, err := loadTestData(t).Talents().learned(build)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range learned {
		if !entry.talent.heroes.matches(u.hero.def) {
			t.Fatalf("slot %d is no hero for %s", u.slot, entry.talent.id)
		}
		s.learnTalent(u, entry.talent, entry.rank)
	}
}

func (s *sim) swing(u *unit) {
	s.attack(u.side*SlotCount+u.slot, u.recipe, &u.recipe.hit, true, false)
}

func TestAttackerAndDefenderBothSurviveOneExchangeOfFatalDamage(t *testing.T) {
	s := &sim{rng: 5}
	attacker := seatTalentHero(t, s, 0, 1, TalentBuild{"nine_lives": 1})
	defender := seatGuardian(t, s, 1, 1, TalentBuild{"unyielding": 1, "spiked_armor": 1})
	s.runeBonus[1].retaliation = 50
	attacker.health, defender.health = 100, 800

	s.swing(attacker)
	if attacker.health != nineLivesHealth || defender.health != unyieldingHealth {
		t.Errorf("the attacker rises to %d and the defender to %d, want %d and %d", attacker.health, defender.health,
			nineLivesHealth, unyieldingHealth)
	}
	if !attacker.alive || !defender.alive || s.fallen != [2]int{} || attacker.talents.rising || defender.talents.rising {
		t.Errorf("the exchange counts %v fallen", s.fallen)
	}
	blow, thorns, runes := s.actions[0].Targets, s.actions[1].Targets, s.actions[2].Targets
	if len(blow) != 1 || blow[0].HealthDelta != 1-800 || len(thorns) != 1 || thorns[0].HealthDelta != 1-100 ||
		len(runes) != 1 || runes[0].HealthDelta != 0 {
		t.Errorf("recorded blow %+v, thorns %+v, retaliation %+v", blow, thorns, runes)
	}

	attacker.health, defender.health = 100, 800
	s.swing(attacker)
	if attacker.alive || defender.alive || s.fallen != [2]int{1, 1} {
		t.Errorf("a second exchange leaves %d and %d health", attacker.health, defender.health)
	}
}

func TestASideSurvivesOneFatalBlowABattle(t *testing.T) {
	s := &sim{rng: 5}
	attacker := seatTalentHero(t, s, 0, 1, TalentBuild{"nine_lives": 1})
	guardian := seatGuardian(t, s, 1, 1, TalentBuild{"unyielding": 1})
	creature := seatTalentHero(t, s, 1, 3, TalentBuild{"nine_lives": 1})
	guardian.health = 500

	s.swing(attacker)
	if guardian.health != unyieldingHealth || creature.health != talentHeroHealth-talentHeroPower {
		t.Fatalf("after one blow the guardian has %d health, the creature %d", guardian.health, creature.health)
	}
	creature.health = 500
	s.swing(attacker)
	if creature.alive {
		t.Errorf("nine lives save a creature with %d health after unyielding was spent", creature.health)
	}
	if s.talentOnce[0].survived {
		t.Error("one side's survival spends the other side's")
	}
}

func TestOnlyStandingAttackersStrikeBack(t *testing.T) {
	riposte := TalentBuild{"riposte": 1}
	s := &sim{rng: 5}
	attacker := seatTalentHero(t, s, 0, 1, nil)
	var guardians [4]*unit
	for slot := range guardians {
		guardians[slot] = seatGuardian(t, s, 1, slot, riposte)
		guardians[slot].talents.effects[talentCounterChance] = certainPct
	}
	fallen, stunned, banner := guardians[0], guardians[2], guardians[3]
	fallen.health = 500
	stunned.stunned = true
	banner.hero.def.specialties = append(banner.hero.def.specialties, specAttackNone)
	attacker.cursePower = true

	s.takeTurn(1)
	if fallen.alive || attacker.health != talentHeroHealth-riposteDamage {
		t.Errorf("the attacker is left with %d health, want one counter of %d", attacker.health, riposteDamage)
	}
	expiry, counter := s.actions[len(s.actions)-2], s.actions[len(s.actions)-1]
	if expiry.Ailments != ailUncursePower || counter.Actor != SlotCount+1 || !counter.ReplayAttack {
		t.Errorf("the turn ends with %+v and %+v, want the curse to expire before the counter", expiry, counter)
	}

	stunned.stunned = false
	attacker.health = 100
	before := len(s.actions)
	s.takeTurn(1)
	if attacker.alive || len(s.actions) != before+2 {
		t.Errorf("a counter kills the attacker, then %d actions follow the swing", len(s.actions)-before-1)
	}

	hidden := seatTalentHero(t, s, 0, 1, nil)
	hidden.gear.stealth = true
	s.takeTurn(1)
	if hidden.health != talentHeroHealth {
		t.Errorf("a stealthy attacker is struck back and keeps %d health", hidden.health)
	}
}

func TestWalkingBombGoesOffOnceAndMayWinTheBattle(t *testing.T) {
	blast := func(healths ...int) *sim {
		s := &sim{rng: 5}
		seatTalentHero(t, s, 0, 1, TalentBuild{"walking_bomb": 1}, "Mage")
		for slot, health := range healths {
			seatTalentHero(t, s, 1, slot, nil).health = health
		}
		s.takeTurn(1)
		return s
	}
	won := blast(900, 1900, 1900)
	if !won.teamDead(1) || won.fallen[1] != 3 || len(won.actions) != 2 || len(won.actions[1].Targets) != 2 {
		t.Errorf("the blast leaves %d fallen after %d actions", won.fallen[1], len(won.actions))
	}
	last := blast(900, 1900, 2900)
	if left := last.unitAt(1, 2); left.health != 900 || last.fallen[1] != 2 {
		t.Errorf("a blast that kills leaves the last enemy with %d health", left.health)
	}
	if calm := blast(1100, 1100); len(calm.actions) != 1 {
		t.Error("the bomb goes off without a kill")
	}
}

func TestTheOpeningStunWaitsForAnEnemyItCanStun(t *testing.T) {
	s := &sim{rng: 5}
	mage := seatTalentHero(t, s, 0, 1, TalentBuild{"fist_of_the_maker": 1}, "Mage")
	weak, strong := seatTalentHero(t, s, 1, 1, nil), seatTalentHero(t, s, 1, 3, nil)
	weak.power = talentHeroPower / 2
	for _, immune := range []*unit{weak, strong} {
		immune.gear.stunImmune = true
	}
	s.swing(mage)
	if weak.stunned || strong.stunned || s.talentOnce[0].stunned || len(s.actions) != 1 {
		t.Fatal("the opening stun is spent on immune enemies")
	}
	weak.gear.stunImmune, strong.gear.stunImmune = false, false
	s.swing(mage)
	if weak.stunned || !strong.stunned || s.actions[len(s.actions)-1].Ailments != ailStunned {
		t.Fatal("the opening stun misses the strongest enemy")
	}
	strong.stunned = false
	s.swing(mage)
	if weak.stunned || strong.stunned {
		t.Error("the opening stun lands twice")
	}
}

func TestATalentStunsEachEnemyOnce(t *testing.T) {
	s := &sim{rng: 5}
	seatTalentHero(t, s, 0, 1, nil)
	weak, strong := seatTalentHero(t, s, 1, 1, nil), seatTalentHero(t, s, 1, 3, nil)
	weak.power = talentHeroPower / 2
	pinning := &attackRecipe{target: recipeTargetAll, repeated: true, repeatedStunPct: certainPct}
	for attack, want := range [][2]bool{{false, true}, {true, false}, {false, false}} {
		weak.stunned, strong.stunned = false, false
		s.attack(1, &abilityRecipe{}, pinning, true, false)
		if got := [2]bool{weak.stunned, strong.stunned}; got != want {
			t.Errorf("attack %d stuns %v, want %v", attack+1, got, want)
		}
	}
	if s.talentOnce[0].stunned {
		t.Error("a repeated attack spends the opening stun")
	}
}

func TestABlowAtAnAllyGainsNothingFromTalents(t *testing.T) {
	s := &sim{rng: 5}
	warrior := seatTalentHero(t, s, 0, 1, TalentBuild{"reckless_charge": 1}, "Warrior")
	warrior.talents.effects[talentLifesteal] = certainPct
	warrior.health = talentHeroHealth / 2
	warrior.recipe.hit.target = recipeTargetOneAlly
	ally := seatTalentHero(t, s, 0, 3, nil)
	s.swing(warrior)
	if ally.health != talentHeroHealth-talentHeroPower || warrior.health != talentHeroHealth/2 {
		t.Errorf("the ally is left with %d health and the warrior with %d", ally.health, warrior.health)
	}
}

func TestARepeatedAttackKeepsTheStrongerOfTwoEffects(t *testing.T) {
	own := attackRecipe{drainPct: 25, drainChance: 30, assassinatePct: 5, selfHealPct: 20, selfCritPct: 10, markPct: 15}
	draining, deadly := TalentBuild{"draining_shot": 1}, TalentBuild{"throatcutter": 1}
	for _, c := range []struct {
		label     string
		build     TalentBuild
		own, want attackRecipe
	}{
		{"a stronger talent drain always lands", draining, own,
			attackRecipe{drainPct: 40, assassinatePct: 5, markPct: 15, repeated: true}},
		{"a talent drain replaces a rare own drain", draining, attackRecipe{drainPct: 50, drainChance: 20},
			attackRecipe{drainPct: 40, repeated: true}},
		{"an own drain that takes more on average stays", draining, attackRecipe{drainPct: 90, drainChance: 50},
			attackRecipe{drainPct: 90, drainChance: 50, repeated: true}},
		{"a certain own drain needs no roll", nil, attackRecipe{drainPct: 50, drainChance: alwaysPct},
			attackRecipe{drainPct: 50, repeated: true}},
		{"a stronger talent kill", deadly, own,
			attackRecipe{drainPct: 25, drainChance: 30, assassinatePct: 20, markPct: 15, repeated: true}},
		{"a stronger own kill", deadly, attackRecipe{assassinatePct: 35}, attackRecipe{assassinatePct: 35, repeated: true}},
	} {
		rogue := seatTalentHero(t, &sim{}, 0, 1, c.build, "Rogue")
		steps := &abilityRecipe{generated: true, steps: []recipeStep{{attack: c.own}, {}}}
		for _, recipe := range []*abilityRecipe{{hit: c.own}, steps} {
			if got := repeatedAttack(rogue, recipe); got != c.want {
				t.Errorf("%s: %+v, want %+v", c.label, got, c.want)
			}
		}
	}
}

func TestADeadAttackerNeitherRepeatsNorBlasts(t *testing.T) {
	s := &sim{rng: 5}
	mage := seatTalentHero(t, s, 0, 1, TalentBuild{"walking_bomb": 1}, "Mage")
	mage.talents.effects[talentAgainChance] = certainPct
	mage.health = 100
	seatTalentHero(t, s, 1, 1, nil).health = 500
	seatGuardian(t, s, 1, 3, TalentBuild{"spiked_armor": 1})
	s.takeTurn(1)
	if mage.alive || len(s.actions) != 2 || s.gearPendingDeaths != 0 {
		t.Errorf("the mage keeps %d health and records %d actions, want a swing and the thorns", mage.health, len(s.actions))
	}
}

func TestThePackAvengesMembersLostToBlastsAndCounters(t *testing.T) {
	const avengedPower = talentHeroPower * 150 / 100
	pack := TalentBuild{"avenge_the_pack": 1}
	s := &sim{rng: 5}
	seatTalentHero(t, s, 0, 1, TalentBuild{"walking_bomb": 1}, "Mage")
	seatTalentHero(t, s, 1, 0, nil).health = 500
	seatTalentHero(t, s, 1, 1, pack).health = 1500
	avenger, outsider := seatTalentHero(t, s, 1, 2, pack), seatTalentHero(t, s, 1, 3, nil)
	cursed := seatTalentHero(t, s, 1, 4, pack)
	cursed.cursePower = true
	s.takeTurn(1)
	if s.fallen[1] != 2 || avenger.power != avengedPower || outsider.power != talentHeroPower ||
		cursed.power != talentHeroPower {
		t.Errorf("after a blast the pack has %d power, the outsider %d and the cursed member %d", avenger.power,
			outsider.power, cursed.power)
	}

	s = &sim{rng: 5}
	seatTalentHero(t, s, 0, 1, pack).health = 100
	avenger = seatTalentHero(t, s, 0, 3, pack)
	seatGuardian(t, s, 1, 1, TalentBuild{"riposte": 1}).talents.effects[talentCounterChance] = certainPct
	s.takeTurn(1)
	if s.fallen[0] != 1 || avenger.power != avengedPower {
		t.Errorf("after a counter the pack has %d power", avenger.power)
	}
}

func TestASurvivorOfADeathCurseRisesBeforeTheBattleEnds(t *testing.T) {
	const cursedSlot = 1
	curse := gearTestEffect(gearStatDamage, certainPct, onSelfDeath, scopeEnemies)
	cursed, guardian := grownHero("UNIT_A", rarityCommon, 100, 10), grownHero("UNIT_B", rarityCommon, 1, 100000)
	cursed.gear[0] = gearTestItem(curse)
	cursed.recipe, guardian.recipe = &abilityRecipe{}, &abilityRecipe{}
	guardian.def.specialties = []specialty{specTaunt}
	guardian.def.speed = speedSlow
	cursed.def.speed = speedQuick
	learned, err := loadTestData(t).Talents().learned(TalentBuild{"unyielding": 1})
	if err != nil {
		t.Fatal(err)
	}
	player, enemy := &side{}, &side{talents: learned, runes: []*runeDef{{buff: buffRetaliation, value: certainPct}}}
	player.heroes[cursedSlot], enemy.heroes[cursedSlot] = cursed, guardian
	s := &sim{}
	if err := s.run(player, enemy, nil, 1); err != nil {
		t.Fatal(err)
	}
	survivor := s.unitAt(1, cursedSlot)
	if !s.teamDead(0) || s.rounds != 1 || survivor.health != survivor.maxHealth*20/100 {
		t.Errorf("the guardian ends round %d with %d of %d health", s.rounds, survivor.health, survivor.maxHealth)
	}
}

func TestARepeatedAttackNeedsAnEnemyToStrike(t *testing.T) {
	for label, build := range map[string]TalentBuild{"rampage": {"rampage": 1}, "ambush": {"ambush": 1}} {
		group := map[string]string{"rampage": "Warrior", "ambush": "Rogue"}[label]
		s := &sim{rng: 5}
		seatTalentHero(t, s, 0, 1, build, group)
		seatTalentHero(t, s, 1, 1, nil).health = 500
		s.takeTurn(1)
		if len(s.actions) != 1 || s.talentOnce[0].attackedAgain {
			t.Errorf("%s: %d actions after the last enemy fell", label, len(s.actions))
		}

		seatTalentHero(t, s, 1, 1, nil).health = 500
		survivor := seatTalentHero(t, s, 1, 3, nil)
		s.takeTurn(1)
		if survivor.health != talentHeroHealth-2*talentHeroPower {
			t.Errorf("%s: the enemy left standing has %d health, want two hits", label, survivor.health)
		}
	}

	s := &sim{rng: 5}
	rogue := seatTalentHero(t, s, 0, 1, TalentBuild{"ambush": 1}, "Rogue")
	rogue.recipe = &abilityRecipe{hit: attackRecipe{target: recipeTargetBackRow}}
	seatTalentHero(t, s, 1, 1, nil)
	s.takeTurn(1)
	if len(s.actions) != 0 {
		t.Errorf("a back row attack without a back row records %+v", s.actions)
	}
}

func TestTalentsComeAfterRenownAndBeforeTheGameChanger(t *testing.T) {
	const talentPct = 10
	changer := &Changer{Effects: []ChangerEffect{{PowerPct: renownChangerPct, HealthPct: renownChangerPct}}}
	taught := renowned(challengers())
	taught.Talents = TalentBuild{"arcane_might": 5, "fade_shield": 5}
	before := seat(t, Replay{Player: renowned(challengers()), Enemy: renownDefenders()}, nil).unitAt(0, 0)
	after := seat(t, Replay{Player: taught, Enemy: renownDefenders(), Changer: changer}, nil).unitAt(0, 0)
	stacked := func(stat int) int {
		return lround(mul(float32(runeApplyPct(stat, talentPct)), 1+percent(renownChangerPct)))
	}
	if after.power != stacked(before.power) || after.startPower != after.power ||
		after.maxHealth != stacked(before.maxHealth) || after.health != after.maxHealth {
		t.Errorf("a mage fights with %d/%d, want %d/%d", after.power, after.maxHealth, stacked(before.power),
			stacked(before.maxHealth))
	}
}

func TestAGiantWispNeverAttacksWithTitansFury(t *testing.T) {
	s := &sim{rng: 5}
	d := loadTestData(t)
	wisp := seatTalentHero(t, s, 0, GiantSlot, nil)
	wisp.hero.def = d.characters[giantWispID]
	wisp.recipe = d.generatedRecipes[wisp.hero.def.ability.key]
	teachTalents(t, s, wisp, TalentBuild{"titans_fury": 1})
	wisp.talents.effects[talentAgainChance] = certainPct
	enemy := seatTalentHero(t, s, 1, 1, nil)
	s.takeTurn(GiantSlot)
	if enemy.health != talentHeroHealth {
		t.Errorf("a wisp without an attack leaves the enemy at %d health", enemy.health)
	}
}

func TestHeroesWhoNeverAttackKeepTheirAttackTalentsUnspent(t *testing.T) {
	s := &sim{rng: 5}
	mage := seatTalentHero(t, s, 0, 1, TalentBuild{"fist_of_the_maker": 1}, "Mage")
	warrior := seatTalentHero(t, s, 0, 2, TalentBuild{"relentless": 1}, "Warrior")
	enemy := seatTalentHero(t, s, 1, 1, nil)
	for _, u := range []*unit{mage, warrior} {
		u.hero.def.specialties = []specialty{specAttackNone}
		u.recipe.hit.cursePowerPct = certainPct
	}
	s.takeTurn(1)
	s.takeTurn(2)
	if !enemy.cursePower || enemy.stunned || s.talentOnce[0].stunned || warrior.talents.rampDamagePct != 0 {
		t.Errorf("cursed %v, stunned %v, opening stun spent %v, damage grew by %d%%", enemy.cursePower, enemy.stunned,
			s.talentOnce[0].stunned, warrior.talents.rampDamagePct)
	}
}

func TestASlowedEnemyStaysAilingUntilTheirOwnTurnEnds(t *testing.T) {
	for _, stunnedToo := range []bool{false, true} {
		s := &sim{rng: 5}
		enemy := seatTalentHero(t, s, 1, 1, nil)
		seatTalentHero(t, s, 0, 1, nil)
		enemy.curInitiative = -50
		s.rollRoundOrder()
		if enemy.curInitiative != 0 || !enemy.ailing() {
			t.Error("a slowed enemy no longer counts as slowed in the round it acts late")
		}
		enemy.stunned = stunnedToo
		s.takeTurn(unitCount/2 + 1)
		if enemy.ailing() {
			t.Errorf("an enemy still counts as slowed after their own turn, stunned %v", stunnedToo)
		}
	}
}

func TestADeadMageStunsNoOne(t *testing.T) {
	s := &sim{rng: 5}
	mage := seatTalentHero(t, s, 0, 1, TalentBuild{"fist_of_the_maker": 1}, "Mage")
	enemy := seatTalentHero(t, s, 1, 1, nil)
	mage.alive = false
	s.talentStun(1, &mage.recipe.hit, []Target{{Unit: SlotCount + 1}})
	if enemy.stunned || s.talentOnce[0].stunned {
		t.Error("a mage who fell during the attack still stuns")
	}
}

func TestASideWithAnUnknownTalentOrRankDoesNotLoad(t *testing.T) {
	d := loadTestData(t)
	for _, broken := range []TalentBuild{{"godhood": 1}, {"thick_plate": 0}, {"thick_plate": -1}, {"thick_plate": 6}} {
		side := challengers()
		side.Talents = broken
		if d.Fields(side) {
			t.Errorf("%v can be fielded", broken)
		}
		for _, replay := range []Replay{
			{Player: side, Enemy: challengers()}, {Player: challengers(), Enemy: side},
			{Player: side, Enemy: challengers(), StatTalentsOnly: true},
		} {
			if _, err := d.Run(replay); err == nil {
				t.Errorf("%v fights", broken)
			}
			if _, err := d.EnemyGiantFightHealth(replay); err == nil {
				t.Errorf("%v meets a boss", broken)
			}
		}
	}
}

func TestStatTalentsOnlyDropsThePlayersOtherTalents(t *testing.T) {
	d := loadTestData(t)
	full := TalentBuild{"arcane_might": 5, "focused_casting": 5, "fist_of_the_maker": 1, "arcane_echo": 1}
	stats := TalentBuild{"arcane_might": 5}
	run := func(seed uint32, player, enemy TalentBuild, statTalentsOnly bool) string {
		t.Helper()
		replay := Replay{Seed: seed, Player: challengers(), Enemy: challengers(), StatTalentsOnly: statTalentsOnly}
		replay.Player.Talents, replay.Enemy.Talents = player, enemy
		outcome, err := d.Run(replay)
		if err != nil {
			t.Fatal(err)
		}
		return outcome.Timeline
	}
	for seed := uint32(1); seed <= talentReplaySeeds; seed++ {
		if run(seed, full, nil, true) != run(seed, stats, nil, false) {
			t.Errorf("seed %d: more than the stat talents count", seed)
		}
		if run(seed, full, nil, false) == run(seed, stats, nil, false) || run(seed, stats, nil, true) == run(seed, nil, nil, true) {
			t.Errorf("seed %d: the fixture talents change nothing", seed)
		}
		if run(seed, nil, full, true) != run(seed, nil, full, false) {
			t.Errorf("seed %d: the enemy lost talents", seed)
		}
	}
	encoded, err := json.Marshal(Replay{StatTalentsOnly: true})
	if err != nil || !strings.Contains(string(encoded), `"stat_talents_only":true`) {
		t.Errorf("the rule is written as %s, %v", encoded, err)
	}
}
