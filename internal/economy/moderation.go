package economy

import (
	"encoding/json"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

type VoidedEvent struct {
	Cycle      int64 `json:"cycle"`
	Banners    int   `json:"banners"`
	WasClaimed bool  `json:"was_claimed"`
	Running    bool  `json:"running"`
}

func VoidEventResult(rules *catalog.PvpRules, server *profile.ServerState, cycle int64, now time.Time) (
	VoidedEvent, error,
) {
	running := now.Unix() / rules.Events.DurationSeconds
	settleFinishedEvents(server, running)
	if cycle == running {
		voided := VoidedEvent{Cycle: cycle, Banners: server.PvpEvent.Banners, Running: true}
		server.PvpEvent.Banners = 0
		return voided, nil
	}
	for i := range server.PvpResults {
		entry := &server.PvpResults[i]
		if entry.Cycle == cycle {
			voided := VoidedEvent{Cycle: cycle, Banners: entry.Banners, WasClaimed: entry.Claimed}
			entry.Banners, entry.Claimed = 0, true
			return voided, nil
		}
	}
	return VoidedEvent{}, refuse(Unavailable, "no result for event %d", cycle)
}

func GrantReward(c *catalog.Catalog, raw json.RawMessage, server *profile.ServerState, reward catalog.PvpReward,
	now time.Time, luck SeedSource,
) (json.RawMessage, BattleResult, error) {
	if reward.Gold < 0 || reward.Gems < 0 {
		return nil, BattleResult{}, &BadRequest{Message: "a grant cannot take gold or gems away"}
	}
	for _, prize := range reward.Prizes {
		if prize.Count <= 0 {
			return nil, BattleResult{}, &BadRequest{Message: "every granted prize needs a positive count"}
		}
		if err := c.CheckPrize(prize); err != nil {
			return nil, BattleResult{}, &BadRequest{Message: err.Error()}
		}
	}
	p, err := openPlayer(c, raw, server, now, luck)
	if err != nil {
		return nil, BattleResult{}, err
	}
	if rewardUnits(reward) > p.rosterRoom() {
		return nil, BattleResult{}, refuse(InventoryFull, "roster has no room for the granted heroes")
	}
	var result BattleResult
	if err := p.payPvpReward(reward, &result); err != nil {
		return nil, BattleResult{}, err
	}
	p.addGold(result.Gold)
	p.addGems(result.Gems)
	result.Granted = p.granted
	encoded, err := p.close()
	if err != nil {
		return nil, BattleResult{}, err
	}
	return encoded, result, nil
}
