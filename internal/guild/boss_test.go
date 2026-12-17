package guild

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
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
	var paid BossClaim
	claimed, err := f.store.ClaimBoss(bossWeek, playerID, reachEvery(100), tiersOpen, testBar,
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

func TestBossDamageDrainsTheGuildsSharedHealth(t *testing.T) {
	f := newBossFixture(t)
	f.hit(leader, bossHit(200, start+10))
	standing, found := f.standing(f.guild)
	if !found || standing.Active != 3 || standing.Health != 3000 || standing.Dealt != 200 ||
		standing.HealthLeft() != 2800 || standing.Cleared != 0 {
		t.Fatalf("standing = %+v", standing)
	}
	f.hit(officer, bossHit(600, start+20))
	standing, _ = f.standing(f.guild)
	if standing.Cleared != 2 || standing.Dealt != 800 || standing.HealthLeft() != 2200 {
		t.Fatalf("800 of 3000 health over chests at 300 and 750: %+v", standing)
	}
	if events := f.events(bossTierEvent); len(events) != 2 || events[1].Params[1].Text != "2" {
		t.Fatalf("tier events = %+v", events)
	}
}

func TestTheBlowThatEmptiesTheBarSlaysTheBoss(t *testing.T) {
	f := newBossFixture(t)
	f.hit(leader, bossHit(1500, start+10))
	f.hit(officer, bossHit(1500, start+20))
	standing, _ := f.standing(f.guild)
	if standing.Cleared != 3 || standing.HealthLeft() != 0 {
		t.Fatalf("standing = %+v", standing)
	}
	slain := f.events(bossSlainEvent)
	if len(slain) != 1 || slain[0].Params[0].Text != officer.Name || len(f.events(bossTierEvent)) != 2 {
		t.Fatalf("slain events = %+v", slain)
	}
}

func TestBossHealthCountsActiveMembersAndEveryMemberWhoAttacks(t *testing.T) {
	f := newBossFixture(t)
	later := start + activeDays + 100
	f.see(leader, later)
	f.hit(leader, bossHit(50, later))
	standing, _ := f.standing(f.guild)
	if standing.Active != 1 || standing.Health != 1000 {
		t.Fatalf("standing = %+v, want only the leader who logged in this week", standing)
	}
	f.see(officer, later+5)
	f.hit(officer, bossHit(50, later+10))
	standing, _ = f.standing(f.guild)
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

func TestEachMembersDamageCountsUpToTheirCap(t *testing.T) {
	f := newBossFixture(t)
	f.hit(leader, bossHit(1200, start+10))
	f.hit(leader, bossHit(900, start+20))
	f.hit(member, bossHit(30, start+30))
	standing, _ := f.standing(f.guild)
	if standing.Dealt != 1530 {
		t.Fatalf("guild damage = %d, want the leader capped at 1500 plus 30", standing.Dealt)
	}
	if f.record(leader.ID).Damage != 2100 {
		t.Fatal("the cap trimmed personal damage")
	}
}

func TestBossGuildsRankByChestsThenTheShareOfHealthTaken(t *testing.T) {
	f := newBossFixture(t)
	small := f.create(Player{ID: "rival", Name: "Anders", Level: 9}, "Mages")
	f.hit(leader, bossHit(250, start+10))
	f.hit(Player{ID: "rival", Name: "Anders"}, bossHit(240, start+20))
	standings := f.standings()
	if len(standings) != 2 || standings[0].GuildID != small || standings[1].GuildID != f.guild {
		t.Fatalf("standings = %+v, want the one-member guild first with 24%% of its health taken", standings)
	}
}

func TestBossRewardsPayOnceAndTierChestsWaitForTheWeekEnd(t *testing.T) {
	f := newBossFixture(t)
	f.hit(leader, bossHit(250, start+10))
	f.hit(officer, bossHit(100, start+20))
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
		t.Fatal("tier chests paid twice")
	}
}

func TestABossClaimThatCannotPayLeavesTheRewardsUnclaimed(t *testing.T) {
	f := newBossFixture(t)
	f.hit(leader, bossHit(350, start+10))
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
	f.hit(leader, bossHit(1500, start+10))
	f.hit(officer, bossHit(1500, start+20))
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
	f.hit(leader, bossHit(1000, later))
	if standing, _ := f.standing(f.guild); standing.Cleared != 3 {
		t.Fatalf("one active member's share = %+v", standing)
	}
	f.hit(officer, bossHit(1, later+10))
	f.hit(member, bossHit(1, later+20))
	standing, _ := f.standing(f.guild)
	if standing.Active != 3 || standing.Health != 3000 || standing.Cleared != 2 {
		t.Fatalf("standing = %+v, want three shares with 1002 dealt", standing)
	}
	if claim, _ := f.claim(member.ID, true); claim.TiersTo != 2 {
		t.Fatalf("member claim = %+v, want the 2 chests the three shares cleared", claim)
	}
	if slain := f.events(bossSlainEvent); len(slain) != 1 {
		t.Fatalf("slain events = %+v", slain)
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
