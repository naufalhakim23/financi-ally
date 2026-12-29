package handler

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/naufalhakim23/financi-ally/backend/internal/auth"
)

const oauthStateCookie = "fa_oauth_state"

// MountOAuth adds the browser sign-in flow for every configured provider:
//
//	GET /auth/oauth/{provider}/start     → 302 to the provider, state cookie set
//	GET /auth/oauth/{provider}/callback  → refresh cookie set, 302 to /app
//
// The state cookie is what stops login CSRF: a callback only completes in the
// browser that started it. It is SameSite=Lax, which a top-level redirect back
// from the provider still carries. Failures land on /login?oauth=<reason>.
func MountOAuth(r chi.Router, svc *auth.Service, oauth *auth.OAuth, secure bool, cookiePath string) {
	statePath := cookiePath + "/oauth"
	setState := func(w http.ResponseWriter, value string, maxAge int) {
		http.SetCookie(w, &http.Cookie{Name: oauthStateCookie, Value: value, Path: statePath,
			MaxAge: maxAge, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode})
	}

	r.Get("/auth/oauth/{provider}/start", func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		provider := chi.URLParam(r, "provider")
		state := base64.RawURLEncoding.EncodeToString(b)
		url, err := oauth.AuthURL(provider, state)
		if err != nil {
			http.Redirect(w, r, "/login?oauth=failed", http.StatusFound)
			return
		}
		// Bound to the provider, so a state from one can't finish another.
		setState(w, provider+"."+state, 600)
		http.Redirect(w, r, url, http.StatusFound)
	})

	r.Get("/auth/oauth/{provider}/callback", func(w http.ResponseWriter, r *http.Request) {
		fail := func(reason string) { http.Redirect(w, r, "/login?oauth="+reason, http.StatusFound) }
		provider, q := chi.URLParam(r, "provider"), r.URL.Query()
		c, err := r.Cookie(oauthStateCookie)
		setState(w, "", -1) // single use, whatever happens next
		want := provider + "." + q.Get("state")
		if err != nil || q.Get("state") == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(want)) != 1 {
			fail("failed")
			return
		}
		if q.Get("code") == "" { // the user said no, or the provider errored
			fail("cancelled")
			return
		}
		sess, err := svc.OAuthLogin(r.Context(), provider, q.Get("code"))
		switch {
		case errors.Is(err, auth.ErrOAuthUnverifiedEmail):
			fail("unverified")
			return
		case err != nil:
			slog.Warn("oauth login", "provider", provider, "err", err)
			fail("failed")
			return
		}
		setRefreshCookie(w, sess.RefreshToken, secure, cookiePath)
		http.Redirect(w, r, "/app", http.StatusFound)
	})
}
