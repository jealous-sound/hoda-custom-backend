package battle

type StarTier int

const (
	Unstarred StarTier = iota
	BronzeStars
	SilverStars
	GoldStars
)

const (
	bronzeCopiesPerStar = 1
	silverCopiesPerStar = 2
	goldCopiesPerStar   = 3
	StarsPerTier        = 5
	StarRankMax         = StarsPerTier * int(GoldStars)
	maxStarBonusLevels  = StarsPerTier * (bronzeCopiesPerStar + silverCopiesPerStar + goldCopiesPerStar)
)

var copiesPerStar = [...]int{
	Unstarred: 0, BronzeStars: bronzeCopiesPerStar, SilverStars: silverCopiesPerStar, GoldStars: goldCopiesPerStar,
}

func clampStarRank(rank int) int {
	return min(max(rank, 0), StarRankMax)
}

func StarTierOf(rank int) StarTier {
	return StarTier((clampStarRank(rank) + StarsPerTier - 1) / StarsPerTier)
}

func StarCopiesNeeded(rank int) int {
	if rank < 0 || rank >= StarRankMax {
		return 0
	}
	return copiesPerStar[StarTierOf(rank+1)]
}

func StarRankWithCopies(rank, copies int) int {
	rank = clampStarRank(rank)
	for rank < StarRankMax && copies >= StarCopiesNeeded(rank) {
		copies -= StarCopiesNeeded(rank)
		rank++
	}
	return rank
}

func StarBonusLevels(rank int) int {
	levels := 0
	for reached := 1; reached <= clampStarRank(rank); reached++ {
		levels += copiesPerStar[StarTierOf(reached)]
	}
	return levels
}
