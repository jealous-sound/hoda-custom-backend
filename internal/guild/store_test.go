package guild

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func storeWithOfficer(t *testing.T) (*Store, string) {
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
