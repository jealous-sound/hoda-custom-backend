package guild

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	bossWeek   = int64(2976)
	activeDays = int64(7 * 86400)
)

var testBar = BossBar{LevelShare: 1000, LevelGrowthPct: 200, Chests: 3, ChestMinAttacks: 1, ActiveWindow: activeDays}

func reachEvery(step int64) BossReach {
	return func(damage int64) int { return int(min(damage/step, 3)) }
}

func bossHit(damage, now int64) BossHit {
	return BossHit{Week: bossWeek, WeekStart: start, Damage: damage, Now: now}
}

type bossFixture struct {
	t     testing.TB
	store *Store
	dir   string
	guild string
}

func newBossFixture(t testing.TB) *bossFixture {
	t.Helper()
	store, dir := storeWithOfficer(t)
	f := &bossFixture{t: t, store: store, dir: dir}
	store.View(func(s *State) { f.guild = s.GuildOf(leader.ID).ID })
	return f
}

func (f *bossFixture) hit(p Player, hit BossHit) {
	f.t.Helper()
	must(f.t, f.store.CreditBoss(p, hit, testBar))
}

func (f *bossFixture) change(change func(*State) error) {
	f.t.Helper()
	must(f.t, f.store.Update(change))
}

func (f *bossFixture) see(p Player, now int64) {
	f.change(func(s *State) error {
		s.GuildOf(p.ID).see(p, now)
		return nil
	})
}

func (f *bossFixture) create(founder Player, name string) string {
	f.t.Helper()
	var id string
	f.change(func(s *State) error {
		g, err := s.Create(founder, openSettings(name), start)
		if err == nil {
			id = g.ID
		}
		return err
	})
	return id
}

func (f *bossFixture) standing(guildID string) (standing BossStanding, found bool) {
	f.store.ViewBoss(func(_ *State, b *BossWeeks) { standing, found = b.Standing(bossWeek, guildID, testBar) })
	return standing, found
}

func (f *bossFixture) standings() (standings []BossStanding) {
	f.store.ViewBoss(func(_ *State, b *BossWeeks) { standings = b.Standings(bossWeek, testBar) })
	return standings
}

func (f *bossFixture) record(playerID string) (record BossRecord) {
	f.store.ViewBoss(func(_ *State, b *BossWeeks) { record = b.Record(bossWeek, playerID) })
	return record
}

func (f *bossFixture) members(guildID string) (members []BossContribution) {
	f.store.ViewBoss(func(s *State, b *BossWeeks) { members = b.Members(s, bossWeek, guildID) })
	return members
}

func (f *bossFixture) weeks() (weeks []int64) {
	f.store.ViewBoss(func(_ *State, b *BossWeeks) {
		for _, w := range b.weeks {
			weeks = append(weeks, w.Week)
		}
	})
	return weeks
}

func (f *bossFixture) claim(playerID string, tiersOpen bool) (BossClaim, bool) {
	f.t.Helper()
	return f.claimWith(testBar, playerID, tiersOpen)
}

func (f *bossFixture) claimWith(bar BossBar, playerID string, tiersOpen bool) (BossClaim, bool) {
	f.t.Helper()
	var paid BossClaim
	claimed, err := f.store.ClaimBoss(bossWeek, playerID, reachEvery(100), tiersOpen, bar,
		func(claim BossClaim) error {
			paid = claim
			return nil
		})
	must(f.t, err)
	return paid, claimed
}

func (f *bossFixture) messages() (count int) {
	f.store.View(func(s *State) { count = len(s.Guild(f.guild).Messages) })
	return count
}

func (f *bossFixture) events(event string) []Message {
	events := []Message{}
	f.store.View(func(s *State) {
		for _, m := range s.Guild(f.guild).Messages {
			if m.Title == "HODA_GUILD_CHAT_EVENT_"+event+"_TITLE" {
				events = append(events, m)
			}
		}
	})
	return events
}

func TestBossDamageBeatsLevelsThatDoubleInHealth(t *testing.T) {
	f := newBossFixture(t)
	f.hit(leader, bossHit(200, start+10))
	standing, found := f.standing(f.guild)
	if !found || standing.Active != 3 || standing.Level != 1 || standing.LevelHealth != 3000 ||
		standing.LevelDealt != 200 || standing.Dealt != 200 || standing.Chests != 0 {
		t.Fatalf("standing = %+v", standing)
	}
	f.hit(officer, bossHit(3000, start+20))
	standing, _ = f.standing(f.guild)
	if standing.Level != 2 || standing.LevelHealth != 6000 || standing.LevelDealt != 200 || standing.Chests != 1 {
		t.Fatalf("3200 dealt beats the 3000 of level 1 and carries 200 into level 2: %+v", standing)
	}
	f.hit(member, bossHit(15000, start+30))
	standing, _ = f.standing(f.guild)
	if standing.Level != 3 || standing.LevelHealth != 12000 || standing.LevelDealt != 9200 || standing.Dealt != 18200 {
		t.Fatalf("18200 dealt is 9200 into level 3: %+v", standing)
	}
	events := f.events(bossLevelEvent)
	if len(events) != 2 || events[0].Params[0].Text != officer.Name || events[0].Params[1].Text != "1" ||
		events[1].Params[0].Text != member.Name || events[1].Params[1].Text != "2" {
		t.Fatalf("level events = %+v", events)
	}
}

func TestOneBigHitBeatsSeveralLevelsAndKeepsTheRest(t *testing.T) {
	f := newBossFixture(t)
	f.hit(leader, bossHit(100000, start+10))
	standing, _ := f.standing(f.guild)
	if standing.Level != 6 || standing.LevelHealth != 96000 || standing.LevelDealt != 7000 || standing.Chests != 3 {
		t.Fatalf("100000 dealt beats 3000+6000+12000+24000+48000 and is 7000 into level 6: %+v", standing)
	}
	if events := f.events(bossLevelEvent); len(events) != 1 || events[0].Params[1].Text != "5" {
		t.Fatalf("one hit should post one event naming the top level beaten: %+v", events)
	}
}

func TestALevelTooBigForInt64IsNeverBeaten(t *testing.T) {
	bar := BossBar{LevelShare: math.MaxInt64 / 2, LevelGrowthPct: 200, Chests: 3}
	level := bar.Level(1, math.MaxInt64)
	if level.Number != 2 || level.Health != math.MaxInt64 || level.HealthLeft() <= 0 {
		t.Fatalf("level = %+v", level)
	}
	if thresholds := bar.ChestThresholds(1); thresholds[1] < thresholds[0] {
		t.Fatalf("thresholds wrapped: %v", thresholds)
	}
}

func TestBossHealthCountsActiveMembersAndEveryMemberWhoAttacks(t *testing.T) {
	f := newBossFixture(t)
	later := start + activeDays + 100
	f.see(leader, later)
	f.hit(leader, bossHit(50, later))
	standing, _ := f.standing(f.guild)
	if standing.Active != 1 || standing.LevelHealth != 1000 {
		t.Fatalf("standing = %+v, want only the leader who logged in this week", standing)
	}
	f.see(officer, later+5)
	f.hit(officer, bossHit(50, later+10))
	standing, _ = f.standing(f.guild)
	if standing.Active != 2 || standing.LevelHealth != 2000 {
		t.Fatalf("standing = %+v, want the officer who attacked counted too", standing)
	}
	if got := testBar.FirstLevelHealth(0); got != 1000 {
		t.Fatalf("an empty guild still faces one member's share, got %d", got)
	}
	if got := testBar.FirstLevelHealth(45); got != 1000*MaxMembers {
		t.Fatalf("a full guild caps at %d members, got %d", MaxMembers, got)
	}
	if got := testBar.ChestThresholds(1); !slices.Equal(got, []int64{1000, 3000, 7000}) {
		t.Fatalf("chest thresholds = %v", got)
	}
}

func TestBossDamageCountsForTheFirstGuildOfTheWeekOnly(t *testing.T) {
	f := newBossFixture(t)
	rival := f.create(Player{ID: "rival", Name: "Anders", Level: 9}, "Mages")
	f.hit(member, bossHit(100, start+10))
	f.change(func(s *State) error { return s.Leave(member, start+20) })
	f.change(func(s *State) error { return s.Join(member, rival, "", start+30) })
	f.hit(member, bossHit(40, start+40))
	record := f.record(member.ID)
	if record.Damage != 140 || record.GuildDamage != 100 || record.Guild != f.guild || record.Attacks != 2 {
		t.Fatalf("record = %+v", record)
	}
	if _, found := f.standing(rival); found {
		t.Fatal("the second guild of the week was credited")
	}
	members := f.members(f.guild)
	if len(members) != 3 || members[0].PlayerID != member.ID || members[0].Damage != 100 ||
		members[0].Name != member.Name {
		t.Fatalf("members = %+v, want the former member listed by name", members)
	}
}

func TestEveryPointOfAMembersDamageCountsForTheGuild(t *testing.T) {
	f := newBossFixture(t)
	f.hit(leader, bossHit(1200, start+10))
	f.hit(leader, bossHit(900, start+20))
	f.hit(member, bossHit(30, start+30))
	standing, _ := f.standing(f.guild)
	if standing.Dealt != 2130 || standing.LevelDealt != 2130 {
		t.Fatalf("standing = %+v, want all 2130 damage on the bar", standing)
	}
	members := f.members(f.guild)
	if members[0].PlayerID != leader.ID || members[0].Damage != 2100 || members[1].Damage != 30 {
		t.Fatalf("members = %+v, want rows that add up to the bar", members)
	}
}

func TestBossGuildsRankByLevelThenTheShareOfTheLevelTaken(t *testing.T) {
	f := newBossFixture(t)
	small := f.create(Player{ID: "rival", Name: "Anders", Level: 9}, "Mages")
	f.hit(leader, bossHit(250, start+10))
	f.hit(Player{ID: "rival", Name: "Anders"}, bossHit(240, start+20))
	standings := f.standings()
	if len(standings) != 2 || standings[0].GuildID != small || standings[1].GuildID != f.guild {
		t.Fatalf("standings = %+v, want the one-member guild first with 24%% of its level taken", standings)
	}
	f.hit(officer, bossHit(2800, start+30))
	standings = f.standings()
	if standings[0].GuildID != f.guild || standings[0].Level != 2 {
		t.Fatalf("standings = %+v, want the guild on level 2 first", standings)
	}
}

func TestBossRewardsPayOnceAndGuildChestsWaitForTheWeekEnd(t *testing.T) {
	f := newBossFixture(t)
	f.hit(leader, bossHit(250, start+10))
	f.hit(officer, bossHit(2850, start+20))
	claim, found := f.claim(leader.ID, false)
	if !found || claim.MilestonesFrom != 0 || claim.MilestonesTo != 2 || claim.TiersTo != 0 {
		t.Fatalf("claim during the week = %+v", claim)
	}
	if _, found := f.claim(leader.ID, false); found {
		t.Fatal("milestones paid twice")
	}
	claim, found = f.claim(leader.ID, true)
	if !found || claim.MilestonesTo != 2 || claim.TiersFrom != 0 || claim.TiersTo != 1 {
		t.Fatalf("claim after the week = %+v", claim)
	}
	if _, found := f.claim(member.ID, true); found {
		t.Fatal("a member who never attacked got the guild's chests")
	}
	if _, found := f.claim(leader.ID, true); found {
		t.Fatal("guild chests paid twice")
	}
}

func TestGuildChestsWaitForAMembersMinimumAttacks(t *testing.T) {
	f := newBossFixture(t)
	gated := testBar
	gated.ChestMinAttacks = 2
	f.hit(leader, bossHit(3500, start+10))
	if claim, _ := f.claimWith(gated, leader.ID, true); claim.TiersTo != 0 {
		t.Fatalf("claim after one attack = %+v, want no guild chests", claim)
	}
	f.hit(leader, bossHit(10, start+20))
	if claim, found := f.claimWith(gated, leader.ID, true); !found || claim.TiersTo != 1 {
		t.Fatalf("claim after two attacks = %+v, want the chest level 1 opened", claim)
	}
}

func TestABossClaimThatCannotPayLeavesTheRewardsUnclaimed(t *testing.T) {
	f := newBossFixture(t)
	f.hit(leader, bossHit(3500, start+10))
	refused := errors.New("roster full")
	_, err := f.store.ClaimBoss(bossWeek, leader.ID, reachEvery(100), true, testBar,
		func(BossClaim) error { return refused })
	if !errors.Is(err, refused) {
		t.Fatalf("claim error = %v, want the payer's refusal", err)
	}
	if record := f.record(leader.ID); record.MilestonesPaid != 0 || record.TiersPaid != 0 {
		t.Fatalf("a refused claim marked rewards paid: %+v", record)
	}
	if claim, found := f.claim(leader.ID, true); !found || claim.MilestonesTo != 3 || claim.TiersTo != 1 {
		t.Fatalf("claim after the refusal = %+v", claim)
	}
}

func TestBossKeepsTheRecentWeeksOnDisk(t *testing.T) {
	f := newBossFixture(t)
	for week := range int64(BossWeeksKept + 2) {
		f.hit(leader, BossHit{Week: week, WeekStart: start, Damage: 10, Now: start})
	}
	if weeks := f.weeks(); !slices.Equal(weeks, []int64{2, 3, 4, 5, 6, 7}) {
		t.Fatalf("kept weeks %v", weeks)
	}
	files, err := os.ReadDir(filepath.Join(f.dir, bossWeeksDirName))
	must(t, err)
	names := []string{}
	for _, file := range files {
		names = append(names, file.Name())
	}
	if !slices.Equal(names, []string{"2.json", "3.json", "4.json", "5.json", "6.json", "7.json"}) {
		t.Fatalf("boss week files %v", names)
	}
	reopened, err := NewStore(f.dir)
	must(t, err)
	reopened.ViewBoss(func(_ *State, b *BossWeeks) {
		if b.Record(2, leader.ID).Damage != 10 || b.Players(7) != 1 {
			t.Fatalf("reopened weeks lost their records: %+v", b.weeks)
		}
	})
}

func TestAFailedBossSaveLeavesTheLiveTalliesAlone(t *testing.T) {
	f := newBossFixture(t)
	f.hit(leader, bossHit(200, start+10))
	bossDir := filepath.Join(f.dir, bossWeeksDirName)
	must(t, os.Chmod(bossDir, 0o500))
	t.Cleanup(func() { os.Chmod(bossDir, 0o755) })
	if err := f.store.CreditBoss(officer, bossHit(50, start+20), testBar); err == nil {
		t.Fatal("a boss hit that could not be saved reported success")
	}
	if standing, _ := f.standing(f.guild); standing.Dealt != 200 || f.record(officer.ID).Attacks != 0 {
		t.Fatalf("the unsaved hit still counts: %+v", standing)
	}
	_, err := f.store.ClaimBoss(bossWeek, leader.ID, reachEvery(100), true, testBar, func(BossClaim) error { return nil })
	if err == nil {
		t.Fatal("a boss claim that could not be saved reported success")
	}
	if record := f.record(leader.ID); record.MilestonesPaid != 0 || record.TiersPaid != 0 {
		t.Fatalf("the unsaved claim still counts: %+v", record)
	}
}

func TestBossDamageCountsOnlyForMembersFromBeforeTheWeek(t *testing.T) {
	f := newBossFixture(t)
	f.hit(leader, bossHit(10000, start+10))
	f.hit(officer, bossHit(11000, start+20))
	latecomer := Player{ID: "latecomer", Name: "Sebastian", Level: 9}
	f.change(func(s *State) error { return s.Join(latecomer, f.guild, "", start+30) })
	f.hit(latecomer, bossHit(5, start+40))
	record := f.record(latecomer.ID)
	if record.Damage != 5 || record.Attacks != 1 || record.Guild != "" || record.GuildDamage != 0 || record.Name != "" {
		t.Fatalf("latecomer record = %+v, want personal damage only", record)
	}
	if claim, _ := f.claim(latecomer.ID, true); claim.TiersTo != 0 {
		t.Fatalf("a member who joined during the week claimed %+v", claim)
	}
	if claim, _ := f.claim(leader.ID, true); claim.TiersTo != 3 {
		t.Fatalf("leader claim = %+v, want all 3 chests", claim)
	}
}

func TestBossDamageNeverFollowsAMoveToAnotherGuild(t *testing.T) {
	f := newBossFixture(t)
	rival := f.create(Player{ID: "rival", Name: "Anders", Level: 9}, "Mages")
	f.change(func(s *State) error { return s.Leave(member, start+20) })
	f.change(func(s *State) error { return s.Join(member, rival, "", start+30) })
	f.hit(member, bossHit(400, start+40))
	if _, found := f.standing(rival); found {
		t.Fatal("a hit landed for a guild joined during the week")
	}
	if record := f.record(member.ID); record.Guild != "" || record.Damage != 400 {
		t.Fatalf("record = %+v", record)
	}
}

func TestBossChestsCloseAgainWhenMoreMembersAttack(t *testing.T) {
	f := newBossFixture(t)
	later := start + activeDays + 100
	f.see(leader, later)
	f.hit(leader, bossHit(3000, later))
	if standing, _ := f.standing(f.guild); standing.Level != 3 || standing.Chests != 2 {
		t.Fatalf("one active member's levels = %+v", standing)
	}
	f.hit(officer, bossHit(1, later+10))
	f.hit(member, bossHit(1, later+20))
	standing, _ := f.standing(f.guild)
	if standing.Active != 3 || standing.LevelHealth != 6000 || standing.Chests != 1 {
		t.Fatalf("standing = %+v, want three shares with 3002 dealt", standing)
	}
	if claim, _ := f.claim(member.ID, true); claim.TiersTo != 1 {
		t.Fatalf("member claim = %+v, want the 1 chest the three shares opened", claim)
	}
	if events := f.events(bossLevelEvent); len(events) != 1 || events[0].Params[1].Text != "2" {
		t.Fatalf("level events = %+v", events)
	}
}

func TestBossHitForAWeekNoLongerKeptChangesNothing(t *testing.T) {
	f := newBossFixture(t)
	for week := range int64(BossWeeksKept) {
		f.hit(leader, BossHit{Week: week + 10, WeekStart: start, Damage: 1, Now: start})
	}
	messages := f.messages()
	f.hit(officer, BossHit{Week: 2, WeekStart: start, Damage: 3000, Now: start})
	if weeks := f.weeks(); len(weeks) != BossWeeksKept || weeks[0] != 10 || f.messages() != messages {
		t.Fatalf("weeks %v, %d new messages", weeks, f.messages()-messages)
	}
	if _, err := os.Stat(filepath.Join(f.dir, bossWeeksDirName, "2.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a week no longer kept was written: %v", err)
	}
}

func TestGuildChestsCountOnlyTheAttacksTheGuildWasCredited(t *testing.T) {
	f := newBossFixture(t)
	gated := testBar
	gated.ChestMinAttacks = 2
	rival := f.create(Player{ID: "rival", Name: "Anders", Level: 9}, "Mages")
	f.hit(member, bossHit(3500, start+10))
	f.change(func(s *State) error { return s.Leave(member, start+20) })
	f.change(func(s *State) error { return s.Join(member, rival, "", start+30) })
	f.hit(member, bossHit(10, start+40))
	if record := f.record(member.ID); record.Attacks != 2 || record.GuildAttacks != 1 {
		t.Fatalf("record = %+v, want two attacks with one credited to the guild", record)
	}
	if claim, _ := f.claimWith(gated, member.ID, true); claim.TiersTo != 0 {
		t.Fatalf("an attack from another guild opened chests: %+v", claim)
	}
}

func TestBossHealthLeavesOutMembersWhoJoinedDuringTheWeek(t *testing.T) {
	baseline := newBossFixture(t)
	baseline.hit(leader, bossHit(10, start+40))
	want, _ := baseline.standing(baseline.guild)
	f := newBossFixture(t)
	for index := range 5 {
		joiner := Player{ID: "joiner-" + string(rune('a'+index)), Name: "Joiner", Level: 9}
		f.change(func(s *State) error { return s.Join(joiner, f.guild, "", start+20) })
	}
	f.hit(leader, bossHit(10, start+40))
	if standing, _ := f.standing(f.guild); standing.Active != want.Active || standing.LevelHealth != want.LevelHealth {
		t.Fatalf("standing = %+v, want %+v without the members who joined during the week", standing, want)
	}
}

func TestABossWeekSavedBeforeGuildAttacksWereKeptCountsItsCreditedAttacks(t *testing.T) {
	f := newBossFixture(t)
	f.hit(leader, bossHit(3500, start+10))
	path := filepath.Join(f.dir, bossWeeksDirName, "2976.json")
	data, err := os.ReadFile(path)
	must(t, err)
	older := []byte(strings.ReplaceAll(string(data), `"guild_attacks":1,`, ""))
	if string(older) == string(data) {
		t.Fatalf("no guild_attacks field to drop in %s", data)
	}
	must(t, os.WriteFile(path, older, 0o600))
	reopened, err := NewStore(f.dir)
	must(t, err)
	reopened.ViewBoss(func(_ *State, b *BossWeeks) {
		if record := b.Record(bossWeek, leader.ID); record.GuildAttacks != 1 {
			t.Fatalf("record = %+v, want its one credited attack", record)
		}
	})
}
