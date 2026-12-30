package httpapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type authContextKey struct{}
type authIdentity struct {
	TokenID     uuid.UUID
	ChannelID   uuid.UUID
	ChannelSlug string
	Label       string
	DefaultTags []string
}

func BootstrapSession(ctx context.Context, db *pgxpool.Pool, token string) error {
	if token == "" {
		return nil
	}
	hash := sha256.Sum256([]byte(token))
	_, err := db.Exec(ctx, `INSERT INTO sessions (token_hash, expires_at) VALUES ($1, now() + interval '365 days') ON CONFLICT (token_hash) DO NOTHING`, hash[:])
	return err
}

func dashboardAuth(db *pgxpool.Pool, allowedOrigins []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := cookieValue(r, "pulse_session")
		hash := sha256.Sum256([]byte(token))
		var valid bool
		err := db.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM sessions WHERE token_hash=$1 AND revoked_at IS NULL AND expires_at>now())`, hash[:]).Scan(&valid)
		if err != nil || token == "" || !valid {
			writeError(w, r, http.StatusUnauthorized, "unauthorized", "Authentication required")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			csrfCookie := cookieValue(r, "pulse_csrf")
			csrfHeader := r.Header.Get("X-CSRF-Token")
			if csrfCookie == "" || csrfHeader == "" || subtle.ConstantTimeCompare([]byte(csrfCookie), []byte(csrfHeader)) != 1 || !sameOrigin(r, allowedOrigins) {
				writeError(w, r, http.StatusBadRequest, "csrf_failed", "CSRF validation failed")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// channelAuth resolves a Bearer key to its channel token. The channel is
// implied by the token: senders never choose a channel per request.
func channelAuth(db *pgxpool.Pool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization := strings.Fields(r.Header.Get("Authorization"))
		if len(authorization) != 2 || !strings.EqualFold(authorization[0], "Bearer") {
			writeError(w, r, http.StatusUnauthorized, "unauthorized", "Channel token required")
			return
		}
		hash := sha256.Sum256([]byte(authorization[1]))
		var identity authIdentity
		err := db.QueryRow(r.Context(),
			`SELECT t.id, t.channel_id, c.slug, t.label, t.default_tags
			 FROM channel_tokens t
			 JOIN channels c ON c.id = t.channel_id
			 WHERE t.key_hash=$1 AND t.revoked_at IS NULL`,
			hash[:]).Scan(&identity.TokenID, &identity.ChannelID, &identity.ChannelSlug, &identity.Label, &identity.DefaultTags)
		if err != nil {
			writeError(w, r, http.StatusUnauthorized, "unauthorized", "Invalid channel token")
			return
		}
		if identity.DefaultTags == nil {
			identity.DefaultTags = []string{}
		}
		_, _ = db.Exec(r.Context(), `UPDATE channel_tokens SET last_used_at=now() WHERE id=$1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute')`, identity.TokenID)
		ctx := context.WithValue(r.Context(), authContextKey{}, identity)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func cookieValue(r *http.Request, name string) string {
	cookie, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func sameOrigin(r *http.Request, allowedOrigins []string) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	if strings.EqualFold(origin, "https://"+r.Host) || strings.EqualFold(origin, "http://"+r.Host) {
		return true
	}
	for _, allowed := range allowedOrigins {
		if strings.EqualFold(origin, allowed) {
			return true
		}
	}
	return false
}

func setSessionCookies(w http.ResponseWriter, token string) {
	csrf := sha256.Sum256([]byte("pulse-csrf:" + token))
	w.Header().Add("Set-Cookie", (&http.Cookie{Name: "pulse_session", Value: token, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode}).String())
	w.Header().Add("Set-Cookie", (&http.Cookie{Name: "pulse_csrf", Value: fmtHex(csrf[:]), Path: "/", Secure: true, SameSite: http.SameSiteStrictMode}).String())
}

func fmtHex(value []byte) string {
	const hex = "0123456789abcdef"
	out := make([]byte, len(value)*2)
	for i, b := range value {
		out[i*2] = hex[b>>4]
		out[i*2+1] = hex[b&15]
	}
	return string(out)
}
