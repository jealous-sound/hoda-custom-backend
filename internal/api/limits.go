package api

import (
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/ratelimit"
)

type Limits struct {
	AccountsPerAddress     ratelimit.Rule
	AccountsPerAllocation  ratelimit.Rule
	AccountsTotal          ratelimit.Rule
	SessionsPerAddress     ratelimit.Rule
	RequestsPerPlayer      ratelimit.Rule
	BattleStartsPerPlayer  ratelimit.Rule
	ChatPerPlayer          ratelimit.Rule
	WorldChatPerPlayer     ratelimit.Rule
	ReportsPerPlayer       ratelimit.Rule
	AdminGuessesPerAddress ratelimit.Rule
	SignInsPerAddress      ratelimit.Rule
	SignInsPerAllocation   ratelimit.Rule
	SignInsPerLogin        ratelimit.Rule
	SignInsTotal           ratelimit.Rule
	PasswordsPerPlayer     ratelimit.Rule
}

func DefaultLimits() Limits {
	return Limits{
		AccountsPerAddress:     ratelimit.Rule{Burst: 10, Every: 6 * time.Minute},
		AccountsPerAllocation:  ratelimit.Rule{Burst: 10, Every: 6 * time.Minute},
		AccountsTotal:          ratelimit.Rule{Burst: 120, Every: 10 * time.Second},
		SessionsPerAddress:     ratelimit.Rule{Burst: 30, Every: 10 * time.Second},
		RequestsPerPlayer:      ratelimit.Rule{Burst: 60, Every: 100 * time.Millisecond},
		BattleStartsPerPlayer:  ratelimit.Rule{Burst: 30, Every: 10 * time.Second},
		ChatPerPlayer:          ratelimit.Rule{Burst: 5, Every: 3 * time.Second},
		WorldChatPerPlayer:     ratelimit.Rule{Burst: 3, Every: 5 * time.Second},
		ReportsPerPlayer:       ratelimit.Rule{Burst: 5, Every: 12 * time.Minute},
		AdminGuessesPerAddress: ratelimit.Rule{Burst: 10, Every: 30 * time.Second},
		SignInsPerAddress:      ratelimit.Rule{Burst: 10, Every: 30 * time.Second},
		SignInsPerAllocation:   ratelimit.Rule{Burst: 10, Every: 30 * time.Second},
		SignInsPerLogin:        ratelimit.Rule{Burst: 10, Every: time.Minute},
		SignInsTotal:           ratelimit.Rule{Burst: 60, Every: time.Second},
		PasswordsPerPlayer:     ratelimit.Rule{Burst: 10, Every: 30 * time.Second},
	}
}

type limiters struct {
	accountsByAddress     *ratelimit.Limiter
	accountsByAllocation  *ratelimit.Limiter
	accountsTotal         *ratelimit.Limiter
	sessionsByAddress     *ratelimit.Limiter
	requestsByPlayer      *ratelimit.Limiter
	battleStartsByPlayer  *ratelimit.Limiter
	chatByPlayer          *ratelimit.Limiter
	worldChatByPlayer     *ratelimit.Limiter
	reportsByPlayer       *ratelimit.Limiter
	adminGuessesByAddress *ratelimit.Limiter
	signInsByAddress      *ratelimit.Limiter
	signInsByAllocation   *ratelimit.Limiter
	signInsByLogin        *ratelimit.Limiter
	signInsTotal          *ratelimit.Limiter
	passwordsByPlayer     *ratelimit.Limiter
}

func newLimiters(limits Limits, now func() time.Time) limiters {
	return limiters{
		accountsByAddress:     ratelimit.New(limits.AccountsPerAddress, now),
		accountsByAllocation:  ratelimit.New(limits.AccountsPerAllocation, now),
		accountsTotal:         ratelimit.New(limits.AccountsTotal, now),
		sessionsByAddress:     ratelimit.New(limits.SessionsPerAddress, now),
		requestsByPlayer:      ratelimit.New(limits.RequestsPerPlayer, now),
		battleStartsByPlayer:  ratelimit.New(limits.BattleStartsPerPlayer, now),
		chatByPlayer:          ratelimit.New(limits.ChatPerPlayer, now),
		worldChatByPlayer:     ratelimit.New(limits.WorldChatPerPlayer, now),
		reportsByPlayer:       ratelimit.New(limits.ReportsPerPlayer, now),
		adminGuessesByAddress: ratelimit.New(limits.AdminGuessesPerAddress, now),
		signInsByAddress:      ratelimit.New(limits.SignInsPerAddress, now),
		signInsByAllocation:   ratelimit.New(limits.SignInsPerAllocation, now),
		signInsByLogin:        ratelimit.New(limits.SignInsPerLogin, now),
		signInsTotal:          ratelimit.New(limits.SignInsTotal, now),
		passwordsByPlayer:     ratelimit.New(limits.PasswordsPerPlayer, now),
	}
}

const passwordWorkRetry = time.Second

func writeRetryable(w http.ResponseWriter, status int, reason string, retry time.Duration) {
	seconds := strconv.Itoa(max(int(math.Ceil(retry.Seconds())), 1))
	w.Header().Set("Retry-After", seconds)
	writeError(w, status, reason+", try again in "+seconds+"s")
}

func writeLimited(w http.ResponseWriter, retry time.Duration) {
	writeRetryable(w, http.StatusTooManyRequests, "too many requests", retry)
}

func writePasswordWorkBusy(w http.ResponseWriter) {
	writeRetryable(w, http.StatusServiceUnavailable, "the server is checking too many passwords", passwordWorkRetry)
}

func (s *Server) allow(w http.ResponseWriter, limiter *ratelimit.Limiter, key string) bool {
	allowed, retry := limiter.Allow(key)
	if !allowed {
		writeLimited(w, retry)
	}
	return allowed
}
