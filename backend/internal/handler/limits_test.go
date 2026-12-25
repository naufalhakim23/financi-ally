package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/naufalhakim23/financi-ally/backend/internal/auth"
)

func TestRateLimit(t *testing.T) {
	h := RateLimit(2, time.Minute, "/auth/login")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	do := func(method, path, ip string) int {
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = ip + ":1234"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for i := 0; i < 2; i++ {
		if c := do("POST", "/auth/login", "1.1.1.1"); c != 200 {
			t.Fatalf("attempt %d: %d", i, c)
		}
	}
	if c := do("POST", "/auth/login", "1.1.1.1"); c != http.StatusTooManyRequests {
		t.Fatalf("third attempt: want 429, got %d", c)
	}
	if c := do("POST", "/auth/login", "2.2.2.2"); c != 200 {
		t.Fatalf("another IP is limited too: %d", c)
	}
	if c := do("POST", "/accounts", "1.1.1.1"); c != 200 {
		t.Fatalf("an unlisted path is limited: %d", c)
	}
}

func TestUnverifiedGate(t *testing.T) {
	j := auth.NewJWTService("test-secret", time.Minute)
	h := AuthInject(j)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	do := func(path string, verified bool) int {
		tok, _, _ := j.Issue("u", "e", verified)
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if c := do("/accounts", false); c != http.StatusForbidden {
		t.Fatalf("unverified /accounts: want 403, got %d", c)
	}
	if c := do("/auth/me", false); c != 200 {
		t.Fatalf("unverified /auth/me: want 200, got %d", c)
	}
	if c := do("/accounts", true); c != 200 {
		t.Fatalf("verified /accounts: want 200, got %d", c)
	}
}
