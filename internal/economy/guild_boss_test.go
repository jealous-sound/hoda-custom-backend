package economy

import (
	"math"
	"testing"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

func TestOneBossAttackIsCreditedUpToTheHealthTheBossFightsWith(t *testing.T) {
	c := mustCatalog(t)
	p := &player{catalog: c}
	for week := range int64(len(c.GuildBoss.Bosses)) {
		boss := c.GuildBoss.BossFor(week)
		pending := profile.PendingBattle{
			Mode: BattleGuildBoss, StartedAt: c.GuildBoss.WeekStart(week),
			Replay: battle.Replay{Player: fixtureSquad(), Enemy: boss.Enemy(), Changer: boss.Favoured},
		}
		fightHealth, err := c.Battle.EnemyGiantFightHealth(pending.Replay)
		if err != nil {
			t.Fatal(err)
		}
		tunedHealth, err := c.Battle.UnitMaxHealth(boss.Unit, boss.Renown)
		if err != nil || fightHealth <= tunedHealth {
			t.Fatalf("%s fights with %d health, tuned to %d, %v", boss.Unit.ID, fightHealth, tunedHealth, err)
		}
		for dealt, want := range map[int64]int64{
			-1: 0, tunedHealth + 1: tunedHealth + 1, fightHealth: fightHealth, math.MaxInt64: fightHealth,
		} {
			hit := p.settleGuildBoss(pending, battle.Outcome{Damage: dealt}).Boss
			if hit.Damage != want || hit.Week != week {
				t.Errorf("%s: %d damage is credited as %+v, want %d", boss.Unit.ID, dealt, hit, want)
			}
		}
	}
}

func TestABossFightThatNoLongerReplaysIsCreditedNothing(t *testing.T) {
	c := mustCatalog(t)
	p := &player{catalog: c}
	pending := profile.PendingBattle{
		Mode:   BattleGuildBoss,
		Replay: battle.Replay{Player: fixtureSquad(), Enemy: battle.Side{Units: []battle.Unit{{ID: "UNIT_NOBODY"}}}},
	}
	if hit := p.settleGuildBoss(pending, battle.Outcome{Damage: 5}).Boss; hit.Damage != 0 {
		t.Errorf("hit = %+v", hit)
	}
}
