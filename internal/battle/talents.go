package battle

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
)

const (
	TalentsFile      = "talents.json"
	supportedTalents = 1
)

type talentRole int

const (
	roleGuardian talentRole = iota
	roleBerserker
	roleRanger
	roleArcane
	roleCreature
	roleGiant
)

var talentRoleNames = []string{"guardian", "berserker", "ranger", "arcane", "creature", "giant"}

type talentEffect int

const (
	talentPower talentEffect = iota
	talentHealth
	talentPackmatePower
	talentCrit
	talentDamage
	talentResist
	talentStunResist
	talentShelter
	talentHitHeal
	talentCounterChance
	talentCounterPower
	talentReflect
	talentSurviveHealth
	talentLastStandHealth
	talentLastStandResist
	talentRageHealth
	talentRageDamage
	talentRampDamage
	talentRampDamageMax
	talentKillAttackAgain
	talentKillBlast
	talentAgainChance
	talentAgainBonus
	talentAgainStun
	talentAgainDrain
	talentAgainKill
	talentOpeningAttackAgain
	talentOpeningStun
	talentLifesteal
	talentAilingDamage
	talentVersusDamage
	talentAllyFallPower
	talentEnemyFallHeal
	talentEnemyFallPower
	talentEffectCount
)

var talentEffectNames = []string{
	talentPower:              "power_pct",
	talentHealth:             "health_pct",
	talentPackmatePower:      "packmate_power_pct",
	talentCrit:               "crit_pct",
	talentDamage:             "damage_pct",
	talentResist:             "resist_pct",
	talentStunResist:         "stun_resist_pct",
	talentShelter:            "shelter_pct",
	talentHitHeal:            "hit_heal_pct",
	talentCounterChance:      "counter_chance_pct",
	talentCounterPower:       "counter_power_pct",
	talentReflect:            "reflect_pct",
	talentSurviveHealth:      "survive_health_pct",
	talentLastStandHealth:    "last_stand_health_pct",
	talentLastStandResist:    "last_stand_resist_pct",
	talentRageHealth:         "rage_health_pct",
	talentRageDamage:         "rage_damage_pct",
	talentRampDamage:         "ramp_damage_pct",
	talentRampDamageMax:      "ramp_damage_max_pct",
	talentKillAttackAgain:    "kill_attack_again",
	talentKillBlast:          "kill_blast_pct",
	talentAgainChance:        "again_chance_pct",
	talentAgainBonus:         "again_bonus_pct",
	talentAgainStun:          "again_stun_pct",
	talentAgainDrain:         "again_drain_pct",
	talentAgainKill:          "again_kill_pct",
	talentOpeningAttackAgain: "opening_attack_again",
	talentOpeningStun:        "opening_stun",
	talentLifesteal:          "lifesteal_pct",
	talentAilingDamage:       "ailing_damage_pct",
	talentVersusDamage:       "versus_damage_pct",
	talentAllyFallPower:      "ally_fall_power_pct",
	talentEnemyFallHeal:      "enemy_fall_heal_pct",
	talentEnemyFallPower:     "enemy_fall_power_pct",
}

type talentFilter struct {
	roles          []talentRole
	allGroups      []string
	anyGroups      []string
	anySpecialties []specialty
	sparesSomeone  bool
}

type talentDef struct {
	id      string
	maxRank int
	heroes  talentFilter
	versus  talentFilter
	effects map[talentEffect]int
}

type talentRow struct {
	points    int
	chooseOne bool
	talents   []*talentDef
}

type talentTree struct {
	id   string
	rows []talentRow
}

type TalentRules struct {
	pointXP []int64
	trees   []talentTree
	talents []*talentDef
}

type TalentBuild map[string]int

type rawTalentFilter struct {
	Roles          []string `json:"roles"`
	AllGroups      []string `json:"all_groups"`
	AnyGroups      []string `json:"any_groups"`
	AnySpecialties []string `json:"any_specialties"`
	SparesSomeone  bool     `json:"spares_someone"`
}

type rawTalents struct {
	Version int     `json:"version"`
	PointXP []int64 `json:"point_xp"`
	Trees   []struct {
		ID    string   `json:"id"`
		Roles []string `json:"roles"`
		Rows  []struct {
			Points    int  `json:"points"`
			ChooseOne bool `json:"choose_one"`
			Talents   []struct {
				ID      string           `json:"id"`
				MaxRank int              `json:"max_rank"`
				Heroes  *rawTalentFilter `json:"heroes"`
				Versus  *rawTalentFilter `json:"versus"`
				Effects map[string]int   `json:"effects"`
			} `json:"talents"`
		} `json:"rows"`
	} `json:"trees"`
}

func parseTalentRoles(names []string) ([]talentRole, error) {
	var roles []talentRole
	for _, name := range names {
		role := slices.Index(talentRoleNames, name)
		if role < 0 {
			return nil, fmt.Errorf("unknown role %q", name)
		}
		roles = append(roles, talentRole(role))
	}
	return roles, nil
}

func parseTalentFilter(raw *rawTalentFilter) (talentFilter, error) {
	if raw == nil {
		return talentFilter{}, nil
	}
	roles, err := parseTalentRoles(raw.Roles)
	if err != nil {
		return talentFilter{}, err
	}
	filter := talentFilter{
		roles: roles, allGroups: raw.AllGroups, anyGroups: raw.AnyGroups, sparesSomeone: raw.SparesSomeone,
	}
	for _, name := range raw.AnySpecialties {
		spec, known := parseSpecialty(name)
		if !known {
			return talentFilter{}, fmt.Errorf("unknown specialty %q", name)
		}
		filter.anySpecialties = append(filter.anySpecialties, spec)
	}
	return filter, nil
}

func parseTalentEffects(raw map[string]int) (map[talentEffect]int, error) {
	effects := map[talentEffect]int{}
	for name, value := range raw {
		effect := slices.Index(talentEffectNames, name)
		if effect < 0 || value == 0 {
			return nil, fmt.Errorf("effect %q with value %d", name, value)
		}
		effects[talentEffect(effect)] = value
	}
	if len(effects) == 0 {
		return nil, fmt.Errorf("no effects")
	}
	return effects, nil
}

func loadTalents(data []byte) (*TalentRules, error) {
	var raw rawTalents
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&raw); err != nil {
		return nil, fmt.Errorf("%s: %w", TalentsFile, err)
	}
	if raw.Version != supportedTalents {
		return nil, fmt.Errorf("%s version %d, want %d", TalentsFile, raw.Version, supportedTalents)
	}
	if len(raw.PointXP) == 0 || len(raw.Trees) == 0 {
		return nil, fmt.Errorf("%s needs point_xp and trees", TalentsFile)
	}
	previousXP := int64(0)
	for _, xp := range raw.PointXP {
		if xp <= previousXP {
			return nil, fmt.Errorf("%s point_xp must rise, got %d after %d", TalentsFile, xp, previousXP)
		}
		previousXP = xp
	}
	rules := &TalentRules{pointXP: raw.PointXP}
	for _, rawTree := range raw.Trees {
		roles, err := parseTalentRoles(rawTree.Roles)
		if err != nil || len(roles) == 0 || len(rawTree.Rows) == 0 {
			return nil, fmt.Errorf("%s tree %s needs known roles and rows", TalentsFile, rawTree.ID)
		}
		tree := talentTree{id: rawTree.ID}
		for index, rawRow := range rawTree.Rows {
			rises := index == 0 && rawRow.Points == 0 || index > 0 && rawRow.Points > tree.rows[index-1].points
			if !rises || len(rawRow.Talents) == 0 {
				return nil, fmt.Errorf("%s tree %s row %d opens at %d points", TalentsFile, tree.id, index, rawRow.Points)
			}
			row := talentRow{points: rawRow.Points, chooseOne: rawRow.ChooseOne}
			for _, rawTalent := range rawRow.Talents {
				if rules.find(rawTalent.ID) != nil || rawTalent.ID == "" {
					return nil, fmt.Errorf("%s names talent %q twice or not at all", TalentsFile, rawTalent.ID)
				}
				if rawTalent.MaxRank <= 0 || rawRow.ChooseOne && rawTalent.MaxRank != 1 {
					return nil, fmt.Errorf("%s talent %s has max_rank %d", TalentsFile, rawTalent.ID, rawTalent.MaxRank)
				}
				talent := &talentDef{id: rawTalent.ID, maxRank: rawTalent.MaxRank}
				if talent.heroes, err = parseTalentFilter(rawTalent.Heroes); err != nil {
					return nil, fmt.Errorf("%s talent %s: %w", TalentsFile, talent.id, err)
				}
				if rawTalent.Heroes == nil {
					talent.heroes.roles = roles
				}
				if talent.versus, err = parseTalentFilter(rawTalent.Versus); err != nil {
					return nil, fmt.Errorf("%s talent %s: %w", TalentsFile, talent.id, err)
				}
				if talent.effects, err = parseTalentEffects(rawTalent.Effects); err != nil {
					return nil, fmt.Errorf("%s talent %s: %w", TalentsFile, talent.id, err)
				}
				row.talents = append(row.talents, talent)
				rules.talents = append(rules.talents, talent)
			}
			tree.rows = append(tree.rows, row)
		}
		rules.trees = append(rules.trees, tree)
	}
	return rules, nil
}

func (r *TalentRules) find(id string) *talentDef {
	for _, talent := range r.talents {
		if talent.id == id {
			return talent
		}
	}
	return nil
}

func (r *TalentRules) PointsEarned(xp int64) int {
	points := 0
	for points < len(r.pointXP) && xp >= r.pointXP[points] {
		points++
	}
	return points
}

func (r *TalentRules) checkRanks(build TalentBuild) error {
	for id, rank := range build {
		talent := r.find(id)
		if talent == nil {
			return fmt.Errorf("unknown talent %q", id)
		}
		if rank < 1 || rank > talent.maxRank {
			return fmt.Errorf("talent %s has rank %d of %d", id, rank, talent.maxRank)
		}
	}
	return nil
}

func (r *TalentRules) Check(build TalentBuild, points int) error {
	if err := r.checkRanks(build); err != nil {
		return err
	}
	spent := 0
	for _, tree := range r.trees {
		spentInTree := 0
		for _, row := range tree.rows {
			chosen, spentInRow := 0, 0
			for _, talent := range row.talents {
				if rank := build[talent.id]; rank > 0 {
					chosen++
					spentInRow += rank
				}
			}
			if chosen > 0 && spentInTree < row.points {
				return fmt.Errorf("a %s row needs %d points, the build has %d", tree.id, row.points, spentInTree)
			}
			if row.chooseOne && chosen > 1 {
				return fmt.Errorf("a %s row allows one perk, the build has %d", tree.id, chosen)
			}
			if !row.chooseOne {
				spentInTree += spentInRow
			}
		}
		spent += spentInTree
	}
	if spent > points {
		return fmt.Errorf("the build spends %d of %d points", spent, points)
	}
	return nil
}

func (b TalentBuild) Canonical() TalentBuild {
	if len(b) == 0 {
		return nil
	}
	canonical := TalentBuild{}
	for id, rank := range b {
		canonical[id] = rank
	}
	return canonical
}

func (t *talentDef) raisesOnlyStats() bool {
	for effect := range t.effects {
		if effect != talentPower && effect != talentHealth && effect != talentPackmatePower {
			return false
		}
	}
	return true
}

func roleOf(def *character) talentRole {
	switch {
	case def.giant:
		return roleGiant
	case def.hasSpecialty(specTaunt) || def.hasSpecialty(specDefender):
		return roleGuardian
	case def.hasGroup("Mage"):
		return roleArcane
	case def.hasGroup("Rogue"):
		return roleRanger
	case def.hasGroup("Warrior"):
		return roleBerserker
	}
	return roleCreature
}

func (f *talentFilter) matches(def *character) bool {
	if len(f.roles) > 0 && !slices.Contains(f.roles, roleOf(def)) {
		return false
	}
	if f.sparesSomeone && def.ability.target == patternAll {
		return false
	}
	for _, group := range f.allGroups {
		if !def.hasGroup(group) {
			return false
		}
	}
	return (len(f.anyGroups) == 0 || slices.ContainsFunc(f.anyGroups, def.hasGroup)) &&
		(len(f.anySpecialties) == 0 || slices.ContainsFunc(f.anySpecialties, def.hasSpecialty))
}

type learnedTalent struct {
	talent *talentDef
	rank   int
}

func (r *TalentRules) learned(build TalentBuild) ([]learnedTalent, error) {
	if err := r.checkRanks(build); err != nil {
		return nil, err
	}
	var learned []learnedTalent
	for _, talent := range r.talents {
		if rank := build[talent.id]; rank > 0 {
			learned = append(learned, learnedTalent{talent: talent, rank: rank})
		}
	}
	return learned, nil
}

func statTalentsOnly(learned []learnedTalent) []learnedTalent {
	var stats []learnedTalent
	for _, entry := range learned {
		if entry.talent.raisesOnlyStats() {
			stats = append(stats, entry)
		}
	}
	return stats
}

func (d *Data) Talents() *TalentRules {
	return d.talents
}
