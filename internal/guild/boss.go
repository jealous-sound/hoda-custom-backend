package guild

import (
	"cmp"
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

func (w *BossWeek) clone() *BossWeek {
	copied := &BossWeek{Week: w.Week, Records: make(map[string]*BossRecord, len(w.Records))}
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

func (s *State) bossWeek(week int64) *BossWeek {
	for _, w := range s.BossWeeks {
		if w.Week == week {
			return w
		}
	}
	return nil
}

func (s *State) openBossWeek(week int64) *BossWeek {
	if w := s.bossWeek(week); w != nil {
		return w
	}
	if len(s.BossWeeks) >= BossWeeksKept && week < s.BossWeeks[0].Week {
		return nil
	}
	w := &BossWeek{Week: week, Entries: []*BossEntry{}, Records: map[string]*BossRecord{}}
	s.BossWeeks = append(s.BossWeeks, w)
	slices.SortFunc(s.BossWeeks, func(a, b *BossWeek) int { return cmp.Compare(a.Week, b.Week) })
	if extra := len(s.BossWeeks) - BossWeeksKept; extra > 0 {
		s.BossWeeks = slices.Clone(s.BossWeeks[extra:])
	}
	return w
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

func (s *State) CreditBoss(p Player, hit BossHit, bar BossBar) {
	w := s.openBossWeek(hit.Week)
	if w == nil {
		return
	}
	record := w.Records[p.ID]
	if record == nil {
		record = &BossRecord{}
		w.Records[p.ID] = record
	}
	if p.Name != "" {
		record.Name = p.Name
	}
	record.Damage += hit.Damage
	record.Best = max(record.Best, hit.Damage)
	record.Attacks++
	g := s.GuildOf(p.ID)
	if g == nil || !g.memberSince(p.ID, hit.WeekStart) {
		return
	}
	if record.Guild == "" {
		record.Guild = g.ID
	}
	if record.Guild != g.ID {
		return
	}
	entry := w.entry(g.ID)
	if entry == nil {
		entry = &BossEntry{GuildID: g.ID, Active: g.activeMembers(hit.Now - bar.ActiveWindow)}
		w.Entries = append(w.Entries, entry)
	}
	entry.Name, entry.Icon = g.Name, g.Icon
	record.GuildDamage += hit.Damage
	cleared := entry.standing(w.tally(g.ID, bar.MemberCap()), bar).Cleared
	for tier := entry.Announced + 1; tier <= cleared; tier++ {
		if tier == len(bar.TierPcts) {
			g.postProjectEvent(hit.Now, bossSlainEvent, plain(p.Name))
		} else {
			g.postProjectEvent(hit.Now, bossTierEvent, plain(p.Name), plain(strconv.Itoa(tier)))
		}
	}
	entry.Announced = max(entry.Announced, cleared)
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

func (s *State) BossStandings(week int64, bar BossBar) []BossStanding {
	w := s.bossWeek(week)
	if w == nil {
		return []BossStanding{}
	}
	return w.standings(bar)
}

func (s *State) BossGuild(week int64, guildID string, bar BossBar) (BossStanding, bool) {
	if w := s.bossWeek(week); w != nil {
		for _, standing := range w.standings(bar) {
			if standing.GuildID == guildID {
				return standing, true
			}
		}
	}
	return BossStanding{}, false
}

func (s *State) BossRecord(week int64, playerID string) BossRecord {
	if w := s.bossWeek(week); w != nil {
		if record := w.Records[playerID]; record != nil {
			return *record
		}
	}
	return BossRecord{}
}

func (s *State) BossPlayers(week int64) int {
	if w := s.bossWeek(week); w != nil {
		return len(w.Records)
	}
	return 0
}

func (s *State) BossWeeksOf(playerID string) []int64 {
	weeks := []int64{}
	for _, w := range s.BossWeeks {
		if _, found := w.Records[playerID]; found {
			weeks = append(weeks, w.Week)
		}
	}
	return weeks
}

func (s *State) BossTiersCleared(week int64, playerID string, bar BossBar) int {
	w := s.bossWeek(week)
	if w == nil {
		return 0
	}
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

func (s *State) BossMembers(week int64, guildID string) []BossContribution {
	contributions := []BossContribution{}
	w := s.bossWeek(week)
	listed := map[string]bool{}
	if g := s.Guild(guildID); g != nil {
		for _, m := range g.Members {
			c := BossContribution{PlayerID: m.PlayerID, Name: m.Name, RenownRank: m.RenownRank, VaultTier: m.VaultTier}
			if record := s.bossRecordFor(w, m.PlayerID, guildID); record != nil {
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

func (s *State) bossRecordFor(w *BossWeek, playerID, guildID string) *BossRecord {
	if w == nil {
		return nil
	}
	if record := w.Records[playerID]; record != nil && record.Guild == guildID {
		return record
	}
	return nil
}

func (s *State) BossActive(week int64, guildID string, now int64, bar BossBar) int {
	if w := s.bossWeek(week); w != nil {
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

func (s *State) BossClaimable(week int64, playerID string, milestones BossReach, tiersOpen bool, bar BossBar) BossClaim {
	w := s.bossWeek(week)
	if w == nil || w.Records[playerID] == nil {
		return BossClaim{Week: week}
	}
	record := w.Records[playerID]
	claim := BossClaim{
		Week: week, MilestonesFrom: record.MilestonesPaid, TiersFrom: record.TiersPaid,
		MilestonesTo: max(record.MilestonesPaid, milestones(record.Damage)), TiersTo: record.TiersPaid,
	}
	if tiersOpen && record.Attacks > 0 {
		claim.TiersTo = max(record.TiersPaid, s.BossTiersCleared(week, playerID, bar))
	}
	return claim
}

func (s *State) ClaimBoss(
	week int64, playerID string, milestones BossReach, tiersOpen bool, bar BossBar,
) (BossClaim, bool) {
	claim := s.BossClaimable(week, playerID, milestones, tiersOpen, bar)
	if claim.Empty() {
		return claim, false
	}
	record := s.bossWeek(week).Records[playerID]
	record.MilestonesPaid, record.TiersPaid = claim.MilestonesTo, claim.TiersTo
	return claim, true
}
