package guild

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strconv"
)

const (
	BossWeeksKept        = 6
	BossLeaderboardLimit = 100
	bossLevelEvent       = "BOSS_LEVEL"
	percent              = 100
)

type BossBar struct {
	LevelShare      int64
	LevelGrowthPct  int64
	Chests          int
	ChestMinAttacks int
	ActiveWindow    int64
}

func (b BossBar) FirstLevelHealth(active int) int64 {
	return b.LevelShare * int64(min(max(active, 1), MaxMembers))
}

func (b BossBar) nextLevelHealth(health int64) int64 {
	if health > math.MaxInt64/b.LevelGrowthPct {
		return math.MaxInt64
	}
	return health * b.LevelGrowthPct / percent
}

func saturatingSum(a, b int64) int64 {
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

type BossLevel struct {
	Number int
	Health int64
	Dealt  int64
}

func (l BossLevel) HealthLeft() int64 {
	return l.Health - l.Dealt
}

func (b BossBar) Level(active int, dealt int64) BossLevel {
	level := BossLevel{Number: 1, Health: b.FirstLevelHealth(active), Dealt: max(dealt, 0)}
	for level.Dealt >= level.Health {
		level.Dealt -= level.Health
		level.Number++
		level.Health = b.nextLevelHealth(level.Health)
	}
	return level
}

func (b BossBar) ChestThresholds(active int) []int64 {
	thresholds := make([]int64, 0, b.Chests)
	health, total := b.FirstLevelHealth(active), int64(0)
	for range b.Chests {
		total = saturatingSum(total, health)
		thresholds = append(thresholds, total)
		health = b.nextLevelHealth(health)
	}
	return thresholds
}

type BossHit struct {
	Week      int64
	WeekStart int64
	Damage    int64
	Now       int64
}

type BossRecord struct {
	Name           string `json:"name"`
	Guild          string `json:"guild,omitempty"`
	Damage         int64  `json:"damage"`
	GuildDamage    int64  `json:"guild_damage"`
	Best           int64  `json:"best"`
	Attacks        int    `json:"attacks"`
	GuildAttacks   int    `json:"guild_attacks"`
	MilestonesPaid int    `json:"milestones_paid"`
	TiersPaid      int    `json:"tiers_paid"`
}

type BossEntry struct {
	GuildID         string `json:"guild_id"`
	Name            string `json:"name"`
	Icon            int    `json:"icon"`
	Active          int    `json:"active"`
	LevelsAnnounced int    `json:"levels_announced"`
}

type BossWeek struct {
	Week    int64                  `json:"week"`
	Entries []*BossEntry           `json:"guilds"`
	Records map[string]*BossRecord `json:"players"`
}

func newBossWeek(week int64) *BossWeek {
	return &BossWeek{Week: week, Entries: []*BossEntry{}, Records: map[string]*BossRecord{}}
}

func (w *BossWeek) normalize() {
	w.Entries = slices.DeleteFunc(w.Entries, func(entry *BossEntry) bool { return entry == nil })
	if w.Entries == nil {
		w.Entries = []*BossEntry{}
	}
	if w.Records == nil {
		w.Records = map[string]*BossRecord{}
	}
	maps.DeleteFunc(w.Records, func(_ string, record *BossRecord) bool { return record == nil })
	for _, record := range w.Records {
		record.countAttacksCreditedBeforeGuildAttacksWereKept()
	}
}

func (r *BossRecord) countAttacksCreditedBeforeGuildAttacksWereKept() {
	if r.Guild != "" && r.GuildAttacks == 0 {
		r.GuildAttacks = r.Attacks
	}
}

func (w *BossWeek) clone() *BossWeek {
	copied := &BossWeek{Week: w.Week, Entries: make([]*BossEntry, 0, len(w.Entries)),
		Records: make(map[string]*BossRecord, len(w.Records))}
	for _, entry := range w.Entries {
		entryCopy := *entry
		copied.Entries = append(copied.Entries, &entryCopy)
	}
	for id, record := range w.Records {
		recordCopy := *record
		copied.Records[id] = &recordCopy
	}
	return copied
}

func (w *BossWeek) entry(guildID string) *BossEntry {
	for _, entry := range w.Entries {
		if entry.GuildID == guildID {
			return entry
		}
	}
	return nil
}

type bossTally struct {
	dealt        int64
	contributors int
}

func (t *bossTally) add(record *BossRecord) {
	t.dealt += record.GuildDamage
	t.contributors++
}

func (w *BossWeek) tallies() map[string]bossTally {
	tallies := make(map[string]bossTally, len(w.Entries))
	for _, record := range w.Records {
		if record.Guild != "" {
			tally := tallies[record.Guild]
			tally.add(record)
			tallies[record.Guild] = tally
		}
	}
	return tallies
}

func (w *BossWeek) tally(guildID string) bossTally {
	var tally bossTally
	for _, record := range w.Records {
		if record.Guild == guildID {
			tally.add(record)
		}
	}
	return tally
}

func (e *BossEntry) standing(tally bossTally, bar BossBar) BossStanding {
	active := max(e.Active, tally.contributors)
	level := bar.Level(active, tally.dealt)
	return BossStanding{
		GuildID: e.GuildID, Name: e.Name, Icon: e.Icon, Chests: min(level.Number-1, bar.Chests), Level: level.Number,
		LevelDealt: level.Dealt, LevelHealth: level.Health, Dealt: tally.dealt, Active: active,
	}
}

type BossWeeks struct {
	weeks []*BossWeek
}

func newBossWeeks() *BossWeeks {
	return &BossWeeks{weeks: []*BossWeek{}}
}

func (b *BossWeeks) week(week int64) *BossWeek {
	for _, w := range b.weeks {
		if w.Week == week {
			return w
		}
	}
	return nil
}

func (b *BossWeeks) tooOld(week int64) bool {
	return len(b.weeks) >= BossWeeksKept && week < b.weeks[0].Week
}

func (b *BossWeeks) editable(week int64) *BossWeek {
	if w := b.week(week); w != nil {
		return w.clone()
	}
	if b.tooOld(week) {
		return nil
	}
	return newBossWeek(week)
}

func (b *BossWeeks) put(w *BossWeek) (dropped []int64) {
	weeks := slices.DeleteFunc(slices.Clone(b.weeks), func(kept *BossWeek) bool { return kept.Week == w.Week })
	weeks = append(weeks, w)
	slices.SortFunc(weeks, func(x, y *BossWeek) int { return cmp.Compare(x.Week, y.Week) })
	for len(weeks) > BossWeeksKept {
		dropped = append(dropped, weeks[0].Week)
		weeks = weeks[1:]
	}
	b.weeks = weeks
	return dropped
}

func (g *Guild) activeMembers(since, weekStart int64) int {
	active := 0
	for _, m := range g.Members {
		if m.LastLogin >= since && m.JoinedAt <= weekStart {
			active++
		}
	}
	return max(active, 1)
}

func (g *Guild) memberSince(playerID string, since int64) bool {
	member, found := g.Member(playerID)
	return found && member.JoinedAt <= since
}

type bossLevelsBeaten struct {
	guildID  string
	by       string
	from, to int
	at       int64
}

func (b bossLevelsBeaten) any() bool {
	return b.to > b.from
}

func (w *BossWeek) credit(s *State, p Player, hit BossHit, bar BossBar) bossLevelsBeaten {
	record := w.Records[p.ID]
	if record == nil {
		record = &BossRecord{}
		w.Records[p.ID] = record
	}
	record.Damage += hit.Damage
	record.Best = max(record.Best, hit.Damage)
	record.Attacks++
	g := s.GuildOf(p.ID)
	if g == nil || !g.memberSince(p.ID, hit.WeekStart) {
		return bossLevelsBeaten{}
	}
	if record.Guild == "" {
		record.Guild = g.ID
	}
	if record.Guild != g.ID {
		return bossLevelsBeaten{}
	}
	if p.Name != "" {
		record.Name = p.Name
	}
	record.GuildAttacks++
	entry := w.entry(g.ID)
	if entry == nil {
		entry = &BossEntry{GuildID: g.ID, Active: g.activeMembers(hit.Now-bar.ActiveWindow, hit.WeekStart)}
		w.Entries = append(w.Entries, entry)
	}
	entry.Name, entry.Icon = g.Name, g.Icon
	record.GuildDamage += hit.Damage
	beaten := entry.standing(w.tally(g.ID), bar).LevelsBeaten()
	levels := bossLevelsBeaten{guildID: g.ID, by: p.Name, from: entry.LevelsAnnounced, to: beaten, at: hit.Now}
	entry.LevelsAnnounced = max(entry.LevelsAnnounced, beaten)
	return levels
}

func (s *State) announceBoss(levels bossLevelsBeaten) {
	if g := s.Guild(levels.guildID); g != nil {
		g.postProjectEvent(levels.at, bossLevelEvent, plain(levels.by), plain(strconv.Itoa(levels.to)))
	}
}

type BossStanding struct {
	GuildID     string `json:"id"`
	Name        string `json:"name"`
	Icon        int    `json:"icon"`
	Chests      int    `json:"tiers"`
	Level       int    `json:"level"`
	LevelDealt  int64  `json:"damage"`
	LevelHealth int64  `json:"health"`
	Dealt       int64  `json:"dealt"`
	Active      int    `json:"active"`
	Rank        int    `json:"rank"`
}

func (s BossStanding) LevelsBeaten() int {
	return s.Level - 1
}

func (s BossStanding) levelShareTaken() float64 {
	return float64(s.LevelDealt) / float64(s.LevelHealth)
}

func (w *BossWeek) standings(bar BossBar) []BossStanding {
	tallies := w.tallies()
	standings := make([]BossStanding, 0, len(w.Entries))
	for _, entry := range w.Entries {
		standings = append(standings, entry.standing(tallies[entry.GuildID], bar))
	}
	slices.SortStableFunc(standings, func(a, b BossStanding) int {
		if order := cmp.Compare(b.Level, a.Level); order != 0 {
			return order
		}
		if order := cmp.Compare(b.levelShareTaken(), a.levelShareTaken()); order != 0 {
			return order
		}
		return cmp.Compare(a.Name, b.Name)
	})
	for i := range standings {
		standings[i].Rank = i + 1
	}
	return standings
}

func (b *BossWeeks) Standings(week int64, bar BossBar) []BossStanding {
	w := b.week(week)
	if w == nil {
		return []BossStanding{}
	}
	return w.standings(bar)
}

func (b *BossWeeks) Standing(week int64, guildID string, bar BossBar) (BossStanding, bool) {
	for _, standing := range b.Standings(week, bar) {
		if standing.GuildID == guildID {
			return standing, true
		}
	}
	return BossStanding{}, false
}

func (r BossRecord) CountingOnlyGuildAttacks() BossRecord {
	r.Attacks = r.GuildAttacks
	return r
}

func (b *BossWeeks) Record(week int64, playerID string) BossRecord {
	if w := b.week(week); w != nil {
		if record := w.Records[playerID]; record != nil {
			return *record
		}
	}
	return BossRecord{}
}

type BossPlayerRecord struct {
	PlayerID string `json:"id"`
	BossRecord
}

func (b *BossWeeks) PlayerRecords(week int64) []BossPlayerRecord {
	records := []BossPlayerRecord{}
	if w := b.week(week); w != nil {
		for id, record := range w.Records {
			records = append(records, BossPlayerRecord{PlayerID: id, BossRecord: *record})
		}
	}
	slices.SortFunc(records, func(a, b BossPlayerRecord) int {
		if order := cmp.Compare(b.Damage, a.Damage); order != 0 {
			return order
		}
		return cmp.Compare(a.PlayerID, b.PlayerID)
	})
	return records
}

func (b *BossWeeks) Players(week int64) int {
	if w := b.week(week); w != nil {
		return len(w.Records)
	}
	return 0
}

func (b *BossWeeks) WeeksOf(playerID string) []int64 {
	weeks := []int64{}
	for _, w := range b.weeks {
		if _, found := w.Records[playerID]; found {
			weeks = append(weeks, w.Week)
		}
	}
	return weeks
}

func (w *BossWeek) chestsOpened(playerID string, bar BossBar) int {
	record := w.Records[playerID]
	if record == nil || record.Guild == "" {
		return 0
	}
	if entry := w.entry(record.Guild); entry != nil {
		return entry.standing(w.tally(record.Guild), bar).Chests
	}
	return 0
}

type BossContribution struct {
	PlayerID   string `json:"id"`
	Name       string `json:"name"`
	Damage     int64  `json:"damage"`
	Attacks    int    `json:"attacks"`
	RenownRank int    `json:"renown_rank,omitempty"`
	VaultTier  int    `json:"vault_tier,omitempty"`
}

func (b *BossWeeks) Members(s *State, week int64, guildID string) []BossContribution {
	contributions := []BossContribution{}
	w := b.week(week)
	listed := map[string]bool{}
	if g := s.Guild(guildID); g != nil {
		for _, m := range g.Members {
			c := BossContribution{PlayerID: m.PlayerID, Name: m.Name, RenownRank: m.RenownRank, VaultTier: m.VaultTier}
			if record := w.recordFor(m.PlayerID, guildID); record != nil {
				c.Damage, c.Attacks = record.GuildDamage, record.GuildAttacks
			}
			contributions = append(contributions, c)
			listed[m.PlayerID] = true
		}
	}
	if w != nil {
		former := []string{}
		for id, record := range w.Records {
			if record.Guild == guildID && !listed[id] {
				former = append(former, id)
			}
		}
		slices.Sort(former)
		for _, id := range former {
			record := w.Records[id]
			contributions = append(contributions, BossContribution{
				PlayerID: id, Name: record.Name, Damage: record.GuildDamage, Attacks: record.GuildAttacks,
			})
		}
	}
	slices.SortStableFunc(contributions, func(a, b BossContribution) int {
		if order := cmp.Compare(b.Damage, a.Damage); order != 0 {
			return order
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return contributions
}

func (w *BossWeek) recordFor(playerID, guildID string) *BossRecord {
	if w == nil {
		return nil
	}
	if record := w.Records[playerID]; record != nil && record.Guild == guildID {
		return record
	}
	return nil
}

func (b *BossWeeks) Active(s *State, week, weekStart int64, guildID string, now int64, bar BossBar) int {
	if w := b.week(week); w != nil {
		if entry := w.entry(guildID); entry != nil {
			return entry.standing(w.tally(guildID), bar).Active
		}
	}
	if g := s.Guild(guildID); g != nil {
		return g.activeMembers(now-bar.ActiveWindow, weekStart)
	}
	return 1
}

type BossClaim struct {
	Week                         int64
	MilestonesFrom, MilestonesTo int
	TiersFrom, TiersTo           int
}

func (c BossClaim) Empty() bool {
	return c.MilestonesFrom >= c.MilestonesTo && c.TiersFrom >= c.TiersTo
}

type BossReach func(damage int64) int

func (b *BossWeeks) Claimable(week int64, playerID string, milestones BossReach, tiersOpen bool, bar BossBar) BossClaim {
	w := b.week(week)
	if w == nil || w.Records[playerID] == nil {
		return BossClaim{Week: week}
	}
	record := w.Records[playerID]
	claim := BossClaim{
		Week: week, MilestonesFrom: record.MilestonesPaid, TiersFrom: record.TiersPaid,
		MilestonesTo: max(record.MilestonesPaid, milestones(record.Damage)), TiersTo: record.TiersPaid,
	}
	if tiersOpen && record.GuildAttacks >= bar.ChestMinAttacks {
		claim.TiersTo = max(record.TiersPaid, w.chestsOpened(playerID, bar))
	}
	return claim
}

func (w *BossWeek) pay(playerID string, claim BossClaim) {
	record := w.Records[playerID]
	record.MilestonesPaid, record.TiersPaid = claim.MilestonesTo, claim.TiersTo
}
