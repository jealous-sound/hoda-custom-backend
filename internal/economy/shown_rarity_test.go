package economy

import (
	"testing"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const drawnLegendaryPlayedAsRare = "UNIT_SISTERNIGHTINGALE"

func TestMissionsCountHeroesAtTheRarityTheyPlayAt(t *testing.T) {
	raw := expeditionProfile(t, 40, func(doc map[string]any) {
		played := rosterEntry(drawnLegendaryPlayedAsRare, 8, "IV")
		played["level"], played["ascended"] = 40, true
		roster := section(doc, "roster")
		roster["next_instance_id"], roster["additions"] = 9, []any{played}
	})
	p, err := openPlayer(mustCatalog(t), raw, &profile.ServerState{}, ruleNow, steadyLuck)
	if err != nil {
		t.Fatal(err)
	}
	view, err := p.missionView()
	if err != nil {
		t.Fatal(err)
	}
	for rarity, want := range map[catalog.Rarity]int64{
		catalog.RarityRare: 1, catalog.RarityLegendary: 0, catalog.RarityMythic: 0,
	} {
		collected := view.value(catalog.Mission{Stat: statCollected, Rarity: rarity, HeroTier: tierIV})
		level := view.value(catalog.Mission{Stat: statTierIVLevel, Rarity: rarity})
		if collected != want || level != want*40 {
			t.Errorf("rarity %d counts %d heroes up to level %d, want %d", rarity, collected, level, want)
		}
	}
}

func TestExpeditionRarityNeedsReadThePanel(t *testing.T) {
	def, ok := mustCatalog(t).Hero(drawnLegendaryPlayedAsRare)
	if !ok {
		t.Fatalf("%s is not in the hero pool", drawnLegendaryPlayedAsRare)
	}
	epicOrBetter := catalog.ExpeditionTrait{Rarity: catalog.RarityEpic, Count: 1}
	if traitMet(epicOrBetter, []*hero{{def: def}}) {
		t.Errorf("%s plays Rare and still filled an Epic-or-better slot", def.ID)
	}
	if !traitMet(epicOrBetter, []*hero{{def: def, ascended: true}}) {
		t.Errorf("an ascended %s shows as Mythic and failed an Epic-or-better slot", def.ID)
	}
}
