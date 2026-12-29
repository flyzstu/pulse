package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/pulse/pulse-server/internal/push"
)

type Pinger interface {
	Ping(context.Context) error
}

func NewRouter(version string, db *pgxpool.Pool, vapidPublicKey, vapidPrivateKey, vapidSubject, dataEncryptionKey string, allowedOrigins []string, fcmEnabled bool, logger *slog.Logger, oidcConfigs ...OIDCConfig) http.Handler {
	return NewRouterWithFCM(version, db, vapidPublicKey, vapidPrivateKey, vapidSubject, dataEncryptionKey, allowedOrigins, fcmEnabled, nil, logger, oidcConfigs...)
}

func NewRouterWithFCM(version string, db *pgxpool.Pool, vapidPublicKey, vapidPrivateKey, vapidSubject, dataEncryptionKey string, allowedOrigins []string, fcmEnabled bool, fcmSender *push.FCMSender, logger *slog.Logger, oidcConfigs ...OIDCConfig) http.Handler {
	registry := prometheus.NewRegistry()
	metrics := newRequestMetrics(registry)

	router := chi.NewRouter()
	router.Use(RequestID)
	router.Use(func(next http.Handler) http.Handler { return Recover(logger, next) })
	router.Use(func(next http.Handler) http.Handler { return AccessLog(logger, next) })
	router.Use(metrics.Middleware)

	router.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, HealthResponse{Status: "ok", Version: version})
	})
	router.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "not_ready", "Service is not ready")
			return
		}
		writeJSON(w, http.StatusOK, HealthResponse{Status: "ok", Version: version})
	})
	router.Handle("/metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))

	router.Route("/api/v1", func(api chi.Router) {
		api.Post("/messages", channelAuth(db, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			createMessage(db, fcmEnabled, w, r)
		})).ServeHTTP)
		api.Get("/ws", func(w http.ResponseWriter, r *http.Request) { websocketEndpoint(db, allowedOrigins, w, r) })
		// Replies accept EITHER a channel Bearer token (agent) or the browser
		// session (user); they carry their own auth, so they must not sit
		// behind the dashboard session middleware.
		api.Post("/messages/{message_id}/replies", func(w http.ResponseWriter, r *http.Request) { createReply(db, allowedOrigins, w, r) })
		api.Get("/messages/{message_id}/replies", func(w http.ResponseWriter, r *http.Request) { listReplies(db, allowedOrigins, w, r) })
		if len(oidcConfigs) > 0 {
			registerOIDCRoutes(api, db, oidcConfigs[0], logger)
		} else {
			api.Get("/auth/info", authInfoHandler(false))
		}

		dashboard := chi.NewRouter()
		dashboard.Use(func(next http.Handler) http.Handler { return dashboardAuth(db, allowedOrigins, next) })
		dashboard.Get("/session", func(w http.ResponseWriter, r *http.Request) {
			token := cookieValue(r, "pulse_session")
			csrf := fmtHex(sha256Bytes([]byte("pulse-csrf:" + token)))
			w.Header().Add("Set-Cookie", (&http.Cookie{Name: "pulse_csrf", Value: csrf, Path: "/", Secure: true, SameSite: http.SameSiteStrictMode}).String())
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"authenticated": true, "mode": "single"}})
		})
		dashboard.Delete("/session", func(w http.ResponseWriter, r *http.Request) {
			hash := sha256Bytes([]byte(cookieValue(r, "pulse_session")))
			_, _ = db.Exec(r.Context(), `UPDATE sessions SET revoked_at=now() WHERE token_hash=$1 AND revoked_at IS NULL`, hash)
			http.SetCookie(w, &http.Cookie{Name: "pulse_session", Value: "", Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
			w.WriteHeader(http.StatusNoContent)
		})
		dashboard.Get("/stats", func(w http.ResponseWriter, r *http.Request) { getStats(db, w, r) })
		dashboard.Get("/tags", func(w http.ResponseWriter, r *http.Request) { listTags(db, w, r) })
		dashboard.Get("/messages", func(w http.ResponseWriter, r *http.Request) { listMessages(db, w, r) })
		dashboard.Post("/messages/mark-all-read", func(w http.ResponseWriter, r *http.Request) { markAllMessagesRead(db, w, r) })
		dashboard.Get("/messages/{message_id}", func(w http.ResponseWriter, r *http.Request) { getMessage(db, w, r) })
		dashboard.Patch("/messages/{message_id}", func(w http.ResponseWriter, r *http.Request) { updateMessage(db, w, r) })
		dashboard.Delete("/messages/{message_id}", func(w http.ResponseWriter, r *http.Request) { deleteMessage(db, w, r) })
		registerManagementRoutes(dashboard, db, vapidPublicKey, vapidPrivateKey, vapidSubject, dataEncryptionKey, fcmSender)
		dashboard.Get("/events", func(w http.ResponseWriter, r *http.Request) { replayEvents(db, w, r) })
		dashboard.Post("/ws-ticket", func(w http.ResponseWriter, r *http.Request) { createWSTicket(db, w, r) })
		dashboard.Get("/push/vapid-public-key", func(w http.ResponseWriter, r *http.Request) { getVapidPublicKey(w, r, vapidPublicKey) })
		dashboard.Get("/push/subscriptions", func(w http.ResponseWriter, r *http.Request) { listPushSubscriptions(db, w, r) })
		dashboard.Post("/push/subscriptions", func(w http.ResponseWriter, r *http.Request) { upsertPushSubscription(db, dataEncryptionKey, w, r) })
		dashboard.Delete("/push/subscriptions/{subscription_id}", func(w http.ResponseWriter, r *http.Request) { deletePushSubscription(db, w, r) })
		dashboard.Get("/settings", func(w http.ResponseWriter, r *http.Request) { getSettings(db, w, r) })
		dashboard.Patch("/settings", func(w http.ResponseWriter, r *http.Request) { updateSettings(db, w, r) })
		api.Mount("/", dashboard)
	})
	// Everything else is the embedded PWA (SPA fallback inside StaticHandler).
	router.NotFound(StaticHandler().ServeHTTP)
	return router
}
