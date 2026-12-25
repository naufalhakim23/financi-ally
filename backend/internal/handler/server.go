// Package handler implements the oapi-codegen-generated StrictServerInterface
// and hosts the auth middleware. M1: /healthz + the full /auth surface.
package handler

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/naufalhakim23/financi-ally/backend/api"
	"github.com/naufalhakim23/financi-ally/backend/internal/auth"
	"github.com/naufalhakim23/financi-ally/backend/internal/db"
	"github.com/naufalhakim23/financi-ally/backend/internal/finance"
	"github.com/naufalhakim23/financi-ally/backend/internal/fx"
	"github.com/naufalhakim23/financi-ally/backend/internal/holdings"
)

// ServerImpl implements api.StrictServerInterface.
type ServerImpl struct {
	db    *db.Pool
	svc   *auth.Service
	fxSvc *fx.Service
	fin   *finance.Repo
	hold  *holdings.Repo

	// Manual refreshes hit free upstreams (Frankfurter, Yahoo, CoinGecko) on
	// behalf of every user, so they share one per-server cooldown; the hourly
	// job in main keeps data current regardless.
	fxCooldown, priceCooldown cooldown
}

// NewServerImpl wires the handler with its dependencies.
func NewServerImpl(pool *db.Pool, svc *auth.Service, fxSvc *fx.Service) *ServerImpl {
	return &ServerImpl{db: pool, svc: svc, fxSvc: fxSvc, fin: finance.NewRepo(pool.Pool), hold: holdings.NewRepo(pool.Pool, holdings.NewSources()),
		fxCooldown: cooldown{every: 5 * time.Minute}, priceCooldown: cooldown{every: 5 * time.Minute}}
}

// Compile-time interface satisfaction; breaks at build if the generated
// strict interface drifts from our impl.
var _ api.StrictServerInterface = (*ServerImpl)(nil)

// GetHealthz is the liveness + DB-connectivity probe.
// 200 {"status":"ok","db":"up"} when Postgres answers; 503 {"db":"down"} when not.
func (s *ServerImpl) GetHealthz(ctx context.Context, _ api.GetHealthzRequestObject) (api.GetHealthzResponseObject, error) {
	status := api.Up
	if err := s.db.Ping(ctx); err != nil {
		status = api.Down
	}
	body := api.HealthStatus{Status: "ok", Db: status}
	if status == api.Down {
		return api.GetHealthz503JSONResponse(body), nil
	}
	return api.GetHealthz200JSONResponse(body), nil
}

// Register creates a credential account and starts a session.
func (s *ServerImpl) Register(ctx context.Context, req api.RegisterRequestObject) (api.RegisterResponseObject, error) {
	baseCur := ""
	if req.Body != nil && req.Body.BaseCurrency != nil {
		baseCur = *req.Body.BaseCurrency
	}
	sess, err := s.svc.Register(ctx, string(req.Body.Email), req.Body.Password, baseCur)
	switch {
	case errors.Is(err, auth.ErrInvalidInput):
		return api.Register400JSONResponse(api.Error{Code: "invalid_input", Message: "email and a password of at least 8 characters are required"}), nil
	case errors.Is(err, auth.ErrEmailExists):
		return api.Register409JSONResponse(api.Error{Code: "email_exists", Message: "email already registered"}), nil
	case err != nil:
		return nil, err
	}
	resp, err := toAPIAuth(sess)
	if err != nil {
		return nil, err
	}
	return api.Register200JSONResponse(resp), nil
}

// Login exchanges credentials for a session.
func (s *ServerImpl) Login(ctx context.Context, req api.LoginRequestObject) (api.LoginResponseObject, error) {
	sess, err := s.svc.Login(ctx, string(req.Body.Email), req.Body.Password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		return api.Login401JSONResponse(api.Error{Code: "invalid_credentials", Message: "invalid credentials"}), nil
	}
	if err != nil {
		return nil, err
	}
	resp, err := toAPIAuth(sess)
	if err != nil {
		return nil, err
	}
	return api.Login200JSONResponse(resp), nil
}

// Refresh rotates a refresh token into a new session.
func (s *ServerImpl) Refresh(ctx context.Context, req api.RefreshRequestObject) (api.RefreshResponseObject, error) {
	// refresh_token is optional in the contract: a browser posts `{}` and
	// presents the token via the fa_refresh cookie, which WebCookieAuth folds
	// into Body before this runs. Nothing at all is simply an invalid token.
	token := refreshTokenOf(req.Body)
	if token == "" {
		return api.Refresh401JSONResponse(api.Error{Code: "invalid_token", Message: "refresh token invalid, expired, or already used"}), nil
	}
	sess, err := s.svc.Refresh(ctx, token)
	if errors.Is(err, auth.ErrInvalidToken) {
		return api.Refresh401JSONResponse(api.Error{Code: "invalid_token", Message: "refresh token invalid, expired, or already used"}), nil
	}
	if err != nil {
		return nil, err
	}
	resp, err := toAPIAuth(sess)
	if err != nil {
		return nil, err
	}
	return api.Refresh200JSONResponse(resp), nil
}

// GoogleAuth exchanges a Google authorization code for a session.
func (s *ServerImpl) GoogleAuth(ctx context.Context, req api.GoogleAuthRequestObject) (api.GoogleAuthResponseObject, error) {
	sess, err := s.svc.GoogleLogin(ctx, req.Body.Code, req.Body.RedirectUri)
	switch {
	case errors.Is(err, auth.ErrGoogleDisabled):
		return api.GoogleAuth503JSONResponse(api.Error{Code: "google_disabled", Message: "google oauth is not configured on the server"}), nil
	case errors.Is(err, auth.ErrOAuthUnverifiedEmail), errors.Is(err, auth.ErrInvalidToken):
		return api.GoogleAuth401JSONResponse(api.Error{Code: "google_rejected", Message: "google rejected the code or email is unverified"}), nil
	case err != nil:
		return nil, err
	}
	resp, err := toAPIAuth(sess)
	if err != nil {
		return nil, err
	}
	return api.GoogleAuth200JSONResponse(resp), nil
}

// ForgotPassword emails a reset code. Always 204: a 404 for an unregistered
// address would let anyone probe which emails have accounts.
func (s *ServerImpl) ForgotPassword(ctx context.Context, req api.ForgotPasswordRequestObject) (api.ForgotPasswordResponseObject, error) {
	err := s.svc.RequestPasswordReset(ctx, string(req.Body.Email))
	if errors.Is(err, auth.ErrInvalidInput) {
		return api.ForgotPassword400JSONResponse(api.Error{Code: "invalid_input", Message: "a valid email address is required"}), nil
	}
	if err != nil {
		return nil, err
	}
	return api.ForgotPassword204Response{}, nil
}

// ResetPassword sets a new password from an emailed code and signs the caller
// in. Wrong / expired / exhausted codes are one indistinguishable 401.
func (s *ServerImpl) ResetPassword(ctx context.Context, req api.ResetPasswordRequestObject) (api.ResetPasswordResponseObject, error) {
	sess, err := s.svc.ResetPassword(ctx, string(req.Body.Email), req.Body.Code, req.Body.Password)
	switch {
	case errors.Is(err, auth.ErrInvalidInput):
		return api.ResetPassword400JSONResponse(api.Error{Code: "invalid_input", Message: "a password of at least 8 characters is required"}), nil
	case errors.Is(err, auth.ErrInvalidResetCode):
		return api.ResetPassword401JSONResponse(api.Error{Code: "invalid_code", Message: "that code is wrong, expired, or already used"}), nil
	case err != nil:
		return nil, err
	}
	resp, err := toAPIAuth(sess)
	if err != nil {
		return nil, err
	}
	return api.ResetPassword200JSONResponse(resp), nil
}

// VerifyEmail redeems the sign-up code for the signed-in user.
func (s *ServerImpl) VerifyEmail(ctx context.Context, req api.VerifyEmailRequestObject) (api.VerifyEmailResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	switch err := s.svc.VerifyEmail(ctx, uid, req.Body.Code); {
	case errors.Is(err, auth.ErrInvalidResetCode):
		return api.VerifyEmail400JSONResponse(api.Error{Code: "invalid_code", Message: "that code is wrong, expired, or already used"}), nil
	case err != nil:
		return nil, err
	}
	return api.VerifyEmail204Response{}, nil
}

// ResendVerification emails a fresh sign-up code.
func (s *ServerImpl) ResendVerification(ctx context.Context, _ api.ResendVerificationRequestObject) (api.ResendVerificationResponseObject, error) {
	uid, err := userID(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.svc.ResendVerification(ctx, uid); err != nil {
		return nil, err
	}
	return api.ResendVerification204Response{}, nil
}

// GetMe returns the authenticated user. The middleware guarantees a principal
// is present; a missing user row (deleted mid-session) still maps to 401.
func (s *ServerImpl) GetMe(ctx context.Context, _ api.GetMeRequestObject) (api.GetMeResponseObject, error) {
	p, ok := PrincipalFrom(ctx)
	if !ok {
		return api.GetMe401JSONResponse(api.Error{Code: "unauthenticated", Message: "missing or invalid token"}), nil
	}
	user, err := s.svc.Me(ctx, p.UserID)
	if errors.Is(err, auth.ErrUserNotFound) {
		return api.GetMe401JSONResponse(api.Error{Code: "unauthenticated", Message: "user no longer exists"}), nil
	}
	if err != nil {
		return nil, err
	}
	u, err := toAPIUser(user)
	if err != nil {
		return nil, err
	}
	return api.GetMe200JSONResponse(u), nil
}

// Logout revokes the presented refresh token. Idempotent: an unknown or
// already-revoked token still returns 204.
func (s *ServerImpl) Logout(ctx context.Context, req api.LogoutRequestObject) (api.LogoutResponseObject, error) {
	p, ok := PrincipalFrom(ctx)
	if !ok {
		return api.Logout401JSONResponse(api.Error{Code: "unauthenticated", Message: "missing or invalid token"}), nil
	}
	// No token presented (a browser whose cookie already expired) still logs
	// out: revoking nothing is the same 204 as revoking an unknown token.
	if err := s.svc.Logout(ctx, p.UserID, refreshTokenOf(req.Body)); err != nil {
		return nil, err
	}
	return api.Logout204Response{}, nil
}

// toAPIUser maps a domain user to the API model, parsing the uuid.
func toAPIUser(u *auth.User) (api.User, error) {
	id, err := uuid.Parse(u.ID)
	if err != nil {
		return api.User{}, err
	}
	return api.User{
		Id:            id,
		Email:         openapi_types.Email(u.Email),
		EmailVerified: u.EmailVerified,
		BaseCurrency:  u.BaseCurrency,
		CreatedAt:     u.CreatedAt,
	}, nil
}

// toAPIAuth maps a domain session to the API auth response.
func toAPIAuth(sess *auth.Session) (api.AuthResponse, error) {
	u, err := toAPIUser(sess.User)
	if err != nil {
		return api.AuthResponse{}, err
	}
	return api.AuthResponse{
		AccessToken:  sess.AccessToken,
		RefreshToken: sess.RefreshToken,
		User:         u,
	}, nil
}

// --- fx handlers -------------------------------------------------------

// ListFxRates returns available FX rates for the latest loaded day.
func (s *ServerImpl) ListFxRates(ctx context.Context, _ api.ListFxRatesRequestObject) (api.ListFxRatesResponseObject, error) {
	p, ok := PrincipalFrom(ctx)
	if !ok {
		return api.ListFxRates401JSONResponse(api.Error{Code: "unauthenticated", Message: "missing or invalid token"}), nil
	}
	_ = p
	bases, err := s.fxSvc.BaseCurrencies(ctx)
	if err != nil {
		return nil, err
	}
	rates := make([]api.FxRate, 0)
	var latestDay time.Time
	for _, base := range bases {
		day, err := s.fxSvc.LatestDay(ctx, base)
		if err != nil {
			return nil, err
		}
		if day.After(latestDay) {
			latestDay = day
		}
	}
	if !latestDay.IsZero() {
		for _, base := range bases {
			dayRates, err := s.fxSvc.DayRates(ctx, base, latestDay)
			if err != nil {
				return nil, err
			}
			for _, r := range dayRates {
				rates = append(rates, api.FxRate{
					Base:   r.Base,
					Quote:  r.Quote,
					Day:    openapi_types.Date{Time: r.Day},
					Rate:   r.Rate,
					Source: r.Source,
				})
			}
		}
	}
	// as_of is the day the rates are from, not today: the UI shows it as the
	// staleness of every converted figure.
	asOf := latestDay
	if asOf.IsZero() {
		asOf = time.Now()
	}
	return api.ListFxRates200JSONResponse(api.FxRateList{Rates: rates, AsOf: openapi_types.Date{Time: asOf}}), nil
}

// RefreshFxRates triggers a manual FX rate refresh.
func (s *ServerImpl) RefreshFxRates(ctx context.Context, _ api.RefreshFxRatesRequestObject) (api.RefreshFxRatesResponseObject, error) {
	p, ok := PrincipalFrom(ctx)
	if !ok {
		return api.RefreshFxRates401JSONResponse(api.Error{Code: "unauthenticated", Message: "missing or invalid token"}), nil
	}
	_ = p
	if !s.fxCooldown.take() {
		return api.RefreshFxRates429JSONResponse(api.Error{Code: "rate_limited", Message: "rates were refreshed in the last 5 minutes"}), nil
	}
	if err := s.fxSvc.RefreshDaily(ctx, []string{"EUR", "USD", "IDR"}); err != nil {
		return nil, err
	}
	return api.RefreshFxRates200JSONResponse(api.FxRefreshResult{Count: 1}), nil
}

// GetFxRate returns the most recent rate for a currency pair.
func (s *ServerImpl) GetFxRate(ctx context.Context, req api.GetFxRateRequestObject) (api.GetFxRateResponseObject, error) {
	p, ok := PrincipalFrom(ctx)
	if !ok {
		return api.GetFxRate401JSONResponse(api.Error{Code: "unauthenticated", Message: "missing or invalid token"}), nil
	}
	_ = p
	asOf := time.Now()
	if req.Params.AsOf != nil {
		asOf = req.Params.AsOf.Time
	}
	rate, err := s.fxSvc.AtOrBefore(ctx, req.Base, req.Quote, asOf)
	if err != nil || rate == nil {
		return api.GetFxRate404JSONResponse(api.Error{Code: "not_found", Message: "no rate available for this pair"}), nil
	}
	return api.GetFxRate200JSONResponse(api.FxRate{
		Base:   rate.Base,
		Quote:  rate.Quote,
		Day:    openapi_types.Date{Time: rate.Day},
		Rate:   rate.Rate,
		Source: rate.Source,
	}), nil
}
