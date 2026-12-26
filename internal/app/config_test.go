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

func setOIDCEnv(t *testing.T) {
	t.Helper()
	t.Setenv("PULSE_DATABASE_URL", "postgres://pulse:secret@localhost:5432/pulse")
	t.Setenv("PULSE_DATA_ENCRYPTION_KEY", "01234567890123456789012345678901")
	t.Setenv("PULSE_OIDC_ISSUER", "https://sso.example.com:8443")
	t.Setenv("PULSE_OIDC_CLIENT_ID", "pulse")
	t.Setenv("PULSE_OIDC_CLIENT_SECRET", "client-secret")
	t.Setenv("PULSE_OIDC_REDIRECT_URL", "https://pulse.example.com:8443/api/v1/auth/callback")
	t.Setenv("PULSE_OIDC_POST_LOGOUT_REDIRECT_URL", "https://pulse.example.com:8443/")
	t.Setenv("PULSE_OIDC_SCOPES", "openid,profile,email,groups")
	t.Setenv("PULSE_SESSION_TTL_HOURS", "2")
	t.Setenv("PULSE_ALLOWED_USER", "alice@example.com")
}

func TestLoadConfigOIDC(t *testing.T) {
	setOIDCEnv(t)
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.OIDCEnabled() {
		t.Fatal("OIDC should be enabled")
	}
	if cfg.OIDCClientID != "pulse" || cfg.OIDCClientSecret != "client-secret" {
		t.Fatalf("unexpected client config: %+v", cfg)
	}
	if cfg.OIDCIssuer != "https://sso.example.com:8443" {
		t.Fatalf("issuer with port lost: %q", cfg.OIDCIssuer)
	}
	if len(cfg.OIDCScopes) != 4 || cfg.OIDCScopes[3] != "groups" {
		t.Fatalf("scopes=%v", cfg.OIDCScopes)
	}
	if cfg.SessionTTL.Hours() != 2 || cfg.AllowedUser != "alice@example.com" {
		t.Fatalf("ttl=%s allowed=%q", cfg.SessionTTL, cfg.AllowedUser)
	}
}

func TestLoadConfigOIDCRejectsIncompleteAndInvalid(t *testing.T) {
	t.Run("missing client secret", func(t *testing.T) {
		setOIDCEnv(t)
		t.Setenv("PULSE_OIDC_CLIENT_SECRET", "")
		if _, err := LoadConfig(); err == nil {
			t.Fatal("missing client secret accepted")
		}
	})
	t.Run("http issuer", func(t *testing.T) {
		setOIDCEnv(t)
		t.Setenv("PULSE_OIDC_ISSUER", "http://sso.example.com")
		if _, err := LoadConfig(); err == nil {
			t.Fatal("http issuer accepted")
		}
	})
	t.Run("issuer with path", func(t *testing.T) {
		setOIDCEnv(t)
		t.Setenv("PULSE_OIDC_ISSUER", "https://sso.example.com/oidc")
		if _, err := LoadConfig(); err == nil {
			t.Fatal("issuer with path accepted")
		}
	})
	t.Run("missing encryption key", func(t *testing.T) {
		setOIDCEnv(t)
		t.Setenv("PULSE_DATA_ENCRYPTION_KEY", "")
		if _, err := LoadConfig(); err == nil {
			t.Fatal("missing encryption key accepted")
		}
	})
	t.Run("invalid ttl", func(t *testing.T) {
		setOIDCEnv(t)
		t.Setenv("PULSE_SESSION_TTL_HOURS", "0")
		if _, err := LoadConfig(); err == nil {
			t.Fatal("invalid ttl accepted")
		}
	})
	t.Run("partial oidc without issuer", func(t *testing.T) {
		t.Setenv("PULSE_DATABASE_URL", "postgres://pulse:secret@localhost:5432/pulse")
		t.Setenv("PULSE_OIDC_ISSUER", "")
		t.Setenv("PULSE_OIDC_CLIENT_ID", "pulse")
		if _, err := LoadConfig(); err == nil {
			t.Fatal("partial OIDC config accepted")
		}
	})
}

func TestLoadConfigFCMOptionalAndPairwise(t *testing.T) {
	t.Setenv("PULSE_DATABASE_URL", "postgres://pulse:secret@localhost:5432/pulse")
	t.Setenv("PULSE_FCM_PROJECT_ID", "")
	t.Setenv("PULSE_FCM_CREDENTIALS_FILE", "")

	// No configuration at all: valid, FCM simply disabled.
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("no-fcm config: %v", err)
	}
	if cfg.FCMEnabled() {
		t.Fatal("FCMEnabled() = true without configuration")
	}

	// Half configuration is a startup error, not a silent fallback.
	t.Setenv("PULSE_FCM_PROJECT_ID", "demo-project")
	if _, err := LoadConfig(); err == nil {
		t.Fatal("project id without credentials file accepted")
	}

	// Both set (file exists): enabled.
	t.Setenv("PULSE_FCM_CREDENTIALS_FILE", "config_test.go")
	cfg, err = LoadConfig()
	if err != nil {
		t.Fatalf("full fcm config: %v", err)
	}
	if !cfg.FCMEnabled() || cfg.FCMProjectID != "demo-project" {
		t.Fatalf("FCMEnabled() = %v, project = %q", cfg.FCMEnabled(), cfg.FCMProjectID)
	}

	// Both set but file missing: startup error.
	t.Setenv("PULSE_FCM_CREDENTIALS_FILE", "/nonexistent/fcm-credentials.json")
	if _, err := LoadConfig(); err == nil {
		t.Fatal("missing credentials file accepted")
	}
}
