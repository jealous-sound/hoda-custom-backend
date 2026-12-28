package economy

import (
	"encoding/json"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/battle"
	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

type Defence int

const (
	EventDefence Defence = iota
	LadderDefence
)

func DefenceFor(event bool) Defence {
	if event {
		return EventDefence
	}
	return LadderDefence
}

type DuelUnit struct {
	Slot      int                   `json:"slot"`
	ID        string                `json:"id"`
	Tier      string                `json:"tier"`
	Level     int                   `json:"level"`
	ConsumeXP int                   `json:"consume_xp"`
	Ascended  bool                  `json:"ascended"`
	StarRank  int                   `json:"star_rank,omitempty"`
	Gear      []string              `json:"gear"`
	Fortify   []battle.FortifyChild `json:"fortify"`
}

type DuelOpponent struct {
	ID         string             `json:"id"`
	Name       string             `json:"name"`
	Level      int                `json:"level"`
	Trophies   int                `json:"trophies"`
	Banners    int                `json:"banners,omitempty"`
	RenownRank int                `json:"renown_rank,omitempty"`
	VaultTier  int                `json:"vault_tier,omitempty"`
	Units      []DuelUnit         `json:"units"`
	Runes      []string           `json:"runes"`
	HeroBuilds bool               `json:"hero_builds"`
	Talents    battle.TalentBuild `json:"talents,omitempty"`
}

type duelProfile struct {
	Account struct {
		Name       string `json:"name"`
		Level      int    `json:"level"`
		Experience int64  `json:"experience"`
		LevelPace  string `json:"level_pace"`
	} `json:"account"`
	Squads [][]*int64 `json:"squads"`
	Roster struct {
		Starters  []storedHero `json:"starters"`
		Additions []storedHero `json:"additions"`
	} `json:"roster"`
	Gear struct {
		Heroes []storedGear `json:"heroes"`
	} `json:"gear"`
	Runes struct {
		Items []struct {
			UUID     int64  `json:"uuid"`
			Def      string `json:"def"`
			ExpireAt int64  `json:"expire_at"`
		} `json:"items"`
		Squads []struct {
			Slots []int64 `json:"slots"`
		} `json:"squads"`
	} `json:"runes"`
	Pvp struct {
		Trophies int `json:"trophies"`
	} `json:"pvp"`
	Talents     json.RawMessage `json:"talents"`
	Vault       lockedVault     `json:"vault"`
	Expeditions struct {
		Active []struct {
			Heroes []int64 `json:"heroes"`
		} `json:"active"`
	} `json:"expeditions"`
}

func (d *duelProfile) heroesAtHome() map[int64]storedHero {
	units := map[int64]storedHero{}
	for _, list := range [][]storedHero{d.Roster.Starters, d.Roster.Additions} {
		for _, entry := range list {
			units[entry.InstanceID] = entry
		}
	}
	for _, expedition := range d.Expeditions.Active {
		for _, instance := range expedition.Heroes {
			delete(units, instance)
		}
	}
	return units
}

func (d *duelProfile) talentsOf(rules *battle.TalentRules, squad int) battle.TalentBuild {
	section, _ := parseDocument(d.Talents)
	return readTalents(rules, section, d.Account.Experience)[squad]
}

func standingAt(data *battle.Data, units map[int64]storedHero, slot int, instance int64) (storedHero, bool) {
	unit, found := units[instance]
	return unit, found && data.FitsSlot(unit.ID, slot)
}

func (d *duelProfile) defendingSquad(data *battle.Data, defence Defence, units map[int64]storedHero) int {
	stands := func(slot int, instance int64) bool {
		_, standing := standingAt(data, units, slot, instance)
		return standing
	}
	if defence == LadderDefence && profile.SquadFields(d.Squads, profile.LadderDefenceSquad, stands) {
		return profile.LadderDefenceSquad
	}
	return profile.EventDefenceSquad
}

func (d *duelProfile) levelForPvp() int {
	if d.Account.LevelPace == LevelPaceClassic {
		return acceleratedLevel(d.Account.Experience)
	}
	return max(d.Account.Level, 1)
}

func DuelOpponentFrom(c *catalog.Catalog, playerID string, raw json.RawMessage, now time.Time, defence Defence) (
	DuelOpponent, error,
) {
	var stored duelProfile
	if err := json.Unmarshal(raw, &stored); err != nil {
		return DuelOpponent{}, refuse(BadProfile, "%v", err)
	}
	opponent := DuelOpponent{
		ID: playerID, Name: stored.Account.Name, Level: stored.levelForPvp(), Trophies: stored.Pvp.Trophies,
		RenownRank: RenownRank(&c.Renown, stored.Account.Experience), VaultTier: VaultTier(c, stored.Vault.Locked),
		Units: []DuelUnit{}, Runes: []string{}, HeroBuilds: true,
	}
	if opponent.Name == "" {
		opponent.Name = playerID
	}
	units := stored.heroesAtHome()
	squad := stored.defendingSquad(c.Battle, defence, units)
	if squad >= len(stored.Squads) {
		return opponent, nil
	}
	opponent.Talents = stored.talentsOf(c.Battle.Talents(), squad)
	gear := map[int64]storedGear{}
	for _, entry := range stored.Gear.Heroes {
		gear[entry.InstanceID] = entry
	}
	for slot, cell := range stored.Squads[squad] {
		if slot >= profile.SquadCells || cell == nil {
			continue
		}
		if unit, standing := standingAt(c.Battle, units, slot, *cell); standing {
			loadout := gear[unit.InstanceID]
			opponent.Units = append(opponent.Units, DuelUnit{
				Slot: slot, ID: unit.ID, Tier: unit.Tier, Level: max(unit.Level, 1),
				ConsumeXP: unit.ConsumeXP, Ascended: unit.Ascended || loadout.Ascended, StarRank: unit.StarRank,
				Gear: wornOnce(loadout.Slots), Fortify: append([]battle.FortifyChild{}, unit.Fortify...),
			})
		}
	}
	if squad >= len(stored.Runes.Squads) {
		return opponent, nil
	}
	for i, uuid := range stored.Runes.Squads[squad].Slots {
		if i >= runeSlotsPerSquad || uuid == 0 {
			continue
		}
		for _, item := range stored.Runes.Items {
			if item.UUID == uuid && item.ExpireAt != 0 && item.ExpireAt >= now.Unix() {
				opponent.Runes = append(opponent.Runes, item.Def)
			}
		}
	}
	return opponent, nil
}

func fieldsEventDefence(c *catalog.Catalog, raw json.RawMessage, now time.Time) (bool, error) {
	defender, err := DuelOpponentFrom(c, "", raw, now, EventDefence)
	return len(defender.Units) > 0, err
}
