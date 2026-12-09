package api

import (
	"net/http"
	"testing"

	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

func (h *harness) checkedBattles(player string, checks profile.BattleChecks) {
	h.t.Helper()
	if _, err := h.profiles.Transact(player, func(record *profile.Record) error {
		record.Server.BattleChecks = checks
		return nil
	}); err != nil {
		h.t.Fatal(err)
	}
}

func TestPlayersWhoseBattlesKeepMismatchingAreFlaggedForTheAdmin(t *testing.T) {
	h := newMaintenanceHarness(t)
	h.storedPlayer("scripted", "Krypto", rivalTrophies, 1)
	h.storedPlayer("unlucky", "Faraon", rivalTrophies, 1)
	h.storedPlayer("quiet", "Varric", rivalTrophies, 1)
	scripted := profile.BattleChecks{Finished: 300, Mismatched: 290, Abandoned: 4, LastMismatchAt: 1_900_000_000}
	for range profile.RecentBattlesChecked {
		scripted.Recent = scripted.Recent<<1 | 1
	}
	h.checkedBattles("scripted", scripted)
	h.checkedBattles("unlucky", profile.BattleChecks{Finished: 80, Mismatched: 3, Recent: 0b101, LastMismatchAt: 5})

	players := h.listedPlayers()
	want := adminBattleChecks{
		Finished: 300, Mismatched: 290, Abandoned: 4, RecentFinished: profile.RecentBattlesChecked,
		RecentMismatches: profile.RecentBattlesChecked, LastMismatchAt: 1_900_000_000,
	}
	if got := players["scripted"]; !got.Flagged || got.BattleChecks != want {
		t.Fatalf("scripted player = %+v %+v, want flagged with %+v", got.Flagged, got.BattleChecks, want)
	}
	if got := players["unlucky"]; got.Flagged || got.BattleChecks.RecentMismatches != 2 {
		t.Fatalf("a player with two recent mismatches = %+v %+v", got.Flagged, got.BattleChecks)
	}
	if got := players["quiet"]; got.Flagged || got.BattleChecks != (adminBattleChecks{}) {
		t.Fatalf("a player with no battles = %+v %+v", got.Flagged, got.BattleChecks)
	}

	flagged := h.overview().Flagged
	if len(flagged) != 1 || flagged[0].PlayerID != "scripted" || flagged[0].Name != "Krypto" ||
		flagged[0].RecentMismatches != profile.RecentBattlesChecked {
		t.Fatalf("overview flags %+v, want only the scripted player", flagged)
	}
	var detail playerReply
	h.adminRead(adminPlayersPath+"/scripted", &detail)
	if !detail.Player.Flagged {
		t.Fatalf("the player detail does not carry the flag: %+v", detail.Player)
	}
	response, body := h.do("GET", adminOverviewPath, "", "", "")
	if response.StatusCode == http.StatusOK {
		t.Fatalf("the overview answered without the token: %s", body)
	}
}
