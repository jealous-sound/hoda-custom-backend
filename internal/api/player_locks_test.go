package api

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/profile"
)

const otherPlayersPatience = 5 * time.Second

func (h *harness) holdTransaction(playerID string) {
	h.t.Helper()
	held := make(chan struct{})
	letGo := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		h.profiles.Transact(playerID, func(*profile.Record) error {
			close(held)
			<-letGo
			return profile.ErrNoChange
		})
	}()
	var once sync.Once
	h.t.Cleanup(func() {
		once.Do(func() {
			close(letGo)
			<-finished
		})
	})
	<-held
}

func TestAPlayerStuckInATransactionHoldsUpNoOtherPlayersRequests(t *testing.T) {
	h := newHarness(t)
	victim := h.guildPlayer("victim", "Varric", 9, 12000)
	h.guildPlayer("stuck", "Hawke", 9, 12000)
	h.holdTransaction("stuck")
	client := &http.Client{Timeout: otherPlayersPatience}
	for _, call := range []struct {
		method, path, ifMatch, body string
		want                        int
	}{
		{"GET", "/v1/players/victim/profile", "", "", http.StatusOK},
		{"PUT", "/v1/players/victim/profile", "1", validProfile, http.StatusOK},
		{"POST", "/v1/players/victim/refills", "2", `{"request_id":"refill-energy-1","kind":"energy"}`, http.StatusOK},
		{"GET", "/v1/players/victim/pvp/ladder", "", "", http.StatusOK},
		{"GET", "/v1/players/victim/pvp/ladder/stuck", "", "", http.StatusNotFound},
		{"GET", "/v1/players/victim/guild", "", "", http.StatusOK},
	} {
		request, err := http.NewRequest(call.method, h.server.URL+call.path, strings.NewReader(call.body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer "+victim)
		if call.ifMatch != "" {
			request.Header.Set("If-Match", call.ifMatch)
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatalf("%s %s while another player's transaction is held: %v", call.method, call.path, err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != call.want {
			t.Fatalf("%s %s = %d %s, want %d", call.method, call.path, response.StatusCode, body, call.want)
		}
	}
}
