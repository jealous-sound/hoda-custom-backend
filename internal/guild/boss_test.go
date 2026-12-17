package guild

import (
	"encoding/json"
	"testing"
)

const (
	bossWeek   = int64(2976)
	activeDays = int64(7 * 86400)
)

var testBar = BossBar{MemberShare: 1000, MemberCapPct: 150, TierPcts: []int64{10, 25, 100}, ActiveWindow: activeDays}

func reachEvery(step int64) BossReach {
	return func(damage int64) int { return int(min(damage/step, 3)) }
}

func bossHit(damage, now int64) BossHit {
	return BossHit{Week: bossWeek, WeekStart: start, Damage: damage, Now: now}
}

func bossEvents(g *Guild, event string) []Message {
	events := []Message{}
	for _, m := range g.Messages {
		if m.Title == "HODA_GUILD_CHAT_EVENT_"+event+"_TITLE" {
			events = append(events, m)
		}
	}
	return events
}

func TestBossDamageDrainsTheGuildsSharedHealth(t *testing.T) {
	s, g := guildWithOfficer(t)
	s.CreditBoss(leader, bossHit(200, start+10), testBar)
	standing, found := s.BossGuild(bossWeek, g.ID, testBar)
	if !found || standing.Active != 3 || standing.Health != 3000 || standing.Dealt != 200 ||
		standing.HealthLeft() != 2800 || standing.Cleared != 0 {
		t.Fatalf("standing = %+v", standing)
	}
	s.CreditBoss(officer, bossHit(600, start+20), testBar)
	standing, _ = s.BossGuild(bossWeek, g.ID, testBar)
	if standing.Cleared != 2 || standing.Dealt != 800 || standing.HealthLeft() != 2200 {
		t.Fatalf("800 of 3000 health over chests at 300 and 750: %+v", standing)
	}
	if events := bossEvents(g, bossTierEvent); len(events) != 2 || events[1].Params[1].Text != "2" {
		t.Fatalf("tier events = %+v", events)
	}
}

func TestTheBlowThatEmptiesTheBarSlaysTheBoss(t *testing.T) {
	s, g := guildWithOfficer(t)
	s.CreditBoss(leader, bossHit(1500, start+10), testBar)
	s.CreditBoss(officer, bossHit(1500, start+20), testBar)
	standing, _ := s.BossGuild(bossWeek, g.ID, testBar)
	if standing.Cleared != 3 || standing.HealthLeft() != 0 {
		t.Fatalf("standing = %+v", standing)
	}
	slain := bossEvents(g, bossSlainEvent)
	if len(slain) != 1 || slain[0].Params[0].Text != officer.Name || len(bossEvents(g, bossTierEvent)) != 2 {
		t.Fatalf("slain events = %+v", slain)
	}
}

func TestBossHealthCountsActiveMembersAndEveryMemberWhoAttacks(t *testing.T) {
	s, g := guildWithOfficer(t)
	later := start + activeDays + 100
	g.see(leader, later)
	s.CreditBoss(leader, bossHit(50, later), testBar)
	standing, _ := s.BossGuild(bossWeek, g.ID, testBar)
	if standing.Active != 1 || standing.Health != 1000 {
		t.Fatalf("standing = %+v, want only the leader who logged in this week", standing)
	}
	g.see(officer, later+5)
	s.CreditBoss(officer, bossHit(50, later+10), testBar)
	standing, _ = s.BossGuild(bossWeek, g.ID, testBar)
	if standing.Active != 2 || standing.Health != 2000 {
		t.Fatalf("standing = %+v, want the officer who attacked counted too", standing)
	}
	if got := testBar.Health(0); got != 1000 {
		t.Fatalf("an empty guild still faces one member's share, got %d", got)
	}
	if got := testBar.Health(45); got != 1000*MaxMembers {
		t.Fatalf("a full guild caps at %d members, got %d", MaxMembers, got)
	}
	if got := testBar.Thresholds(1); got[0] != 100 || got[2] != 1000 {
		t.Fatalf("thresholds = %v", got)
	}
}

func TestBossDamageCountsForTheFirstGuildOfTheWeekOnly(t *testing.T) {
	s, g := guildWithOfficer(t)
	rival, err := s.Create(Player{ID: "rival", Name: "Anders", Level: 9}, openSettings("Mages"), start)
	must(t, err)
	s.CreditBoss(member, bossHit(100, start+10), testBar)
	must(t, s.Leave(member, start+20))
	must(t, s.Join(member, rival.ID, "", start+30))
	s.CreditBoss(member, bossHit(40, start+40), testBar)
	record := s.BossRecord(bossWeek, member.ID)
	if record.Damage != 140 || record.GuildDamage != 100 || record.Guild != g.ID || record.Attacks != 2 {
		t.Fatalf("record = %+v", record)
	}
	if _, found := s.BossGuild(bossWeek, rival.ID, testBar); found {
		t.Fatal("the second guild of the week was credited")
	}
	members := s.BossMembers(bossWeek, g.ID)
	if len(members) != 3 || members[0].PlayerID != member.ID || members[0].Damage != 100 {
		t.Fatalf("members = %+v", members)
	}
}

func TestEachMembersDamageCountsUpToTheirCap(t *testing.T) {
	s, g := guildWithOfficer(t)
	s.CreditBoss(leader, bossHit(1200, start+10), testBar)
	s.CreditBoss(leader, bossHit(900, start+20), testBar)
	s.CreditBoss(member, bossHit(30, start+30), testBar)
	standing, _ := s.BossGuild(bossWeek, g.ID, testBar)
	if standing.Dealt != 1530 {
		t.Fatalf("guild damage = %d, want the leader capped at 1500 plus 30", standing.Dealt)
	}
	if s.BossRecord(bossWeek, leader.ID).Damage != 2100 {
		t.Fatal("the cap trimmed personal damage")
	}
}

func TestBossGuildsRankByChestsThenTheShareOfHealthTaken(t *testing.T) {
	s, g := guildWithOfficer(t)
	small, err := s.Create(Player{ID: "rival", Name: "Anders", Level: 9}, openSettings("Mages"), start)
	must(t, err)
	s.CreditBoss(leader, bossHit(250, start+10), testBar)
	s.CreditBoss(Player{ID: "rival", Name: "Anders"}, bossHit(240, start+20), testBar)
	standings := s.BossStandings(bossWeek, testBar)
	if len(standings) != 2 || standings[0].GuildID != small.ID || standings[1].GuildID != g.ID {
		t.Fatalf("standings = %+v, want the one-member guild first with 24%% of its health taken", standings)
	}
}

func TestBossRewardsPayOnceAndTierChestsWaitForTheWeekEnd(t *testing.T) {
	s, _ := guildWithOfficer(t)
	s.CreditBoss(leader, bossHit(250, start+10), testBar)
	s.CreditBoss(officer, bossHit(100, start+20), testBar)
	claim, found := s.ClaimBoss(bossWeek, leader.ID, reachEvery(100), false, testBar)
	if !found || claim.MilestonesFrom != 0 || claim.MilestonesTo != 2 || claim.TiersTo != 0 {
		t.Fatalf("claim during the week = %+v", claim)
	}
	if _, found := s.ClaimBoss(bossWeek, leader.ID, reachEvery(100), false, testBar); found {
		t.Fatal("milestones paid twice")
	}
	claim, found = s.ClaimBoss(bossWeek, leader.ID, reachEvery(100), true, testBar)
	if !found || claim.MilestonesTo != 2 || claim.TiersFrom != 0 || claim.TiersTo != 1 {
		t.Fatalf("claim after the week = %+v", claim)
	}
	if _, found := s.ClaimBoss(bossWeek, member.ID, reachEvery(100), true, testBar); found {
		t.Fatal("a member who never attacked got the guild's chests")
	}
	if _, found := s.ClaimBoss(bossWeek, leader.ID, reachEvery(100), true, testBar); found {
		t.Fatal("tier chests paid twice")
	}
}

func TestBossKeepsTheRecentWeeksApartFromClones(t *testing.T) {
	s, _ := guildWithOfficer(t)
	for week := range int64(BossWeeksKept + 2) {
		s.CreditBoss(leader, BossHit{Week: week, WeekStart: start, Damage: 10, Now: start}, testBar)
	}
	if len(s.BossWeeks) != BossWeeksKept || s.BossWeeks[0].Week != 2 {
		t.Fatalf("kept %d weeks from week %d", len(s.BossWeeks), s.BossWeeks[0].Week)
	}
	copied := s.clone()
	copied.BossWeeks[0].Records[leader.ID].Damage = 99
	copied.BossWeeks[0].Entries[0].Announced = 9
	if s.BossRecord(2, leader.ID).Damage != 10 || s.BossWeeks[0].Entries[0].Announced != 0 {
		t.Fatal("a clone shares boss tallies")
	}
}

func TestBossDamageCountsOnlyForMembersFromBeforeTheWeek(t *testing.T) {
	s, g := guildWithOfficer(t)
	s.CreditBoss(leader, bossHit(1500, start+10), testBar)
	s.CreditBoss(officer, bossHit(1500, start+20), testBar)
	latecomer := Player{ID: "latecomer", Name: "Sebastian", Level: 9}
	must(t, s.Join(latecomer, g.ID, "", start+30))
	s.CreditBoss(latecomer, bossHit(5, start+40), testBar)
	record := s.BossRecord(bossWeek, latecomer.ID)
	if record.Damage != 5 || record.Attacks != 1 || record.Guild != "" || record.GuildDamage != 0 {
		t.Fatalf("latecomer record = %+v, want personal damage only", record)
	}
	if claim, _ := s.ClaimBoss(bossWeek, latecomer.ID, reachEvery(100), true, testBar); claim.TiersTo != 0 {
		t.Fatalf("a member who joined during the week claimed %+v", claim)
	}
	if claim, _ := s.ClaimBoss(bossWeek, leader.ID, reachEvery(100), true, testBar); claim.TiersTo != 3 {
		t.Fatalf("leader claim = %+v, want all 3 chests", claim)
	}
}

func TestBossDamageNeverFollowsAMoveToAnotherGuild(t *testing.T) {
	s, _ := guildWithOfficer(t)
	rival, err := s.Create(Player{ID: "rival", Name: "Anders", Level: 9}, openSettings("Mages"), start)
	must(t, err)
	must(t, s.Leave(member, start+20))
	must(t, s.Join(member, rival.ID, "", start+30))
	s.CreditBoss(member, bossHit(400, start+40), testBar)
	if _, found := s.BossGuild(bossWeek, rival.ID, testBar); found {
		t.Fatal("a hit landed for a guild joined during the week")
	}
	if record := s.BossRecord(bossWeek, member.ID); record.Guild != "" || record.Damage != 400 {
		t.Fatalf("record = %+v", record)
	}
}

func TestBossChestsCloseAgainWhenMoreMembersAttack(t *testing.T) {
	s, g := guildWithOfficer(t)
	later := start + activeDays + 100
	g.see(leader, later)
	s.CreditBoss(leader, bossHit(1000, later), testBar)
	if standing, _ := s.BossGuild(bossWeek, g.ID, testBar); standing.Cleared != 3 {
		t.Fatalf("one active member's share = %+v", standing)
	}
	s.CreditBoss(officer, bossHit(1, later+10), testBar)
	s.CreditBoss(member, bossHit(1, later+20), testBar)
	standing, _ := s.BossGuild(bossWeek, g.ID, testBar)
	if standing.Active != 3 || standing.Health != 3000 || standing.Cleared != 2 {
		t.Fatalf("standing = %+v, want three shares with 1002 dealt", standing)
	}
	if claim, _ := s.ClaimBoss(bossWeek, member.ID, reachEvery(100), true, testBar); claim.TiersTo != 2 {
		t.Fatalf("member claim = %+v, want the 2 chests the three shares cleared", claim)
	}
	if slain := bossEvents(g, bossSlainEvent); len(slain) != 1 {
		t.Fatalf("slain events = %+v", slain)
	}
}

func TestBossHitForAWeekNoLongerKeptChangesNothing(t *testing.T) {
	s, g := guildWithOfficer(t)
	for week := range int64(BossWeeksKept) {
		s.CreditBoss(leader, BossHit{Week: week + 10, WeekStart: start, Damage: 1, Now: start}, testBar)
	}
	messages := len(g.Messages)
	s.CreditBoss(officer, BossHit{Week: 2, WeekStart: start, Damage: 3000, Now: start}, testBar)
	if len(s.BossWeeks) != BossWeeksKept || s.BossWeeks[0].Week != 10 || len(g.Messages) != messages {
		t.Fatalf("weeks from %d, %d new messages", s.BossWeeks[0].Week, len(g.Messages)-messages)
	}
}

func TestNullBossRowsAreDroppedOnLoad(t *testing.T) {
	var s State
	raw := `{"boss_weeks":[null,{"week":3,"guilds":[null,{"guild_id":"g"}],"players":{"a":null,"b":{"damage":4}}}]}`
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatal(err)
	}
	s.normalize()
	if len(s.BossWeeks) != 1 || len(s.BossWeeks[0].Entries) != 1 || len(s.BossWeeks[0].Records) != 1 {
		t.Fatalf("boss weeks = %+v", s.BossWeeks)
	}
	_ = s.clone()
}
