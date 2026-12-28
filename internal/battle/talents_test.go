package battle

import (
	"maps"
	"strings"
	"testing"
)

const everyTalentPoint = 30

func guardianBuild() TalentBuild {
	return TalentBuild{"thick_plate": 5, "shield_wall": 5, "riposte": 1, "second_wind": 5, "shield_brothers": 5, "unyielding": 1}
}

func TestTalentPointsComeFromRawExperience(t *testing.T) {
	rules := loadTestData(t).Talents()
	for _, step := range []struct {
		xp     int64
		points int
	}{{0, 0}, {539, 0}, {540, 1}, {1189, 1}, {1190, 2}, {221539, 29}, {221540, 30}, {1 << 40, 30}} {
		if points := rules.PointsEarned(step.xp); points != step.points {
			t.Errorf("%d XP earns %d points, want %d", step.xp, points, step.points)
		}
	}
}

func TestABuildIsLegalOnlyWithinItsPointsRowsAndPerks(t *testing.T) {
	rules := loadTestData(t).Talents()
	with := func(changes TalentBuild) TalentBuild {
		build := guardianBuild()
		maps.Copy(build, changes)
		return build
	}
	if err := rules.Check(guardianBuild(), 20); err != nil {
		t.Errorf("a full Guardian build is refused: %v", err)
	}
	if err := rules.Check(nil, 0); err != nil {
		t.Errorf("an empty build is refused: %v", err)
	}
	for _, illegal := range []struct {
		label, reason string
		build         TalentBuild
		points        int
	}{
		{"too few points", "spends 20 of 19", guardianBuild(), 19},
		{"an unknown talent", "unknown talent", with(TalentBuild{"godhood": 1}), everyTalentPoint},
		{"a rank past the top", "rank 6 of 5", with(TalentBuild{"thick_plate": 6}), everyTalentPoint},
		{"a zero rank", "rank 0 of 3", with(TalentBuild{"stand_firm": 0}), everyTalentPoint},
		{"a negative rank", "rank -1 of 3", with(TalentBuild{"stand_firm": -1}), everyTalentPoint},
		{"both perks of a pair", "allows one perk", with(TalentBuild{"spiked_armor": 1}), everyTalentPoint},
		{"a closed row", "needs 5 points", TalentBuild{"second_wind": 1}, everyTalentPoint},
		{"a perk that lifts its own row", "needs 10 points", TalentBuild{"thick_plate": 5, "second_wind": 4, "riposte": 1},
			everyTalentPoint},
	} {
		err := rules.Check(illegal.build, illegal.points)
		if err == nil || !strings.Contains(err.Error(), illegal.reason) {
			t.Errorf("%s: got %v, want an error with %q", illegal.label, err, illegal.reason)
		}
	}
}

func TestOnlyStatTalentsReachAGuildBoss(t *testing.T) {
	learned, err := loadTestData(t).Talents().learned(
		TalentBuild{"thick_plate": 5, "shield_wall": 5, "pack_bond": 2, "feral_might": 1, "riposte": 1})
	if err != nil {
		t.Fatal(err)
	}
	kept := TalentBuild{}
	for _, entry := range statTalentsOnly(learned) {
		kept[entry.talent.id] = entry.rank
	}
	if !maps.Equal(kept, TalentBuild{"thick_plate": 5, "pack_bond": 2, "feral_might": 1}) {
		t.Errorf("a guild boss fight keeps %v", kept)
	}
}

func TestTheTalentFileIsReadStrictly(t *testing.T) {
	file := func(talent string) string {
		return `{"version":1,"point_xp":[10],"trees":[{"id":"t","roles":["giant"],"rows":[{"points":0,"talents":[` +
			talent + `]}]}]}`
	}
	if _, err := loadTalents([]byte(file(`{"id":"a","max_rank":1,"effects":{"power_pct":1}}`))); err != nil {
		t.Errorf("a small file is refused: %v", err)
	}
	for _, broken := range []string{
		`{"id":"a","max_rank":1,"effects":{"luck_pct":1}}`,
		`{"id":"a","max_rank":1,"effects":{}}`,
		`{"id":"a","max_rank":0,"effects":{"power_pct":1}}`,
		`{"id":"a","max_rank":1,"hero":{"roles":["giant"]},"effects":{"power_pct":1}}`,
		`{"id":"a","max_rank":1,"heroes":{"roles":["bard"]},"effects":{"power_pct":1}}`,
		`{"id":"a","max_rank":1,"effects":{"power_pct":1}},{"id":"a","max_rank":1,"effects":{"power_pct":1}}`,
	} {
		if _, err := loadTalents([]byte(file(broken))); err == nil {
			t.Errorf("%s loads", broken)
		}
	}
}
