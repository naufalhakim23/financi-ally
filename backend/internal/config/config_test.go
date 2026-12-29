package config

import "testing"

// TestLoadDefaults verifies env defaults apply when nothing is set; the
// smallest check that proves `make test` runs and the config path compiles.
func TestLoadDefaults(t *testing.T) {
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Server.Port != "8080" {
		t.Errorf("port = %q, want 8080", cfg.Server.Port)
	}
	if cfg.Database.URL == "" {
		t.Error("db url should default to local docker compose DSN")
	}
}

func TestLoadEnvOverride(t *testing.T) {
	t.Setenv("SERVER_PORT", "9090")
	t.Setenv("DATABASE_URL", "postgres://x:x@localhost:5432/x?sslmode=disable")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Server.Port != "9090" {
		t.Errorf("port = %q, want 9090", cfg.Server.Port)
	}
	if cfg.Database.URL != "postgres://x:x@localhost:5432/x?sslmode=disable" {
		t.Errorf("db url override not applied: %q", cfg.Database.URL)
	}
}

// Production must not silently answer every picture with the stand-in draft.
func TestProductionNeedsScanKeyOrMock(t *testing.T) {
	t.Setenv("ENVIRONMENT", "production")
	t.Setenv("JWT_SECRET", "real")
	t.Setenv("MAIL_MOCK", "true")
	if _, err := Load(); err == nil {
		t.Fatal("production loaded with no ANTHROPIC_API_KEY and no SCAN_MOCK")
	}
	t.Setenv("SCAN_MOCK", "true")
	if _, err := Load(); err != nil {
		t.Fatalf("SCAN_MOCK=true: %v", err)
	}
}
