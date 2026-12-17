package guild

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func storeWithOfficer(t testing.TB) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := NewStore(dir)
	must(t, err)
	must(t, store.Update(func(state *State) error {
		seeded, _ := guildWithOfficer(t)
		*state = *seeded
		return nil
	}))
	return store, dir
}

func savedMember(t *testing.T, dir, playerID string) (Member, *State) {
	t.Helper()
	reopened, err := NewStore(dir)
	must(t, err)
	var found Member
	var saved *State
	reopened.View(func(state *State) {
		saved = state
		found, _ = state.GuildOf(playerID).Member(playerID)
	})
	return found, saved
}

func liveMember(store *Store, playerID string) Member {
	var found Member
	store.View(func(state *State) { found, _ = state.GuildOf(playerID).Member(playerID) })
	return found
}

func TestATouchWaitsInMemoryForThePresenceSave(t *testing.T) {
	store, dir := storeWithOfficer(t)
	must(t, store.Touch(member, start+60))
	if seen := liveMember(store, member.ID); seen.LastLogin != start+60 {
		t.Fatalf("the guild shows %s last seen at %d, want %d", member.Name, seen.LastLogin, start+60)
	}
	if saved, _ := savedMember(t, dir, member.ID); saved.LastLogin != start {
		t.Fatalf("a touch rewrote guilds.json: last seen %d", saved.LastLogin)
	}
	must(t, store.SavePresence())
	if saved, _ := savedMember(t, dir, member.ID); saved.LastLogin != start+60 {
		t.Fatalf("the presence save kept last seen %d, want %d", saved.LastLogin, start+60)
	}
}

func TestThePresenceSaveWritesNothingWhileNobodyWasSeen(t *testing.T) {
	store, dir := storeWithOfficer(t)
	must(t, store.Touch(rookie, start+60))
	path := filepath.Join(dir, stateFileName)
	must(t, os.Remove(path))
	must(t, store.SavePresence())
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a presence save with nothing to save wrote guilds.json: %v", err)
	}
}

func TestTheNextGuildChangeSavesEarlierTouches(t *testing.T) {
	store, dir := storeWithOfficer(t)
	must(t, store.Touch(member, start+60))
	must(t, store.Update(func(state *State) error { return state.Say(officer, "hello", start+61) }))
	if saved, _ := savedMember(t, dir, member.ID); saved.LastLogin != start+60 {
		t.Fatalf("the change saved last seen %d, want %d", saved.LastLogin, start+60)
	}
}

func TestATouchThatHandsOverLeadershipIsSavedAtOnce(t *testing.T) {
	store, dir := storeWithOfficer(t)
	later := start + InactiveLeaderSeconds
	must(t, store.Touch(member, later))
	saved, state := savedMember(t, dir, member.ID)
	if saved.Rank != RankLeader {
		t.Fatalf("the saved guild kept the idle leader: %+v", state.GuildOf(member.ID).Members)
	}
	if notices := state.Notices[member.ID]; len(notices) != 1 || notices[0].Kind != NoticeNewLeader {
		t.Fatalf("the new leader's notice was not saved: %+v", notices)
	}
}

func TestAMovedReadMarkerWaitsForThePresenceSave(t *testing.T) {
	store, dir := storeWithOfficer(t)
	must(t, store.Update(func(state *State) error { return state.Say(member, "hello", start) }))
	var last int64
	store.View(func(state *State) { last = state.GuildOf(officer.ID).LastMessageID() })
	store.MarkRead(officer.ID, last)
	if _, saved := savedMember(t, dir, officer.ID); saved.GuildOf(officer.ID).ReadThrough[officer.ID] != 0 {
		t.Fatal("marking messages read rewrote guilds.json")
	}
	must(t, store.SavePresence())
	if _, saved := savedMember(t, dir, officer.ID); saved.GuildOf(officer.ID).ReadThrough[officer.ID] != last {
		t.Fatalf("the presence save kept read marker %d, want %d",
			saved.GuildOf(officer.ID).ReadThrough[officer.ID], last)
	}
}

const oldGuildsWithBossWeeks = `{"guilds":[{"id":"guild-old","name":"Champions","status":0,"members":[` +
	`{"id":"leader","name":"Hawke","rank":2,"join_date":1}]}],` +
	`"boss_weeks":[null,` +
	`{"week":5,"guilds":[null,{"guild_id":"guild-old","name":"Champions","active":1,"cleared":1}],` +
	`"players":{"gone":null,"leader":{"name":"Hawke","guild":"guild-old","damage":400,"guild_damage":400,` +
	`"best":300,"attacks":2,"milestones_paid":1}}},` +
	`{"week":6,"guilds":[],"players":{"leader":{"damage":7,"attacks":1}}}]}`

func openOldGuilds(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, stateFileName), []byte(oldGuildsWithBossWeeks), 0o644))
	return dir
}

func TestBossWeeksMoveOutOfAnOldGuildsFile(t *testing.T) {
	dir := openOldGuilds(t)
	_, err := NewStore(dir)
	must(t, err)
	stored, err := os.ReadFile(filepath.Join(dir, stateFileName))
	must(t, err)
	if bytes.Contains(stored, []byte("boss_weeks")) || !bytes.Contains(stored, []byte("guild-old")) {
		t.Fatalf("guilds.json after the move = %s", stored)
	}
	reopened, err := NewStore(dir)
	must(t, err)
	reopened.ViewBoss(func(s *State, b *BossWeeks) {
		record := b.Record(5, leader.ID)
		if record.Damage != 400 || record.GuildDamage != 400 || record.Attacks != 2 || record.MilestonesPaid != 1 ||
			record.Name != "Hawke" {
			t.Fatalf("week 5 record = %+v", record)
		}
		if standing, found := b.Standing(5, "guild-old", testBar); !found || standing.Dealt != 400 {
			t.Fatalf("week 5 standing = %+v", standing)
		}
		if b.Players(5) != 1 || len(b.week(5).Entries) != 1 || b.Record(6, leader.ID).Damage != 7 {
			t.Fatalf("moved weeks = %+v %+v", b.week(5), b.week(6))
		}
		if s.Guild("guild-old") == nil {
			t.Fatal("the guild itself was lost")
		}
	})
}

func TestABossWeekAlreadyMovedWinsOverTheCopyLeftInGuilds(t *testing.T) {
	dir := openOldGuilds(t)
	moved := filepath.Join(dir, bossWeeksDirName)
	must(t, os.MkdirAll(moved, 0o755))
	must(t, os.WriteFile(filepath.Join(moved, "6.json"), []byte(`{"week":6,"players":{"leader":{"damage":50}}}`), 0o644))
	store, err := NewStore(dir)
	must(t, err)
	store.ViewBoss(func(_ *State, b *BossWeeks) {
		if b.Record(6, leader.ID).Damage != 50 || b.Record(5, leader.ID).Damage != 400 {
			t.Fatalf("week 6 = %+v, week 5 = %+v", b.Record(6, leader.ID), b.Record(5, leader.ID))
		}
	})
}

func TestGuildChatLeavesBossWeeksAlone(t *testing.T) {
	f := newBossFixture(t)
	f.hit(leader, bossHit(200, start+10))
	must(t, os.RemoveAll(filepath.Join(f.dir, bossWeeksDirName)))
	f.change(func(s *State) error { return s.Say(member, "hello", start+20) })
	must(t, f.store.Touch(officer, start+30))
	must(t, f.store.SavePresence())
	if _, err := os.Stat(filepath.Join(f.dir, bossWeeksDirName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a guild write touched the boss weeks: %v", err)
	}
	stored, err := os.ReadFile(filepath.Join(f.dir, stateFileName))
	must(t, err)
	if bytes.Contains(stored, []byte("guild_damage")) || bytes.Contains(stored, []byte("boss_weeks")) {
		t.Fatalf("guilds.json holds boss records: %s", stored)
	}
	if f.record(leader.ID).Damage != 200 {
		t.Fatal("the guild write dropped the live boss record")
	}
}

func storeWithBossRecords(t testing.TB, records int) *Store {
	t.Helper()
	store, _ := storeWithOfficer(t)
	w := newBossWeek(bossWeek)
	store.View(func(s *State) {
		guildID := s.GuildOf(leader.ID).ID
		for i := range records {
			w.Records["player-"+strconv.Itoa(i)] = &BossRecord{
				Name: "Player " + strconv.Itoa(i), Guild: guildID, Damage: 1_234_567, GuildDamage: 1_234_567,
				Best: 600_000, Attacks: 3, MilestonesPaid: 2,
			}
		}
	})
	store.mutex.Lock()
	defer store.mutex.Unlock()
	must(t, store.putBossWeek(w))
	return store
}

func chatAllocations(t *testing.T, store *Store) float64 {
	sent := int64(0)
	return testing.AllocsPerRun(20, func() {
		sent++
		must(t, store.Update(func(s *State) error { return s.Say(member, "hello", start+sent) }))
	})
}

func TestGuildWritesCostTheSameBesideManyBossRecords(t *testing.T) {
	without := chatAllocations(t, storeWithBossRecords(t, 0))
	beside := chatAllocations(t, storeWithBossRecords(t, 20_000))
	if beside > 2*without {
		t.Fatalf("a chat line allocates %.0f times beside 20000 boss records, %.0f without", beside, without)
	}
}

func BenchmarkGuildChatBesideBossRecords(b *testing.B) {
	for _, records := range []int{0, 10_000, 50_000} {
		b.Run(fmt.Sprintf("records=%d", records), func(b *testing.B) {
			store := storeWithBossRecords(b, records)
			b.ReportAllocs()
			sent := int64(0)
			for b.Loop() {
				sent++
				must(b, store.Update(func(s *State) error { return s.Say(member, "hello", start+sent) }))
			}
		})
	}
}

func BenchmarkBossHitBesideBossRecords(b *testing.B) {
	for _, records := range []int{0, 10_000, 50_000} {
		b.Run(fmt.Sprintf("records=%d", records), func(b *testing.B) {
			store := storeWithBossRecords(b, records)
			b.ReportAllocs()
			for b.Loop() {
				must(b, store.CreditBoss(leader, bossHit(1, start+10), testBar))
			}
		})
	}
}
