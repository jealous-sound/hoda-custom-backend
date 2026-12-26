package economy

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	RosterCapacity          = 2048
	RuneInventoryCapacity   = 512
	RuneInventoryLifetime   = 30 * 24 * time.Hour
	EnergyRefillGemCost     = 3
	StaminaRefillGemCost    = 6
	RevivePotionGemCost     = 5
	voucherOfferPrice       = 1
	firstRuneUUID           = 1
	firstInstanceID         = 1
	lastInstanceID          = math.MaxInt32
	newHeroLevel            = 1
	summonedMissionStat     = "summoned"
	packsSinceLegendary     = "packs_since_legendary"
	packsSinceStarGuarantee = "packs_since_star_guarantee"
)

type RefusalCode string

const (
	CantAfford     RefusalCode = "cant_afford"
	InventoryFull  RefusalCode = "inventory_full"
	Unavailable    RefusalCode = "unavailable"
	CounterLimit   RefusalCode = "counter_limit"
	OfferChanged   RefusalCode = "offer_changed"
	AlreadyFull    RefusalCode = "already_full"
	AlreadyClaimed RefusalCode = "already_claimed"
	BadProfile     RefusalCode = "bad_profile"
	Maintenance    RefusalCode = "maintenance"
)

type Refusal struct {
	Code      RefusalCode
	Message   string
	Committed bool
}

func (r *Refusal) Error() string {
	return fmt.Sprintf("%s: %s", r.Code, r.Message)
}

type StillPlaying struct {
	Wait time.Duration
}

func (s *StillPlaying) Error() string {
	return fmt.Sprintf("the battle is still playing for %s", s.Wait)
}

func refuse(code RefusalCode, format string, args ...any) *Refusal {
	return &Refusal{Code: code, Message: fmt.Sprintf(format, args...)}
}

type PurchaseRequest struct {
	Pack     string           `json:"pack"`
	Currency catalog.Currency `json:"currency"`
	Price    int              `json:"price"`
	Scripted bool             `json:"scripted"`
}

type GrantedHero struct {
	ID         string `json:"id"`
	InstanceID int64  `json:"instance_id"`
}

type Granted struct {
	Heroes   []GrantedHero `json:"heroes"`
	Runes    []string      `json:"runes"`
	Gear     []string      `json:"gear"`
	Tome     bool          `json:"tome"`
	Tomes    int           `json:"tomes,omitempty"`
	Vouchers []int         `json:"vouchers,omitempty"`
	Gold     int64         `json:"gold,omitempty"`
	Gems     int64         `json:"gems,omitempty"`
}

type purchase struct {
	catalog *catalog.Catalog
	pack    *catalog.Pack
	doc     document
	server  *profile.ServerState
	now     time.Time
	rng     rng
	granted Granted
}

func PurchaseWith(
	c *catalog.Catalog, raw json.RawMessage, server *profile.ServerState, request PurchaseRequest, now time.Time,
	luck SeedSource,
) (json.RawMessage, Granted, error) {
	pack, ok := c.Pack(request.Pack)
	if !ok {
		return nil, Granted{}, refuse(Unavailable, "no pack %q", request.Pack)
	}
	doc, err := parseDocument(raw)
	if err != nil {
		return nil, Granted{}, refuse(BadProfile, "%v", err)
	}
	luckyStream, err := luckyRng(server.StoreRNG, luck)
	if err != nil {
		return nil, Granted{}, err
	}
	p := &purchase{
		catalog: c, pack: pack, doc: doc, server: server, now: now, rng: luckyStream,
		granted: Granted{Heroes: []GrantedHero{}, Runes: []string{}, Gear: []string{}},
	}
	if err := p.run(request); err != nil {
		return nil, Granted{}, err
	}
	if err := syncMissions(c, doc, server, now); err != nil {
		return nil, Granted{}, err
	}
	encoded, err := doc.encode()
	if err != nil {
		return nil, Granted{}, err
	}
	server.StoreRNG = p.rng.state
	return encoded, p.granted, nil
}

func (p *purchase) run(request PurchaseRequest) error {
	scripted, err := p.scriptedContents(request.Scripted)
	if err != nil {
		return err
	}
	if scripted == nil && !p.catalog.PackOnSale(p.pack, p.now) {
		return refuse(Unavailable, "pack %s is not on sale", p.pack.ID)
	}
	wallet, err := p.loadWallet()
	if err != nil {
		return err
	}
	offer := wallet.activeOffer(p.pack)
	if offer.Currency != request.Currency || offer.Price != request.Price {
		return refuse(OfferChanged, "pack %s costs %d %s", p.pack.ID, offer.Price, offer.Currency)
	}
	giveaway := scripted == nil && offer.Free()
	window := p.catalog.SaleWindow(p.pack, p.now)
	if giveaway && freeOfferClaimed(p.server, p.pack.ID, window) {
		return refuse(AlreadyClaimed, "pack %s is free once a sale and was already opened in this one", p.pack.ID)
	}
	switch p.pack.Kind {
	case catalog.KindRune:
		err = p.buyRunePack(wallet, offer)
	case catalog.KindGear:
		err = p.buyGearPack(wallet, offer)
	default:
		err = p.buyHeroPack(wallet, offer, scripted)
	}
	if err != nil {
		return err
	}
	if giveaway {
		claimFreeOffer(p.server, p.pack.ID, window)
	}
	return wallet.store(p.doc)
}

func freeOfferClaimed(server *profile.ServerState, pack string, window int64) bool {
	return slices.Contains(server.FreeOffers, profile.FreeOfferClaim{Pack: pack, Window: window})
}

func claimFreeOffer(server *profile.ServerState, pack string, window int64) {
	claims := []profile.FreeOfferClaim{{Pack: pack, Window: window}}
	for _, earlier := range server.FreeOffers {
		if earlier.Pack != pack {
			claims = append(claims, earlier)
		}
	}
	server.FreeOffers = claims
}

func (p *purchase) scriptedContents(wanted bool) (*catalog.ScriptedPack, error) {
	contents, known := p.catalog.Scripted[p.pack.ID]
	tutorialDone, err := tutorialFinished(p.doc)
	if err != nil {
		return nil, err
	}
	eligible := wanted && known && !tutorialDone && !slices.Contains(p.server.ScriptedPacks, p.pack.ID) &&
		p.pack.Kind == catalog.KindHero && len(contents.Heroes) == p.pack.HeroCount
	if eligible {
		return &contents, nil
	}
	if p.pack.TutorialOnly {
		return nil, refuse(Unavailable, "pack %s is only sold during the tutorial", p.pack.ID)
	}
	return nil, nil
}

func tutorialFinished(doc document) (bool, error) {
	if _, present := doc["tutorial"]; !present {
		return true, nil
	}
	tutorial, err := doc.section("tutorial")
	if err != nil {
		return false, refuse(BadProfile, "%v", err)
	}
	return tutorial.boolField("complete") && tutorial.boolField("consume_complete"), nil
}

type wallet struct {
	gold, gems              int64
	vouchers                []int64
	openedTotal             int64
	openedByPack            []int64
	packsSinceLegendary     map[string]int64
	packsSinceStarGuarantee map[string]starCounters
}

func (p *purchase) loadWallet() (*wallet, error) {
	account, err := p.doc.section("account")
	if err != nil {
		return nil, refuse(BadProfile, "%v", err)
	}
	store, err := p.doc.section("store")
	if err != nil {
		return nil, refuse(BadProfile, "%v", err)
	}
	w := &wallet{}
	fields := []struct {
		section document
		name    string
		target  *int64
	}{
		{account, "gold", &w.gold},
		{account, "gems", &w.gems},
		{store, "opened_total", &w.openedTotal},
	}
	for _, field := range fields {
		value, err := field.section.int64Field(field.name)
		if err != nil {
			return nil, refuse(BadProfile, "%v", err)
		}
		*field.target = value
	}
	vouchers, err := store.array("vouchers")
	if err == nil {
		w.vouchers, err = intArray(vouchers, "vouchers")
	}
	if err != nil {
		return nil, refuse(BadProfile, "%v", err)
	}
	for len(w.vouchers) < len(p.catalog.Vouchers) {
		w.vouchers = append(w.vouchers, 0)
	}
	opened, err := store.array("opened_by_pack")
	if err == nil {
		w.openedByPack, err = intArray(opened, "opened_by_pack")
	}
	if err != nil || len(w.openedByPack) != catalog.StoreCounterCount {
		return nil, refuse(BadProfile, "store.opened_by_pack must hold %d counters", catalog.StoreCounterCount)
	}
	if w.packsSinceLegendary, err = loadPacksSinceLegendary(store); err != nil {
		return nil, refuse(BadProfile, "%v", err)
	}
	if w.packsSinceStarGuarantee, err = loadPacksSinceStarGuarantee(store); err != nil {
		return nil, refuse(BadProfile, "%v", err)
	}
	return w, nil
}

func loadPacksSinceLegendary(store document) (map[string]int64, error) {
	counters := map[string]int64{}
	value, present := store[packsSinceLegendary]
	if !present {
		return counters, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("store.%s is not an object", packsSinceLegendary)
	}
	for counter, raw := range object {
		count, err := numberValue(raw, packsSinceLegendary+"."+counter)
		if err != nil {
			return nil, err
		}
		if count < 0 || count > math.MaxInt32 {
			return nil, fmt.Errorf("store.%s.%s is out of range", packsSinceLegendary, counter)
		}
		counters[counter] = count
	}
	return counters, nil
}

func storePacksSinceLegendary(store document, counters map[string]int64) {
	object := map[string]any{}
	for counter, count := range counters {
		object[counter] = json.Number(strconv.FormatInt(count, 10))
	}
	store[packsSinceLegendary] = object
}

func loadPacksSinceStarGuarantee(store document) (map[string]starCounters, error) {
	counters := map[string]starCounters{}
	value, present := store[packsSinceStarGuarantee]
	if !present {
		return counters, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("store.%s is not an object", packsSinceStarGuarantee)
	}
	for counter, rawTiers := range object {
		tiers, ok := rawTiers.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("store.%s.%s is not an object", packsSinceStarGuarantee, counter)
		}
		var packs starCounters
		for name, raw := range tiers {
			path := packsSinceStarGuarantee + "." + counter + "." + name
			lowest, err := strconv.Atoi(name)
			if err != nil || lowest < catalog.StarGuaranteeLowest || lowest > catalog.LegendaryStarMax {
				return nil, fmt.Errorf("store.%s names no star guarantee", path)
			}
			count, err := numberValue(raw, path)
			if err != nil {
				return nil, err
			}
			if count < 0 || count > math.MaxInt32 {
				return nil, fmt.Errorf("store.%s is out of range", path)
			}
			packs[lowest] = int(count)
		}
		counters[counter] = packs
	}
	return counters, nil
}

func storePacksSinceStarGuarantee(store document, counters map[string]starCounters) {
	object := map[string]any{}
	for counter, packs := range counters {
		tiers := map[string]any{}
		for lowest := catalog.StarGuaranteeLowest; lowest <= catalog.LegendaryStarMax; lowest++ {
			if packs[lowest] > 0 {
				tiers[strconv.Itoa(lowest)] = json.Number(strconv.Itoa(packs[lowest]))
			}
		}
		if len(tiers) > 0 {
			object[counter] = tiers
		}
	}
	store[packsSinceStarGuarantee] = object
}

func (w *wallet) activeOffer(pack *catalog.Pack) catalog.Offer {
	if pack.Voucher >= 0 && (w.vouchers[pack.Voucher] > 0 || pack.Paid == nil) {
		return catalog.Offer{Currency: catalog.CurrencyVoucher, Price: voucherOfferPrice, Voucher: pack.Voucher}
	}
	return *pack.Paid
}

func (w *wallet) balance(offer catalog.Offer) *int64 {
	switch offer.Currency {
	case catalog.CurrencyVoucher:
		return &w.vouchers[offer.Voucher]
	case catalog.CurrencyGems:
		return &w.gems
	default:
		return &w.gold
	}
}

func (w *wallet) affordable(offer catalog.Offer) bool {
	return *w.balance(offer) >= int64(offer.Price)
}

func (w *wallet) pay(offer catalog.Offer) {
	*w.balance(offer) -= int64(offer.Price)
}

func (w *wallet) store(doc document) error {
	account, err := doc.section("account")
	if err != nil {
		return err
	}
	store, err := doc.section("store")
	if err != nil {
		return err
	}
	account.setInt("gold", w.gold)
	account.setInt("gems", w.gems)
	store["vouchers"] = numberArray(w.vouchers)
	store.setInt("opened_total", w.openedTotal)
	store["opened_by_pack"] = numberArray(w.openedByPack)
	storePacksSinceLegendary(store, w.packsSinceLegendary)
	storePacksSinceStarGuarantee(store, w.packsSinceStarGuarantee)
	return nil
}

func (p *purchase) buyHeroPack(w *wallet, offer catalog.Offer, scripted *catalog.ScriptedPack) error {
	roster, err := newRosterWriter(p.doc)
	if err != nil {
		return err
	}
	if !roster.hasRoom(p.pack.HeroCount) {
		return refuse(InventoryFull, "roster has no room for %d heroes", p.pack.HeroCount)
	}
	if !w.affordable(offer) {
		return refuse(CantAfford, "pack %s costs %d %s", p.pack.ID, offer.Price, offer.Currency)
	}
	counter := p.pack.OpenedCounter
	if w.openedTotal >= math.MaxInt32 || w.openedByPack[counter] >= math.MaxInt32 {
		return refuse(CounterLimit, "pack counters are at their limit")
	}
	roll := heroRoll{}
	pityCounter := p.pack.PityCounter()
	sinceLegendary := int(w.packsSinceLegendary[pityCounter])
	starsSinceFired := w.packsSinceStarGuarantee[pityCounter]
	guaranteedStars := dueStarGuarantee(p.pack, starsSinceFired)
	if scripted == nil {
		var ok bool
		due := packDue{sinceLegendary: sinceLegendary, guaranteedStars: guaranteedStars}
		roll, ok = rollHeroes(p.catalog, p.pack, due, ownedHeroes(p.catalog, p.doc), &p.rng)
		if !ok {
			return refuse(Unavailable, "pack %s has no heroes to roll", p.pack.ID)
		}
	} else {
		for _, id := range scripted.Heroes {
			index, _ := p.catalog.HeroIndex(id)
			roll.heroes = append(roll.heroes, index)
			roll.rarities = append(roll.rarities, p.catalog.Heroes[index].Rarity)
		}
	}
	if p.pack.HeroCount > 1 {
		sortByRarity(roll.heroes, roll.rarities)
	}
	for _, index := range roll.heroes {
		hero := p.catalog.Heroes[index]
		p.granted.Heroes = append(p.granted.Heroes, GrantedHero{ID: hero.ID, InstanceID: roster.add(hero)})
	}
	roster.store()
	w.pay(offer)

	runes, err := newRuneWriter(p.doc, p.now)
	if err != nil {
		return err
	}
	if scripted != nil {
		if scripted.Rune != "" && runes.grant(scripted.Rune) {
			p.granted.Runes = append(p.granted.Runes, scripted.Rune)
		}
		p.server.ScriptedPacks = append(p.server.ScriptedPacks, p.pack.ID)
	} else {
		bonus := catalog.RuneSlot{MinRarity: p.pack.RuneMinRarity, MaxRarity: p.pack.RuneMaxRarity}
		for i := 0; i < p.pack.RuneCount; i++ {
			if !p.rng.chance(p.pack.RuneChancePct) {
				continue
			}
			if index := rollRune(p.catalog, bonus, &p.rng); index != noRoll && runes.grant(p.catalog.Runes[index].ID) {
				p.granted.Runes = append(p.granted.Runes, p.catalog.Runes[index].ID)
			}
		}
		if p.rng.chance(p.pack.GearChancePct) {
			if index := rollGear(p.catalog, p.pack.GearMinRarity, p.pack.GearMaxRarity, &p.rng); index != noRoll {
				if err := grantGear(p.doc, p.catalog.Gear[index].ID, false); err != nil {
					return err
				}
				p.granted.Gear = append(p.granted.Gear, p.catalog.Gear[index].ID)
			}
		}
	}
	runes.store()

	w.openedTotal++
	w.openedByPack[counter]++
	if scripted == nil && p.pack.LegendaryPityPacks > 0 {
		w.packsSinceLegendary[pityCounter] = int64(packsSinceLegendaryAfter(sinceLegendary, roll.rarities))
	}
	if scripted == nil && p.pack.HasStarGuarantees() {
		w.packsSinceStarGuarantee[pityCounter] = starCountersAfter(p.pack, starsSinceFired, guaranteedStars)
	}
	if err := addMissionCounter(p.doc, summonedMissionStat, int64(p.pack.HeroCount)); err != nil {
		return err
	}
	return countQuests(p.doc, p.now, questCount{catalog.QuestStatSummoned, int64(p.pack.HeroCount)})
}

func (p *purchase) buyRunePack(w *wallet, offer catalog.Offer) error {
	runes, err := newRuneWriter(p.doc, p.now)
	if err != nil {
		return err
	}
	if !runes.hasRoom(len(p.pack.Slots)) {
		return refuse(InventoryFull, "rune inventory has no room for %d runes", len(p.pack.Slots))
	}
	if !w.affordable(offer) {
		return refuse(CantAfford, "pack %s costs %d %s", p.pack.ID, offer.Price, offer.Currency)
	}
	for _, slot := range p.pack.Slots {
		index := rollRune(p.catalog, slot, &p.rng)
		if index == noRoll || !runes.grant(p.catalog.Runes[index].ID) {
			return refuse(Unavailable, "pack %s has no rune to roll", p.pack.ID)
		}
		p.granted.Runes = append(p.granted.Runes, p.catalog.Runes[index].ID)
	}
	runes.store()
	w.pay(offer)
	return nil
}

func (p *purchase) buyGearPack(w *wallet, offer catalog.Offer) error {
	if !w.affordable(offer) {
		return refuse(CantAfford, "pack %s costs %d %s", p.pack.ID, offer.Price, offer.Currency)
	}
	w.pay(offer)
	for i := 0; i < p.pack.GearCount; i++ {
		index := rollGear(p.catalog, p.pack.GearItemMinRarity(i), p.pack.GearMaxRarity, &p.rng)
		if index == noRoll {
			return refuse(Unavailable, "pack %s has no gear to roll", p.pack.ID)
		}
		if err := grantGear(p.doc, p.catalog.Gear[index].ID, false); err != nil {
			return err
		}
		p.granted.Gear = append(p.granted.Gear, p.catalog.Gear[index].ID)
	}
	if rollTome(p.pack.TomeChancePct, &p.rng) {
		p.granted.Tome = true
		return grantGear(p.doc, "", true)
	}
	return nil
}
