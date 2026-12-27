package httpapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulse/pulse-server/internal/security"
	"golang.org/x/oauth2"
)

const (
	oidcStateCookie     = "pulse_oidc_state"
	sessionCookie       = "pulse_session"
	csrfCookie          = "pulse_csrf"
	authLoginPath       = "/api/v1/auth/login"
	mobileHandoffParam  = "handoff"
	callbackURIParam    = "callback_uri"
	mobileHandoffScheme = "pulse://auth/callback"
	handoffTTL          = 2 * time.Minute
)

// OIDCIdentity is the subset of the ID token / UserInfo Pulse uses.
type OIDCIdentity struct {
	Subject  string
	Username string
	Email    string
	Name     string
	Groups   []string
	IDToken  string
}

// OIDCClient abstracts the protocol so handlers can be tested without an IdP.
type OIDCClient interface {
	AuthCodeURL(state, nonce, codeChallenge string) string
	Exchange(ctx context.Context, code, verifier, expectedNonce string) (OIDCIdentity, error)
	EndSessionURL(idTokenHint, postLogoutRedirect string) string
}

// OIDCConfig is passed to NewRouter to enable the OIDC login flow.
type OIDCConfig struct {
	Client        OIDCClient
	AllowedUser   string
	SessionTTL    time.Duration
	DataKey       string
	PostLogoutURL string
	SecureCookies bool
}

type oidcState struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Redirect string `json:"redirect"`
	// Handoff marks a native client login: the callback does not set browser cookies
	// and instead redirects a one-time code to HandoffURI (or mobileHandoffScheme).
	Handoff    bool   `json:"handoff,omitempty"`
	HandoffURI string `json:"handoff_uri,omitempty"`
}

// RemoteOIDC is the production OIDCClient backed by go-oidc + oauth2.
type RemoteOIDC struct {
	provider      *oidc.Provider
	verifier      *oidc.IDTokenVerifier
	oauth2        *oauth2.Config
	endSessionURL string
	clientID      string
}

func NewRemoteOIDC(ctx context.Context, issuer, clientID, clientSecret, redirectURL string, scopes []string) (*RemoteOIDC, error) {
	provider, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, fmt.Errorf("discover OIDC provider: %w", err)
	}
	endpoint := provider.Endpoint()
	endpoint.AuthStyle = oauth2.AuthStyleInHeader // Authelia client_secret_basic
	var discovery struct {
		EndSessionEndpoint string `json:"end_session_endpoint"`
	}
	_ = provider.Claims(&discovery)
	return &RemoteOIDC{
		provider: provider,
		verifier: provider.Verifier(&oidc.Config{ClientID: clientID}),
		oauth2: &oauth2.Config{
			ClientID:     clientID,
			ClientSecret: clientSecret,
			Endpoint:     endpoint,
			RedirectURL:  redirectURL,
			Scopes:       scopes,
		},
		endSessionURL: discovery.EndSessionEndpoint,
		clientID:      clientID,
	}, nil
}

func (r *RemoteOIDC) AuthCodeURL(state, nonce, codeChallenge string) string {
	return r.oauth2.AuthCodeURL(state,
		oauth2.SetAuthURLParam("nonce", nonce),
		oauth2.SetAuthURLParam("code_challenge", codeChallenge),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"),
	)
}

func (r *RemoteOIDC) Exchange(ctx context.Context, code, verifier, expectedNonce string) (OIDCIdentity, error) {
	token, err := r.oauth2.Exchange(ctx, code, oauth2.SetAuthURLParam("code_verifier", verifier))
	if err != nil {
		return OIDCIdentity{}, fmt.Errorf("exchange authorization code: %w", err)
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return OIDCIdentity{}, errors.New("token response has no id_token")
	}
	idToken, err := r.verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return OIDCIdentity{}, fmt.Errorf("verify id token: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(expectedNonce)) != 1 {
		return OIDCIdentity{}, errors.New("id token nonce mismatch")
	}
	var claims struct {
		Sub               string   `json:"sub"`
		PreferredUsername string   `json:"preferred_username"`
		Email             string   `json:"email"`
		Name              string   `json:"name"`
		Groups            []string `json:"groups"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return OIDCIdentity{}, fmt.Errorf("decode id token claims: %w", err)
	}
	userinfo, err := r.provider.UserInfo(ctx, oauth2.StaticTokenSource(token))
	if err != nil {
		return OIDCIdentity{}, fmt.Errorf("fetch userinfo: %w", err)
	}
	if userinfo.Subject != idToken.Subject {
		return OIDCIdentity{}, errors.New("userinfo subject does not match id token")
	}
	var ui struct {
		PreferredUsername string   `json:"preferred_username"`
		Email             string   `json:"email"`
		Name              string   `json:"name"`
		Groups            []string `json:"groups"`
	}
	if err := userinfo.Claims(&ui); err != nil {
		return OIDCIdentity{}, fmt.Errorf("decode userinfo claims: %w", err)
	}
	groups := ui.Groups
	if len(groups) == 0 {
		groups = claims.Groups
	}
	return OIDCIdentity{
		Subject:  idToken.Subject,
		Username: firstNonEmpty(ui.PreferredUsername, claims.PreferredUsername, claims.Email, claims.Sub),
		Email:    firstNonEmpty(ui.Email, claims.Email),
		Name:     firstNonEmpty(ui.Name, claims.Name, ui.PreferredUsername, claims.PreferredUsername),
		Groups:   groups,
		IDToken:  rawIDToken,
	}, nil
}

func (r *RemoteOIDC) EndSessionURL(idTokenHint, postLogoutRedirect string) string {
	if r.endSessionURL == "" || idTokenHint == "" || postLogoutRedirect == "" {
		return ""
	}
	u, err := url.Parse(r.endSessionURL)
	if err != nil {
		return ""
	}
	q := u.Query()
	q.Set("id_token_hint", idTokenHint)
	q.Set("post_logout_redirect_uri", postLogoutRedirect)
	q.Set("client_id", r.clientID)
	u.RawQuery = q.Encode()
	return u.String()
}

func registerOIDCRoutes(api chi.Router, db *pgxpool.Pool, cfg OIDCConfig, logger *slog.Logger) {
	api.Get("/auth/info", authInfoHandler(true))
	api.Get("/auth/login", oidcLoginHandler(cfg, logger))
	api.Get("/auth/callback", oidcCallbackHandler(db, cfg, logger))
	api.Post("/auth/handoff", oidcHandoffHandler(db, cfg, logger))
	api.Get("/auth/logout", oidcLogoutHandler(db, cfg, logger))
}

func authInfoHandler(oidcEnabled bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if oidcEnabled {
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
				"mode": "oidc", "login_url": authLoginPath, "handoff": true,
			}})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
			"mode": "token", "login_url": "", "handoff": false,
		}})
	}
}

func oidcLoginHandler(cfg OIDCConfig, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		state, err := newSecret("oidc_")
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to start login")
			return
		}
		nonce, err := newSecret("nonce_")
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to start login")
			return
		}
		verifier, err := newSecret("verifier_")
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to start login")
			return
		}
		challenge := base64.RawURLEncoding.EncodeToString(sha256Bytes([]byte(verifier)))
		handoffMode := r.URL.Query().Get(mobileHandoffParam)
		var payload []byte
		switch handoffMode {
		case "android":
			// The app reads a one-time code from the custom-scheme redirect, not a path.
			payload, err = json.Marshal(oidcState{
				State: state, Nonce: nonce, Verifier: verifier, Handoff: true,
			})
		case "desktop":
			cbURI := strings.TrimSpace(r.URL.Query().Get(callbackURIParam))
			if !isSafeLoopbackCallback(cbURI) {
				writeError(w, r, 400, "invalid_request", "Invalid loopback callback_uri")
				return
			}
			payload, err = json.Marshal(oidcState{
				State: state, Nonce: nonce, Verifier: verifier, Handoff: true, HandoffURI: cbURI,
			})
		default:
			payload, err = json.Marshal(oidcState{
				State: state, Nonce: nonce, Verifier: verifier,
				Redirect: safeRedirect(r.URL.Query().Get("redirect")),
			})
		}
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to start login")
			return
		}
		sealed, err := security.Encrypt(cfg.DataKey, string(payload))
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to start login")
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name: oidcStateCookie, Value: sealed, Path: "/api/v1/auth",
			HttpOnly: true, Secure: cfg.SecureCookies,
			SameSite: http.SameSiteLaxMode, MaxAge: 600,
		})
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, cfg.Client.AuthCodeURL(state, nonce, challenge), http.StatusFound)
	}
}

// oidcHandoffHandler exchanges a mobile one-time handoff code for the session
// token created during the browser OIDC callback. Codes are single-use and
// expire after handoffTTL.
func oidcHandoffHandler(db *pgxpool.Pool, cfg OIDCConfig, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Code string `json:"code"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeError(w, r, 400, "invalid_request", "Invalid request body")
			return
		}
		code := strings.TrimSpace(req.Code)
		if code == "" {
			writeError(w, r, 400, "invalid_request", "Missing code")
			return
		}
		codeHash := sha256.Sum256([]byte(code))
		var encrypted []byte
		var expiresAt time.Time
		var consumedAt *time.Time
		err := db.QueryRow(r.Context(),
			`SELECT token_encrypted, expires_at, consumed_at FROM auth_handoffs WHERE code_hash=$1`,
			codeHash[:]).Scan(&encrypted, &expiresAt, &consumedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, 401, "invalid_code", "Invalid or expired code")
			return
		}
		if err != nil {
			logger.ErrorContext(r.Context(), "auth handoff lookup failed", "error", err.Error())
			writeError(w, r, 500, "internal_error", "Unable to complete login")
			return
		}
		if consumedAt != nil || time.Now().After(expiresAt) {
			writeError(w, r, 401, "invalid_code", "Invalid or expired code")
			return
		}
		tag, err := db.Exec(r.Context(),
			`UPDATE auth_handoffs SET consumed_at = now() WHERE code_hash=$1 AND consumed_at IS NULL`,
			codeHash[:])
		if err != nil {
			logger.ErrorContext(r.Context(), "auth handoff consume failed", "error", err.Error())
			writeError(w, r, 500, "internal_error", "Unable to complete login")
			return
		}
		if tag.RowsAffected() != 1 {
			writeError(w, r, 401, "invalid_code", "Invalid or expired code")
			return
		}
		token, err := security.Decrypt(cfg.DataKey, string(encrypted))
		if err != nil {
			logger.ErrorContext(r.Context(), "auth handoff decrypt failed", "error", err.Error())
			writeError(w, r, 500, "internal_error", "Unable to complete login")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"session": token}})
	}
}

func oidcCallbackHandler(db *pgxpool.Pool, cfg OIDCConfig, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(oidcStateCookie)
		if err != nil {
			http.Error(w, "missing state cookie", http.StatusBadRequest)
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name: oidcStateCookie, Value: "", Path: "/api/v1/auth", MaxAge: -1,
			HttpOnly: true, Secure: cfg.SecureCookies, SameSite: http.SameSiteLaxMode,
		})
		raw, err := security.Decrypt(cfg.DataKey, cookie.Value)
		if err != nil {
			http.Error(w, "invalid state cookie", http.StatusBadRequest)
			return
		}
		var state oidcState
		if err := json.Unmarshal([]byte(raw), &state); err != nil {
			http.Error(w, "invalid state payload", http.StatusBadRequest)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("state")), []byte(state.State)) != 1 {
			http.Error(w, "state mismatch", http.StatusBadRequest)
			return
		}
		if e := r.URL.Query().Get("error"); e != "" {
			logger.WarnContext(r.Context(), "oidc authorization failed", "error", e, "description", r.URL.Query().Get("error_description"))
			http.Error(w, "authorization failed", http.StatusBadRequest)
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" {
			http.Error(w, "missing code", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		identity, err := cfg.Client.Exchange(ctx, code, state.Verifier, state.Nonce)
		if err != nil {
			logger.WarnContext(r.Context(), "oidc token exchange failed", "error", err.Error())
			http.Error(w, "token exchange failed", http.StatusBadGateway)
			return
		}
		if cfg.AllowedUser != "" && !matchesAllowedUser(cfg.AllowedUser, identity) {
			logger.WarnContext(r.Context(), "oidc user not allowed", "subject", identity.Subject)
			http.Error(w, "user not allowed", http.StatusForbidden)
			return
		}

		token, err := newSecret("sess_")
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to create session")
			return
		}
		hash := sha256.Sum256([]byte(token))
		encryptedIDToken, err := security.Encrypt(cfg.DataKey, identity.IDToken)
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to create session")
			return
		}
		if _, err := db.Exec(r.Context(),
			`INSERT INTO sessions(token_hash,expires_at,id_token_encrypted,user_subject,user_email,user_name)
			 VALUES($1,$2,$3,$4,$5,$6)`,
			hash[:], time.Now().Add(cfg.SessionTTL), encryptedIDToken,
			identity.Subject, identity.Email, identity.Name); err != nil {
			logger.ErrorContext(r.Context(), "oidc session insert failed", "error", err.Error())
			writeError(w, r, 500, "internal_error", "Unable to create session")
			return
		}

		if state.Handoff {
			code, err := newSecret("mh_")
			if err != nil {
				writeError(w, r, 500, "internal_error", "Unable to finish login")
				return
			}
			codeHash := sha256.Sum256([]byte(code))
			encryptedToken, err := security.Encrypt(cfg.DataKey, token)
			if err != nil {
				writeError(w, r, 500, "internal_error", "Unable to finish login")
				return
			}
			if _, err := db.Exec(r.Context(),
				`INSERT INTO auth_handoffs(code_hash,token_encrypted,expires_at) VALUES($1,$2,$3)`,
				codeHash[:], encryptedToken, time.Now().Add(handoffTTL)); err != nil {
				logger.ErrorContext(r.Context(), "auth handoff insert failed", "error", err.Error())
				writeError(w, r, 500, "internal_error", "Unable to finish login")
				return
			}
			_, _ = db.Exec(r.Context(), `DELETE FROM auth_handoffs WHERE expires_at < now() - interval '1 day'`)
			target := mobileHandoffScheme
			if isSafeLoopbackCallback(state.HandoffURI) {
				target = state.HandoffURI
			}
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, target+"?code="+url.QueryEscape(code), http.StatusFound)
			return
		}

		csrf := fmtHex(sha256Bytes([]byte("pulse-csrf:" + token)))
		maxAge := int(cfg.SessionTTL.Seconds())
		http.SetCookie(w, &http.Cookie{
			Name: sessionCookie, Value: token, Path: "/",
			HttpOnly: true, Secure: cfg.SecureCookies,
			SameSite: http.SameSiteStrictMode, MaxAge: maxAge,
		})
		http.SetCookie(w, &http.Cookie{
			Name: csrfCookie, Value: csrf, Path: "/",
			Secure: cfg.SecureCookies, SameSite: http.SameSiteStrictMode, MaxAge: maxAge,
		})
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, state.Redirect, http.StatusFound)
	}
}

func oidcLogoutHandler(db *pgxpool.Pool, cfg OIDCConfig, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var idToken string
		if cookie, err := r.Cookie(sessionCookie); err == nil {
			hash := sha256.Sum256([]byte(cookie.Value))
			var encryptedIDToken *string
			err := db.QueryRow(r.Context(),
				`SELECT id_token_encrypted FROM sessions WHERE token_hash=$1`, hash[:]).Scan(&encryptedIDToken)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				logger.WarnContext(r.Context(), "oidc logout lookup failed", "error", err.Error())
			}
			if encryptedIDToken != nil {
				if decrypted, err := security.Decrypt(cfg.DataKey, *encryptedIDToken); err == nil {
					idToken = decrypted
				}
			}
			_, _ = db.Exec(r.Context(), `UPDATE sessions SET revoked_at=now() WHERE token_hash=$1 AND revoked_at IS NULL`, hash[:])
		}
		for _, name := range []string{sessionCookie, csrfCookie} {
			http.SetCookie(w, &http.Cookie{
				Name: name, Value: "", Path: "/", MaxAge: -1,
				HttpOnly: name == sessionCookie, Secure: cfg.SecureCookies,
				SameSite: http.SameSiteStrictMode,
			})
		}
		w.Header().Set("Cache-Control", "no-store")
		// Some IdPs (e.g. Authelia 4.39) expose no end_session_endpoint. Then
		// signing out is local-only: cookies are cleared and the session is
		// revoked, but the user stays signed in at the IdP.
		if endSession := cfg.Client.EndSessionURL(idToken, cfg.PostLogoutURL); endSession != "" {
			http.Redirect(w, r, endSession, http.StatusFound)
			return
		}
		http.Redirect(w, r, "/", http.StatusFound)
	}
}

func safeRedirect(raw string) string {
	if raw == "" {
		return "/"
	}
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || u.Host != "" ||
		!strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") ||
		strings.Contains(u.Path, "\\") {
		return "/"
	}
	return u.RequestURI()
}

// isSafeLoopbackCallback enforces RFC 8252 strict loopback redirect URIs for desktop clients:
// http://127.0.0.1:<port>/callback or http://[::1]:<port>/callback (ephemeral port 1024..65535).
func isSafeLoopbackCallback(raw string) bool {
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if u.Path != "/callback" {
		return false
	}
	host := u.Hostname()
	if host != "127.0.0.1" && host != "::1" {
		return false
	}
	portStr := u.Port()
	if portStr == "" {
		return false
	}
	var port int
	for _, ch := range portStr {
		if ch < '0' || ch > '9' {
			return false
		}
		port = port*10 + int(ch-'0')
		if port > 65535 {
			return false
		}
	}
	return port >= 1024 && port <= 65535
}

func matchesAllowedUser(allowed string, identity OIDCIdentity) bool {
	for _, candidate := range []string{identity.Subject, identity.Username, identity.Email} {
		if candidate != "" && strings.EqualFold(candidate, allowed) {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
