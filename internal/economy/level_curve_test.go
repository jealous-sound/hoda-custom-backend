package economy

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

type convertedXP struct {
	released int64
	level    int
	original int64
}

func sharedConversionSamples() []convertedXP {
	return []convertedXP{
		{0, 1, 0},
		{19, 1, 76},
		{20, 2, 80},
		{109, 4, 422},
		{540, 10, 2000},
		{18290, 60, 476270},
		{25000, 70, 773026},
		{50489, 99, 2272111},
		{50490, 100, 2272180},
		{55765, 100, 2397180},
		{61040, 100, 2522180},
		{500000, 100, 7664493},
		{2147483647, 100, 517867238},
	}
}

func onTheReleasedCurve(level int, experience int64) func(doc map[string]any) {
	return func(doc map[string]any) {
		seasoned(level, experience)(doc)
		delete(section(doc, "account"), levelCurveField)
	}
}

func TestReleasedXPKeepsItsLevelAndRankOnTheOriginalCurve(t *testing.T) {
	rules := &mustCatalog(t).Renown
	for _, sample := range sharedConversionSamples() {
		got := xpFromReleasedCurve(rules, sample.released)
		if got != sample.original || rules.Levels.LevelFor(got) != sample.level {
			t.Errorf("%d released xp became %d at level %d, want %d at level %d", sample.released, got,
				rules.Levels.LevelFor(got), sample.original, sample.level)
		}
	}
	previous := int64(-1)
	for released := int64(0); released < 80000; released++ {
		got := xpFromReleasedCurve(rules, released)
		if got < previous {
			t.Fatalf("%d released xp is worth less than %d", released, released-1)
		}
		previous = got
		wantRank := releasedCurveLevel(released) / releasedCurveLevelsPerRank
		wantLevel := min(releasedCurveLevel(released), catalog.MaxAccountLevel)
		if rules.RankFor(got) != wantRank || rules.Levels.LevelFor(got) != wantLevel {
			t.Fatalf("%d released xp moved to rank %d level %d, want rank %d level %d", released, rules.RankFor(got),
				rules.Levels.LevelFor(got), wantRank, wantLevel)
		}
	}
	if xpFromReleasedCurve(rules, math.MaxInt64) > math.MaxInt32 || xpFromReleasedCurve(rules, -7) != 0 {
		t.Error("experience outside the game's range was not clamped")
	}
}

func TestStoredPlayersMoveToTheOriginalCurveOnce(t *testing.T) {
	c := mustCatalog(t)
	store, err := profile.NewStore(t.TempDir(), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	perks := map[string]any{catalog.RenownPowerPct: 5, catalog.RenownEnergyMax: 1}
	veteran := edited(t, onTheReleasedCurve(60, 18290), withRenown(perks))
	markedByAnUpload := edited(t, seasoned(60, 18290), withAccount(map[string]any{
		"experience_min": 18290, "experience_max": 18900, levelCurveField: originalLevelCurve,
	}))
	newcomer := edited(t, seasoned(5, 600), withAccount(map[string]any{
		"experience_min": c.AccountLevels.XPToReach(5), "experience_max": c.AccountLevels.XPToReach(6),
	}))
	for player, stored := range map[string]json.RawMessage{
		"veteran": veteran, "marked": markedByAnUpload, "newcomer": newcomer,
		"broken": json.RawMessage(`{"account":[]}`),
	} {
		if _, err := store.Put(player, 0, stored); err != nil {
			t.Fatal(err)
		}
	}
	moved, err := MovePlayersToOriginalLevelCurve(store, c)
	if moved != 2 || err == nil {
		t.Errorf("moved %d players, error %v; want two players and a report of the broken one", moved, err)
	}
	record, err := store.Get("veteran")
	if err != nil {
		t.Fatal(err)
	}
	doc := asMap(t, record.Profile)
	if record.Revision != 1 || number(t, doc, "account", "level") != 60 ||
		number(t, doc, "account", "experience") != float64(c.AccountLevels.XPToReach(60)) ||
		number(t, doc, "account", "experience_min") != float64(c.AccountLevels.XPToReach(60)) ||
		number(t, doc, "account", "experience_max") != float64(c.AccountLevels.XPToReach(61)) ||
		number(t, doc, "account", levelCurveField) != originalLevelCurve || len(storedPerks(t, doc)) != len(perks) {
		t.Errorf("revision %d account %v renown %v", record.Revision, doc["account"], doc[renownSection])
	}
	if again, _ := MovePlayersToOriginalLevelCurve(store, c); again != 0 {
		t.Errorf("a second start moved %d players again", again)
	}
	unchanged, err := store.Get("veteran")
	if err != nil || string(unchanged.Profile) != string(record.Profile) {
		t.Errorf("a second start rewrote the save: %v", err)
	}
	marked, err := store.Get("marked")
	if err != nil ||
		number(t, asMap(t, marked.Profile), "account", "experience") != float64(c.AccountLevels.XPToReach(60)) {
		t.Errorf("released xp under an uploaded marker was not converted: %v", err)
	}
	kept, err := store.Get("newcomer")
	if err != nil || number(t, asMap(t, kept.Profile), "account", "experience") != 600 {
		t.Errorf("a save already on the original curve was converted: %v", err)
	}
}

func TestAnUploadCannotDropTheCurveOrTheRefillCount(t *testing.T) {
	c := mustCatalog(t)
	today := ruleNow.Unix() / secondsPerDay
	stored := edited(t, withAccount(map[string]any{refillDayField: today, "energy_refills": 4, "stamina_refills": 2}))
	upload := edited(t, onTheReleasedCurve(5, 600), withAccount(map[string]any{
		refillDayField: 0, "energy_refills": 0, "stamina_refills": 0,
	}))
	merged, err := MergeUpload(c, profile.Record{Profile: stored, Revision: 1}, &profile.ServerState{}, upload, ruleNow)
	if err != nil {
		t.Fatal(err)
	}
	doc := asMap(t, merged)
	if number(t, doc, "account", levelCurveField) != originalLevelCurve ||
		number(t, doc, "account", refillDayField) != float64(today) ||
		number(t, doc, "account", "energy_refills") != 4 || number(t, doc, "account", "stamina_refills") != 2 {
		t.Errorf("account = %v", doc["account"])
	}
}

func TestLevelsGainedInABattlePayGoldAndTheMilestonePack(t *testing.T) {
	c := mustCatalog(t)
	node := c.Campaign[0].Nodes[0]
	start := edited(t, seasoned(9, c.AccountLevels.XPToReach(10)-1))
	doc, result, _ := fight(t, start, &profile.ServerState{StoreRNG: 3}, campaignStart(t, 0, 0), true)
	if result.LevelsUp != 1 || result.XP != int64(node.XP+node.FirstWinXP) {
		t.Fatalf("result = %+v", result)
	}
	reward := c.AccountLevels.RewardBetween(9, 10)
	if number(t, doc, "account", "gold") != float64(1000+result.Gold+int64(reward.Gold)) {
		t.Errorf("gold = %v after winning %d and levelling up for %d", section(doc, "account")["gold"], result.Gold,
			reward.Gold)
	}
	prize := reward.Prizes[0]
	if held := section(doc, "store")["vouchers"].([]any)[prize.Index].(float64); held < float64(prize.Count) {
		t.Errorf("%v %s vouchers after level 10, want %d", held, prize.ID, prize.Count)
	}
}

func TestRefillsCostMoreEachTimeUntilTheNextDay(t *testing.T) {
	c := mustCatalog(t)
	server := &profile.ServerState{}
	raw := edited(t, withAccount(map[string]any{"gems": 1000, "energy": 0, "stamina": 0}))
	pay := func(kind RefillKind, now time.Time) float64 {
		t.Helper()
		doc := asMap(t, raw)
		section(doc, "account")["energy"], section(doc, "account")["stamina"] = 0, 0
		next, err := Refill(c, reencode(t, doc), server, kind, now)
		if err != nil {
			t.Fatal(err)
		}
		before := number(t, asMap(t, raw), "account", "gems")
		raw = next
		return before - number(t, asMap(t, next), "account", "gems")
	}
	lateToday := ruleNow.Truncate(24 * time.Hour).Add(24*time.Hour - time.Second)
	for refill, want := range []float64{3, 3, 5, 8, 12, 16, 16} {
		if got := pay(RefillEnergy, lateToday); got != want {
			t.Errorf("energy refill %d cost %v gems, want %v", refill+1, got, want)
		}
	}
	if got := pay(RefillStamina, lateToday); got != 6 {
		t.Errorf("energy refills raised the stamina price to %v", got)
	}
	tomorrow := lateToday.Add(time.Second)
	if got := pay(RefillStamina, tomorrow); got != 6 {
		t.Errorf("the first stamina refill of the day cost %v gems", got)
	}
	if got := pay(RefillEnergy, tomorrow); got != 3 {
		t.Errorf("the first energy refill of the day cost %v gems", got)
	}
}
