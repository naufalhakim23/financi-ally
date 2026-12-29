package config

import (
	"errors"
	"os"
	"strconv"
	"time"
)

// devJWTSecret is the insecure default used only in development. A production
// load fails fast if JWTSecret is still this value; a forgetful deploy must
// never mint tokens signed with a public default.
const devJWTSecret = "change-this-jwt-secret-in-production"

// Config holds application configuration.
type Config struct {
	Server   ServerConfig
	Database DatabaseConfig
	Auth     AuthConfig
	OAuth    OAuthConfig
	FX       FXConfig
	Mail     MailConfig
	Scan     ScanConfig
}

// ScanConfig holds picture parsing. An empty APIKey (or Mock=true) uses the
// stand-in extractor, which returns a fixed draft without reading anything.
type ScanConfig struct {
	APIKey     string
	Model      string
	Mock       bool
	DailyLimit int // scans per user per UTC day; 0 turns the cap off
}

// MailConfig holds the transactional-email settings. An empty APIKey (or
// Mock=true) puts the sender in logging mode — see internal/mail.
type MailConfig struct {
	APIKey string
	From   string
	Mock   bool
}

// FXConfig holds foreign-exchange settings.
type FXConfig struct {
	BaseCurrencies    []string // which currencies to fetch daily
	RefreshSchedule   string   // cron expression (unused in M4, manual via API)
	FrankfurterAPIURL string   // override for testing
}

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	Port        string
	Environment string // development | production
}

// DatabaseConfig holds the Postgres connection pool settings.
type DatabaseConfig struct {
	URL          string
	MaxOpenConns int
	MaxIdleConns int
	ConnMaxIdle  string
	ConnMaxLife  string
}

// AuthConfig holds JWT + refresh-token + base-currency settings.
type AuthConfig struct {
	JWTSecret           string
	AccessTokenTTL      time.Duration
	RefreshTokenTTL     time.Duration
	BaseCurrencyDefault string // ISO 4217, e.g. IDR

	// WebCookieAuth mirrors the refresh token into an httpOnly cookie so the
	// browser client can survive a reload without parking a long-lived
	// credential in localStorage. Off by default: it is only meaningful when the
	// SPA is served same-origin with the API, and the mobile app neither needs
	// nor notices it.
	WebCookieAuth bool
	// WebCookieSecure marks that cookie Secure. Must stay false for plain-HTTP
	// local dev — a Secure cookie is simply not stored over http:// — and is
	// forced on in production, where a refresh token over cleartext is a
	// credential leak, not a configuration preference.
	WebCookieSecure bool
	// RegistrationOpen gates POST /auth/register. See internal/handler/registration.go.
	RegistrationOpen bool
	// WebCookiePath scopes the refresh cookie to the auth routes *as the browser
	// sees them* — a deploy fact, not a code one. Wrong value fails quietly:
	// login works, then a reload signs the user out.
	WebCookiePath string
}

// OAuthConfig holds the sign-in providers' clients. A provider with an empty
// id or secret is off. RedirectBase is the callback prefix as the browser sees
// it; register RedirectBase/<provider>/callback with each provider.
type OAuthConfig struct {
	RedirectBase              string
	Google, GitHub, Microsoft OAuthClient
}

// OAuthClient mirrors auth.OAuthClient so main can convert one to the other.
type OAuthClient struct{ ID, Secret string }

// Load reads configuration from environment variables, applying defaults.
// In production it fails fast on a missing JWT secret.
func Load() (*Config, error) {
	cfg := &Config{
		Server: ServerConfig{
			Port:        getEnv("SERVER_PORT", "8080"),
			Environment: getEnv("ENVIRONMENT", "development"),
		},
		Database: DatabaseConfig{
			URL:          getEnv("DATABASE_URL", "postgres://financially:financially@localhost:5434/financially?sslmode=disable"),
			MaxOpenConns: getEnvInt("DB_MAX_OPEN_CONNS", 25),
			MaxIdleConns: getEnvInt("DB_MAX_IDLE_CONNS", 5),
			ConnMaxIdle:  getEnv("DB_CONN_MAX_IDLE", "5m"),
			ConnMaxLife:  getEnv("DB_CONN_MAX_LIFE", "1h"),
		},
		Auth: AuthConfig{
			JWTSecret:           getEnv("JWT_SECRET", devJWTSecret),
			AccessTokenTTL:      getEnvDuration("JWT_ACCESS_TTL", 15*time.Minute),
			RefreshTokenTTL:     getEnvDuration("REFRESH_TOKEN_TTL", 30*24*time.Hour),
			BaseCurrencyDefault: getEnv("BASE_CURRENCY_DEFAULT", "IDR"),
			WebCookieAuth:       getEnvBool("WEB_COOKIE_AUTH", false),
			WebCookieSecure:     getEnvBool("WEB_COOKIE_SECURE", false),
			WebCookiePath:       getEnv("WEB_COOKIE_PATH", "/api/auth"),
			RegistrationOpen:    getEnvBool("REGISTRATION_OPEN", true),
		},
		OAuth: OAuthConfig{
			RedirectBase: getEnv("OAUTH_REDIRECT_BASE", "http://localhost:5180/api/auth/oauth"),
			Google:       OAuthClient{getEnv("GOOGLE_OAUTH_CLIENT_ID", ""), getEnv("GOOGLE_OAUTH_CLIENT_SECRET", "")},
			GitHub:       OAuthClient{getEnv("GITHUB_OAUTH_CLIENT_ID", ""), getEnv("GITHUB_OAUTH_CLIENT_SECRET", "")},
			Microsoft:    OAuthClient{getEnv("MICROSOFT_OAUTH_CLIENT_ID", ""), getEnv("MICROSOFT_OAUTH_CLIENT_SECRET", "")},
		},
		FX: FXConfig{
			BaseCurrencies:    []string{"EUR", "USD", "IDR", "GBP", "JPY", "SGD", "MYR", "AUD"},
			FrankfurterAPIURL: getEnv("FX_FRANKFURTER_URL", "https://api.frankfurter.app"),
		},
		Mail: MailConfig{
			APIKey: getEnv("RESEND_API_KEY", ""),
			From:   getEnv("MAIL_FROM", "Financi-Ally <onboarding@resend.dev>"),
			Mock:   getEnvBool("MAIL_MOCK", false),
		},
		Scan: ScanConfig{
			APIKey:     getEnv("ANTHROPIC_API_KEY", ""),
			Model:      getEnv("SCAN_MODEL", "claude-haiku-4-5"),
			Mock:       getEnvBool("SCAN_MOCK", false),
			DailyLimit: getEnvInt("SCAN_DAILY_LIMIT", 20),
		},
	}

	// A refresh token is a bearer credential for the whole account; shipping it
	// over cleartext in production is not a knob worth honouring.
	if cfg.Server.Environment == "production" && cfg.Auth.WebCookieAuth {
		cfg.Auth.WebCookieSecure = true
	}
	if cfg.Server.Environment == "production" && cfg.Auth.JWTSecret == devJWTSecret {
		return nil, errors.New("JWT_SECRET must be set to a non-default value in production")
	}
	// The mock sender logs the reset code in full; a production fallback would
	// write credentials to the app log while the user received nothing.
	if cfg.Server.Environment == "production" && !cfg.Mail.Mock && cfg.Mail.APIKey == "" {
		return nil, errors.New("RESEND_API_KEY must be set in production (or MAIL_MOCK=true to acknowledge no email is sent)")
	}
	// The stand-in answers every picture with the same coffee; in production
	// that would look like a working scanner that books made-up spending.
	if cfg.Server.Environment == "production" && !cfg.Scan.Mock && cfg.Scan.APIKey == "" {
		return nil, errors.New("ANTHROPIC_API_KEY must be set in production (or SCAN_MOCK=true to use the stand-in extractor)")
	}
	return cfg, nil
}

func getEnv(key, defaultVal string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultVal
}

func getEnvInt(key string, defaultVal int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return defaultVal
}

func getEnvBool(key string, defaultVal bool) bool {
	if v := os.Getenv(key); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return defaultVal
}

func getEnvDuration(key string, defaultVal time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return defaultVal
}
