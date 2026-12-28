package economy

import (
	"reflect"
	"testing"

	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const seventhSquad = 6

func withExtraSquad(squad int, instances ...any) func(doc map[string]any) {
	return func(doc map[string]any) {
		extra := make([]any, PlayerMaxSquads-squadsEveryClientReads)
		for index := range extra {
			extra[index] = make([]any, squadSlotCount)
		}
		copy(extra[squad-squadsEveryClientReads].([]any), instances)
		doc[extraSquadsField] = extra
	}
}

func extraCells(doc map[string]any, squad int) any {
	return doc[extraSquadsField].([]any)[squad-squadsEveryClientReads]
}

func TestAnOlderClientsUploadKeepsTheSquadsItCannotSee(t *testing.T) {
	stored := edited(t, withExtraSquad(seventhSquad, 2), func(doc map[string]any) {
		doc[selectedSquadField] = seventhSquad
		section(doc, "runes")[extraSquadsField] = []any{
			map[string]any{"prestige_unlocked": true, "slots": []any{1, 0, 0}},
		}
	})
	merged := merge(t, stored, edited(t, withSquad(1)), &profile.ServerState{})
	if cells := extraCells(merged, seventhSquad).([]any); cells[0] != float64(2) {
		t.Errorf("squad 7 became %v", cells)
	}
	if _, selected := merged[selectedSquadField]; selected {
		t.Errorf("the older client's current squad is overridden by %v", merged[selectedSquadField])
	}
	runeSquads := section(merged, "runes")[extraSquadsField].([]any)
	if runeSquads[0].(map[string]any)["prestige_unlocked"] != true {
		t.Errorf("rune squads became %v", runeSquads)
	}

	changed := merge(t, stored, edited(t, withExtraSquad(seventhSquad, 1)), &profile.ServerState{})
	if cells := extraCells(changed, seventhSquad).([]any); cells[0] != float64(1) {
		t.Errorf("a new squad 7 was stored as %v", cells)
	}
}

func TestEverySquadProtectsItsHeroes(t *testing.T) {
	doc, err := parseDocument(edited(t, withExtraSquad(seventhSquad, 2)))
	if err != nil {
		t.Fatal(err)
	}
	if !inAnySquad(doc, 1) || !inAnySquad(doc, 2) || inAnySquad(doc, 3) {
		t.Error("the squads do not hold heroes 1 and 2 alone")
	}
	if got := currentSquad(doc); !reflect.DeepEqual(got, []int64{1}) {
		t.Errorf("without a selected squad the current one is %v", got)
	}
	doc.setInt(selectedSquadField, seventhSquad)
	if got := currentSquad(doc); !reflect.DeepEqual(got, []int64{2}) {
		t.Errorf("the selected squad is %v", got)
	}
	doc.setInt(selectedSquadField, PlayerMaxSquads)
	if got := currentSquad(doc); !reflect.DeepEqual(got, []int64{1}) {
		t.Errorf("a squad past the last one selected %v", got)
	}
}

func TestAnUploadCannotPutAGiantOnASmallPadOfAnExtraSquad(t *testing.T) {
	withOgre := func(doc map[string]any) {
		roster := section(doc, "roster")
		roster["next_instance_id"] = 4
		roster["additions"] = append(roster["additions"].([]any), map[string]any{"id": "UNIT_OGRE", "instance_id": 3,
			"tier": "I", "level": 1, "xp": 0, "ascended": false, "consume_xp": 0})
	}
	stored := edited(t, withOgre)
	merged := merge(t, stored, edited(t, withOgre, withExtraSquad(seventhSquad, 3, 2, nil, nil, 3)), &profile.ServerState{})
	want := []any{nil, float64(2), nil, nil, float64(3)}
	if cells := extraCells(merged, seventhSquad); !reflect.DeepEqual(cells, want) {
		t.Errorf("squad 7 = %v, want %v", cells, want)
	}
}

func TestEverySquadCanUnlockItsPrestigeRuneSlot(t *testing.T) {
	doc, _ := mustAct(t, edited(t), &profile.ServerState{}, ActionRunePrestige, `{"squad":11}`)
	runes := section(doc, "runes")
	squads, extra := runes[squadsField].([]any), runes[extraSquadsField].([]any)
	if len(squads) != squadsEveryClientReads || len(squads)+len(extra) != PlayerMaxSquads ||
		extra[len(extra)-1].(map[string]any)["prestige_unlocked"] != true ||
		number(t, doc, "account", "gems") != 200-RunePrestigeGems {
		t.Errorf("runes = %v", runes)
	}
	if _, _, err := act(t, reencode(t, doc), &profile.ServerState{}, ActionRunePrestige, `{"squad":11}`); refusalCode(err) != AlreadyFull {
		t.Errorf("a second unlock: %v", err)
	}
	if _, _, err := act(t, edited(t), &profile.ServerState{}, ActionRunePrestige, `{"squad":12}`); refusalCode(err) != Unavailable {
		t.Errorf("a thirteenth squad: %v", err)
	}
	forged := merge(t, edited(t), reencode(t, doc), &profile.ServerState{})
	for index, squad := range section(forged, "runes")[extraSquadsField].([]any) {
		if squad.(map[string]any)["prestige_unlocked"] != false {
			t.Errorf("an upload unlocked the prestige slot of extra squad %d", index)
		}
	}
}
