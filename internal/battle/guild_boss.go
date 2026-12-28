package battle

import (
	"encoding/json"
	"fmt"
)

func (d *Data) UnitMaxHealth(u Unit, renown *SideRenown) (int64, error) {
	h, err := d.buildHero(u, false)
	if err != nil {
		return 0, err
	}
	health := h.statHealth()
	if renown != nil {
		health = runeApplyPct(health, renown.HealthPct)
	}
	return int64(health), nil
}

func (d *Data) EnemyGiantFightHealth(r Replay) (int64, error) {
	s, player, enemy, err := d.prepare(r)
	if err != nil {
		return 0, err
	}
	s.setup(player, enemy, r.Changer)
	return int64(s.unitAt(1, GiantSlot).maxHealth), nil
}

func DecodeChanger(data []byte) (*Changer, error) {
	var effects []rawChangerEffect
	if err := json.Unmarshal(data, &effects); err != nil {
		return nil, fmt.Errorf("game changer: %w", err)
	}
	return parseChanger(effects)
}

func (d *Data) ChangerReaches(changer *Changer, id string) bool {
	def, ok := d.characters[id]
	if !ok || changer == nil {
		return false
	}
	for _, effect := range changer.Effects {
		grouped := true
		for _, group := range effect.Groups {
			grouped = grouped && def.hasGroup(group)
		}
		named := len(effect.Units) == 0
		for _, unit := range effect.Units {
			named = named || unit == id
		}
		if grouped && named {
			return true
		}
	}
	return false
}
