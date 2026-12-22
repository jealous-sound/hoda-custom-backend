package api

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jealous-sound/hoda-custom-backend/internal/account"
	"github.com/jealous-sound/hoda-custom-backend/internal/ratelimit"
)

func from(address string) map[string]string {
	return map[string]string{cloudflareClientHeader: address}
}

func TestAddressLimitsKeyOnTheSubscriberNotTheFullAddress(t *testing.T) {
	for address, want := range map[string]string{
		"2001:db8:1:2:aaaa:bbbb:cccc:dddd": "2001:db8:1:2::/64",
		"2001:db8:1:2::1":                  "2001:db8:1:2::/64",
		"fe80::1%eth0":                     "fe80::/64",
		"::ffff:198.51.100.7":              "198.51.100.7",
		"198.51.100.7":                     "198.51.100.7",
		"not an address":                   "not an address",
	} {
		if got := subscriberOf(address); got != want {
			t.Errorf("subscriberOf(%q) = %q, want %q", address, got, want)
		}
	}
}

func TestRotatingIPv6LowBitsDoesNotEscapeAddressLimits(t *testing.T) {
	h := newHarnessWith(t, Config{
		TrustCloudflareHeader: true, Limits: Limits{AccountsPerAddress: ratelimit.Rule{Burst: 2, Every: time.Hour}},
	})
	create := func(address string) (*http.Response, string) {
		return h.doFrom("POST", "/v1/players", "", "", from(address))
	}
	for _, address := range []string{"2001:db8:1:2::1", "2001:db8:1:2:aaaa:bbbb:cccc:dddd"} {
		response, body := create(address)
		expectStatus(t, response, body, http.StatusCreated)
	}
	for i := range 20 {
		response, body := create(fmt.Sprintf("2001:db8:1:2::%x", 0x100+i))
		expectTooMany(t, response, body)
	}
	response, body := create("2001:db8:1:3::1")
	expectStatus(t, response, body, http.StatusCreated)
	for range 2 {
		response, body := create("198.51.100.7")
		expectStatus(t, response, body, http.StatusCreated)
	}
	response, body = create("::ffff:198.51.100.7")
	expectTooMany(t, response, body)
}

func TestWrongAdminGuessesNeverLockOutTheRightToken(t *testing.T) {
	h := newHarnessWith(t, Config{
		TrustCloudflareHeader: true, AdminToken: testAdminToken,
		Limits: Limits{AdminGuessesPerAddress: ratelimit.Rule{Burst: 2, Every: time.Hour}},
	})
	sharedEgress := from("34.82.10.10")
	for range 2 {
		response, body := h.doFrom("GET", adminOverviewPath, "wrong", "", sharedEgress)
		expectStatus(t, response, body, http.StatusUnauthorized)
	}
	response, body := h.doFrom("GET", adminOverviewPath, "wrong", "", sharedEgress)
	expectTooMany(t, response, body)
	for range 3 {
		response, body = h.doFrom("GET", adminOverviewPath, testAdminToken, "", sharedEgress)
		expectStatus(t, response, body, http.StatusOK)
	}
	response, body = h.doFrom("GET", adminOverviewPath, "wrong again", "", sharedEgress)
	expectTooMany(t, response, body)
}

func (h *harness) signInFrom(login, password, address string) (*http.Response, string) {
	h.t.Helper()
	return h.doFrom("POST", "/v1/logins", "", credentialsBody(login, password), from(address))
}

func TestStrangersGuessingALoginDoNotLockItsOwnerOut(t *testing.T) {
	h := newHarnessWith(t, Config{
		TrustCloudflareHeader: true, Limits: Limits{SignInsPerLogin: ratelimit.Rule{Burst: 2, Every: time.Hour}},
	})
	home := h.registeredDevice("Hawke")
	for i := range 2 {
		response, body := h.signInFrom("hawke", anotherPassword, fmt.Sprintf("203.0.113.%d", i+1))
		expectRefusal(t, response, body, http.StatusUnauthorized, accountCodeWrongCredentials)
	}
	response, body := h.signInFrom("Hawke", hawkePassword, "192.0.2.50")
	expectTooMany(t, response, body)
	h.signedInDevice("Hawke", hawkePassword)

	request, _ := json.Marshal(sessionRequest{PlayerID: home.player, Secret: home.secret})
	response, body = h.doFrom("POST", "/v1/sessions", "", string(request), from("2001:db8:cafe:1::10"))
	expectStatus(t, response, body, http.StatusOK)
	response, body = h.signInFrom("Hawke", hawkePassword, "2001:db8:cafe:1::99")
	expectStatus(t, response, body, http.StatusOK)

	change := `{"current_password":"` + hawkePassword + `","new_password":"` + anotherPassword +
		`","secret":"` + home.secret + `"}`
	response, body = h.account(home, "/password", change)
	expectStatus(t, response, body, http.StatusOK)
	response, body = h.signInFrom("Hawke", anotherPassword, "2001:db8:cafe:1::99")
	expectTooMany(t, response, body)
	h.signedInDevice("Hawke", anotherPassword)
}

func TestBusyPasswordWorkAsksTheClientToRetry(t *testing.T) {
	s := &Server{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for name, refuse := range map[string]func(http.ResponseWriter){
		"sign in":        func(w http.ResponseWriter) { s.refuseSignIn(w, account.ErrPasswordWorkBusy) },
		"account change": func(w http.ResponseWriter) { s.refuseAccountChange(w, "local", account.ErrPasswordWorkBusy) },
	} {
		recorder := httptest.NewRecorder()
		refuse(recorder)
		if recorder.Code != http.StatusServiceUnavailable || recorder.Header().Get("Retry-After") != "1" {
			t.Errorf("%s: %d with Retry-After %q, want 503 and 1", name, recorder.Code,
				recorder.Header().Get("Retry-After"))
		}
	}
}
