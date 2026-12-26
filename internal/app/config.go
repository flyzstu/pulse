package app

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr          string
	DatabaseURL       string
	MigrationsDir     string
	Version           string
	LogLevel          string
	SessionToken      string
	DataEncryptionKey string
	AllowedOrigins    []string
	VAPIDPublicKey    string
	VAPIDPrivateKey   string
	VAPIDSubject      string
	PublicBaseURL     string
	ShutdownDelay     time.Duration

	// Optional FCM (HTTP v1) push. Both must be set together; when unset the
	// FCM channel stays disabled and every existing delivery channel is
	// unaffected.
	FCMProjectID       string
	FCMCredentialsFile string

	OIDCIssuer                string
	OIDCClientID              string
	OIDCClientSecret          string
	OIDCRedirectURL           string
	OIDCPostLogoutRedirectURL string
	OIDCScopes                []string
	AllowedUser               string
	SessionTTL                time.Duration
}

func (c Config) OIDCEnabled() bool { return c.OIDCIssuer != "" }

// FCMEnabled reports whether FCM delivery has been configured. Missing
// configuration is a valid state: the worker simply skips FCM fan-out.
func (c Config) FCMEnabled() bool {
	return c.FCMProjectID != "" && c.FCMCredentialsFile != ""
}

func LoadConfig() (Config, error) {
	cfg := Config{
		HTTPAddr:          envOr("PULSE_HTTP_ADDR", ":8080"),
		DatabaseURL:       os.Getenv("PULSE_DATABASE_URL"),
		MigrationsDir:     envOr("PULSE_MIGRATIONS_DIR", "migrations"),
		Version:           envOr("PULSE_VERSION", "dev"),
		LogLevel:          envOr("PULSE_LOG_LEVEL", "info"),
		SessionToken:      os.Getenv("PULSE_SESSION_TOKEN"),
		DataEncryptionKey: os.Getenv("PULSE_DATA_ENCRYPTION_KEY"),
		AllowedOrigins:    parseAllowedOrigins(os.Getenv("PULSE_ALLOWED_ORIGINS")),
		VAPIDPublicKey:    os.Getenv("PULSE_VAPID_PUBLIC_KEY"),
		VAPIDPrivateKey:   os.Getenv("PULSE_VAPID_PRIVATE_KEY"),
		VAPIDSubject:      envOr("PULSE_VAPID_SUBJECT", "mailto:admin@example.com"),
		PublicBaseURL:     strings.TrimRight(strings.TrimSpace(os.Getenv("PULSE_PUBLIC_BASE_URL")), "/"),

		FCMProjectID:       strings.TrimSpace(os.Getenv("PULSE_FCM_PROJECT_ID")),
		FCMCredentialsFile: strings.TrimSpace(os.Getenv("PULSE_FCM_CREDENTIALS_FILE")),

		OIDCIssuer:                strings.TrimRight(os.Getenv("PULSE_OIDC_ISSUER"), "/"),
		OIDCClientID:              os.Getenv("PULSE_OIDC_CLIENT_ID"),
		OIDCClientSecret:          os.Getenv("PULSE_OIDC_CLIENT_SECRET"),
		OIDCRedirectURL:           os.Getenv("PULSE_OIDC_REDIRECT_URL"),
		OIDCPostLogoutRedirectURL: os.Getenv("PULSE_OIDC_POST_LOGOUT_REDIRECT_URL"),
		AllowedUser:               strings.TrimSpace(os.Getenv("PULSE_ALLOWED_USER")),
	}

	scopes := parseScopes(os.Getenv("PULSE_OIDC_SCOPES"))
	if len(scopes) == 0 {
		scopes = []string{"openid", "profile", "email", "groups"}
	}
	cfg.OIDCScopes = scopes

	sessionTTLHours, err := strconv.Atoi(envOr("PULSE_SESSION_TTL_HOURS", "720"))
	if err != nil || sessionTTLHours < 1 || sessionTTLHours > 8760 {
		return Config{}, fmt.Errorf("PULSE_SESSION_TTL_HOURS must be between 1 and 8760")
	}
	cfg.SessionTTL = time.Duration(sessionTTLHours) * time.Hour

	if (cfg.FCMProjectID == "") != (cfg.FCMCredentialsFile == "") {
		return Config{}, fmt.Errorf("PULSE_FCM_PROJECT_ID and PULSE_FCM_CREDENTIALS_FILE must be set together")
	}
	if cfg.FCMCredentialsFile != "" {
		if _, err := os.Stat(cfg.FCMCredentialsFile); err != nil {
			return Config{}, fmt.Errorf("PULSE_FCM_CREDENTIALS_FILE: %w", err)
		}
	}

	if cfg.OIDCIssuer != "" {
		if cfg.OIDCClientID == "" || cfg.OIDCClientSecret == "" || cfg.OIDCRedirectURL == "" {
			return Config{}, fmt.Errorf("PULSE_OIDC_ISSUER requires PULSE_OIDC_CLIENT_ID, PULSE_OIDC_CLIENT_SECRET and PULSE_OIDC_REDIRECT_URL")
		}
		issuer, err := url.Parse(cfg.OIDCIssuer)
		if err != nil || issuer.Scheme != "https" || issuer.Host == "" || issuer.Path != "" {
			return Config{}, fmt.Errorf("PULSE_OIDC_ISSUER must be an https origin without a path")
		}
		redirect, err := url.Parse(cfg.OIDCRedirectURL)
		if err != nil || redirect.Scheme != "https" || redirect.Host == "" {
			return Config{}, fmt.Errorf("PULSE_OIDC_REDIRECT_URL must be an https URL")
		}
		if cfg.OIDCPostLogoutRedirectURL != "" {
			postLogout, err := url.Parse(cfg.OIDCPostLogoutRedirectURL)
			if err != nil || postLogout.Scheme != "https" || postLogout.Host == "" {
				return Config{}, fmt.Errorf("PULSE_OIDC_POST_LOGOUT_REDIRECT_URL must be an https URL")
			}
		}
		if cfg.DataEncryptionKey == "" {
			return Config{}, fmt.Errorf("PULSE_OIDC_ISSUER requires PULSE_DATA_ENCRYPTION_KEY")
		}
	} else if cfg.OIDCClientID != "" || cfg.OIDCClientSecret != "" || cfg.OIDCRedirectURL != "" {
		return Config{}, fmt.Errorf("PULSE_OIDC_CLIENT_ID, PULSE_OIDC_CLIENT_SECRET and PULSE_OIDC_REDIRECT_URL require PULSE_OIDC_ISSUER")
	}

	shutdownSeconds, err := strconv.Atoi(envOr("PULSE_SHUTDOWN_TIMEOUT_SECONDS", "10"))
	if err != nil || shutdownSeconds < 1 || shutdownSeconds > 300 {
		return Config{}, fmt.Errorf("PULSE_SHUTDOWN_TIMEOUT_SECONDS must be between 1 and 300")
	}
	cfg.ShutdownDelay = time.Duration(shutdownSeconds) * time.Second

	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("PULSE_DATABASE_URL is required")
	}
	databaseURL, err := url.Parse(cfg.DatabaseURL)
	if err != nil || (databaseURL.Scheme != "postgres" && databaseURL.Scheme != "postgresql") || databaseURL.Host == "" {
		return Config{}, fmt.Errorf("PULSE_DATABASE_URL must be a valid PostgreSQL URL")
	}
	if cfg.HTTPAddr == "" {
		return Config{}, fmt.Errorf("PULSE_HTTP_ADDR cannot be empty")
	}
	if cfg.MigrationsDir == "" {
		return Config{}, fmt.Errorf("PULSE_MIGRATIONS_DIR cannot be empty")
	}
	for i, origin := range cfg.AllowedOrigins {
		parsed, err := url.Parse(origin)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
			return Config{}, fmt.Errorf("PULSE_ALLOWED_ORIGINS contains an invalid origin")
		}
		cfg.AllowedOrigins[i] = parsed.Scheme + "://" + parsed.Host
	}
	if cfg.PublicBaseURL == "" && len(cfg.AllowedOrigins) > 0 {
		cfg.PublicBaseURL = cfg.AllowedOrigins[0]
	}
	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return Config{}, fmt.Errorf("PULSE_LOG_LEVEL must be debug, info, warn, or error")
	}
	return cfg, nil
}

func parseScopes(raw string) []string {
	raw = strings.ReplaceAll(raw, ",", " ")
	fields := strings.Fields(raw)
	seen := map[string]bool{}
	out := make([]string, 0, len(fields))
	for _, scope := range fields {
		if scope != "" && !seen[scope] {
			seen[scope] = true
			out = append(out, scope)
		}
	}
	return out
}

func parseAllowedOrigins(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var origins []string
	for _, origin := range strings.Split(raw, ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			origins = append(origins, origin)
		}
	}
	return origins
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
