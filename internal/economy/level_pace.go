package economy

const (
	levelPaceField = "level_pace"

	LevelPaceChoosing    = "choosing"
	LevelPaceAccelerated = "accelerated"
	LevelPaceClassic     = "classic"
)

func (a *account) xpToFinishLevel(level int) int64 {
	if a.pace == LevelPaceClassic {
		return a.classic.XPToFinish(level)
	}
	return cumulativeXPThroughLevel(level)
}

func (a *account) climbToEarnedLevel() {
	for a.Level < MaxPlayerLevel && a.Experience >= a.xpToFinishLevel(a.Level) {
		a.Level++
	}
}

func acceleratedLevel(experience int64) int {
	return clampLevel(virtualLevel(experience))
}

func (a *account) levelForPvp() int {
	if a.pace == LevelPaceClassic {
		return acceleratedLevel(a.Experience)
	}
	return a.Level
}

func (p *player) awardAccountXP(xp int64) error {
	levelBefore := p.account.Level
	p.account.awardBattleXP(xp)
	return p.payClassicLevels(levelBefore)
}

func (p *player) payClassicLevels(levelBefore int) error {
	if p.account.pace != LevelPaceClassic {
		return nil
	}
	reward := p.catalog.ClassicLevels.RewardBetween(levelBefore, p.account.Level)
	p.addGold(int64(reward.Gold))
	for _, prize := range reward.Prizes {
		if err := p.addVoucher(prize.Index, prize.Count); err != nil {
			return err
		}
	}
	return nil
}

type LevelPaceRequest struct {
	Pace string `json:"pace"`
}

func (p *player) ChooseLevelPace(request LevelPaceRequest) (BattleResult, error) {
	a := p.account
	if a.pace != LevelPaceChoosing {
		return BattleResult{}, refuse(Unavailable, "this account cannot choose its level pace")
	}
	switch request.Pace {
	case LevelPaceAccelerated:
		a.pace = LevelPaceAccelerated
		return BattleResult{}, nil
	case LevelPaceClassic:
		a.pace = LevelPaceClassic
		a.Level = newPlayerLevel
		a.climbToEarnedLevel()
		a.EnergyMax = energyMaxWith(a.Level, a.renown)
		a.Energy = min(a.Energy, a.EnergyMax)
		return BattleResult{}, p.payClassicLevels(newPlayerLevel)
	}
	return BattleResult{}, refuse(Unavailable, "no level pace %q", request.Pace)
}

func accountPace(section document) string {
	switch pace, _ := section[levelPaceField].(string); pace {
	case LevelPaceChoosing, LevelPaceClassic:
		return pace
	}
	return LevelPaceAccelerated
}

func (a *account) asked() bool {
	_, asked := a.doc[levelPaceField]
	return asked
}
