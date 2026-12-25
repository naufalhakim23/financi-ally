package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeGitHub plays GitHub's token endpoint and API. verified flips whether the
// primary email is verified.
func fakeGitHub(t *testing.T, verified *bool) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("code") != "good-code" {
			http.Error(w, `{"error":"bad_verification_code"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"access_token":"tok","token_type":"bearer"}`)
	})
	mux.HandleFunc("/user", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no token", http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"id":42}`)
	})
	mux.HandleFunc("/user/emails", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `[{"email":"other@example.com","primary":false,"verified":true},
			{"email":"Dev@Example.com","primary":true,"verified":%t}]`, *verified)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestOAuthGitHubLogin(t *testing.T) {
	svc, cleanup := newTestService(t)
	defer cleanup()
	ctx := context.Background()
	verified := true
	srv := fakeGitHub(t, &verified)
	old := githubAPIURL
	githubAPIURL = srv.URL
	defer func() { githubAPIURL = old }()

	o := NewOAuth("https://app.test/api/auth/oauth", OAuthClient{}, OAuthClient{"id", "secret"}, OAuthClient{})
	o.providers["github"].conf.Endpoint.TokenURL = srv.URL + "/token"
	svc.oauth = o

	if got := strings.Join(o.Providers(), ","); got != "github" {
		t.Fatalf("providers = %q, want only the configured one", got)
	}
	u, _ := o.AuthURL("github", "st")
	if !strings.Contains(u, "state=st") || !strings.Contains(u, "redirect_uri=https%3A%2F%2Fapp.test%2Fapi%2Fauth%2Foauth%2Fgithub%2Fcallback") {
		t.Fatalf("auth url: %s", u)
	}
	if _, err := svc.OAuthLogin(ctx, "google", "good-code"); !errors.Is(err, ErrOAuthUnknown) {
		t.Fatalf("unconfigured provider: %v", err)
	}
	if _, err := svc.OAuthLogin(ctx, "github", "bad-code"); err == nil {
		t.Fatal("a bad code signed in")
	}

	first, err := svc.OAuthLogin(ctx, "github", "good-code")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if first.User.Email != "dev@example.com" || !first.User.EmailVerified {
		t.Fatalf("user from the primary email, verified: %+v", first.User)
	}
	again, err := svc.OAuthLogin(ctx, "github", "good-code")
	if err != nil || again.User.ID != first.User.ID {
		t.Fatalf("second login should be the same user: %v", err)
	}

	verified = false
	if _, err := svc.OAuthLogin(ctx, "github", "good-code"); !errors.Is(err, ErrOAuthUnverifiedEmail) {
		t.Fatalf("unverified primary email: %v", err)
	}
}
