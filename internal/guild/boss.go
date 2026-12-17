package guild

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
)

const (
	BossWeeksKept        = 6
	BossLeaderboardLimit = 100
	bossTierEvent        = "BOSS_TIER"
	bossSlainEvent       = "BOSS_SLAIN"
	percent              = 100
)

type BossBar struct {
	MemberShare  int64
	MemberCapPct int64
	TierPcts     []int64
	ActiveWindow int64
}

func (b BossBar) Health(active int) int64 {
	return b.MemberShare * int64(min(max(active, 1), MaxMembers))
}

func (b BossBar) MemberCap() int64 {
	return b.MemberShare * b.MemberCapPct / percent
}

func (b BossBar) Thresholds(active int) []int64 {
	health := b.Health(active)
	thresholds := make([]int64, len(b.TierPcts))
	for i, pct := range b.TierPcts {
		thresholds[i] = (health*pct + percent - 1) / percent
	}
	return thresholds
}

func (b BossBar) cleared(active int, dealt int64) int {
	cleared := 0
	for _, threshold := range b.Thresholds(active) {
		if dealt >= threshold {
			cleared++
		}
	}
	return cleared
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
	MilestonesPaid int    `json:"milestones_paid"`
	TiersPaid      int    `json:"tiers_paid"`
}

type BossEntry struct {
	GuildID   string `json:"guild_id"`
	Name      string `json:"name"`
	Icon      int    `json:"icon"`
	Active    int    `json:"active"`
	Announced int    `json:"cleared"`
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

func (t *bossTally) add(record *BossRecord, memberCap int64) {
	t.dealt += min(record.GuildDamage, memberCap)
	t.contributors++
}

func (w *BossWeek) tallies(memberCap int64) map[string]bossTally {
	tallies := make(map[string]bossTally, len(w.Entries))
	for _, record := range w.Records {
		if record.Guild != "" {
			tally := tallies[record.Guild]
			tally.add(record, memberCap)
			tallies[record.Guild] = tally
		}
	}
	return tallies
}

func (w *BossWeek) tally(guildID string, memberCap int64) bossTally {
	var tally bossTally
	for _, record := range w.Records {
		if record.Guild == guildID {
			tally.add(record, memberCap)
		}
	}
	return tally
}

func (e *BossEntry) standing(tally bossTally, bar BossBar) BossStanding {
	active := max(e.Active, tally.contributors)
	return BossStanding{
		GuildID: e.GuildID, Name: e.Name, Icon: e.Icon, Cleared: bar.cleared(active, tally.dealt),
		Dealt: tally.dealt, Health: bar.Health(active), Active: active,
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

func (g *Guild) activeMembers(since int64) int {
	active := 0
	for _, m := range g.Members {
		if m.LastLogin >= since {
			active++
		}
	}
	return max(active, 1)
}

func (g *Guild) memberSince(playerID string, since int64) bool {
	member, found := g.Member(playerID)
	return found && member.JoinedAt <= since
}

type bossClears struct {
	guildID   string
	by        string
	from, to  int
	finalTier int
	at        int64
}

func (c bossClears) any() bool {
	return c.to > c.from
}

func (w *BossWeek) credit(s *State, p Player, hit BossHit, bar BossBar) bossClears {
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
		return bossClears{}
	}
	if record.Guild == "" {
		record.Guild = g.ID
	}
	if record.Guild != g.ID {
		return bossClears{}
	}
	if p.Name != "" {
		record.Name = p.Name
	}
	entry := w.entry(g.ID)
	if entry == nil {
		entry = &BossEntry{GuildID: g.ID, Active: g.activeMembers(hit.Now - bar.ActiveWindow)}
		w.Entries = append(w.Entries, entry)
	}
	entry.Name, entry.Icon = g.Name, g.Icon
	record.GuildDamage += hit.Damage
	cleared := entry.standing(w.tally(g.ID, bar.MemberCap()), bar).Cleared
	clears := bossClears{
		guildID: g.ID, by: p.Name, from: entry.Announced, to: cleared, finalTier: len(bar.TierPcts), at: hit.Now,
	}
	entry.Announced = max(entry.Announced, cleared)
	return clears
}

func (s *State) announceBoss(clears bossClears) {
	g := s.Guild(clears.guildID)
	if g == nil {
		return
	}
	for tier := clears.from + 1; tier <= clears.to; tier++ {
		if tier == clears.finalTier {
			g.postProjectEvent(clears.at, bossSlainEvent, plain(clears.by))
		} else {
			g.postProjectEvent(clears.at, bossTierEvent, plain(clears.by), plain(strconv.Itoa(tier)))
		}
	}
}

type BossStanding struct {
	GuildID string `json:"id"`
	Name    string `json:"name"`
	Icon    int    `json:"icon"`
	Cleared int    `json:"tiers"`
	Dealt   int64  `json:"damage"`
	Health  int64  `json:"health"`
	Active  int    `json:"active"`
	Rank    int    `json:"rank"`
}

func (s BossStanding) HealthLeft() int64 {
	return max(s.Health-s.Dealt, 0)
}

func (w *BossWeek) standings(bar BossBar) []BossStanding {
	tallies := w.tallies(bar.MemberCap())
	standings := make([]BossStanding, 0, len(w.Entries))
	for _, entry := range w.Entries {
		standings = append(standings, entry.standing(tallies[entry.GuildID], bar))
	}
	slices.SortStableFunc(standings, func(a, b BossStanding) int {
		if order := cmp.Compare(b.Cleared, a.Cleared); order != 0 {
			return order
		}
		if order := cmp.Compare(min(b.Dealt, b.Health)*a.Health, min(a.Dealt, a.Health)*b.Health); order != 0 {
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

func (b *BossWeeks) Record(week int64, playerID string) BossRecord {
	if w := b.week(week); w != nil {
		if record := w.Records[playerID]; record != nil {
			return *record
		}
	}
	return BossRecord{}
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

func (w *BossWeek) tiersCleared(playerID string, bar BossBar) int {
	record := w.Records[playerID]
	if record == nil || record.Guild == "" {
		return 0
	}
	if entry := w.entry(record.Guild); entry != nil {
		return entry.standing(w.tally(record.Guild, bar.MemberCap()), bar).Cleared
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
				c.Damage, c.Attacks = record.GuildDamage, record.Attacks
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
				PlayerID: id, Name: record.Name, Damage: record.GuildDamage, Attacks: record.Attacks,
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

func (b *BossWeeks) Active(s *State, week int64, guildID string, now int64, bar BossBar) int {
	if w := b.week(week); w != nil {
		if entry := w.entry(guildID); entry != nil {
			return entry.standing(w.tally(guildID, bar.MemberCap()), bar).Active
		}
	}
	if g := s.Guild(guildID); g != nil {
		return g.activeMembers(now - bar.ActiveWindow)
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
	if tiersOpen && record.Attacks > 0 {
		claim.TiersTo = max(record.TiersPaid, w.tiersCleared(playerID, bar))
	}
	return claim
}

func (w *BossWeek) pay(playerID string, claim BossClaim) {
	record := w.Records[playerID]
	record.MilestonesPaid, record.TiersPaid = claim.MilestonesTo, claim.TiersTo
}
