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
	ShutdownDelay     time.Duration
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
	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return Config{}, fmt.Errorf("PULSE_LOG_LEVEL must be debug, info, warn, or error")
	}
	return cfg, nil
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
