package economy

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	newYearHeroClaim  = "new_year_2027_hero"
	newYearGemsClaim  = "new_year_2027_gems"
	newYearPacksClaim = "new_year_2027_packs"
	newYearHero       = "UNIT_WINTERSENDCULLEN"
	newYearGems       = 100
	newYearPacks      = 3
	wintersendVoucher = 9
	profileGems       = 200
)

var (
	newYearOpens  = time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	newYearCloses = time.Date(2027, time.January, 16, 0, 0, 0, 0, time.UTC)
	newYearsDay   = newYearOpens.Add(12 * time.Hour)
)

func claimNewsAt(t *testing.T, raw json.RawMessage, claim string, at time.Time) (json.RawMessage, BattleResult, error) {
	t.Helper()
	return Act(mustCatalog(t), raw, &profile.ServerState{}, ActionNewsClaim, []byte(`{"claim":"`+claim+`"}`), at)
}

func mustClaimNews(t *testing.T, raw json.RawMessage, claim string) (json.RawMessage, BattleResult) {
	t.Helper()
	next, result, err := claimNewsAt(t, raw, claim, newYearsDay)
	if err != nil {
		t.Fatalf("%s: %v", claim, err)
	}
	return next, result
}

func heroCopies(t *testing.T, raw json.RawMessage, id string) int {
	t.Helper()
	copies := 0
	for _, entry := range section(asMap(t, raw), "roster")["additions"].([]any) {
		if entry.(map[string]any)["id"] == id {
			copies++
		}
	}
	return copies
}

func vouchersOf(t *testing.T, raw json.RawMessage, index int) float64 {
	t.Helper()
	return section(asMap(t, raw), "store")["vouchers"].([]any)[index].(float64)
}

func TestTheNewYearPresentIsClaimedInThreeParts(t *testing.T) {
	raw, hero := mustClaimNews(t, gameProfile(t, nil), newYearHeroClaim)
	if heroCopies(t, raw, newYearHero) != 1 || len(hero.Granted.Heroes) != 1 {
		t.Errorf("the hero claim granted %+v", hero.Granted)
	}
	raw, gems := mustClaimNews(t, raw, newYearGemsClaim)
	if number(t, asMap(t, raw), "account", "gems") != profileGems+newYearGems || gems.Gems != newYearGems {
		t.Errorf("the gem claim granted %+v", gems)
	}
	raw, packs := mustClaimNews(t, raw, newYearPacksClaim)
	if vouchersOf(t, raw, wintersendVoucher) != newYearPacks || len(packs.Granted.Vouchers) != newYearPacks {
		t.Errorf("the pack claim granted %+v", packs.Granted)
	}
}

func TestANewsClaimPaysOnce(t *testing.T) {
	for _, claim := range []string{newYearHeroClaim, newYearGemsClaim, newYearPacksClaim} {
		raw, _ := mustClaimNews(t, gameProfile(t, nil), claim)
		if _, _, err := claimNewsAt(t, raw, claim, newYearsDay); refusalCode(err) != AlreadyClaimed {
			t.Errorf("claiming %s again gave %v", claim, err)
		}
	}
}

func TestANewsClaimIsOpenOnlyInItsWindow(t *testing.T) {
	raw := gameProfile(t, nil)
	for name, at := range map[string]time.Time{"before": newYearOpens.Add(-time.Second), "after": newYearCloses} {
		if _, _, err := claimNewsAt(t, raw, newYearGemsClaim, at); refusalCode(err) != Unavailable {
			t.Errorf("claiming %s the window gave %v", name, err)
		}
	}
	for name, at := range map[string]time.Time{"first": newYearOpens, "last": newYearCloses.Add(-time.Second)} {
		if _, _, err := claimNewsAt(t, raw, newYearGemsClaim, at); err != nil {
			t.Errorf("claiming in the %s second gave %v", name, err)
		}
	}
	if _, _, err := claimNewsAt(t, raw, "no_such_claim", newYearsDay); refusalCode(err) != Unavailable {
		t.Errorf("claiming an unlisted present gave %v", err)
	}
}

func TestNewsClaimsWaitForTheTutorial(t *testing.T) {
	learning := edited(t, func(doc map[string]any) {
		doc["tutorial"] = map[string]any{"complete": true, "consume_complete": false}
	})
	if _, _, err := claimNewsAt(t, learning, newYearHeroClaim, newYearsDay); refusalCode(err) != Unavailable {
		t.Errorf("claiming during the tutorial gave %v", err)
	}
}

func TestAFullRosterKeepsTheHeroClaimOpen(t *testing.T) {
	full := edited(t, func(doc map[string]any) {
		roster := section(doc, "roster")
		additions := roster["additions"].([]any)
		for id := len(additions) + 1; len(additions) < RosterCapacity; id++ {
			additions = append(additions, map[string]any{"id": "UNIT_ELVENMAGE", "instance_id": id, "tier": "I",
				"level": 1, "xp": 0, "ascended": false, "consume_xp": 0})
		}
		roster["additions"] = additions
		roster["next_instance_id"] = RosterCapacity + 1
	})
	if _, _, err := claimNewsAt(t, full, newYearHeroClaim, newYearsDay); refusalCode(err) != InventoryFull {
		t.Errorf("claiming a hero with a full roster gave %v", err)
	}
	if _, _, err := claimNewsAt(t, full, newYearGemsClaim, newYearsDay); err != nil {
		t.Errorf("claiming gems with a full roster gave %v", err)
	}
}

func TestUploadCannotReopenANewsClaim(t *testing.T) {
	stored, _ := mustClaimNews(t, gameProfile(t, nil), newYearGemsClaim)
	record := profile.Record{PlayerID: "local", Profile: stored}
	uploads := map[string]func(doc map[string]any){
		"released client": func(doc map[string]any) { delete(doc, newsClaimsSection) },
		"emptied list":    func(doc map[string]any) { doc[newsClaimsSection] = map[string]any{newsClaimed: []any{}} },
		"no list":         func(doc map[string]any) { doc[newsClaimsSection] = "gone" },
	}
	for name, edit := range uploads {
		upload := asMap(t, stored)
		edit(upload)
		merged, err := MergeUpload(mustCatalog(t), record, &profile.ServerState{}, reencode(t, upload), newYearsDay)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, _, err := claimNewsAt(t, merged, newYearGemsClaim, newYearsDay); refusalCode(err) != AlreadyClaimed {
			t.Errorf("after an upload from a %s the claim gave %v", name, err)
		}
	}
}

func TestTheWintersendPacksCanBeOpenedForAsLongAsTheyCanBeClaimed(t *testing.T) {
	c := mustCatalog(t)
	claim, _ := c.NewsClaim(newYearPacksClaim)
	pack, known := c.Pack(claim.Reward.Prizes[0].ID)
	if !known {
		t.Fatal("no pack takes the claimed voucher")
	}
	lastSecond := time.Unix(claim.EndsAt-1, 0)
	raw, _, err := claimNewsAt(t, gameProfile(t, nil), newYearPacksClaim, lastSecond)
	if err != nil {
		t.Fatal(err)
	}
	request := PurchaseRequest{Pack: pack.ID, Currency: catalog.CurrencyVoucher, Price: 1}
	after, granted, err := Purchase(c, raw, &profile.ServerState{}, request, lastSecond)
	if err != nil || len(granted.Heroes) != 1 {
		t.Fatalf("opening a claimed pack in the last second gave %+v, %v", granted, err)
	}
	if vouchersOf(t, after, wintersendVoucher) != newYearPacks-1 {
		t.Error("the pack did not take one voucher")
	}
}
