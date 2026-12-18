package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/economy"
	"github.com/jealous-sound/hoda-custom-backend/internal/guild"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	guildBossClaimAction = "guild_boss_claim"
	secondsPerDay        = 86400
)

type bossClaimable struct {
	Week           int64 `json:"week"`
	Boss           int   `json:"boss"`
	MilestonesFrom int   `json:"milestones_from"`
	Milestones     int   `json:"milestones"`
	TiersFrom      int   `json:"tiers_from"`
	Tiers          int   `json:"tiers"`
}

type guildBossReply struct {
	Week             int64                    `json:"week"`
	WeekEnd          int64                    `json:"week_end"`
	NextDay          int64                    `json:"next_day"`
	Boss             int                      `json:"boss"`
	AttacksLeft      int                      `json:"attacks_left"`
	AttacksPerDay    int                      `json:"attacks_per_day"`
	InGuild          bool                     `json:"in_guild"`
	Me               guild.BossRecord         `json:"me"`
	Guild            *guild.BossStanding      `json:"guild"`
	Active           int                      `json:"active"`
	FirstLevelHealth int64                    `json:"health"`
	LevelGrowthPct   int64                    `json:"level_growth_pct"`
	ChestMinAttacks  int                      `json:"chest_min_attacks"`
	ChestThresholds  []int64                  `json:"tiers"`
	Members          []guild.BossContribution `json:"members"`
	TotalGuilds      int                      `json:"total_guilds"`
	Guilds           []guild.BossStanding     `json:"guilds"`
	Claimable        []bossClaimable          `json:"claimable"`
}

type guildBossClaimBody struct {
	Week int64 `json:"week"`
}

func (s *Server) bossBar() guild.BossBar {
	rules := &s.catalog.GuildBoss
	return guild.BossBar{
		LevelShare: rules.LevelShare, LevelGrowthPct: rules.LevelGrowthPct, Chests: len(rules.Chests),
		ChestMinAttacks: rules.ChestMinAttacks, ActiveWindow: rules.ActiveDays * secondsPerDay,
	}
}

func (s *Server) bossMilestones(damage int64) int {
	return s.catalog.GuildBoss.MilestonesReached(damage)
}

func (s *Server) bossClaimables(boss *guild.BossWeeks, player string, current int64) []bossClaimable {
	claimables := []bossClaimable{}
	for _, week := range boss.WeeksOf(player) {
		claim := boss.Claimable(week, player, s.bossMilestones, week < current, s.bossBar())
		if claim.Empty() {
			continue
		}
		claimables = append(claimables, bossClaimable{
			Week: week, Boss: s.catalog.GuildBoss.BossIndex(week),
			MilestonesFrom: claim.MilestonesFrom, Milestones: claim.MilestonesTo - claim.MilestonesFrom,
			TiersFrom: claim.TiersFrom, Tiers: claim.TiersTo - claim.TiersFrom,
		})
	}
	return claimables
}

func (s *Server) guildBossBoard(w http.ResponseWriter, _ *http.Request, player string) {
	record, err := s.profiles.Get(player)
	if err != nil && !errors.Is(err, profile.ErrNotFound) {
		s.log.Error("read profile", "player", player, "error", err)
		writeError(w, http.StatusInternalServerError, "could not read profile")
		return
	}
	rules := &s.catalog.GuildBoss
	now := s.now().Unix()
	week := rules.Week(now)
	bar := s.bossBar()
	reply := guildBossReply{
		Week: week, WeekEnd: rules.WeekStart(week + 1), NextDay: (now/secondsPerDay + 1) * secondsPerDay,
		Boss: rules.BossIndex(week), AttacksPerDay: rules.AttacksPerDay,
		AttacksLeft:    economy.BossAttacksLeft(&record.Server, rules.AttacksPerDay, now),
		LevelGrowthPct: bar.LevelGrowthPct, ChestMinAttacks: bar.ChestMinAttacks, ChestThresholds: []int64{},
		Members: []guild.BossContribution{}, Guilds: []guild.BossStanding{},
	}
	s.guilds.ViewBoss(func(state *guild.State, boss *guild.BossWeeks) {
		reply.Me = boss.Record(week, player).CountingOnlyGuildAttacks()
		standings := boss.Standings(week, bar)
		reply.TotalGuilds = len(standings)
		reply.Guilds = standings[:min(len(standings), guild.BossLeaderboardLimit)]
		reply.Claimable = s.bossClaimables(boss, player, week)
		g := state.GuildOf(player)
		if g == nil {
			return
		}
		reply.InGuild = true
		guildID := g.ID
		if reply.Me.Guild != "" {
			guildID = reply.Me.Guild
		}
		if mine := slices.IndexFunc(standings, func(g guild.BossStanding) bool { return g.GuildID == guildID }); mine >= 0 {
			reply.Guild = &standings[mine]
		}
		reply.Active = boss.Active(state, week, rules.WeekStart(week), guildID, now, bar)
		reply.FirstLevelHealth = bar.FirstLevelHealth(reply.Active)
		reply.ChestThresholds = bar.ChestThresholds(reply.Active)
		reply.Members = boss.Members(state, week, guildID)
	})
	writeJSON(w, http.StatusOK, reply)
}

func (s *Server) bossReward(claim guild.BossClaim) catalog.PvpReward {
	rules := &s.catalog.GuildBoss
	total := catalog.PvpReward{Prizes: []catalog.PvpPrize{}}
	add := func(reward catalog.PvpReward) {
		total.Gold += reward.Gold
		total.Gems += reward.Gems
		total.Prizes = append(total.Prizes, reward.Prizes...)
	}
	for i := claim.MilestonesFrom; i < claim.MilestonesTo; i++ {
		add(rules.Milestones[i].PvpReward)
	}
	for i := claim.TiersFrom; i < claim.TiersTo; i++ {
		add(rules.Chests[i])
	}
	return total
}

func (s *Server) claimGuildBoss(w http.ResponseWriter, r *http.Request, player string) {
	s.runAction(w, r, player, guildBossClaimAction, func(body []byte) (action, error) {
		var request guildBossClaimBody
		if err := json.Unmarshal(body, &request); err != nil {
			return nil, errors.New(`body must be {"request_id", "week"}`)
		}
		return func(record *profile.Record) (any, error) {
			var result economy.BattleResult
			current := s.catalog.GuildBoss.Week(s.now().Unix())
			claimed, err := s.guilds.ClaimBoss(request.Week, player, s.bossMilestones, request.Week < current,
				s.bossBar(), func(claim guild.BossClaim) error {
					next, granted, err := economy.ClaimGuildAward(s.catalog, record.Profile, &record.Server,
						s.bossReward(claim), 0, s.now(), s.luck)
					if err != nil {
						return err
					}
					record.Profile, result = next, granted
					return nil
				})
			if err == nil && !claimed {
				err = &economy.Refusal{Code: economy.AlreadyClaimed, Message: "no unclaimed guild boss rewards"}
			}
			return result, err
		}, nil
	})
}

func (s *Server) checkBossFighter(player string, request genericActionBody) error {
	if request.Action != economy.ActionBattleStart || request.Mode != economy.BattleGuildBoss {
		return nil
	}
	inGuild := false
	s.guilds.View(func(state *guild.State) { inGuild = state.GuildOf(player) != nil })
	if !inGuild {
		return &economy.Refusal{Code: economy.Unavailable, Message: "join a guild to fight the guild boss"}
	}
	return nil
}

func (s *Server) creditGuildBoss(record *profile.Record, playerID string, result economy.BattleResult) error {
	if result.Boss == nil {
		return nil
	}
	p, err := s.identityFrom(playerID, record.Profile)
	if err != nil {
		return nil
	}
	hit := guild.BossHit{
		Week: result.Boss.Week, WeekStart: s.catalog.GuildBoss.WeekStart(result.Boss.Week),
		Damage: result.Boss.Damage, Now: s.now().Unix(),
	}
	return s.guilds.CreditBoss(p, hit, s.bossBar())
}

type adminGuildBossReply struct {
	ServerTime int64                    `json:"server_time"`
	Week       int64                    `json:"week"`
	Boss       string                   `json:"boss"`
	Guilds     []guild.BossStanding     `json:"guilds"`
	Players    int                      `json:"players"`
	Records    []guild.BossPlayerRecord `json:"records"`
}

func (s *Server) adminGuildBoss(w http.ResponseWriter, _ *http.Request) {
	rules := &s.catalog.GuildBoss
	now := s.now().Unix()
	week := rules.Week(now)
	reply := adminGuildBossReply{ServerTime: now, Week: week, Boss: rules.BossFor(week).Unit.ID}
	s.guilds.ViewBoss(func(_ *guild.State, boss *guild.BossWeeks) {
		reply.Guilds = boss.Standings(week, s.bossBar())
		reply.Players = boss.Players(week)
		reply.Records = boss.PlayerRecords(week)
	})
	writeJSON(w, http.StatusOK, reply)
}
