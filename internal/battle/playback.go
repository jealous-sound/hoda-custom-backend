package battle

import "time"

const (
	clientFastSpeed         = 3
	clientCombatCameraTime  = 500 * time.Millisecond
	clientIntroDelay        = time.Second
	clientMessageTime       = 1060 * time.Millisecond
	clientDelayAfterTurn    = 250 * time.Millisecond
	wornOffAilments         = ailUnstunned | ailUncursePower | ailUncurseHealth
	clientTimeBeforeActions = clientCombatCameraTime + clientIntroDelay
)

func (a *Action) showsDamage() bool {
	for i := range a.Targets {
		if a.Targets[i].HealthDelta+a.Targets[i].HealthFactionDelta < 0 {
			return true
		}
	}
	return false
}

func (a *Action) wearsOff() bool {
	return a.Ailments&wornOffAilments != 0
}

func (a *Action) continuesTurnOf(previous *Action) bool {
	return !a.NewRound && !a.wearsOff() && a.Actor == previous.Actor
}

func shortestPlayback(actions []Action) time.Duration {
	normalSpeed := clientTimeBeforeActions
	for i := range actions {
		a := &actions[i]
		if a.NewRound {
			continue
		}
		if !a.wearsOff() && a.showsDamage() {
			normalSpeed += clientMessageTime
		}
		turnGoesOn := !a.wearsOff() && i+1 < len(actions) && actions[i+1].continuesTurnOf(a)
		if !turnGoesOn {
			normalSpeed += clientDelayAfterTurn
		}
	}
	return normalSpeed / clientFastSpeed
}
