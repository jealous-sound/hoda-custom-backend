package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/economy"
)

type guildBossBoard struct {
	Week        int64 `json:"week"`
	WeekEnd     int64 `json:"week_end"`
	Boss        int   `json:"boss"`
	AttacksLeft int   `json:"attacks_left"`
	InGuild     bool  `json:"in_guild"`
	Me          struct {
		Damage         int64 `json:"damage"`
		GuildDamage    int64 `json:"guild_damage"`
		Attacks        int   `json:"attacks"`
		MilestonesPaid int   `json:"milestones_paid"`
	} `json:"me"`
	Guild *struct {
		Damage  int64 `json:"damage"`
		Health  int64 `json:"health"`
		Cleared int   `json:"tiers"`
		Active  int   `json:"active"`
	} `json:"guild"`
	Health    int64   `json:"health"`
	MemberCap int64   `json:"member_cap"`
	Tiers     []int64 `json:"tiers"`
	Members   []struct {
		ID     string `json:"id"`
		Damage int64  `json:"damage"`
	} `json:"members"`
	Claimable []struct {
		Week           int64 `json:"week"`
		Boss           int   `json:"boss"`
		MilestonesFrom int   `json:"milestones_from"`
		Milestones     int   `json:"milestones"`
		TiersFrom      int   `json:"tiers_from"`
		Tiers          int   `json:"tiers"`
	} `json:"claimable"`
}

func (h *harness) bossBoard(player, token string) guildBossBoard {
	h.t.Helper()
	response, body := h.do("GET", "/v1/players/"+player+"/guild/boss", token, "", "")
	expectStatus(h.t, response, body, http.StatusOK)
	var board guildBossBoard
	if err := json.Unmarshal([]byte(body), &board); err != nil {
		h.t.Fatal(err)
	}
	return board
}

func (h *harness) bossStart(player string) economy.BattleStartRequest {
	h.t.Helper()
	rules := &h.catalog().GuildBoss
	boss := rules.BossFor(rules.Week(h.now.Unix()))
	return economy.BattleStartRequest{
		Mode: economy.BattleGuildBoss, Squad: h.storedSquad(player), Enemy: boss.Enemy(), Changer: boss.Favoured,
	}
}

func (h *harness) startBoss(player, token string, revision int64, id string, seed uint32) (*http.Response, string) {
	h.t.Helper()
	*h.seed = seed
	fields := map[string]any{}
	raw, _ := json.Marshal(h.bossStart(player))
	_ = json.Unmarshal(raw, &fields)
	fields["request_id"], fields["action"] = id+"-start", economy.ActionBattleStart
	raw, _ = json.Marshal(fields)
	return h.do("POST", "/v1/players/"+player+"/actions", token, fmt.Sprint(revision), string(raw))
}

type bossFight struct {
	revision int64
	outcome  battle.Outcome
	hit      *economy.BossHit
}

func (h *harness) fightBoss(player, token string, revision int64, id string, seed uint32) bossFight {
	h.t.Helper()
	request := h.bossStart(player)
	response, reply := h.startBoss(player, token, revision, id, seed)
	expectStatus(h.t, response, reply, http.StatusOK)
	var started struct {
		Revision int64 `json:"revision"`
		Granted  struct {
			BattleID int64 `json:"battle_id"`
		} `json:"granted"`
	}
	if err := json.Unmarshal([]byte(reply), &started); err != nil {
		h.t.Fatal(err)
	}
	outcome, err := h.catalog().Battle.Run(battle.Replay{
		Seed: seed, Player: request.Squad, Enemy: request.Enemy, Changer: request.Changer,
	})
	if err != nil {
		h.t.Fatal(err)
	}
	finish := fmt.Sprintf(`{"request_id":"%s-finish","action":"battle","battle_id":%d,"won":%v,"crit_gold":%d}`,
		id, started.Granted.BattleID, outcome.Won, battle.CritGoldFor(outcome.Crits))
	response, reply = h.do("POST", "/v1/players/"+player+"/actions", token, fmt.Sprint(started.Revision), finish)
	expectStatus(h.t, response, reply, http.StatusOK)
	var finished struct {
		Revision int64 `json:"revision"`
		Granted  struct {
			Gold int64            `json:"gold"`
			XP   int64            `json:"xp"`
			Boss *economy.BossHit `json:"boss"`
		} `json:"granted"`
	}
	if err := json.Unmarshal([]byte(reply), &finished); err != nil {
		h.t.Fatal(err)
	}
	if finished.Granted.Boss == nil || finished.Granted.Gold != 0 || finished.Granted.XP != 0 {
		h.t.Fatalf("finish reply %s", reply)
	}
	return bossFight{revision: finished.Revision, outcome: outcome, hit: finished.Granted.Boss}
}

func (h *harness) guildFromLastWeek(t *testing.T) (leader, ally, guildID string) {
	t.Helper()
	rules := &h.catalog().GuildBoss
	*h.now = time.Unix(rules.WeekStart(rules.Week(fixedNow.Unix()))-3600, 0)
	leader, ally, guildID = h.guildWithAlly(t)
	*h.now = fixedNow
	return leader, ally, guildID
}

func TestGuildBossAttacksDrainTheGuildsHealthByTheReplayedDamage(t *testing.T) {
	h := newHarness(t)
	leader, ally, _ := h.guildFromLastWeek(t)
	rules := &h.catalog().GuildBoss
	before := h.bossBoard("local", leader)
	if !before.InGuild || before.AttacksLeft != rules.AttacksPerDay || before.Guild != nil ||
		before.Health != rules.MemberShare*2 || before.MemberCap != rules.MemberShare*rules.MemberCapPct/100 ||
		len(before.Tiers) != len(rules.Tiers) || before.Tiers[len(before.Tiers)-1] != before.Health {
		t.Fatalf("board before = %+v", before)
	}
	fightHealth := rules.BossFor(before.Week).Health
	revision := int64(2)
	var damage int64
	for attack := range rules.AttacksPerDay {
		fight := h.fightBoss("local", leader, revision, fmt.Sprintf("boss-%d", attack), uint32(11+attack))
		if fight.hit.Damage != min(fight.outcome.Damage, fightHealth) || fight.hit.Damage <= 0 {
			t.Fatalf("attack %d hit %+v from %d damage", attack, fight.hit, fight.outcome.Damage)
		}
		revision, damage = fight.revision, damage+fight.hit.Damage
	}
	response, body := h.startBoss("local", leader, revision, "boss-extra", 99)
	expectStatus(t, response, body, http.StatusUnprocessableEntity)

	board := h.bossBoard("local", leader)
	if board.AttacksLeft != 0 || board.Me.Damage != damage || board.Me.GuildDamage != damage ||
		board.Me.Attacks != 3 || board.Guild == nil || board.Guild.Damage != min(damage, board.MemberCap) ||
		board.Guild.Health != before.Health || board.Guild.Active != 2 {
		t.Fatalf("board after = %+v, want %d damage", board, damage)
	}
	if len(board.Members) != 2 || board.Members[0].ID != "local" || h.bossBoard("ally", ally).Guild == nil {
		t.Fatalf("members = %+v", board.Members)
	}

	*h.now = fixedNow.Add(24 * time.Hour)
	if h.bossBoard("local", leader).AttacksLeft != rules.AttacksPerDay {
		t.Fatal("attacks did not come back the next day")
	}
}

func TestGuildBossNeedsAGuild(t *testing.T) {
	h := newHarness(t)
	token := h.guildPlayer("local", "Hawke", 9, 10)
	response, body := h.startBoss("local", token, 1, "boss-alone", 5)
	expectStatus(t, response, body, http.StatusUnprocessableEntity)
	if board := h.bossBoard("local", token); board.InGuild || board.Guild != nil {
		t.Fatalf("board = %+v", board)
	}
}

func TestGuildBossMilestonesPayNowAndTierChestsAfterTheWeek(t *testing.T) {
	h := newHarness(t)
	leader, ally, _ := h.guildFromLastWeek(t)
	rules := &h.catalog().GuildBoss
	revision, allyRevision := int64(2), int64(1)
	for attack := range rules.AttacksPerDay {
		revision = h.fightBoss("local", leader, revision, fmt.Sprintf("boss-%d", attack), uint32(21+attack)).revision
		allyRevision = h.fightBoss("ally", ally, allyRevision, fmt.Sprintf("ally-%d", attack), uint32(31+attack)).revision
	}
	board := h.bossBoard("local", leader)
	if board.Guild == nil || board.Guild.Cleared == 0 || board.Guild.Cleared != clearedBy(board.Tiers, board.Guild.Damage) {
		t.Fatalf("two members' attacks should clear a chest: %+v of %v", board.Guild, board.Tiers)
	}
	if len(board.Claimable) != 1 || board.Claimable[0].Milestones == 0 || board.Claimable[0].Tiers != 0 {
		t.Fatalf("claimable during the week = %+v (%d damage)", board.Claimable, board.Me.Damage)
	}
	if board.Claimable[0].Boss != board.Boss || board.Claimable[0].MilestonesFrom != 0 {
		t.Fatalf("claimable during the week = %+v, want boss %d from the first milestone", board.Claimable, board.Boss)
	}
	milestones := board.Claimable[0].Milestones
	var wantGems int64
	for _, milestone := range rules.Milestones[:milestones] {
		wantGems += int64(milestone.Gems)
	}
	claim := fmt.Sprintf(`{"request_id":"boss-claim-1","week":%d}`, board.Week)
	response, body := h.do("POST", "/v1/players/local/guild/boss/claim", leader, fmt.Sprint(revision), claim)
	expectStatus(t, response, body, http.StatusOK)
	var claimed revisioned
	if err := json.Unmarshal([]byte(body), &claimed); err != nil {
		t.Fatal(err)
	}
	if claimed.Granted.Gems != wantGems {
		t.Fatalf("claimed %+v, want %d gems for %d milestones", claimed.Granted, wantGems, milestones)
	}
	response, body = h.do("POST", "/v1/players/local/guild/boss/claim", leader, fmt.Sprint(claimed.Revision), claim)
	expectStatus(t, response, body, http.StatusOK)
	again := `{"request_id":"boss-claim-2","week":` + fmt.Sprint(board.Week) + `}`
	response, body = h.do("POST", "/v1/players/local/guild/boss/claim", leader, fmt.Sprint(claimed.Revision), again)
	expectStatus(t, response, body, http.StatusUnprocessableEntity)

	*h.now = time.Unix(board.WeekEnd, 0)
	after := h.bossBoard("local", leader)
	if after.Week != board.Week+1 || after.Me.Damage != 0 {
		t.Fatalf("the next week = %+v", after)
	}
	if len(after.Claimable) != 1 || after.Claimable[0].Tiers != board.Guild.Cleared {
		t.Fatalf("claimable after the week = %+v, want %d tiers", after.Claimable, board.Guild.Cleared)
	}
	if left := after.Claimable[0]; left.Boss != board.Boss || left.TiersFrom != 0 || left.Milestones != 0 {
		t.Fatalf("claimable after the week = %+v, want only boss %d's chests", left, board.Boss)
	}
}

func clearedBy(thresholds []int64, damage int64) int {
	cleared := 0
	for _, threshold := range thresholds {
		if damage >= threshold {
			cleared++
		}
	}
	return cleared
}

func TestGuildBossDamageFromAMemberWhoJoinedThisWeekStaysPersonal(t *testing.T) {
	h := newHarness(t)
	_, _, guildID := h.guildFromLastWeek(t)
	latecomer := h.guildPlayer("late", "Sebastian", 9, 10)
	response, body := h.do("POST", "/v1/players/late/guilds/"+guildID+"/join", latecomer, "", `{}`)
	expectStatus(t, response, body, http.StatusOK)
	fight := h.fightBoss("late", latecomer, 1, "late-boss", 41)
	board := h.bossBoard("late", latecomer)
	if board.Me.Damage != fight.hit.Damage || board.Me.GuildDamage != 0 || board.Guild != nil {
		t.Fatalf("latecomer board = %+v, want %d personal damage and no guild credit", board, fight.hit.Damage)
	}
	*h.now = time.Unix(board.WeekEnd, 0)
	for _, claimable := range h.bossBoard("late", latecomer).Claimable {
		if claimable.Tiers != 0 {
			t.Fatalf("latecomer claimable = %+v", claimable)
		}
	}
}

func TestGuildBossFightsLeaveTheBattleDamageMissionAlone(t *testing.T) {
	h := newHarness(t)
	leader, _, _ := h.guildFromLastWeek(t)
	h.fightBoss("local", leader, 2, "boss-mission", 51)
	record, err := h.profiles.Get("local")
	if err != nil {
		t.Fatal(err)
	}
	var stored struct {
		Missions struct {
			Counters map[string]float64 `json:"counters"`
		} `json:"missions"`
	}
	if err := json.Unmarshal(record.Profile, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Missions.Counters["battle_damage"] != 0 || stored.Missions.Counters["battle_days"] != 1 {
		t.Fatalf("counters = %v", stored.Missions.Counters)
	}
}
