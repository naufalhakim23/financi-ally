package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/joho/godotenv"

	"github.com/naufalhakim23/financi-ally/backend/api"
	"github.com/naufalhakim23/financi-ally/backend/internal/auth"
	"github.com/naufalhakim23/financi-ally/backend/internal/config"
	"github.com/naufalhakim23/financi-ally/backend/internal/db"
	"github.com/naufalhakim23/financi-ally/backend/internal/fx"
	"github.com/naufalhakim23/financi-ally/backend/internal/handler"
	"github.com/naufalhakim23/financi-ally/backend/internal/holdings"
	"github.com/naufalhakim23/financi-ally/backend/internal/mail"
	"github.com/naufalhakim23/financi-ally/backend/internal/scan"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	if err := godotenv.Load(); err != nil {
		slog.Warn("no .env file found, using environment variables")
	}

	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load config", "err", err)
		os.Exit(1)
	}

	pool, err := db.New(&db.Config{
		URL:          cfg.Database.URL,
		MaxOpenConns: cfg.Database.MaxOpenConns,
		MaxIdleConns: cfg.Database.MaxIdleConns,
		ConnMaxIdle:  cfg.Database.ConnMaxIdle,
		ConnMaxLife:  cfg.Database.ConnMaxLife,
	})
	if err != nil {
		slog.Error("failed to connect to database", "err", err)
		os.Exit(1)
	}
	defer pool.Close()
	slog.Info("database connected")

	// Migrate on boot: fail-closed; a backend that can't reach schema parity
	// is worse than one that refuses to start.
	if err := db.Migrate(cfg.Database.URL); err != nil {
		slog.Error("failed to apply migrations", "err", err)
		os.Exit(1)
	}
	slog.Info("migrations applied")

	// Auth wiring: repo → password/jwt/google primitives → service → handler.
	repo := auth.NewRepo(pool.Pool)
	jwtSvc := auth.NewJWTService(cfg.Auth.JWTSecret, cfg.Auth.AccessTokenTTL)
	oauth := auth.NewOAuth(cfg.OAuth.RedirectBase, auth.OAuthClient(cfg.OAuth.Google),
		auth.OAuthClient(cfg.OAuth.GitHub), auth.OAuthClient(cfg.OAuth.Microsoft))
	mailSvc := mail.New(mail.Config{APIKey: cfg.Mail.APIKey, From: cfg.Mail.From, Mock: cfg.Mail.Mock})
	svc := auth.NewService(repo, jwtSvc, oauth, mailSvc, cfg.Auth.RefreshTokenTTL, cfg.Auth.BaseCurrencyDefault)

	// FX wiring: repo → service.
	fxRepo := fx.NewRepo(pool.Pool)
	fxSvc := fx.NewService(fxRepo)

	serverImpl := handler.NewServerImpl(pool, svc, fxSvc, oauth,
		scan.New(cfg.Scan.APIKey, cfg.Scan.Model, cfg.Scan.Mock), cfg.Scan.DailyLimit)

	// Hourly jobs, idempotent, so a tick at boot plus hourly covers restarts:
	// SBN coupons post as income on their payment date, FX and prices refresh,
	// and publisher news is filed under the IDX stocks people hold.
	// ponytail: in-process ticker; move to the V5 cron if we run >1 replica.
	go func() {
		coupons := holdings.NewRepo(pool.Pool, nil)
		news := holdings.NewRepo(pool.Pool, holdings.NewSources())
		for {
			if n, err := coupons.PostCoupons(context.Background(), time.Now()); err != nil {
				slog.Error("post coupons", "err", err)
			} else if n > 0 {
				slog.Info("posted coupons", "count", n)
			}
			// FX and prices refresh here so no user has to press a button and
			// no external cron needs a token. Both are idempotent upserts.
			if err := fxSvc.RefreshDaily(context.Background(), []string{"EUR", "USD", "IDR"}); err != nil {
				slog.Warn("refresh fx", "err", err)
			}
			if n, failed, err := news.RefreshPrices(context.Background()); err != nil {
				slog.Warn("refresh prices", "err", err)
			} else {
				slog.Info("refreshed prices", "count", n, "failed", failed)
			}
			// Publisher feeds only hold a day or two of news, so collect hourly.
			if n, err := news.CollectFeedNews(context.Background()); err != nil {
				slog.Warn("collect feed news", "err", err)
			} else if n > 0 {
				slog.Info("collected feed news", "count", n)
			}
			time.Sleep(time.Hour)
		}
	}()

	// Strict-server error handlers emit our JSON Error shape instead of plain
	// text, and never leak internal error strings to clients.
	opts := api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, _ error) {
			writeStrictError(w, http.StatusBadRequest, "bad_request", "malformed request body")
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			slog.Error("unhandled error", "err", err)
			writeStrictError(w, http.StatusInternalServerError, "internal_error", "internal server error")
		},
	}
	// The browser client's refresh token lives in an httpOnly cookie rather than
	// localStorage; see internal/handler/cookie_auth.go. Mobile is unaffected
	// either way, so this stays off unless a web deploy asks for it.
	var strictMW []api.StrictMiddlewareFunc
	if cfg.Auth.WebCookieAuth {
		strictMW = append(strictMW, handler.WebCookieAuth(cfg.Auth.WebCookieSecure, cfg.Auth.WebCookiePath))
	}
	strict := api.NewStrictHandlerWithOptions(serverImpl, strictMW, opts)

	// Spec-derived request validation + bearer security (replaces the M1 path
	// allowlist once ledger grew the protected surface past a handful).
	validator, err := handler.SpecValidator()
	if err != nil {
		slog.Error("build spec validator", "err", err)
		os.Exit(1)
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(30 * time.Second))
	// A 1 MB CSV import is the biggest body; JSON escaping can nearly double it.
	r.Use(middleware.RequestSize(3 << 20))
	r.Use(handler.ClosedRegistration(cfg.Auth.RegistrationOpen))
	// Unauthenticated endpoints that cost argon2 or send email. Ten a minute per
	// IP is well above a person mistyping and far below a guessing script.
	r.Use(handler.RateLimit(10, time.Minute, "/auth/login", "/auth/register",
		"/auth/password/forgot", "/auth/password/reset", "/auth/email/verify", "/auth/email/resend"))
	r.Use(handler.AuthInject(jwtSvc)) // verify + inject principal (best-effort, all routes)
	// OAuth is browser redirects, not JSON, so it sits beside the contract
	// rather than in it (see /auth/providers in the spec).
	handler.MountOAuth(r, svc, oauth, cfg.Auth.WebCookieSecure, cfg.Auth.WebCookiePath)
	r.Group(func(r chi.Router) {
		r.Use(validator) // schema validation + enforce bearerAuth on protected routes
		r.Mount("/", api.Handler(strict))
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Server.Port,
		Handler:           r,
		ReadHeaderTimeout: 5 * time.Second, // cheap Slowloris guard
	}

	go func() {
		slog.Info("server starting", "port", cfg.Server.Port, "env", cfg.Server.Environment,
			"oauth", oauth.Providers())
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("failed to start server", "err", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("shutting down server")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("server forced to shutdown", "err", err)
		os.Exit(1)
	}
	slog.Info("server exited")
}

// writeStrictError writes a JSON Error body for the strict-server fallback
// handlers (bad request body / unhandled 500). Kept in main because it's the
// only place these top-level fallbacks fire.
func writeStrictError(w http.ResponseWriter, code int, errCode, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write([]byte(`{"code":"` + errCode + `","message":"` + message + `"}`))
}
