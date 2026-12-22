package economy

import (
	"encoding/json"
	"math"
	"strconv"
	"testing"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	goldStarLevels  = 30
	starMergeGold   = 20000
	starTarget      = 1
	starredHero     = "UNIT_ELVENMAGE"
	goldStarredHero = "UNIT_VIVIENNE"
)

func starCopy(instance int) map[string]any {
	return rosterEntry(starredHero, instance, "I")
}

func starProfile(t *testing.T, rank int, edit func(doc map[string]any), copies ...map[string]any) json.RawMessage {
	t.Helper()
	return fortifyProfile(t, nil, func(doc map[string]any) {
		target := section(doc, "roster")["additions"].([]any)[0].(map[string]any)
		target["tier"] = "IV"
		if rank > 0 {
			target[starRankField] = rank
		}
		section(doc, "account")["gold"] = starMergeGold
		if edit != nil {
			edit(doc)
		}
	}, copies...)
}

func starMergeBody(t *testing.T, copies ...int64) string {
	t.Helper()
	return string(encodeBody(t, StarMergeRequest{Target: starTarget, Copies: copies}))
}

func withGearOn(entry map[string]any) func(doc map[string]any) {
	return func(doc map[string]any) {
		section(doc, "gear")["heroes"] = []any{entry}
	}
}

func gearEntry(instance int) map[string]any {
	return map[string]any{
		"instance_id": instance, "ascended": false, "prestige_unlocked": false, "slots": []any{"", "", "", "", ""},
	}
}

func awayOnAnExpedition(instance int) func(doc map[string]any) {
	return func(doc map[string]any) {
		doc[expeditionsSection] = map[string]any{expeditionsActive: []any{map[string]any{
			"id": "storm_coast", "heroes": []any{instance}, "started_at": ruleNow.Unix(),
			"ends_at": ruleNow.Unix() + 3600,
		}}}
	}
}

func starRankOf(t *testing.T, doc map[string]any, instance float64) float64 {
	t.Helper()
	rank, starred := rosterHero(t, doc, instance)[starRankField]
	if !starred {
		return 0
	}
	return rank.(float64)
}

func TestStarMergeTakesSpareCopiesForTheNextStar(t *testing.T) {
	for _, test := range []struct {
		rank, reached int
		copies        []int64
		gold          float64
	}{
		{0, 1, []int64{3}, 500}, {4, 5, []int64{4}, 500}, {5, 6, []int64{3, 4}, 1000}, {9, 10, []int64{5, 3}, 1000},
		{10, 11, []int64{3, 4, 5}, 1500}, {14, 15, []int64{5, 4, 3}, 1500},
		{0, 2, []int64{3, 4}, 1000}, {0, 3, []int64{5, 4, 3}, 1500}, {4, 6, []int64{3, 4, 5}, 1500},
	} {
		raw := starProfile(t, test.rank, withGearOn(gearEntry(3)), starCopy(3), starCopy(4), starCopy(5))
		doc, result := mustAct(t, raw, &profile.ServerState{}, ActionStarMerge, starMergeBody(t, test.copies...))
		if got := starRankOf(t, doc, starTarget); got != float64(test.reached) {
			t.Errorf("rank %d with %v rose to %v", test.rank, test.copies, got)
		}
		if paid := starMergeGold - number(t, doc, "account", "gold"); paid != test.gold {
			t.Errorf("rank %d with %v cost %v gold, want %v", test.rank, test.copies, paid, test.gold)
		}
		spent := map[float64]bool{}
		for _, instance := range test.copies {
			spent[float64(instance)] = true
		}
		for _, instance := range []float64{3, 4, 5} {
			if hasHero(doc, instance) == spent[instance] {
				t.Errorf("rank %d with %v: hero %v kept = %v", test.rank, test.copies, instance, !spent[instance])
			}
		}
		if heroes := section(doc, "gear")["heroes"].([]any); len(heroes) != 0 && spent[3] {
			t.Errorf("a merged copy kept its gear entry: %v", heroes)
		}
		if result.Gold != 0 || result.Gems != 0 || len(result.Granted.Heroes) != 0 {
			t.Errorf("a star merge paid %+v", result)
		}
	}
}

func TestStarMergeRefusesWhatCannotBeMerged(t *testing.T) {
	ascended, starred, fortifiedCopy := starCopy(3), starCopy(3), starCopy(3)
	ascended["ascended"] = true
	starred[starRankField] = 1
	fortifiedCopy[fortifyField] = []any{fortifyEntry(0, "UNIT_REDIRONMAGE", "I", false)}
	ascendedInGear, wearing, prestige := gearEntry(3), gearEntry(3), gearEntry(3)
	ascendedInGear["ascended"] = true
	wearing["slots"] = []any{"", "templar_longsword", "", "", ""}
	prestige["prestige_unlocked"] = true
	belowTopTier := func(doc map[string]any) {
		section(doc, "roster")["additions"].([]any)[0].(map[string]any)["tier"] = "III"
	}
	for name, test := range map[string]struct {
		rank   int
		edit   func(doc map[string]any)
		copies []map[string]any
		body   string
	}{
		"no target":                   {0, nil, []map[string]any{starCopy(3)}, `{"target":9,"copies":[3]}`},
		"a target below its top tier": {0, belowTopTier, []map[string]any{starCopy(3)}, starMergeBody(t, 3)},
		"a target with every star":    {battle.StarRankMax, nil, []map[string]any{starCopy(3)}, starMergeBody(t, 3)},
		"no copies":                   {0, nil, []map[string]any{starCopy(3)}, starMergeBody(t)},
		"too few copies":              {5, nil, []map[string]any{starCopy(3), starCopy(4)}, starMergeBody(t, 3)},
		"one copy past a star":        {4, nil, []map[string]any{starCopy(3), starCopy(4)}, starMergeBody(t, 3, 4)},
		"more copies than Gold takes": {14, nil, []map[string]any{starCopy(3), starCopy(4), starCopy(5), starCopy(6)}, starMergeBody(t, 3, 4, 5, 6)},
		"the target as its own copy":  {0, nil, nil, starMergeBody(t, starTarget)},
		"a copy twice":                {5, nil, []map[string]any{starCopy(3)}, starMergeBody(t, 3, 3)},
		"an unknown copy":             {0, nil, nil, starMergeBody(t, 9)},
		"another hero":                {0, nil, nil, starMergeBody(t, 2)},
		"a starred copy":              {0, nil, []map[string]any{starred}, starMergeBody(t, 3)},
		"an ascended copy":            {0, nil, []map[string]any{ascended}, starMergeBody(t, 3)},
		"a copy ascended in its gear": {0, withGearOn(ascendedInGear), []map[string]any{starCopy(3)}, starMergeBody(t, 3)},
		"a copy wearing gear":         {0, withGearOn(wearing), []map[string]any{starCopy(3)}, starMergeBody(t, 3)},
		"a copy with a prestige slot": {0, withGearOn(prestige), []map[string]any{starCopy(3)}, starMergeBody(t, 3)},
		"a fortified copy":            {0, nil, []map[string]any{fortifiedCopy}, starMergeBody(t, 3)},
		"a copy in a squad":           {0, withSquad(2, 3), []map[string]any{starCopy(3)}, starMergeBody(t, 3)},
		"a copy on an expedition":     {0, awayOnAnExpedition(3), []map[string]any{starCopy(3)}, starMergeBody(t, 3)},
		"a target on an expedition":   {0, awayOnAnExpedition(starTarget), []map[string]any{starCopy(3)}, starMergeBody(t, 3)},
	} {
		raw := starProfile(t, test.rank, test.edit, test.copies...)
		if _, _, err := act(t, raw, &profile.ServerState{}, ActionStarMerge, test.body); refusalCode(err) != Unavailable {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestStarMergeRefusesWhatTheWalletCannotPay(t *testing.T) {
	for _, test := range []struct {
		rank   int
		copies []int64
		gold   int
	}{
		{0, []int64{3}, 500}, {5, []int64{3, 4}, 1000}, {10, []int64{3, 4, 5}, 1500}, {0, []int64{3, 4, 5}, 1500},
	} {
		wallet := func(gold int) json.RawMessage {
			return starProfile(t, test.rank, func(doc map[string]any) { section(doc, "account")["gold"] = gold },
				starCopy(3), starCopy(4), starCopy(5))
		}
		body := starMergeBody(t, test.copies...)
		if _, _, err := act(t, wallet(test.gold-1), &profile.ServerState{}, ActionStarMerge, body); refusalCode(err) != CantAfford {
			t.Errorf("rank %d with %v and %d gold: %v", test.rank, test.copies, test.gold-1, err)
		}
		doc, _ := mustAct(t, wallet(test.gold), &profile.ServerState{}, ActionStarMerge, body)
		if left := number(t, doc, "account", "gold"); left != 0 {
			t.Errorf("rank %d with %v left %v of %d gold", test.rank, test.copies, left, test.gold)
		}
	}
}

func TestOneMergeCanEarnEveryStar(t *testing.T) {
	copies, instances := []map[string]any{}, []int64{}
	for instance := 3; len(copies) < goldStarLevels; instance++ {
		copies, instances = append(copies, starCopy(instance)), append(instances, int64(instance))
	}
	kept := 3 + goldStarLevels
	raw := starProfile(t, 0, nil, append(copies, starCopy(kept))...)
	doc, _ := mustAct(t, raw, &profile.ServerState{}, ActionStarMerge, starMergeBody(t, instances...))
	if got := starRankOf(t, doc, starTarget); got != float64(battle.StarRankMax) {
		t.Errorf("%d copies raised the hero to rank %v", len(instances), got)
	}
	if paid := starMergeGold - number(t, doc, "account", "gold"); paid != 15000 {
		t.Errorf("every star at once cost %v gold", paid)
	}
	if hasHero(doc, 3) || !hasHero(doc, float64(kept)) {
		t.Error("the merge did not take exactly the copies it named")
	}
}

func TestStarMergeRefusesAWispTarget(t *testing.T) {
	wisp := func(instance int) map[string]any { return rosterEntry("UNIT_LEGENDARYWHITEWISP", instance, "IV") }
	raw := fortifyProfile(t, nil, nil, wisp(3), wisp(4))
	body := `{"target":3,"copies":[4]}`
	if _, _, err := act(t, raw, &profile.ServerState{}, ActionStarMerge, body); refusalCode(err) != Unavailable {
		t.Errorf("a wisp earned a star: %v", err)
	}
}

func TestAMergedCopyIsConsumedByItsHero(t *testing.T) {
	def, _ := mustCatalog(t).Hero(starredHero)
	trainedXP := xpForLevel(def.Consume.LevelTable, 5)
	trained := starCopy(3)
	trained["level"], trained["xp"] = 5, trainedXP
	server := &profile.ServerState{}
	merged, _ := mustAct(t, starProfile(t, 0, nil, trained), server, ActionStarMerge, starMergeBody(t, 3))
	consumed, _ := mustAct(t, starProfile(t, 0, nil, trained), &profile.ServerState{}, ActionConsume,
		`{"target":1,"seeds":[3]}`)
	starred, fed := rosterHero(t, merged, starTarget), rosterHero(t, consumed, starTarget)
	if starred["xp"].(float64) < float64(trainedXP) {
		t.Errorf("the copy's XP was lost: %v", starred)
	}
	for _, field := range []string{"xp", "level", "consume_xp", "tier"} {
		if starred[field] != fed[field] {
			t.Errorf("%s after a merge is %v, after consuming %v", field, starred[field], fed[field])
		}
	}
	for _, stat := range []string{consumedMissionStat, combinedMissionStat} {
		if got := number(t, merged, "missions", "counters", stat); got != 1 {
			t.Errorf("a merge counted %v %s heroes", got, stat)
		}
	}
}

func TestConsumeAndFortifyRefuseAStarredHero(t *testing.T) {
	starredCopy, starredMage := starCopy(3), rosterEntry("UNIT_REDIRONMAGE", 3, "I")
	starredCopy[starRankField], starredMage[starRankField] = 1, 1
	for action, test := range map[string]struct {
		hero map[string]any
		body string
	}{
		ActionConsume: {starredCopy, `{"target":1,"seeds":[3]}`},
		ActionFortify: {starredMage, `{"parent":1,"slots":[{"index":0,"unit":3}]}`},
	} {
		raw := fortifyProfile(t, nil, nil, test.hero)
		if _, _, err := act(t, raw, &profile.ServerState{}, action, test.body); refusalCode(err) != Unavailable {
			t.Errorf("%s took a starred hero: %v", action, err)
		}
		delete(test.hero, starRankField)
		if _, _, err := act(t, fortifyProfile(t, nil, nil, test.hero), &profile.ServerState{}, action, test.body); err != nil {
			t.Errorf("%s refused the hero without its star: %v", action, err)
		}
	}
}

func TestStarRanksRaiseTheLevelCapPastAscension(t *testing.T) {
	c := mustCatalog(t)
	def, _ := c.Hero(goldStarredHero)
	topLevel := int64(def.Tiers[def.MaxTier].MaxLevel)
	for _, test := range []struct {
		rank int
		want int64
	}{
		{0, topLevel + ascensionBonusLevels},
		{5, topLevel + ascensionBonusLevels + 5},
		{10, topLevel + ascensionBonusLevels + 15},
		{battle.StarRankMax, topLevel + ascensionBonusLevels + goldStarLevels},
	} {
		entry := map[string]any{
			"id": goldStarredHero, "instance_id": json.Number("1"), "tier": "IV", "ascended": true,
			"level": json.Number("100"), starRankField: json.Number(strconv.Itoa(test.rank)),
		}
		h, ok := readHero(c, entry)
		if !ok {
			t.Fatal("hero not read")
		}
		h.awardXP(math.MaxInt64)
		if h.level != test.want || h.levelCap(h.tier) != test.want {
			t.Errorf("rank %d levels to %d under cap %d, want %d", test.rank, h.level, h.levelCap(h.tier), test.want)
		}
		h.store()
		if stored, _ := numberValue(entry["level"], "level"); stored != test.want {
			t.Errorf("rank %d stored level %d, want %d", test.rank, stored, test.want)
		}
	}
}

func TestEveryHeroLevelsToItsGoldStarredCap(t *testing.T) {
	c := mustCatalog(t)
	checked := 0
	for _, def := range c.Heroes {
		if def.Consume == nil {
			continue
		}
		h := &hero{def: def, ascended: true, starRank: battle.StarRankMax}
		levels := def.Consume.LevelTable
		for tier, stats := range def.Tiers {
			if !stats.Present {
				continue
			}
			want := int64(stats.MaxLevel) + ascensionBonusLevels + goldStarLevels
			if got := h.levelCap(tier); got != want {
				t.Errorf("%s tier %d caps at %d, want %d", def.ID, tier+1, got, want)
			}
			if xpForLevel(levels, want) <= xpForLevel(levels, want-1) {
				t.Errorf("%s tier %d has no XP step up to level %d", def.ID, tier+1, want)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no hero tiers checked")
	}
}

func TestUploadCannotSetOrDropAStarRank(t *testing.T) {
	stored := starProfile(t, 2, nil)
	forged := gameProfile(t, func(doc map[string]any) {
		additions := section(doc, "roster")["additions"].([]any)
		additions[0].(map[string]any)[starRankField] = battle.StarRankMax
		additions[1].(map[string]any)[starRankField] = 3
	})
	doc := merge(t, stored, forged, &profile.ServerState{})
	if starRankOf(t, doc, 1) != 2 || starRankOf(t, doc, 2) != 0 {
		t.Errorf("forged star ranks were kept: %v", doc["roster"])
	}
	if _, written := rosterHero(t, doc, 2)[starRankField]; written {
		t.Errorf("an unstarred hero carries a star rank: %v", rosterHero(t, doc, 2))
	}
	doc = merge(t, stored, gameProfile(t, nil), &profile.ServerState{})
	if starRankOf(t, doc, 1) != 2 {
		t.Errorf("an upload without the star rank dropped it: %v", rosterHero(t, doc, 1))
	}
}

func TestBattleStartFieldsTheStoredStarRank(t *testing.T) {
	raw := gameProfile(t, func(doc map[string]any) {
		section(doc, "roster")["additions"].([]any)[0].(map[string]any)[starRankField] = 3
	})
	request := campaignStart(t, 0, 0)
	request.Squad.Units[0].StarRank = 3
	server := &profile.ServerState{}
	if _, _, err := startBattle(t, raw, server, request, 1); err != nil {
		t.Fatalf("a starred squad: %v", err)
	}
	if fielded := server.Battle.Replay.Player.Units[0].StarRank; fielded != 3 {
		t.Errorf("the replay fields star rank %d", fielded)
	}
	for name, claim := range map[string]func(*BattleStartRequest){
		"no stars":          func(r *BattleStartRequest) { r.Squad.Units[0].StarRank = 0 },
		"more stars":        func(r *BattleStartRequest) { r.Squad.Units[0].StarRank = 4 },
		"an unstarred hero": func(r *BattleStartRequest) { r.Squad.Units[1].StarRank = 3 },
	} {
		forged := campaignStart(t, 0, 0)
		forged.Squad.Units[0].StarRank = 3
		claim(&forged)
		if _, _, err := startBattle(t, raw, &profile.ServerState{}, forged, 1); refusalCode(err) != SquadChanged {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestADuelIsFoughtAgainstTheDefendersStars(t *testing.T) {
	raw := gameProfile(t, func(doc map[string]any) {
		doc["squads"] = []any{[]any{1, 2, nil, nil, nil}}
		section(doc, "roster")["additions"].([]any)[0].(map[string]any)[starRankField] = 3
	})
	opponent := duelOpponent(t, raw)
	if opponent.Units[0].StarRank != 3 || opponent.Units[1].StarRank != 0 {
		t.Fatalf("the duel opponent carries %+v", opponent.Units)
	}
	claimed := sideOnTheWire(t, opponent)
	server, err := startDuel(t, opponent, claimed)
	if err != nil {
		t.Fatal(err)
	}
	if fought := server.Battle.Replay.Enemy.Units[0]; fought.StarRank != 3 {
		t.Errorf("the pending duel fields %+v", fought)
	}
	claimed.Units[0].StarRank = 0
	if _, err := startDuel(t, opponent, claimed); refusalCode(err) != OpponentChanged {
		t.Errorf("a defender stripped of its stars was accepted: %v", err)
	}
}
