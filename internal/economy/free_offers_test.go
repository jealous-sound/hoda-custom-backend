package economy

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const daysSearchedForASale = 366

var newYearsWeek = time.Date(2027, time.January, 2, 12, 0, 0, 0, time.UTC)

func freeOfferPacks(c *catalog.Catalog) []*catalog.Pack {
	var packs []*catalog.Pack
	for i := range c.Packs {
		pack := &c.Packs[i]
		if pack.Paid != nil && pack.Paid.Free() && !pack.TutorialOnly {
			packs = append(packs, pack)
		}
	}
	return packs
}

func firstSaleDay(t *testing.T, c *catalog.Catalog, pack *catalog.Pack) time.Time {
	t.Helper()
	for day := range daysSearchedForASale {
		at := newYearsWeek.AddDate(0, 0, day)
		if c.PackOnSale(pack, at) {
			return at
		}
	}
	t.Fatalf("pack %s is never on sale", pack.ID)
	return time.Time{}
}

func openFree(c *catalog.Catalog, raw json.RawMessage, server *profile.ServerState, pack *catalog.Pack,
	at time.Time,
) (json.RawMessage, Granted, error) {
	request := PurchaseRequest{Pack: pack.ID, Currency: pack.Paid.Currency, Price: pack.Paid.Price}
	return Purchase(c, raw, server, request, at)
}

func TestEveryFreeOfferOpensOnceASale(t *testing.T) {
	c := mustCatalog(t)
	packs := freeOfferPacks(c)
	if len(packs) == 0 {
		t.Fatal("the catalog sells no free offer")
	}
	for _, pack := range packs {
		at := firstSaleDay(t, c, pack)
		server := &profile.ServerState{}
		raw, granted, err := openFree(c, fixture{}.profile(t), server, pack, at)
		if err != nil || len(granted.Heroes)+len(granted.Runes)+len(granted.Gear) == 0 {
			t.Fatalf("the first %s: %+v, %v", pack.ID, granted, err)
		}
		_, again, err := openFree(c, raw, server, pack, at.Add(time.Hour))
		if refusalCode(err) != AlreadyClaimed || len(again.Heroes) != 0 {
			t.Errorf("a second %s in one sale: %+v, %v", pack.ID, again, err)
		}
	}
}

func TestAFreeOfferOpensAgainInItsNextSale(t *testing.T) {
	c := mustCatalog(t)
	wisp, _ := c.Pack("free_wisp")
	server := &profile.ServerState{}
	raw, _, err := openFree(c, fixture{}.profile(t), server, wisp, newYearsWeek)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := openFree(c, raw, server, wisp, newYearsWeek.AddDate(0, 0, 4)); refusalCode(err) != AlreadyClaimed {
		t.Fatalf("a second free wisp later in the same sale: %v", err)
	}
	if _, _, err := openFree(c, raw, server, wisp, newYearsWeek.AddDate(1, 0, 0)); err != nil {
		t.Fatalf("the free wisp of the next new year: %v", err)
	}
	if want := []profile.FreeOfferClaim{{Pack: wisp.ID, Window: 2028}}; !slices.Equal(server.FreeOffers, want) {
		t.Errorf("free offers = %+v, want %+v", server.FreeOffers, want)
	}
}

func TestAResetKeepsTheFreeOffersAlreadyOpened(t *testing.T) {
	c := mustCatalog(t)
	wisp, _ := c.Pack("free_wisp")
	server := &profile.ServerState{}
	raw, _, err := openFree(c, gameProfile(t, nil), server, wisp, newYearsWeek)
	if err != nil {
		t.Fatal(err)
	}
	record := profile.Record{PlayerID: "warden", Profile: raw, Server: *server}
	if err := ResetProgress(c, &record, newYearsWeek); err != nil {
		t.Fatal(err)
	}
	_, _, err = openFree(c, record.Profile, &record.Server, wisp, newYearsWeek)
	if refusalCode(err) != AlreadyClaimed {
		t.Fatalf("a reset player's second free wisp: %v", err)
	}
}
