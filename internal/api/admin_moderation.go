package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/jealous-sound/hoda-custom-backend/internal/catalog"
	"github.com/jealous-sound/hoda-custom-backend/internal/economy"
	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const (
	maxGrantBodyBytes = 8192
	grantBodyShape    = `body must be {"reason": "...", "gold": 0, "gems": 0, "prizes": [{"kind", "id", "index", "count"}]}`
)

type voidedEventReply struct {
	PlayerID string `json:"player_id"`
	economy.VoidedEvent
}

type grantRequest struct {
	Reason string `json:"reason"`
	catalog.PvpReward
}

type grantReply struct {
	PlayerID string          `json:"player_id"`
	Gold     int64           `json:"gold"`
	Gems     int64           `json:"gems"`
	Granted  economy.Granted `json:"granted"`
}

func (s *Server) adminVoidEvent(w http.ResponseWriter, r *http.Request) {
	playerID := r.PathValue("player")
	cycle, err := strconv.ParseInt(r.PathValue("cycle"), 10, 64)
	if err != nil || cycle < 0 {
		writeError(w, http.StatusBadRequest, "the event cycle must be a whole number")
		return
	}
	var voided economy.VoidedEvent
	_, err = s.profiles.AmendKeepingRevision(playerID, func(record *profile.Record) error {
		var voidErr error
		voided, voidErr = economy.VoidEventResult(&s.catalog.Pvp, &record.Server, cycle, s.now())
		return voidErr
	})
	if s.moderationFailed(w, "void an event result", playerID, err) {
		return
	}
	s.log.Info("operator voided an event result", "player", playerID, "cycle", cycle, "banners", voided.Banners,
		"was_claimed", voided.WasClaimed, "running", voided.Running)
	writeJSON(w, http.StatusOK, voidedEventReply{PlayerID: playerID, VoidedEvent: voided})
}

func (s *Server) adminGrant(w http.ResponseWriter, r *http.Request) {
	playerID := r.PathValue("player")
	var request grantRequest
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxGrantBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, grantBodyShape)
		return
	}
	if strings.TrimSpace(request.Reason) == "" {
		writeError(w, http.StatusBadRequest, "a grant needs a reason")
		return
	}
	if request.Gold == 0 && request.Gems == 0 && len(request.Prizes) == 0 {
		writeError(w, http.StatusBadRequest, "a grant needs gold, gems or prizes")
		return
	}
	var result economy.BattleResult
	_, err := s.profiles.AmendKeepingRevision(playerID, func(record *profile.Record) error {
		next, granted, grantErr := economy.GrantReward(s.catalog, record.Profile, &record.Server, request.PvpReward,
			s.now())
		if grantErr != nil {
			return grantErr
		}
		record.Profile, result = next, granted
		return nil
	})
	if s.moderationFailed(w, "grant a reward", playerID, err) {
		return
	}
	heroes := make([]string, len(result.Granted.Heroes))
	for i, hero := range result.Granted.Heroes {
		heroes[i] = hero.ID
	}
	s.log.Info("operator granted a reward", "player", playerID, "reason", request.Reason, "gold", result.Gold,
		"gems", result.Gems, "heroes", heroes, "gear", result.Granted.Gear, "tomes", result.Granted.Tomes,
		"vouchers", result.Granted.Vouchers)
	writeJSON(w, http.StatusOK, grantReply{
		PlayerID: playerID, Gold: result.Gold, Gems: result.Gems, Granted: result.Granted,
	})
}

func (s *Server) moderationFailed(w http.ResponseWriter, task, playerID string, err error) bool {
	var refusal *economy.Refusal
	var badRequest *economy.BadRequest
	switch {
	case err == nil:
		return false
	case errors.Is(err, profile.ErrNotFound), errors.Is(err, profile.ErrInvalidPlayerID):
		writeError(w, http.StatusNotFound, "no such player")
	case errors.As(err, &badRequest):
		writeError(w, http.StatusBadRequest, badRequest.Message)
	case errors.As(err, &refusal) && refusal.Code == economy.Unavailable:
		writeError(w, http.StatusNotFound, refusal.Message)
	case errors.As(err, &refusal):
		writeError(w, http.StatusUnprocessableEntity, refusal.Message)
	default:
		s.log.Error("admin "+task, "player", playerID, "error", err)
		writeError(w, http.StatusInternalServerError, "could not "+task)
	}
	return true
}
