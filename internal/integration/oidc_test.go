package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pulse/pulse-server/internal/httpapi"
)

type fakeOIDCClient struct {
	state       string
	nonce       string
	verifier    string
	identity    httpapi.OIDCIdentity
	exchangeErr error
}

func (f *fakeOIDCClient) AuthCodeURL(state, nonce, challenge string) string {
	f.state, f.nonce = state, nonce
	return "https://idp.example/authorize?state=" + url.QueryEscape(state)
}

func (f *fakeOIDCClient) Exchange(ctx context.Context, code, verifier, expectedNonce string) (httpapi.OIDCIdentity, error) {
	f.verifier = verifier
	if f.exchangeErr != nil {
		return httpapi.OIDCIdentity{}, f.exchangeErr
	}
	return f.identity, nil
}

func (f *fakeOIDCClient) EndSessionURL(idTokenHint, postLogoutRedirect string) string {
	if idTokenHint == "" {
		return ""
	}
	return "https://idp.example/logout?id_token_hint=" + url.QueryEscape(idTokenHint) +
		"&post_logout_redirect_uri=" + url.QueryEscape(postLogoutRedirect)
}

func newOIDCServer(t *testing.T, rig *testRig, fake *fakeOIDCClient, allowed string) *httptest.Server {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := httptest.NewServer(httpapi.NewRouter(
		"integration", rig.pool, "", "", "", testEncryptionKey, nil, false, logger,
		httpapi.OIDCConfig{
			Client:        fake,
			AllowedUser:   allowed,
			SessionTTL:    time.Hour,
			DataKey:       testEncryptionKey,
			PostLogoutURL: "https://app.example/",
			SecureCookies: false,
		},
	))
	t.Cleanup(server.Close)
	t.Cleanup(func() {
		_, _ = rig.pool.Exec(context.Background(), `DELETE FROM sessions WHERE user_subject IN ('alice','bob')`)
	})
	return server
}

func noRedirectClient() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

func cookieByName(cookies []*http.Cookie, name string) *http.Cookie {
	for _, cookie := range cookies {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

func getJSON(t *testing.T, client *http.Client, rawURL string, cookies ...*http.Cookie) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, rawURL, nil)
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var decoded map[string]any
	_ = json.Unmarshal(body, &decoded)
	return resp.StatusCode, decoded
}

func TestOIDCDisabledInfo(t *testing.T) {
	rig := newTestRig(t)
	status, body := getJSON(t, http.DefaultClient, rig.server.URL+"/api/v1/auth/info")
	if status != http.StatusOK {
		t.Fatalf("status=%d", status)
	}
	data := body["data"].(map[string]any)
	if data["mode"] != "token" || data["login_url"] != "" {
		t.Fatalf("info=%v", data)
	}
}

func TestOIDCLoginCallbackLogout(t *testing.T) {
	rig := newTestRig(t)
	fake := &fakeOIDCClient{identity: httpapi.OIDCIdentity{
		Subject: "alice", Username: "alice", Email: "alice@example.com",
		Name: "Alice", Groups: []string{"admins"}, IDToken: "fake-id-token",
	}}
	server := newOIDCServer(t, rig, fake, "alice@example.com")
	client := noRedirectClient()

	status, body := getJSON(t, client, server.URL+"/api/v1/auth/info")
	if status != http.StatusOK || body["data"].(map[string]any)["mode"] != "oidc" {
		t.Fatalf("info status=%d body=%v", status, body)
	}

	login, err := client.Get(server.URL + "/api/v1/auth/login?redirect=/inbox")
	if err != nil {
		t.Fatal(err)
	}
	login.Body.Close()
	if login.StatusCode != http.StatusFound {
		t.Fatalf("login status=%d", login.StatusCode)
	}
	if location := login.Header.Get("Location"); !strings.HasPrefix(location, "https://idp.example/authorize") {
		t.Fatalf("login location=%s", location)
	}
	stateCookie := cookieByName(login.Cookies(), "pulse_oidc_state")
	if stateCookie == nil || stateCookie.Value == "" {
		t.Fatal("missing oidc state cookie")
	}

	// Missing state cookie.
	if resp, err := client.Get(server.URL + "/api/v1/auth/callback?code=good&state=" + url.QueryEscape(fake.state)); err != nil {
		t.Fatal(err)
	} else {
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("callback without state cookie status=%d", resp.StatusCode)
		}
	}

	// Wrong state.
	badReq, _ := http.NewRequest(http.MethodGet,
		server.URL+"/api/v1/auth/callback?code=good&state=wrong", nil)
	badReq.AddCookie(stateCookie)
	badResp, err := client.Do(badReq)
	if err != nil {
		t.Fatal(err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("wrong state status=%d", badResp.StatusCode)
	}

	// Successful callback (the state cookie was not consumed by the failed request
	// because the handler only clears it after reading it; reuse the original).
	callbackReq, _ := http.NewRequest(http.MethodGet,
		server.URL+"/api/v1/auth/callback?code=good&state="+url.QueryEscape(fake.state), nil)
	callbackReq.AddCookie(stateCookie)
	callback, err := client.Do(callbackReq)
	if err != nil {
		t.Fatal(err)
	}
	callback.Body.Close()
	if callback.StatusCode != http.StatusFound {
		t.Fatalf("callback status=%d", callback.StatusCode)
	}
	if location := callback.Header.Get("Location"); location != "/inbox" {
		t.Fatalf("callback location=%s", location)
	}
	sessionCookie := cookieByName(callback.Cookies(), "pulse_session")
	csrfCookie := cookieByName(callback.Cookies(), "pulse_csrf")
	if sessionCookie == nil || sessionCookie.Value == "" || csrfCookie == nil || csrfCookie.Value == "" {
		t.Fatalf("missing session cookies: %v", callback.Cookies())
	}
	if fake.verifier == "" {
		t.Fatal("code verifier was not forwarded to the token exchange")
	}

	status, body = getJSON(t, client, server.URL+"/api/v1/session", sessionCookie)
	if status != http.StatusOK {
		t.Fatalf("session status=%d body=%v", status, body)
	}
	if body["data"].(map[string]any)["authenticated"] != true {
		t.Fatalf("session body=%v", body)
	}

	logout, err := func() (*http.Response, error) {
		req, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/auth/logout", nil)
		req.AddCookie(sessionCookie)
		return client.Do(req)
	}()
	if err != nil {
		t.Fatal(err)
	}
	logout.Body.Close()
	if logout.StatusCode != http.StatusFound {
		t.Fatalf("logout status=%d", logout.StatusCode)
	}
	location := logout.Header.Get("Location")
	if !strings.HasPrefix(location, "https://idp.example/logout") || !strings.Contains(location, "fake-id-token") {
		t.Fatalf("logout location=%s", location)
	}

	status, _ = getJSON(t, client, server.URL+"/api/v1/session", sessionCookie)
	if status != http.StatusUnauthorized {
		t.Fatalf("session after logout status=%d want 401", status)
	}
}

func TestOIDCAllowedUserAndExchangeFailure(t *testing.T) {
	rig := newTestRig(t)
	fake := &fakeOIDCClient{identity: httpapi.OIDCIdentity{
		Subject: "bob", Username: "bob", Email: "bob@example.com", IDToken: "bob-token",
	}}
	server := newOIDCServer(t, rig, fake, "alice@example.com")
	client := noRedirectClient()

	login, _ := client.Get(server.URL + "/api/v1/auth/login")
	login.Body.Close()
	stateCookie := cookieByName(login.Cookies(), "pulse_oidc_state")
	req, _ := http.NewRequest(http.MethodGet,
		server.URL+"/api/v1/auth/callback?code=good&state="+url.QueryEscape(fake.state), nil)
	req.AddCookie(stateCookie)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("disallowed user status=%d want 403", resp.StatusCode)
	}

	fake.exchangeErr = fmt.Errorf("idp unavailable")
	login2, _ := client.Get(server.URL + "/api/v1/auth/login")
	login2.Body.Close()
	stateCookie2 := cookieByName(login2.Cookies(), "pulse_oidc_state")
	req2, _ := http.NewRequest(http.MethodGet,
		server.URL+"/api/v1/auth/callback?code=good&state="+url.QueryEscape(fake.state), nil)
	req2.AddCookie(stateCookie2)
	resp2, err := client.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusBadGateway {
		t.Fatalf("exchange failure status=%d want 502", resp2.StatusCode)
	}
}

func TestOIDCMobileHandoff(t *testing.T) {
	rig := newTestRig(t)
	fake := &fakeOIDCClient{identity: httpapi.OIDCIdentity{
		Subject: "alice", Username: "alice", Email: "alice@example.com",
		Name: "Alice", IDToken: "fake-id-token",
	}}
	server := newOIDCServer(t, rig, fake, "alice@example.com")
	client := noRedirectClient()

	status, body := getJSON(t, client, server.URL+"/api/v1/auth/info")
	if status != http.StatusOK || body["data"].(map[string]any)["handoff"] != true {
		t.Fatalf("info status=%d body=%v", status, body)
	}

	login, err := client.Get(server.URL + "/api/v1/auth/login?handoff=android")
	if err != nil {
		t.Fatal(err)
	}
	login.Body.Close()
	if login.StatusCode != http.StatusFound {
		t.Fatalf("login status=%d", login.StatusCode)
	}
	stateCookie := cookieByName(login.Cookies(), "pulse_oidc_state")
	if stateCookie == nil {
		t.Fatal("missing oidc state cookie")
	}

	req, _ := http.NewRequest(http.MethodGet,
		server.URL+"/api/v1/auth/callback?code=good&state="+url.QueryEscape(fake.state), nil)
	req.AddCookie(stateCookie)
	callback, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	callback.Body.Close()
	if callback.StatusCode != http.StatusFound {
		t.Fatalf("callback status=%d", callback.StatusCode)
	}
	if cookieByName(callback.Cookies(), "pulse_session") != nil {
		t.Fatal("handoff callback must not set a browser session cookie")
	}
	location := callback.Header.Get("Location")
	if !strings.HasPrefix(location, "pulse://auth/callback?code=") {
		t.Fatalf("handoff location=%s", location)
	}
	code := strings.TrimPrefix(location, "pulse://auth/callback?code=")
	code, _ = url.QueryUnescape(code)
	if code == "" {
		t.Fatal("empty handoff code")
	}

	exchange := func(code string) (int, map[string]any) {
		body := strings.NewReader(`{"code":"` + code + `"}`)
		resp, err := http.Post(server.URL+"/api/v1/auth/handoff", "application/json", body)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var decoded map[string]any
		_ = json.Unmarshal(raw, &decoded)
		return resp.StatusCode, decoded
	}

	exchangeStatus, exchangeBody := exchange(code)
	if exchangeStatus != http.StatusOK {
		t.Fatalf("exchange status=%d body=%v", exchangeStatus, exchangeBody)
	}
	session, _ := exchangeBody["data"].(map[string]any)["session"].(string)
	if session == "" {
		t.Fatalf("exchange body=%v", exchangeBody)
	}

	// Single use: replaying the code is rejected.
	if replayStatus, _ := exchange(code); replayStatus != http.StatusUnauthorized {
		t.Fatalf("replay status=%d want 401", replayStatus)
	}

	// The issued session token is a real Pulse session.
	sessionCookie := &http.Cookie{Name: "pulse_session", Value: session}
	if status, body := getJSON(t, client, server.URL+"/api/v1/session", sessionCookie); status != http.StatusOK {
		t.Fatalf("session status=%d body=%v", status, body)
	}
}
