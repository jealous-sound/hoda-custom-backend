package economy

import (
	"math"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	StartEnergyMax    = 12
	StartStaminaMax   = 8
	StartGold         = 1725
	StartGems         = 41
	StartPotions      = 3
	StartPotionMax    = 10
	RegenPeriod       = 300 * time.Second
	energyRegenTimer  = "energy_regen_timer"
	staminaRegenTimer = "stamina_regen_timer"
	levelCurveField   = "level_curve"
	refillDayField    = "refill_day"
)

var refillCountFields = map[string]string{
	catalog.RefillEnergy: "energy_refills", catalog.RefillStamina: "stamina_refills",
}

func energyMaxForLevel(level int) int64 {
	return StartEnergyMax + int64(catalog.ClampAccountLevel(level)) - 1
}

func saturatingAdd(value, amount int64) int64 {
	if amount <= 0 {
		return value
	}
	if value > math.MaxInt32-amount {
		return math.MaxInt32
	}
	return value + amount
}

type account struct {
	doc        document
	levels     *catalog.AccountLevels
	renown     *renown
	Level      int
	Experience int64
	Energy     int64
	EnergyMax  int64
	Stamina    int64
	StaminaMax int64
	Gold       int64
	Gems       int64
}

func loadAccount(doc document, c *catalog.Catalog) (*account, error) {
	section, err := doc.section("account")
	if err != nil {
		return nil, refuse(BadProfile, "%v", err)
	}
	a := &account{doc: section, levels: &c.AccountLevels, renown: loadRenown(&c.Renown, doc)}
	level, err := section.intField("level")
	if err != nil {
		return nil, refuse(BadProfile, "%v", err)
	}
	a.Level = catalog.ClampAccountLevel(level)
	fields := map[string]*int64{
		"experience": &a.Experience, "energy": &a.Energy, "energy_max": &a.EnergyMax,
		"stamina": &a.Stamina, "stamina_max": &a.StaminaMax, "gold": &a.Gold, "gems": &a.Gems,
	}
	for name, target := range fields {
		if _, present := section[name]; !present {
			continue
		}
		value, err := section.int64Field(name)
		if err != nil {
			return nil, refuse(BadProfile, "%v", err)
		}
		*target = value
	}
	a.renown = a.renown.withinRank(a.Experience)
	return a, nil
}

func (a *account) name() string {
	name, _ := a.doc["name"].(string)
	return name
}

func (a *account) experienceBounds() (low, high int64) {
	if a.Level < catalog.MaxAccountLevel {
		return a.levels.XPToReach(a.Level), a.levels.XPToReach(a.Level + 1)
	}
	return a.renown.rankExperienceBounds(a.Experience)
}

func (a *account) store() {
	low, high := a.experienceBounds()
	a.doc.setInt("level", int64(a.Level))
	a.doc.setInt("experience", a.Experience)
	a.doc.setInt("experience_min", low)
	a.doc.setInt("experience_max", high)
	a.doc.setInt("energy", a.Energy)
	a.doc.setInt("energy_max", a.EnergyMax)
	a.doc.setInt("stamina", a.Stamina)
	a.doc.setInt("stamina_max", a.StaminaMax)
	a.doc.setInt("gold", a.Gold)
	a.doc.setInt("gems", a.Gems)
}

func (a *account) spendGold(cost int64) error {
	if cost < 0 || a.Gold < cost {
		return refuse(CantAfford, "needs %d gold", cost)
	}
	a.Gold -= cost
	return nil
}

func (a *account) spendGems(cost int64) error {
	if cost < 0 || a.Gems < cost {
		return refuse(CantAfford, "needs %d gems", cost)
	}
	a.Gems -= cost
	return nil
}

func (a *account) spendEnergy(cost int64) error {
	if cost < 0 || a.Energy < cost {
		return refuse(CantAfford, "needs %d energy", cost)
	}
	a.Energy -= cost
	return nil
}

func (a *account) spendStamina(cost int64) error {
	if cost < 0 || a.Stamina < cost {
		return refuse(CantAfford, "needs %d stamina", cost)
	}
	a.Stamina -= cost
	return nil
}

func (a *account) awardBattleXP(xp int64) {
	if xp <= 0 {
		return
	}
	levelBefore, rankBefore := a.Level, a.renown.rank(a.Experience)
	a.Experience = saturatingAdd(a.Experience, xp)
	for a.Level < catalog.MaxAccountLevel && a.Experience >= a.levels.XPToReach(a.Level+1) {
		a.Level++
	}
	rankAfter := a.renown.rank(a.Experience)
	if rankAfter > rankBefore {
		a.Gems = saturatingAdd(a.Gems, int64(a.renown.rules.RankGems)*int64(rankAfter-rankBefore))
	}
	if a.Level == levelBefore && rankAfter == rankBefore {
		return
	}
	a.EnergyMax = energyMaxWith(a.Level, a.renown)
	a.Energy = a.EnergyMax
	a.Stamina = a.StaminaMax
	a.doc.setFloat(energyRegenTimer, 0)
	a.doc.setFloat(staminaRegenTimer, 0)
}

func (a *account) refillsOn(day int64, kind string) int64 {
	if counted, _ := a.doc.optionalInt64(refillDayField); counted != day {
		return 0
	}
	used, _ := a.doc.optionalInt64(refillCountFields[kind])
	return used
}

func (a *account) payForRefill(kind string, day int64) error {
	used := map[string]int64{}
	for counted := range refillCountFields {
		used[counted] = a.refillsOn(day, counted)
	}
	if err := a.spendGems(a.levels.RefillGems(kind, used[kind])); err != nil {
		return err
	}
	used[kind]++
	a.doc.setInt(refillDayField, day)
	for counted, field := range refillCountFields {
		a.doc.setInt(field, used[counted])
	}
	return nil
}

type regenPool struct {
	value, maximum, timer string
}

var regenPools = []regenPool{
	{"energy", "energy_max", energyRegenTimer},
	{"stamina", "stamina_max", staminaRegenTimer},
}

func regenSince(server *profile.ServerState) time.Time {
	if server.RegenAt <= 0 {
		return time.Time{}
	}
	return time.Unix(server.RegenAt, 0)
}

func regenerate(doc document, since, now time.Time) error {
	section, err := doc.section("account")
	if err != nil {
		return refuse(BadProfile, "%v", err)
	}
	elapsed := 0.0
	if !since.IsZero() && now.After(since) {
		elapsed = now.Sub(since).Seconds()
	}
	period := RegenPeriod.Seconds()
	for _, pool := range regenPools {
		value, err := section.int64Field(pool.value)
		if err != nil {
			return refuse(BadProfile, "%v", err)
		}
		maximum, err := section.int64Field(pool.maximum)
		if err != nil {
			return refuse(BadProfile, "%v", err)
		}
		timer := 0.0
		if _, ok := section[pool.timer]; ok {
			if timer, err = section.floatField(pool.timer); err != nil {
				return refuse(BadProfile, "%v", err)
			}
		}
		if value >= maximum {
			section.setFloat(pool.timer, 0)
			continue
		}
		timer = max(timer, 0) + elapsed
		gained := min(int64(timer/period), maximum-value)
		value += gained
		timer -= float64(gained) * period
		if value >= maximum {
			timer = 0
		}
		section.setInt(pool.value, value)
		section.setFloat(pool.timer, timer)
	}
	return nil
}
