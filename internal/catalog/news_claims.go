package catalog

import (
	"fmt"
	"time"
)

const (
	NewsClaimsFile      = "news_claims.json"
	supportedNewsClaims = 1
)

type NewsClaim struct {
	ID       string    `json:"id"`
	StartsAt int64     `json:"starts_at"`
	EndsAt   int64     `json:"ends_at"`
	Reward   PvpReward `json:"reward"`
}

func (n NewsClaim) OpenAt(now time.Time) bool {
	at := now.Unix()
	return at >= n.StartsAt && at < n.EndsAt
}

func (c *Catalog) NewsClaim(id string) (NewsClaim, bool) {
	for _, claim := range c.NewsClaims {
		if claim.ID == id {
			return claim, true
		}
	}
	return NewsClaim{}, false
}

func (c *Catalog) loadNewsClaims(read func(name string) ([]byte, error)) error {
	var raw struct {
		Version int         `json:"version"`
		Claims  []NewsClaim `json:"claims"`
	}
	if err := decodeFile(read, NewsClaimsFile, &raw); err != nil {
		return err
	}
	if raw.Version != supportedNewsClaims {
		return fmt.Errorf("%s version %d, want %d", NewsClaimsFile, raw.Version, supportedNewsClaims)
	}
	seen := map[string]bool{}
	for _, claim := range raw.Claims {
		if claim.ID == "" || seen[claim.ID] {
			return fmt.Errorf("%s needs a distinct id for claim %q", NewsClaimsFile, claim.ID)
		}
		seen[claim.ID] = true
		if claim.StartsAt <= 0 || claim.EndsAt <= claim.StartsAt {
			return fmt.Errorf("%s claim %s ends before it starts", NewsClaimsFile, claim.ID)
		}
		if err := c.checkNewsClaimReward(claim); err != nil {
			return err
		}
	}
	c.NewsClaims = raw.Claims
	return nil
}

func (c *Catalog) checkNewsClaimReward(claim NewsClaim) error {
	reward := claim.Reward
	gifts := len(reward.Prizes)
	for _, amount := range []int{reward.Gold, reward.Gems} {
		if amount < 0 {
			return fmt.Errorf("%s claim %s takes instead of giving", NewsClaimsFile, claim.ID)
		}
		if amount > 0 {
			gifts++
		}
	}
	if gifts != 1 {
		return fmt.Errorf("%s claim %s gives %d things, want 1 for its one row", NewsClaimsFile, claim.ID, gifts)
	}
	for _, prize := range reward.Prizes {
		if prize.Count <= 0 {
			return fmt.Errorf("%s claim %s gives %d of %s", NewsClaimsFile, claim.ID, prize.Count, prize.ID)
		}
		if err := c.CheckPrize(prize); err != nil {
			return fmt.Errorf("%s claim %s: %w", NewsClaimsFile, claim.ID, err)
		}
		if prize.Kind == PrizeVoucher && (prize.Index >= len(c.Vouchers) || c.Vouchers[prize.Index] != prize.ID) {
			return fmt.Errorf("%s claim %s: voucher %s is not at index %d", NewsClaimsFile, claim.ID, prize.ID, prize.Index)
		}
	}
	return nil
}
