package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/github"
	"golang.org/x/oauth2/google"
	"golang.org/x/oauth2/microsoft"
)

// ErrOAuthUnknown: the provider isn't one we know, or it isn't configured.
var ErrOAuthUnknown = errors.New("oauth provider not configured")

// OAuthClient is one provider's id and secret, from config. Empty disables it.
type OAuthClient struct{ ID, Secret string }

// provider is one OAuth sign-in option. identify turns an access token into a
// stable provider user id plus an email the provider has verified, since we
// link accounts by email and an unverified one would let anyone claim yours.
type provider struct {
	conf     oauth2.Config
	identify func(ctx context.Context, c *http.Client) (uid, email string, err error)
}

// OAuth holds the configured sign-in providers. The browser flow (start,
// callback, state cookie) lives in handler/oauth.go; this only builds the
// authorize URL and redeems the code.
type OAuth struct {
	providers map[string]*provider
}

// NewOAuth builds the providers that have a client id and secret. redirectBase
// is the callback prefix as the browser sees it, e.g.
// https://example.com/api/auth/oauth; each provider calls back to
// redirectBase/<id>/callback, which is what to register with the provider.
//
// Not offered: Apple (needs the paid developer program and a form_post
// callback) and Facebook (no verified-email flag, so email linking is unsafe).
func NewOAuth(redirectBase string, google_, github_, microsoft_ OAuthClient) *OAuth {
	o := &OAuth{providers: map[string]*provider{}}
	add := func(id string, c OAuthClient, ep oauth2.Endpoint, scopes []string, identify func(context.Context, *http.Client) (string, string, error)) {
		if c.ID == "" || c.Secret == "" {
			return
		}
		o.providers[id] = &provider{
			conf: oauth2.Config{ClientID: c.ID, ClientSecret: c.Secret, Endpoint: ep, Scopes: scopes,
				RedirectURL: redirectBase + "/" + id + "/callback"},
			identify: identify,
		}
	}
	add("google", google_, google.Endpoint, []string{"openid", "email"}, identifyGoogle)
	add("github", github_, github.Endpoint, []string{"user:email"}, identifyGitHub)
	// "consumers" = personal Microsoft accounts only. Work/school tenants let an
	// admin set any email without proving it (the "nOAuth" hole), and we link
	// by email, so they stay out.
	add("microsoft", microsoft_, microsoft.AzureADEndpoint("consumers"), []string{"openid", "email", "profile"}, identifyMicrosoft)
	return o
}

// Providers lists the enabled provider ids, sorted.
func (o *OAuth) Providers() []string {
	ids := make([]string, 0, len(o.providers))
	for id := range o.providers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// AuthURL is where the browser goes to sign in with id.
func (o *OAuth) AuthURL(id, state string) (string, error) {
	p, ok := o.providers[id]
	if !ok {
		return "", ErrOAuthUnknown
	}
	return p.conf.AuthCodeURL(state), nil
}

// Exchange redeems the code and returns the provider's user id and verified email.
func (o *OAuth) Exchange(ctx context.Context, id, code string) (uid, email string, err error) {
	p, ok := o.providers[id]
	if !ok {
		return "", "", ErrOAuthUnknown
	}
	// Bound the round-trips so a slow provider can't hold the request open.
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tok, err := p.conf.Exchange(ctx, code)
	if err != nil {
		return "", "", fmt.Errorf("%s code exchange: %w", id, err)
	}
	return p.identify(ctx, p.conf.Client(ctx, tok))
}

// getJSON GETs url with the provider's authed client and decodes into v.
func getJSON(ctx context.Context, c *http.Client, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("GET %s: %d %s", url, resp.StatusCode, body)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

// Userinfo URLs are variables so the test can point them at a fake server.
var (
	googleUserInfoURL    = "https://www.googleapis.com/oauth2/v2/userinfo"
	githubAPIURL         = "https://api.github.com"
	microsoftUserInfoURL = "https://graph.microsoft.com/oidc/userinfo"
)

func identifyGoogle(ctx context.Context, c *http.Client) (string, string, error) {
	var u struct {
		ID       string `json:"id"`
		Email    string `json:"email"`
		Verified bool   `json:"verified_email"`
	}
	if err := getJSON(ctx, c, googleUserInfoURL, &u); err != nil {
		return "", "", err
	}
	return checked(u.ID, u.Email, u.Verified)
}

// GitHub's profile email is optional and unverified; /user/emails says which
// address is primary and verified.
func identifyGitHub(ctx context.Context, c *http.Client) (string, string, error) {
	var u struct {
		ID int64 `json:"id"`
	}
	if err := getJSON(ctx, c, githubAPIURL+"/user", &u); err != nil {
		return "", "", err
	}
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := getJSON(ctx, c, githubAPIURL+"/user/emails", &emails); err != nil {
		return "", "", err
	}
	for _, e := range emails {
		if e.Primary {
			return checked(strconv.FormatInt(u.ID, 10), e.Email, e.Verified)
		}
	}
	return "", "", ErrOAuthUnverifiedEmail
}

// A personal Microsoft account's sign-in email was verified when the account
// was made, so the email claim is trusted here (see the "consumers" note).
func identifyMicrosoft(ctx context.Context, c *http.Client) (string, string, error) {
	var u struct {
		Sub   string `json:"sub"`
		Email string `json:"email"`
	}
	if err := getJSON(ctx, c, microsoftUserInfoURL, &u); err != nil {
		return "", "", err
	}
	return checked(u.Sub, u.Email, true)
}

func checked(uid, email string, verified bool) (string, string, error) {
	switch {
	case uid == "" || uid == "0" || email == "":
		return "", "", errors.New("oauth identity missing id or email")
	case !verified:
		return "", "", ErrOAuthUnverifiedEmail
	}
	return uid, email, nil
}
