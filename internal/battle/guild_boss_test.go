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
