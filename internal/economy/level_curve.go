package economy

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	originalLevelCurve = 1

	releasedCurveSquare        = 5
	releasedCurveLinear        = 15
	releasedCurveLevelsPerRank = 10
	releasedCurveLastXP        = math.MaxInt32
)

func releasedCurveXPToReach(level int) int64 {
	finished := int64(max(level-1, 0))
	return releasedCurveSquare*finished*finished + releasedCurveLinear*finished
}

func releasedCurveLevel(xp int64) int {
	level := 1
	for releasedCurveXPToReach(level+1) <= xp {
		level++
	}
	return level
}

func xpAtSameProgress(released, releasedLow, releasedHigh, low, high int64) int64 {
	return low + (released-releasedLow)*(high-low)/(releasedHigh-releasedLow)
}

func xpFromReleasedCurve(rules *catalog.RenownRules, released int64) int64 {
	released = min(max(released, 0), releasedCurveLastXP)
	level := releasedCurveLevel(released)
	if level < catalog.MaxAccountLevel {
		return xpAtSameProgress(released, releasedCurveXPToReach(level), releasedCurveXPToReach(level+1),
			rules.Levels.XPToReach(level), rules.Levels.XPToReach(level+1))
	}
	rank := level / releasedCurveLevelsPerRank
	return xpAtSameProgress(released, releasedCurveXPToReach(rank*releasedCurveLevelsPerRank),
		releasedCurveXPToReach((rank+1)*releasedCurveLevelsPerRank), rules.XPToReachRank(rank),
		rules.XPToReachRank(rank+1))
}

func onOriginalLevelCurve(levels catalog.AccountLevels, raw json.RawMessage) (bool, error) {
	var stored struct {
		Account struct {
			LevelCurve    int     `json:"level_curve"`
			Level         float64 `json:"level"`
			ExperienceMax float64 `json:"experience_max"`
		} `json:"account"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return false, fmt.Errorf("read level curve: %w", err)
	}
	boundsOnOriginalCurve := int64(stored.Account.ExperienceMax) >= levels.XPToReach(int(stored.Account.Level)+1)
	return stored.Account.LevelCurve >= originalLevelCurve && boundsOnOriginalCurve, nil
}

func moveToOriginalLevelCurve(c *catalog.Catalog, raw json.RawMessage) (json.RawMessage, error) {
	doc, err := parseDocument(raw)
	if err != nil {
		return nil, err
	}
	a, err := loadAccount(doc, c)
	if err != nil {
		return nil, err
	}
	a.Experience = xpFromReleasedCurve(&c.Renown, a.Experience)
	a.renown = loadRenown(&c.Renown, doc).withinRank(a.Experience)
	low, high := a.experienceBounds()
	a.doc.setInt("experience", a.Experience)
	a.doc.setInt("experience_min", low)
	a.doc.setInt("experience_max", high)
	a.doc.setInt(levelCurveField, originalLevelCurve)
	return doc.encode()
}

func MovePlayersToOriginalLevelCurve(store *profile.Store, c *catalog.Catalog) (moved int, err error) {
	players, err := store.Players()
	if err != nil {
		return 0, err
	}
	var failures []error
	for _, playerID := range players {
		_, err := store.AmendKeepingRevision(playerID, func(record *profile.Record) error {
			done, err := onOriginalLevelCurve(c.AccountLevels, record.Profile)
			if err != nil {
				return err
			}
			if done {
				return profile.ErrNoChange
			}
			next, err := moveToOriginalLevelCurve(c, record.Profile)
			if err != nil {
				return err
			}
			record.Profile = next
			return nil
		})
		switch {
		case err == nil:
			moved++
		case !errors.Is(err, profile.ErrNoChange):
			failures = append(failures, fmt.Errorf("player %s: %w", playerID, err))
		}
	}
	return moved, errors.Join(failures...)
}
