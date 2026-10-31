package app

import "testing"

func TestLoadConfigDefaults(t *testing.T) {
	t.Setenv("PULSE_DATABASE_URL", "postgres://pulse:secret@localhost:5432/pulse?sslmode=disable")
	t.Setenv("PULSE_HTTP_ADDR", "")
	t.Setenv("PULSE_MIGRATIONS_DIR", "")
	t.Setenv("PULSE_VERSION", "")
	t.Setenv("PULSE_LOG_LEVEL", "")
	t.Setenv("PULSE_DATA_ENCRYPTION_KEY", "")
	t.Setenv("PULSE_ALLOWED_ORIGINS", "")
	t.Setenv("PULSE_SHUTDOWN_TIMEOUT_SECONDS", "")

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if cfg.HTTPAddr != ":8080" || cfg.MigrationsDir != "migrations" || cfg.Version != "dev" || cfg.LogLevel != "info" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.ShutdownDelay.Seconds() != 10 {
		t.Fatalf("ShutdownDelay = %s, want 10s", cfg.ShutdownDelay)
	}
}

func TestLoadConfigAllowedOrigins(t *testing.T) {
	t.Setenv("PULSE_DATABASE_URL", "postgres://pulse:secret@localhost:5432/pulse")
	t.Setenv("PULSE_ALLOWED_ORIGINS", " http://localhost:5173,https://127.0.0.1:5173 ")
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.AllowedOrigins) != 2 || cfg.AllowedOrigins[0] != "http://localhost:5173" || cfg.AllowedOrigins[1] != "https://127.0.0.1:5173" {
		t.Fatalf("origins parsed incorrectly: %#v", cfg.AllowedOrigins)
	}
	t.Setenv("PULSE_ALLOWED_ORIGINS", "https://attacker.example/path")
	if _, err := LoadConfig(); err == nil {
		t.Fatal("origin with path accepted")
	}
}

func TestLoadConfigRequiresPostgresURL(t *testing.T) {
	t.Setenv("PULSE_DATABASE_URL", "http://localhost/database")
	if _, err := LoadConfig(); err == nil {
		t.Fatal("LoadConfig() expected invalid database URL error")
	}
}

func TestLoadConfigRejectsInvalidShutdownTimeout(t *testing.T) {
	t.Setenv("PULSE_DATABASE_URL", "postgres://pulse:secret@localhost:5432/pulse")
	t.Setenv("PULSE_SHUTDOWN_TIMEOUT_SECONDS", "0")
	if _, err := LoadConfig(); err == nil {
		t.Fatal("LoadConfig() expected shutdown timeout validation error")
	}
}
