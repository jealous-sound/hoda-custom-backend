package economy

import (
	"testing"

	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

func TestVoidingTheRunningEventZeroesItsBannersAndKeepsTheMilestones(t *testing.T) {
	rules := &mustCatalog(t).Pvp
	running := ruleNow.Unix() / rules.Events.DurationSeconds
	server := &profile.ServerState{
		PvpEvent:   profile.PvpEventState{Cycle: running, Banners: 900, MilestonesPaid: 3},
		PvpResults: []profile.PvpEventResult{{Cycle: running - 1, Banners: 40, Claimed: true}},
	}
	voided, err := VoidEventResult(rules, server, running, ruleNow)
	if err != nil {
		t.Fatal(err)
	}
	if voided != (VoidedEvent{Cycle: running, Banners: 900, Running: true}) ||
		server.PvpEvent != (profile.PvpEventState{Cycle: running, MilestonesPaid: 3}) {
		t.Fatalf("voided %+v leaving %+v", voided, server.PvpEvent)
	}

	claimed, err := VoidEventResult(rules, server, running-1, ruleNow)
	if err != nil || claimed != (VoidedEvent{Cycle: running - 1, Banners: 40, WasClaimed: true}) ||
		server.PvpResults[0] != (profile.PvpEventResult{Cycle: running - 1, Claimed: true}) {
		t.Fatalf("voiding a claimed event gave %+v %v leaving %+v", claimed, err, server.PvpResults)
	}
	if _, err := VoidEventResult(rules, server, running-2, ruleNow); refusalCode(err) != Unavailable {
		t.Fatalf("voiding an event the player never played: %v", err)
	}
}
