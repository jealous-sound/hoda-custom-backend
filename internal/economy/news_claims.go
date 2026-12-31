package economy

import "slices"

const (
	newsClaimsSection = "news_claims"
	newsClaimed       = "claimed"
)

type NewsClaimRequest struct {
	Claim string `json:"claim"`
}

func (p *player) ClaimNews(request NewsClaimRequest) (BattleResult, error) {
	claim, known := p.catalog.NewsClaim(request.Claim)
	if !known || !claim.OpenAt(p.now) {
		return BattleResult{}, refuse(Unavailable, "news claim %q is not open", request.Claim)
	}
	tutorialDone, err := tutorialFinished(p.doc)
	if err != nil {
		return BattleResult{}, err
	}
	if !tutorialDone {
		return BattleResult{}, refuse(Unavailable, "news claims open after the tutorial")
	}
	section, err := p.doc.section(newsClaimsSection)
	if err != nil {
		return BattleResult{}, err
	}
	claimed, err := section.array(newsClaimed)
	if err != nil {
		return BattleResult{}, err
	}
	if slices.Contains(claimed, any(claim.ID)) {
		return BattleResult{}, refuse(AlreadyClaimed, "news claim %s was already claimed", claim.ID)
	}
	result := BattleResult{}
	if err := p.payPvpReward(claim.Reward, &result); err != nil {
		return BattleResult{}, err
	}
	p.addGold(result.Gold)
	p.addGems(result.Gems)
	section[newsClaimed] = append(claimed, claim.ID)
	result.Granted = p.granted
	return result, nil
}
