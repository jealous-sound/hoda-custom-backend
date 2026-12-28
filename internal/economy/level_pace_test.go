package economy

import (
	"encoding/json"
	"testing"

	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	xpAfterTheTutorial = 90
	chooseClassic      = `{"pace":"classic"}`
	chooseAccelerated  = `{"pace":"accelerated"}`
)

func atPace(pace string) func(doc map[string]any) {
	return withAccount(map[string]any{levelPaceField: pace})
}

func vouchersHeld(t *testing.T, doc map[string]any) float64 {
	t.Helper()
	held := 0.0
	vouchers, _ := section(doc, "store")["vouchers"].([]any)
	for _, count := range vouchers {
		held += count.(float64)
	}
	return held
}

func TestANewAccountChoosesClassicOnce(t *testing.T) {
	server := &profile.ServerState{}
	raw := edited(t, seasoned(4, xpAfterTheTutorial), atPace(LevelPaceChoosing),
		withAccount(map[string]any{"energy": 15, "energy_max": 15}))
	gold := number(t, asMap(t, raw), "account", "gold")
	doc, _ := mustAct(t, raw, server, ActionLevelPace, chooseClassic)
	want := map[string]float64{
		"level": 2, "experience": xpAfterTheTutorial, "experience_min": 80, "experience_max": 200,
		"energy": 13, "energy_max": 13, "gold": gold + 200,
	}
	for field, value := range want {
		if got := number(t, doc, "account", field); got != value {
			t.Errorf("%s = %v, want %v", field, got, value)
		}
	}
	if pace := section(doc, "account")[levelPaceField]; pace != LevelPaceClassic {
		t.Errorf("pace = %v", pace)
	}
	for _, body := range []string{chooseClassic, chooseAccelerated} {
		if _, _, err := act(t, reencode(t, doc), server, ActionLevelPace, body); refusalCode(err) != Unavailable {
			t.Errorf("a second choice %s: %v", body, err)
		}
	}
}

func TestChoosingAcceleratedChangesNothingElse(t *testing.T) {
	raw := edited(t, seasoned(4, xpAfterTheTutorial), atPace(LevelPaceChoosing))
	before, _ := json.Marshal(section(asMap(t, reencode(t, asMap(t, raw))), "account")["gold"])
	doc, _ := mustAct(t, raw, &profile.ServerState{}, ActionLevelPace, chooseAccelerated)
	after, _ := json.Marshal(section(doc, "account")["gold"])
	if number(t, doc, "account", "level") != 4 || string(before) != string(after) ||
		section(doc, "account")[levelPaceField] != LevelPaceAccelerated {
		t.Errorf("account = %v", doc["account"])
	}
}

func TestOnlyAnUndecidedAccountMayChoose(t *testing.T) {
	accounts := map[string]json.RawMessage{
		"existing":    edited(t, seasoned(60, 18290)),
		"classic":     edited(t, seasoned(2, xpAfterTheTutorial), atPace(LevelPaceClassic)),
		"accelerated": edited(t, seasoned(4, xpAfterTheTutorial), atPace(LevelPaceAccelerated)),
	}
	for name, raw := range accounts {
		if _, _, err := act(t, raw, &profile.ServerState{}, ActionLevelPace, chooseClassic); refusalCode(err) != Unavailable {
			t.Errorf("%s account: %v", name, err)
		}
	}
	undecided := edited(t, atPace(LevelPaceChoosing))
	for _, body := range []string{`{}`, `{"pace":"choosing"}`, `{"pace":"glacial"}`} {
		if _, _, err := act(t, undecided, &profile.ServerState{}, ActionLevelPace, body); refusalCode(err) != Unavailable {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestAnUploadCannotSetTheLevelPace(t *testing.T) {
	first, err := MergeUpload(mustCatalog(t), profile.Record{}, &profile.ServerState{},
		edited(t, atPace(LevelPaceClassic)), ruleNow)
	if err != nil {
		t.Fatal(err)
	}
	if pace := section(asMap(t, first), "account")[levelPaceField]; pace != LevelPaceChoosing {
		t.Errorf("a new account starts at pace %v", pace)
	}
	existing := edited(t, seasoned(60, 18290))
	merged := merge(t, existing, edited(t, seasoned(60, 18290), atPace(LevelPaceChoosing)), &profile.ServerState{})
	if pace, marked := section(merged, "account")[levelPaceField]; marked {
		t.Errorf("an existing account became %v", pace)
	}
	classic := edited(t, seasoned(2, xpAfterTheTutorial), atPace(LevelPaceClassic))
	merged = merge(t, classic, edited(t, seasoned(2, xpAfterTheTutorial)), &profile.ServerState{})
	if pace := section(merged, "account")[levelPaceField]; pace != LevelPaceClassic {
		t.Errorf("an older client's upload turned Classic into %v", pace)
	}
}

func TestOnlyClassicLevelsPayGoldAndPacks(t *testing.T) {
	c := mustCatalog(t)
	node := c.Campaign[0].Nodes[0]
	almostTen := c.ClassicLevels.XPToFinish(9) - 1
	classic := edited(t, seasoned(9, almostTen), atPace(LevelPaceClassic))
	before := asMap(t, classic)
	doc, result, outcome := fight(t, classic, &profile.ServerState{StoreRNG: 3}, campaignStart(t, 0, 0), true)
	earned := number(t, doc, "account", "gold") - number(t, before, "account", "gold")
	if result.LevelsUp != 1 || number(t, doc, "account", "level") != 10 || earned < 1000 ||
		vouchersHeld(t, doc) != vouchersHeld(t, before)+1 {
		t.Errorf("reaching level 10 gave %v gold after %+v, result = %+v", earned, outcome.Crits, result)
	}
	accelerated := edited(t, seasoned(9, cumulativeXPThroughLevel(9)-1))
	before = asMap(t, accelerated)
	doc, result, _ = fight(t, accelerated, &profile.ServerState{StoreRNG: 3}, campaignStart(t, 0, 0), true)
	earned = number(t, doc, "account", "gold") - number(t, before, "account", "gold")
	if result.LevelsUp != 1 || earned >= 1000 || vouchersHeld(t, doc) != vouchersHeld(t, before) {
		t.Errorf("an accelerated level paid %v gold for a node worth %d", earned, node.Gold)
	}
}

func TestClassicPlayersMeetTheSameOpponentsAndRanks(t *testing.T) {
	for _, xp := range []int64{0, 90, 5000, 49490, 60000, 3_000_000} {
		accelerated, classic := accountOf(t, edited(t)), accountOf(t, edited(t, atPace(LevelPaceClassic)))
		for _, a := range []*account{accelerated, classic} {
			a.Level, a.Experience = 1, 0
			a.awardBattleXP(xp)
		}
		if classic.Level > accelerated.Level || classic.levelForPvp() != accelerated.levelForPvp() ||
			accelerated.levelForPvp() != accelerated.Level || classic.Gems != accelerated.Gems {
			t.Errorf("%d xp: classic level %d fights at %d, accelerated level %d fights at %d", xp, classic.Level,
				classic.levelForPvp(), accelerated.Level, accelerated.levelForPvp())
		}
	}
	rival, err := DuelOpponentFrom(mustCatalog(t), "p1", edited(t, seasoned(12, 5000), atPace(LevelPaceClassic)),
		ruleNow, LadderDefence)
	if err != nil {
		t.Fatal(err)
	}
	if want := acceleratedLevel(5000); rival.Level != want {
		t.Errorf("a classic rival is worth level %d, want %d", rival.Level, want)
	}
}
