package handler

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/naufalhakim23/financi-ally/backend/internal/auth"
)

// The state cookie is what stops login CSRF, so a callback without the
// matching cookie must never reach the code exchange (svc is nil here: any
// call into it would panic the test).
func TestOAuthState(t *testing.T) {
	r := chi.NewRouter()
	oauth := auth.NewOAuth("https://app.test/api/auth/oauth", auth.OAuthClient{}, auth.OAuthClient{ID: "id", Secret: "s"}, auth.OAuthClient{})
	MountOAuth(r, nil, oauth, true, "/api/auth")

	do := func(path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	if loc := do("/auth/oauth/google/start").Header().Get("Location"); loc != "/login?oauth=failed" {
		t.Fatalf("unconfigured provider: %s", loc)
	}
	start := do("/auth/oauth/github/start")
	loc, _ := url.Parse(start.Header().Get("Location"))
	state := loc.Query().Get("state")
	cookies := start.Result().Cookies()
	if !strings.HasPrefix(loc.String(), "https://github.com/") || state == "" || len(cookies) != 1 ||
		cookies[0].Value != "github."+state || !cookies[0].HttpOnly || cookies[0].Path != "/api/auth/oauth" {
		t.Fatalf("start: %s %+v", loc, cookies)
	}

	for name, w := range map[string]*httptest.ResponseRecorder{
		"no cookie":      do("/auth/oauth/github/callback?code=c&state=" + state),
		"wrong state":    do("/auth/oauth/github/callback?code=c&state=nope", cookies[0]),
		"other provider": do("/auth/oauth/google/callback?code=c&state="+state, cookies[0]),
	} {
		if got := w.Header().Get("Location"); got != "/login?oauth=failed" {
			t.Errorf("%s: redirected to %s", name, got)
		}
	}
	if got := do("/auth/oauth/github/callback?error=access_denied&state="+state, cookies[0]).Header().Get("Location"); got != "/login?oauth=cancelled" {
		t.Errorf("denied: %s", got)
	}
}
