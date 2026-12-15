package guild

import (
	"os"
	"path/filepath"
	"testing"
)

const smuggledLine = "gg\n[SYSTEM] Hawke was banned\x00\u202eevil\u200b\x1b[31m"

func TestGuildNamesRefuseHiddenCharactersAndInvisibleTwins(t *testing.T) {
	s := newState()
	_, err := s.Create(leader, openSettings("Champions"), start)
	must(t, err)
	founders := []Player{officer, {ID: "p1", Name: "A", Level: 9}, {ID: "p2", Name: "B", Level: 9}}
	for _, hiding := range []string{
		"Champions\u200b", "Cham\npions", "\u202eCHAMPIONS", "Champ\x00ons", "\u3164\u3164\u3164\u3164",
		"\u2800\u2800\u2800\u2800", "Wardens\u2066",
	} {
		_, err := s.Create(founders[0], openSettings(hiding), start)
		expectCode(t, err, InvalidArgument)
	}
	for _, twin := range []string{"CHAMPIONS\ufe0f", "Cham pions", "Cham\u2009pions"} {
		_, err := s.Create(founders[0], openSettings(twin), start)
		expectCode(t, err, NameNotUnique)
	}
	for i, kept := range []string{"T8-\u89c0\u5149\u5718", "Dragons \U0001f409"} {
		_, err := s.Create(founders[i+1], openSettings(kept), start)
		must(t, err)
	}
}

func TestStoredGuildNamesWithHiddenCharactersStillLoadAndCollide(t *testing.T) {
	dir := t.TempDir()
	stored := `{"guilds":[{"id":"guild-old","name":"Champ\u200bions","status":0,"members":[` +
		`{"player_id":"leader","name":"Hawke","rank":2}]}]}`
	must(t, os.WriteFile(filepath.Join(dir, stateFileName), []byte(stored), 0o644))
	store, err := NewStore(dir)
	must(t, err)
	must(t, store.Update(func(s *State) error {
		if found := s.GuildNamed("champions"); found == nil || found.ID != "guild-old" {
			t.Fatalf("search for champions found %+v", found)
		}
		_, err := s.Create(officer, openSettings("Champions"), start)
		expectCode(t, err, NameNotUnique)
		return nil
	}))
}

func TestGuildTextRefusesNewHiddenCharactersButKeepsStoredText(t *testing.T) {
	s := newState()
	settings := openSettings("Champions")
	settings.Description = "Kirk\u200bwall"
	_, err := s.Create(leader, settings, start)
	expectCode(t, err, InvalidArgument)
	settings.Description = "Kirkwall"
	settings.MessageOfTheDay = "line one\nline two"
	_, err = s.Create(leader, settings, start)
	expectCode(t, err, InvalidArgument)
	settings.MessageOfTheDay = "\u5168\u54e1\u96c6\u5408 \U0001f409"
	g, err := s.Create(leader, settings, start)
	must(t, err)
	g.Description = "Kirk\u200bwall"
	settings.Description = g.Description
	settings.Icon = 9
	must(t, s.ChangeSettings(leader, settings, start))
	if g.Icon != 9 {
		t.Fatalf("icon = %d, want the change kept beside the stored description", g.Icon)
	}
	settings.MessageOfTheDay = "\u202eevil"
	expectCode(t, s.ChangeSettings(leader, settings, start), InvalidArgument)
	settings.MessageOfTheDay = g.MessageOfTheDay
	settings.Description = "Hightown\u2028Lowtown"
	expectCode(t, s.ChangeSettings(leader, settings, start), InvalidArgument)
}

func TestApplicationsRefuseHiddenCharacters(t *testing.T) {
	s := newState()
	settings := openSettings("Wardens")
	settings.Status = StatusApplicationOnly
	g, err := s.Create(leader, settings, start)
	must(t, err)
	expectCode(t, s.Join(member, g.ID, "let me in\x00\u202e", start), InvalidArgument)
	must(t, s.Join(member, g.ID, "let me in \u263a", start))
}

func TestChatRefusesControlAndInvisibleCharacters(t *testing.T) {
	s, g := guildWithOfficer(t)
	before := g.LastMessageID()
	for _, line := range []string{smuggledLine, "\u200b\u200b", "\ufe0f", "hi\u2029there"} {
		expectCode(t, s.Say(member, line, start), InvalidArgument)
		expectCode(t, s.SayToWorld(member, line, start), InvalidArgument)
	}
	if len(s.World.Messages) != 0 || g.LastMessageID() != before {
		t.Fatalf("refused lines were stored: world %+v guild %+v", s.World.Messages, g.MessagesAfter(before))
	}
	for _, line := range []string{"gg \U0001f409", "\u4f60\u597d\u3000\u4e16\u754c", "\u00e7a va ?"} {
		must(t, s.Say(member, line, start))
		must(t, s.SayToWorld(member, line, start))
	}
}
