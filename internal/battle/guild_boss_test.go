package battle

import "testing"

func TestABossHealthFollowsItsRenown(t *testing.T) {
	d := loadTestData(t)
	boss := Unit{Slot: GiantSlot, ID: "UNIT_ICEGIANT", Tier: "IV", Level: 95}
	base, err := d.UnitMaxHealth(boss, nil)
	if err != nil {
		t.Fatal(err)
	}
	doubled, _ := d.UnitMaxHealth(boss, NewSideRenown(0, 100, 0))
	if base <= 0 || doubled != base*2 {
		t.Fatalf("base %d, +100%% health %d", base, doubled)
	}
	if _, err := d.UnitMaxHealth(Unit{Slot: 0, ID: "UNIT_ICEGIANT", Tier: "IV", Level: 95}, nil); err == nil {
		t.Fatal("a giant outside the giant slot has health")
	}
}

func TestAGiantFightsWithTheHealthOfEveryBattleStartAura(t *testing.T) {
	d := loadTestData(t)
	mother := Unit{Slot: GiantSlot, ID: "UNIT_THEMOTHER", Tier: "IV", Level: 95}
	renown := NewSideRenown(0, 7662735, 0)
	tuned, err := d.UnitMaxHealth(mother, renown)
	if err != nil || tuned != 699_999_977 {
		t.Fatalf("tuned health %d, %v", tuned, err)
	}
	for attacker, want := range map[string]int64{"UNIT_ABELAS": 944_980_812, "UNIT_DIAMONDSHALE": 875_019_129} {
		slot := 0
		if d.characters[attacker].giant {
			slot = GiantSlot
		}
		health, err := d.EnemyGiantFightHealth(Replay{
			Player: Side{Units: []Unit{{Slot: slot, ID: attacker, Tier: "IV", Level: 100}}},
			Enemy:  Side{Units: []Unit{mother}, Renown: renown},
		})
		if err != nil || health != want {
			t.Errorf("against %s: %d health, %v, want %d", attacker, health, err, want)
		}
	}
	if _, err := d.EnemyGiantFightHealth(Replay{Enemy: Side{Units: []Unit{{ID: "UNIT_NOBODY"}}}}); err == nil {
		t.Error("an unknown giant has fight health")
	}
}
