package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/pulse/pulse-server/internal/app"
	"github.com/pulse/pulse-server/internal/database"
	"github.com/pulse/pulse-server/internal/httpapi"
	"github.com/pulse/pulse-server/internal/push"
	"github.com/pulse/pulse-server/internal/worker"
)

func main() {
	if err := run(); err != nil {
		_, _ = os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
}

func run() error {
	cfg, err := app.LoadConfig()
	if err != nil {
		return err
	}
	logger := newLogger(cfg.LogLevel)
	startupCtx, cancelStartup := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelStartup()

	db, err := database.NewPool(startupCtx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := database.ApplyMigrations(cfg.DatabaseURL, cfg.MigrationsDir); err != nil {
		return err
	}
	var oidcConfigs []httpapi.OIDCConfig
	if cfg.OIDCEnabled() {
		oidcCtx, cancelOIDC := context.WithTimeout(context.Background(), 15*time.Second)
		client, err := httpapi.NewRemoteOIDC(oidcCtx, cfg.OIDCIssuer, cfg.OIDCClientID, cfg.OIDCClientSecret, cfg.OIDCRedirectURL, cfg.OIDCScopes)
		cancelOIDC()
		if err != nil {
			return fmt.Errorf("initialize OIDC: %w", err)
		}
		oidcConfigs = append(oidcConfigs, httpapi.OIDCConfig{
			Client:        client,
			AllowedUser:   cfg.AllowedUser,
			SessionTTL:    cfg.SessionTTL,
			DataKey:       cfg.DataEncryptionKey,
			PostLogoutURL: cfg.OIDCPostLogoutRedirectURL,
			SecureCookies: true,
		})
	} else if err := httpapi.BootstrapSession(startupCtx, db.Pool, cfg.SessionToken); err != nil {
		return err
	}

	var fcmSender *push.FCMSender
	if cfg.FCMEnabled() {
		var err error
		fcmSender, err = push.NewFCMSenderFromFile(cfg.FCMProjectID, cfg.FCMCredentialsFile)
		if err != nil {
			return fmt.Errorf("configure fcm sender: %w", err)
		}
		logger.Info("fcm delivery enabled", "project_id", cfg.FCMProjectID)
	}

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           httpapi.NewRouterWithFCM(cfg.Version, db.Pool, cfg.VAPIDPublicKey, cfg.VAPIDPrivateKey, cfg.VAPIDSubject, cfg.DataEncryptionKey, cfg.AllowedOrigins, cfg.FCMEnabled(), fcmSender, logger, oidcConfigs...),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serviceCtx, cancelService := context.WithCancel(context.Background())
	defer cancelService()
	backgroundWorker := worker.New(db.Pool, logger, cfg.VAPIDPublicKey, cfg.VAPIDPrivateKey, cfg.VAPIDSubject, cfg.DataEncryptionKey)
	backgroundWorker.SetPublicBaseURL(cfg.PublicBaseURL)
	if fcmSender != nil {
		backgroundWorker.SetFCMSender(fcmSender)
	}
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		backgroundWorker.Run(serviceCtx)
	}()

	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("starting HTTP server", "address", cfg.HTTPAddr, "version", cfg.Version)
		serverErrors <- server.ListenAndServe()
	}()

	shutdownCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	select {
	case err := <-serverErrors:
		cancelService()
		<-workerDone
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-shutdownCtx.Done():
	}

	ctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownDelay)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		cancelService()
		<-workerDone
		return err
	}
	cancelService()
	<-workerDone
	return nil
}

func newLogger(level string) *slog.Logger {
	var logLevel slog.Level
	switch level {
	case "debug":
		logLevel = slog.LevelDebug
	case "warn":
		logLevel = slog.LevelWarn
	case "error":
		logLevel = slog.LevelError
	default:
		logLevel = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel}))
}
