package economy

import (
	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	BattleGuildBoss             = "guild_boss"
	NoBossAttacks   RefusalCode = "no_boss_attacks"
)

type BossHit struct {
	Week   int64 `json:"week"`
	Boss   int   `json:"boss"`
	Damage int64 `json:"damage"`
}

func BossAttacksLeft(server *profile.ServerState, attacksPerDay int, now int64) int {
	if server.BossDay != pvpDay(now) {
		return attacksPerDay
	}
	return max(attacksPerDay-server.BossAttacks, 0)
}

func (p *player) startGuildBoss() (battleStart, error) {
	rules := &p.catalog.GuildBoss
	if BossAttacksLeft(p.server, rules.AttacksPerDay, p.now.Unix()) <= 0 {
		return battleStart{}, refuse(NoBossAttacks, "no guild boss attacks left today")
	}
	week := rules.Week(p.now.Unix())
	boss := rules.BossFor(week)
	pending := profile.PendingBattle{Step: rules.BossIndex(week)}
	return battleStart{pending: pending, enemy: boss.Enemy(), changer: boss.Favoured}, nil
}

func (p *player) spendBossAttack() {
	day := pvpDay(p.now.Unix())
	if p.server.BossDay != day {
		p.server.BossDay, p.server.BossAttacks = day, 0
	}
	p.server.BossAttacks++
}

func (p *player) settleGuildBoss(pending profile.PendingBattle, outcome battle.Outcome) BattleResult {
	rules := &p.catalog.GuildBoss
	week := rules.Week(pending.StartedAt)
	return BattleResult{Boss: &BossHit{
		Week: week, Boss: rules.BossIndex(week),
		Damage: min(max(outcome.Damage, 0), p.bossFightHealth(pending.Replay)),
	}}
}

func (p *player) bossFightHealth(replay battle.Replay) int64 {
	health, err := p.catalog.Battle.EnemyGiantFightHealth(replay)
	if err != nil {
		return 0
	}
	return health
}
