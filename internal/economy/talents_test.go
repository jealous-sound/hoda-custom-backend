package economy

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	tenPointsXP   = 15390
	allPointsXP   = 221540
	unearnedXP    = 0
	lookAlikeKeyS = "ſ"
	lastSquad     = PlayerMaxSquads - 1
)

func inLastSquad(build battle.TalentBuild, first ...battle.TalentBuild) []battle.TalentBuild {
	builds := make([]battle.TalentBuild, PlayerMaxSquads)
	copy(builds, first)
	builds[lastSquad] = build
	return builds
}

func arcaneBuild() battle.TalentBuild {
	return battle.TalentBuild{"arcane_might": 5, "fade_shield": 5, "fist_of_the_maker": 1}
}

func guardianBuild() battle.TalentBuild {
	return battle.TalentBuild{"thick_plate": 5, "shield_wall": 5, "riposte": 1}
}

func fullBuild() battle.TalentBuild {
	return battle.TalentBuild{
		"arcane_might": 5, "fade_shield": 5, "focused_casting": 5, "shatter": 5, "fist_of_the_maker": 1,
		"blood_magic": 3, "melt_armor": 3, "arcane_echo": 1, "battle_fury": 4,
	}
}

func storedBuilds(builds ...battle.TalentBuild) []any {
	squads := []any{}
	for _, build := range builds {
		if build == nil {
			build = battle.TalentBuild{}
		}
		squads = append(squads, build)
	}
	return squads
}

func withTalents(builds ...battle.TalentBuild) func(doc map[string]any) {
	return func(doc map[string]any) {
		doc[talentsSection] = map[string]any{talentSquadsField: storedBuilds(builds...)}
	}
}

func talented(t *testing.T, xp int64, builds ...battle.TalentBuild) json.RawMessage {
	t.Helper()
	return edited(t, seasoned(MaxPlayerLevel, xp), withTalents(builds...))
}

func savedTalents(t *testing.T, doc map[string]any) []battle.TalentBuild {
	t.Helper()
	var saved struct {
		Squads []battle.TalentBuild `json:"squads"`
	}
	if err := json.Unmarshal(encodeBody(t, doc[talentsSection]), &saved); err != nil {
		t.Fatal(err)
	}
	return saved.Squads
}

func expectSaved(t *testing.T, name string, doc map[string]any, want ...battle.TalentBuild) {
	t.Helper()
	saved := savedTalents(t, doc)
	for len(want) < PlayerMaxSquads {
		want = append(want, nil)
	}
	if len(saved) != PlayerMaxSquads {
		t.Errorf("%s: %d builds are saved, want %d", name, len(saved), PlayerMaxSquads)
		return
	}
	for squad := range want {
		if !reflect.DeepEqual(saved[squad].Canonical(), want[squad].Canonical()) {
			t.Errorf("%s: squad %d keeps %v, want %v", name, squad, saved[squad], want[squad])
		}
	}
}

func setTalents(t *testing.T, squad int, build battle.TalentBuild) string {
	t.Helper()
	return string(encodeBody(t, map[string]any{"squad": squad, "talents": build}))
}

func TestTalentsSetReplacesTheBuildOfOneSquad(t *testing.T) {
	raw := edited(t, seasoned(MaxPlayerLevel, allPointsXP))
	server := &profile.ServerState{}
	steps := []struct {
		name  string
		squad int
		build battle.TalentBuild
		want  []battle.TalentBuild
	}{
		{"the first build of an old profile", 1, arcaneBuild(), []battle.TalentBuild{nil, arcaneBuild()}},
		{"the last squad", lastSquad, fullBuild(), inLastSquad(fullBuild(), nil, arcaneBuild())},
		{"the same build again", lastSquad, fullBuild(), inLastSquad(fullBuild(), nil, arcaneBuild())},
		{"another tree", 1, guardianBuild(), inLastSquad(fullBuild(), nil, guardianBuild())},
		{"a cleared build", lastSquad, battle.TalentBuild{}, []battle.TalentBuild{nil, guardianBuild()}},
	}
	for _, step := range steps {
		doc, _ := mustAct(t, raw, server, ActionTalentsSet, setTalents(t, step.squad, step.build))
		expectSaved(t, step.name, doc, step.want...)
		if number(t, doc, "account", "gold") != 1000 || number(t, doc, "account", "gems") != 200 {
			t.Errorf("%s cost currency: %v", step.name, doc["account"])
		}
		raw = reencode(t, doc)
	}
}

func TestTalentsSetSpendsThePointsTheExperienceEarned(t *testing.T) {
	full := setTalents(t, 0, fullBuild())
	ten := setTalents(t, 0, arcaneBuild())
	cases := []struct {
		xp       int64
		body     string
		accepted bool
	}{
		{unearnedXP, setTalents(t, 0, battle.TalentBuild{"arcane_might": 1}), false},
		{tenPointsXP - 1, ten, false},
		{tenPointsXP, ten, true},
		{tenPointsXP, full, false},
		{allPointsXP - 1, full, false},
		{allPointsXP, full, true},
	}
	for _, c := range cases {
		_, _, err := act(t, edited(t, seasoned(MaxPlayerLevel, c.xp)), &profile.ServerState{}, ActionTalentsSet, c.body)
		if c.accepted && err != nil || !c.accepted && refusalCode(err) != CantAfford {
			t.Errorf("%s with %d xp: %v, want accepted=%v", c.body, c.xp, err, c.accepted)
		}
	}
}

func levelAtPace(t *testing.T, pace string, xp int64) int {
	t.Helper()
	climber := account{Level: newPlayerLevel, Experience: xp, pace: pace, classic: &mustCatalog(t).ClassicLevels}
	climber.climbToEarnedLevel()
	return climber.Level
}

func TestBothLevelPacesEarnTheSamePoints(t *testing.T) {
	if levelAtPace(t, LevelPaceClassic, tenPointsXP) >= levelAtPace(t, LevelPaceAccelerated, tenPointsXP) {
		t.Fatalf("%d xp reaches the same level on both paces", tenPointsXP)
	}
	ten := setTalents(t, lastSquad, arcaneBuild())
	for _, pace := range []string{LevelPaceChoosing, LevelPaceAccelerated, LevelPaceClassic} {
		at := func(xp int64) json.RawMessage {
			return edited(t, seasoned(levelAtPace(t, pace, xp), xp), atPace(pace))
		}
		doc, _ := mustAct(t, at(tenPointsXP), &profile.ServerState{}, ActionTalentsSet, ten)
		expectSaved(t, "pace "+pace, doc, inLastSquad(arcaneBuild())...)
		_, _, err := act(t, at(tenPointsXP-1), &profile.ServerState{}, ActionTalentsSet, ten)
		if refusalCode(err) != CantAfford {
			t.Errorf("pace %s spends ten points one xp too early: %v", pace, err)
		}
	}
}

func TestAnUploadFromAClientWithoutTalentsKeepsEverySquadsBuild(t *testing.T) {
	builds := inLastSquad(guardianBuild(), arcaneBuild())
	merged := merge(t, talented(t, tenPointsXP, builds...), edited(t, withSquad(1)), &profile.ServerState{})
	expectSaved(t, "an older client's upload", merged, builds...)
}

func TestTalentsSetRefusesIllegalBuildsAndTouchesNothing(t *testing.T) {
	raw := talented(t, allPointsXP, guardianBuild())
	with := func(build battle.TalentBuild, id string, rank int) battle.TalentBuild {
		changed := build.Canonical()
		changed[id] = rank
		return changed
	}
	crowd := battle.TalentBuild{}
	for i := range 500 {
		crowd[fmt.Sprintf("talent_%d", i)] = 1
	}
	refused := []struct {
		name, body, reason string
		code               RefusalCode
	}{
		{"no squad", `{"talents":{}}`, "squad", Unavailable},
		{"a null squad", `{"squad":null,"talents":{}}`, "squad", Unavailable},
		{"a negative squad", setTalents(t, -1, arcaneBuild()), "squad", Unavailable},
		{"a thirteenth squad", setTalents(t, PlayerMaxSquads, arcaneBuild()), "squad", Unavailable},
		{"no build", `{"squad":0}`, "whole build", Unavailable},
		{"a null build", `{"squad":0,"talents":null}`, "whole build", Unavailable},
		{"an unknown talent", setTalents(t, 0, with(arcaneBuild(), "luck", 1)), `unknown talent "luck"`, Unavailable},
		{"the old perk's name", setTalents(t, 0, battle.TalentBuild{"power_pct": 5}), "unknown talent", Unavailable},
		{"a talent in capitals", setTalents(t, 0, battle.TalentBuild{"THICK_PLATE": 1}), "unknown talent", Unavailable},
		{"more ids than the catalog", setTalents(t, 0, crowd), "unknown talent", Unavailable},
		{"a rank of zero", setTalents(t, 0, with(arcaneBuild(), "arcane_might", 0)), "rank 0 of 5", Unavailable},
		{"a negative rank", setTalents(t, 0, with(fullBuild(), "thick_plate", -5)), "rank -5 of 5", Unavailable},
		{"a rank past its maximum", setTalents(t, 0, with(arcaneBuild(), "arcane_might", 6)), "rank 6 of 5", Unavailable},
		{"a perk taken twice", setTalents(t, 0, with(arcaneBuild(), "fist_of_the_maker", 2)), "rank 2 of 1", Unavailable},
		{"both perks of a pair", setTalents(t, 0, with(arcaneBuild(), "tevinter_dominion", 1)), "one perk", Unavailable},
		{"a closed row", setTalents(t, 0, battle.TalentBuild{"arcane_might": 4, "shatter": 1}), "needs 5 points", Unavailable},
		{"a perk above its points", setTalents(t, 0, battle.TalentBuild{"arcane_might": 5, "fist_of_the_maker": 1}),
			"needs 10 points", Unavailable},
		{"points of another tree", setTalents(t, 0, battle.TalentBuild{"thick_plate": 5, "shatter": 1}),
			"needs 5 points", Unavailable},
		{"a point too many", setTalents(t, 0, with(fullBuild(), "battle_fury", 5)), "31 of 30 points", CantAfford},
	}
	for _, c := range refused {
		server := &profile.ServerState{StoreRNG: 7, RegenAt: 5}
		next, _, err := Act(mustCatalog(t), raw, server, ActionTalentsSet, []byte(c.body), ruleNow)
		if refusalCode(err) != c.code || !strings.Contains(err.Error(), c.reason) {
			t.Errorf("%s: %v, want %s naming %q", c.name, err, c.code, c.reason)
		}
		if next != nil || !reflect.DeepEqual(server, &profile.ServerState{StoreRNG: 7, RegenAt: 5}) {
			t.Errorf("%s: the refused action left %s and %+v", c.name, next, server)
		}
	}
	for _, body := range []string{
		`{"squad":"0","talents":{}}`, `{"squad":0.5,"talents":{}}`, `{"squad":0,"talents":[]}`,
		`{"squad":0,"talents":{"arcane_might":1.5}}`, `{"squad":0,"talents":{"arcane_might":"5"}}`,
		`{"squad":0,"talents":{"arcane_might":99999999999999999999}}`, `{"squad":0,"talents":{"arcane_might":{}}}`,
	} {
		if _, _, err := act(t, raw, &profile.ServerState{}, ActionTalentsSet, body); err == nil {
			t.Errorf("%s was accepted", body)
		}
	}
}

func malformedTalentSections() map[string]any {
	squads := func(first any) map[string]any { return map[string]any{talentSquadsField: []any{first}} }
	return map[string]any{
		"a section of null":  nil,
		"text for a section": "max",
		"a list":             []any{arcaneBuild()},
		"no squads":          map[string]any{},
		"squads by name":     map[string]any{talentSquadsField: map[string]any{"0": arcaneBuild()}},
		"null squads":        map[string]any{talentSquadsField: nil},
		"a null build":       squads(nil),
		"a listed build":     squads([]any{"arcane_might"}),
		"a named rank":       squads(map[string]any{"arcane_might": "five"}),
		"a fractional rank":  squads(map[string]any{"arcane_might": 1.5}),
		"a huge rank":        squads(map[string]any{"arcane_might": 1e300}),
		"an unknown talent":  squads(map[string]any{"arcane_might": 5, "luck": 1}),
		"a closed row":       squads(battle.TalentBuild{"shatter": 5}),
		"both perks": squads(battle.TalentBuild{
			"arcane_might": 5, "fade_shield": 5, "fist_of_the_maker": 1, "tevinter_dominion": 1,
		}),
		"more points than earned": squads(fullBuild()),
	}
}

func TestAnIllegalStoredBuildCountsAsEmpty(t *testing.T) {
	c := mustCatalog(t)
	for name, stored := range malformedTalentSections() {
		storing := func(doc map[string]any) { doc[talentsSection] = stored }
		raw := edited(t, seasoned(MaxPlayerLevel, tenPointsXP), storing)
		server := &profile.ServerState{}
		if _, _, err := startBattle(t, raw, server, campaignStart(t, 0, 0), 1); err != nil {
			t.Errorf("%s: a battle with the bare squad: %v", name, err)
		} else if server.Battle.Replay.Player.Talents != nil {
			t.Errorf("%s: the battle fields %v", name, server.Battle.Replay.Player.Talents)
		}
		current := profile.Record{Profile: raw, Revision: 1}
		upload := edited(t, seasoned(MaxPlayerLevel, tenPointsXP))
		if _, err := MergeUpload(c, current, &profile.ServerState{}, upload, ruleNow); err != nil {
			t.Errorf("%s: an upload over it: %v", name, err)
		}
		defender := asMap(t, grownDefender(t))
		seasoned(MaxPlayerLevel, tenPointsXP)(defender)
		storing(defender)
		opponent := duelOpponent(t, reencode(t, defender))
		if opponent.Talents != nil || len(opponent.Units) == 0 ||
			strings.Contains(string(encodeBody(t, opponent)), talentsSection) {
			t.Errorf("%s: as a duel defender it is %+v", name, opponent)
		}
		doc, _, err := act(t, raw, &profile.ServerState{}, ActionTalentsSet, setTalents(t, 1, arcaneBuild()))
		if err != nil {
			t.Errorf("%s: a new build over it: %v", name, err)
			continue
		}
		expectSaved(t, name, doc, nil, arcaneBuild())
	}
}

func TestOneIllegalBuildLeavesTheOtherSquadsTheirs(t *testing.T) {
	stored := inLastSquad(arcaneBuild(), arcaneBuild(), fullBuild(), guardianBuild(), battle.TalentBuild{"luck": 1})
	raw := talented(t, tenPointsXP, append(stored, guardianBuild())...)
	doc, _ := mustAct(t, raw, &profile.ServerState{}, ActionTalentsSet, setTalents(t, 3, guardianBuild()))
	expectSaved(t, "after setting the fourth", doc,
		inLastSquad(arcaneBuild(), arcaneBuild(), nil, guardianBuild(), guardianBuild())...)
}

func TestUploadCannotChangeTalentsAndIsNeverRefusedForThem(t *testing.T) {
	stored := talented(t, allPointsXP, arcaneBuild(), guardianBuild())
	uploads := map[string]func(doc map[string]any){
		"forged builds":   withTalents(fullBuild(), fullBuild(), fullBuild(), fullBuild()),
		"cleared builds":  withTalents(nil, nil, nil, nil),
		"swapped builds":  withTalents(guardianBuild(), arcaneBuild()),
		"no section":      func(doc map[string]any) { delete(doc, talentsSection) },
		"a null section":  func(doc map[string]any) { doc[talentsSection] = nil },
		"a listed build":  func(doc map[string]any) { doc[talentsSection] = []any{fullBuild()} },
		"a string":        func(doc map[string]any) { doc[talentsSection] = "max" },
		"no squads":       func(doc map[string]any) { doc[talentsSection] = map[string]any{} },
		"more experience": seasoned(MaxPlayerLevel, 2*allPointsXP),
	}
	for name, forge := range uploads {
		upload := edited(t, seasoned(MaxPlayerLevel, allPointsXP), withTalents(arcaneBuild(), guardianBuild()), forge)
		if _, err := profile.Validate(upload); err != nil {
			t.Errorf("%s: the upload is not valid: %v", name, err)
		}
		server := &profile.ServerState{}
		doc := merge(t, stored, upload, server)
		if saved := savedTalents(t, doc); len(saved) != 2 || !reflect.DeepEqual(saved[0], arcaneBuild()) ||
			!reflect.DeepEqual(saved[1], guardianBuild()) {
			t.Errorf("%s: builds after the upload = %v", name, saved)
		}
	}
}

func TestATalentKeyReadAsAnotherIsNotAValidUpload(t *testing.T) {
	forgeries := map[string]func(doc map[string]any){
		"a look-alike section": func(doc map[string]any) {
			doc["talent"+lookAlikeKeyS] = map[string]any{talentSquadsField: storedBuilds(fullBuild())}
		},
		"a capital section": func(doc map[string]any) {
			doc["Talents"] = map[string]any{talentSquadsField: storedBuilds(fullBuild())}
		},
		"look-alike squads": func(doc map[string]any) {
			section(doc, talentsSection)["squad"+lookAlikeKeyS] = storedBuilds(fullBuild())
		},
	}
	for name, forge := range forgeries {
		upload := edited(t, withTalents(nil, nil, nil, nil), forge)
		if _, err := profile.Validate(upload); err == nil {
			t.Errorf("%s is a valid upload", name)
		}
	}
}

func TestANewAccountAndAResetAccountStartWithoutTalents(t *testing.T) {
	c := mustCatalog(t)
	forged := talented(t, allPointsXP, fullBuild(), fullBuild(), fullBuild(), fullBuild())
	first, err := MergeUpload(c, profile.Record{}, &profile.ServerState{}, forged, ruleNow)
	if err != nil {
		t.Fatal(err)
	}
	expectSaved(t, "a first upload with forged builds", asMap(t, first))

	record := profile.Record{PlayerID: "hawke", Profile: forged, Revision: 3}
	if err := ResetProgress(c, &record, ruleNow); err != nil {
		t.Fatal(err)
	}
	expectSaved(t, "a reset account", asMap(t, record.Profile))

	server := &profile.ServerState{}
	beforeTalents := gameProfile(t, nil)
	doc := merge(t, beforeTalents, forged, server)
	if saved := savedTalents(t, doc); len(saved) != 0 {
		t.Errorf("an upload gave a profile from before talents %v", saved)
	}
	if _, _, err := startBattle(t, reencode(t, doc), server, campaignStart(t, 0, 0), 1); err != nil {
		t.Errorf("a battle after that upload: %v", err)
	}
}

func fielding(request BattleStartRequest, squad int, build battle.TalentBuild) BattleStartRequest {
	request.SquadIndex, request.Squad.Talents = squad, build
	return request
}

func TestABattleIsFoughtWithTheBuildOfItsSquad(t *testing.T) {
	builds := inLastSquad(guardianBuild(), arcaneBuild(), guardianBuild())
	raw := talented(t, tenPointsXP, builds...)
	start := campaignStart(t, 0, 0)
	for squad, build := range builds {
		server := &profile.ServerState{}
		if _, _, err := startBattle(t, raw, server, fielding(start, squad, build), 1); err != nil {
			t.Fatalf("squad %d with its build: %v", squad, err)
		}
		if fielded := server.Battle.Replay.Player.Talents; !reflect.DeepEqual(fielded, build) {
			t.Errorf("squad %d is replayed with %v, want %v", squad, fielded, build)
		}
	}
	doc, _, _ := fight(t, raw, &profile.ServerState{StoreRNG: 3}, fielding(start, 0, arcaneBuild()), true)
	if number(t, doc, "account", "gold") <= 1000 {
		t.Errorf("a win with talents paid nothing: %v", doc["account"])
	}

	withoutIndex := asMap(t, encodeBody(t, fielding(start, 0, arcaneBuild())))
	delete(withoutIndex, "squad_index")
	if _, _, err := act(t, raw, &profile.ServerState{}, ActionBattleStart, string(encodeBody(t, withoutIndex))); err != nil {
		t.Errorf("a start without squad_index is not the first squad's: %v", err)
	}
	emptyBuild := fielding(start, 2, battle.TalentBuild{})
	emptyBody := asMap(t, encodeBody(t, emptyBuild))
	section(emptyBody, "squad")["talents"] = map[string]any{}
	if _, _, err := act(t, raw, &profile.ServerState{}, ActionBattleStart, string(encodeBody(t, emptyBody))); err != nil {
		t.Errorf("a squad without talents that sends an empty build: %v", err)
	}
}

func TestBattleStartRefusesTalentsTheSquadDoesNotHave(t *testing.T) {
	raw := talented(t, tenPointsXP, arcaneBuild(), guardianBuild(), nil, fullBuild())
	start := campaignStart(t, 0, 0)
	swapped := arcaneBuild()
	delete(swapped, "fist_of_the_maker")
	swapped["tevinter_dominion"] = 1
	unused := arcaneBuild()
	unused["thick_plate"] = 0
	claims := map[string]BattleStartRequest{
		"no talents":                    fielding(start, 0, nil),
		"another squad's build":         fielding(start, 0, guardianBuild()),
		"the build under another index": fielding(start, 1, arcaneBuild()),
		"more points":                   fielding(start, 0, fullBuild()),
		"the other perk":                fielding(start, 0, swapped),
		"an extra rank of zero":         fielding(start, 0, unused),
		"a build for an empty squad":    fielding(start, 2, arcaneBuild()),
		"a stored build past the xp":    fielding(start, 3, fullBuild()),
		"an unknown talent":             fielding(start, 2, battle.TalentBuild{"luck": 1}),
	}
	for name, claim := range claims {
		server := &profile.ServerState{}
		if _, _, err := startBattle(t, raw, server, claim, 1); refusalCode(err) != SquadChanged || server.Battle != nil {
			t.Errorf("%s: %v with %+v pending", name, err, server.Battle)
		}
	}
	for _, squad := range []int{-1, PlayerMaxSquads, 1 << 40} {
		_, _, err := startBattle(t, raw, &profile.ServerState{}, fielding(start, squad, nil), 1)
		if refusalCode(err) != Unavailable {
			t.Errorf("squad %d: %v", squad, err)
		}
	}
	boosted := fielding(start, 0, arcaneBuild())
	boosted.Enemy.Talents = battle.TalentBuild{"arcane_might": 1}
	if _, _, err := startBattle(t, raw, &profile.ServerState{}, boosted, 1); refusalCode(err) != OpponentChanged {
		t.Errorf("a campaign enemy claimed with talents: %v", err)
	}
}

func bossStart(t *testing.T, squad battle.Side) BattleStartRequest {
	t.Helper()
	rules := &mustCatalog(t).GuildBoss
	boss := rules.BossFor(rules.Week(ruleNow.Unix()))
	return BattleStartRequest{Mode: BattleGuildBoss, Squad: squad, Enemy: boss.Enemy(), Changer: boss.Favoured}
}

func TestEveryKindOfBattleFieldsTheTalentsOfItsSquad(t *testing.T) {
	const squadIndex = lastSquad
	raw := edited(t, func(doc map[string]any) {
		enlistVeterans(doc)
		doc[selectedSquadField] = squadIndex
		seasoned(MaxPlayerLevel, allPointsXP)(doc)
		section(doc, "account")["energy"] = 99
		doc["gauntlet"] = gauntletSave(ruleNow, 3, "", 0, map[string]any{})
		withTalents(inLastSquad(fullBuild(), guardianBuild(), guardianBuild())...)(doc)
	})
	rival := defenderFielding("rival-0", 0, defendingHero)
	modes := map[string]func(server *profile.ServerState) BattleStartRequest{
		"campaign": func(*profile.ServerState) BattleStartRequest { return campaignStart(t, 0, 0) },
		"nexus":    func(*profile.ServerState) BattleStartRequest { return nexusStart(t, 1) },
		"gauntlet": func(*profile.ServerState) BattleStartRequest {
			return gauntletStart(t, originsMap, 1, veteranSquad())
		},
		"proving grounds": func(server *profile.ServerState) BattleStartRequest {
			return pvpMatched(t, raw, server, false, 42)
		},
		"pvp event": func(server *profile.ServerState) BattleStartRequest {
			return pvpMatched(t, raw, server, true, 42)
		},
		"duel": func(*profile.ServerState) BattleStartRequest {
			return BattleStartRequest{Mode: BattlePvp, Duel: "rival-0", Enemy: sideOnTheWire(t, rival.Opponent)}
		},
		"guild boss": func(*profile.ServerState) BattleStartRequest { return bossStart(t, veteranSquad()) },
	}
	duels := fixedDuels{match: DuelMatch{Name: "Rival", Level: 30}, squad: rival.Opponent}
	for name, prepare := range modes {
		server := &profile.ServerState{StoreRNG: 3}
		request := prepare(server)
		request.Squad = veteranSquad()
		start := func(request BattleStartRequest) error {
			_, _, err := ActWith(mustCatalog(t), raw, server, ActionBattleStart, encodeBody(t, request), ruleNow,
				Env{Luck: steadyLuck, Seeds: fixedSeed(1), Duels: duels})
			return err
		}
		if err := start(fielding(request, squadIndex, nil)); refusalCode(err) != SquadChanged {
			t.Errorf("%s: a squad hiding its talents: %v", name, err)
		}
		if err := start(fielding(request, squadIndex, fullBuild())); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		replay := server.Battle.Replay
		if !reflect.DeepEqual(replay.Player.Talents, fullBuild()) || replay.Player.Renown != nil {
			t.Errorf("%s: the player fights with %v and renown %+v", name, replay.Player.Talents, replay.Player.Renown)
		}
		if replay.StatTalentsOnly != (name == "guild boss") {
			t.Errorf("%s: only stat talents work = %v", name, replay.StatTalentsOnly)
		}
	}
}

func TestOnlyStatTalentsWorkAgainstAGuildBoss(t *testing.T) {
	data := mustCatalog(t).Battle
	raw := edited(t, func(doc map[string]any) {
		enlistVeterans(doc)
		seasoned(MaxPlayerLevel, allPointsXP)(doc)
		withTalents(fullBuild())(doc)
	})
	server := &profile.ServerState{}
	if _, _, err := startBattle(t, raw, server, fielding(bossStart(t, veteranSquad()), 0, fullBuild()), 1); err != nil {
		t.Fatal(err)
	}
	run := func(edit func(replay *battle.Replay)) battle.Outcome {
		t.Helper()
		replay := server.Battle.Replay
		edit(&replay)
		outcome, err := data.Run(replay)
		if err != nil {
			t.Fatal(err)
		}
		return outcome
	}
	fought := run(func(*battle.Replay) {})
	statsAlone := run(func(replay *battle.Replay) {
		replay.StatTalentsOnly = false
		replay.Player.Talents = battle.TalentBuild{"arcane_might": 5, "fade_shield": 5, "battle_fury": 4}
	})
	if fought != statsAlone {
		t.Errorf("a full build gives %+v against the boss, its stat talents alone %+v", fought, statsAlone)
	}
	if unrestricted := run(func(replay *battle.Replay) { replay.StatTalentsOnly = false }); unrestricted == fought {
		t.Error("the whole build works against the boss")
	}
	if bare := run(func(replay *battle.Replay) { replay.Player.Talents = nil }); bare == fought {
		t.Error("the stat talents do nothing against the boss")
	}
}

func TestADefenceCarriesTheTalentsOfTheSquadThatDefends(t *testing.T) {
	first, second := []any{1, nil, nil, nil, nil}, []any{2, nil, nil, nil, nil}
	cases := []struct {
		name    string
		squads  []any
		defence Defence
		want    battle.TalentBuild
	}{
		{"an event", []any{first, second}, EventDefence, arcaneBuild()},
		{"the ladder", []any{first, second}, LadderDefence, guardianBuild()},
		{"the ladder without a second squad", []any{first}, LadderDefence, arcaneBuild()},
		{"the ladder with an empty second squad", []any{first, []any{nil, nil, nil, nil, nil}}, LadderDefence,
			arcaneBuild()},
		{"the ladder with a second squad the battle refuses", []any{first, []any{nil, nil, nil, nil, 2}}, LadderDefence,
			arcaneBuild()},
		{"no squads", []any{}, LadderDefence, nil},
	}
	for _, c := range cases {
		doc := asMap(t, defenderWithSquads(t, c.squads))
		seasoned(MaxPlayerLevel, tenPointsXP)(doc)
		withTalents(inLastSquad(fullBuild(), arcaneBuild(), guardianBuild())...)(doc)
		doc[selectedSquadField] = lastSquad
		opponent, err := DuelOpponentFrom(mustCatalog(t), "defender", reencode(t, doc), ruleNow, c.defence)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !reflect.DeepEqual(opponent.Talents, c.want) {
			t.Errorf("%s is defended with %v, want %v", c.name, opponent.Talents, c.want)
		}
		if side := duelSide(mustCatalog(t).Battle, opponent); !reflect.DeepEqual(side.Talents, c.want) {
			t.Errorf("%s: the defending side fights with %v, want %v", c.name, side.Talents, c.want)
		}
	}
}

func TestABotAttackMeetsTheTalentsOfTheLadderSquad(t *testing.T) {
	doc := asMap(t, defenderWithSquads(t, []any{[]any{1, nil, nil, nil, nil}, []any{2, nil, nil, nil, nil}}))
	seasoned(MaxPlayerLevel, tenPointsXP)(doc)
	withTalents(guardianBuild(), arcaneBuild())(doc)
	p, err := openPlayer(mustCatalog(t), reencode(t, doc), &profile.ServerState{}, ruleNow, steadyLuck)
	if err != nil {
		t.Fatal(err)
	}
	side, err := p.ladderSquad(ruleNow.Unix())
	if err != nil || !reflect.DeepEqual(side.Talents, arcaneBuild()) {
		t.Errorf("a bot attacks a squad with %v: %v", side.Talents, err)
	}
}

func talentedDefender(t *testing.T, build battle.TalentBuild) DuelOpponent {
	t.Helper()
	defender := asMap(t, grownDefender(t))
	seasoned(MaxPlayerLevel, tenPointsXP)(defender)
	withTalents(build)(defender)
	return duelOpponent(t, reencode(t, defender))
}

func TestADuelIsFoughtAgainstTheDefendersTalents(t *testing.T) {
	opponent := talentedDefender(t, arcaneBuild())
	wire := string(encodeBody(t, opponent))
	if !strings.Contains(wire, `"talents":{"arcane_might":5,"fade_shield":5,"fist_of_the_maker":1}`) {
		t.Fatalf("the duel opponent is sent as %s", wire)
	}
	claimed := sideOnTheWire(t, opponent)
	server, err := startDuel(t, opponent, claimed)
	if err != nil {
		t.Fatal(err)
	}
	fought := server.Battle.Replay
	if !reflect.DeepEqual(fought.Enemy.Talents, arcaneBuild()) || fought.Player.Talents != nil {
		t.Errorf("the duel fields %v against the attacker's %v", fought.Enemy.Talents, fought.Player.Talents)
	}
	stripped := claimed
	stripped.Talents = nil
	weakened := claimed
	weakened.Talents = battle.TalentBuild{"arcane_might": 5}
	for name, side := range map[string]battle.Side{"no talents": stripped, "fewer talents": weakened} {
		if _, err := startDuel(t, opponent, side); refusalCode(err) != OpponentChanged {
			t.Errorf("a defender claimed with %s was accepted: %v", name, err)
		}
	}
	data := mustCatalog(t).Battle
	with, err := data.Run(fought)
	if err != nil {
		t.Fatal(err)
	}
	fought.Enemy.Talents = nil
	without, err := data.Run(fought)
	if err != nil {
		t.Fatal(err)
	}
	if with.Timeline == without.Timeline {
		t.Error("the defender's talents changed nothing in the duel")
	}
}

func TestAMatchedPlayerIsOfferedAndFoughtWithTheirTalents(t *testing.T) {
	raw, server, ladder := topPlayer(t), &profile.ServerState{StoreRNG: 3}, ladderAt(topTrophies)
	rival := ladder["rival-0"]
	rival.Opponent.Talents = guardianBuild()
	ladder["rival-0"] = rival
	raw, offer := askForMatch(t, raw, server, ladder, PvpMatchRequest{Players: true}, 42, ruleNow)
	request := matchedStart(t, offer)
	if !reflect.DeepEqual(request.Enemy.Talents, guardianBuild()) {
		t.Fatalf("the offered rival has talents %v", request.Enemy.Talents)
	}
	hidden := request
	hidden.Enemy.Talents = nil
	if _, _, err := startMatched(t, raw, server, ladder, hidden, 1, ruleNow); refusalCode(err) != OpponentChanged {
		t.Errorf("a rival claimed without talents: %v", err)
	}
	if _, _, err := startMatched(t, raw, server, ladder, request, 1, ruleNow); err != nil {
		t.Fatal(err)
	}
	if fielded := server.Battle.Replay.Enemy.Talents; !reflect.DeepEqual(fielded, guardianBuild()) {
		t.Errorf("the matched battle fields %v", fielded)
	}
}

func TestABattleAndADefenceStoredBeforeTalentsStillLoad(t *testing.T) {
	squad := fixtureSquad()
	squad.Renown = battle.NewSideRenown(10, 0, 5)
	enemy := campaignStart(t, 0, 0).Enemy
	stored := encodeBody(t, map[string]any{"battles": 4, "battle": map[string]any{
		"id": 4, "mode": BattleCampaign, "started_at": ruleNow.Add(-time.Minute).Unix(),
		"replay": map[string]any{"seed": 9, "player": squad, "enemy": enemy, "changer": nil},
	}})
	if strings.Contains(string(stored), "talent") {
		t.Fatalf("the old battle names talents: %s", stored)
	}
	var server profile.ServerState
	if err := json.Unmarshal(stored, &server); err != nil {
		t.Fatal(err)
	}
	outcome, err := mustCatalog(t).Battle.Run(battle.Replay{Seed: 9, Player: squad, Enemy: enemy})
	if err != nil {
		t.Fatal(err)
	}
	claim := BattleRequest{BattleID: 4, Won: outcome.Won, CritGold: battle.CritGoldFor(outcome.Crits)}
	if _, _, err := finishBattle(t, gameProfile(t, nil), &server, claim); err != nil {
		t.Errorf("a battle started before talents with the retired bonus: %v", err)
	}

	var opponent DuelOpponent
	old := `{"id":"old","name":"Old","level":9,"trophies":5,"units":[],"runes":[],"hero_builds":true,` +
		`"renown":{"power_pct":10,"health_pct":0,"crit_permille":5}}`
	if err := json.Unmarshal([]byte(old), &opponent); err != nil || opponent.Talents != nil {
		t.Errorf("an old defence loads as %+v: %v", opponent, err)
	}
	defence := duelOpponent(t, grownDefender(t))
	if defence.Talents != nil || strings.Contains(string(encodeBody(t, defence)), talentsSection) {
		t.Errorf("a defender from before talents is sent with %v", defence.Talents)
	}
}
