package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/oauth2/jwt"
)

// ErrFCMNotConfigured reports that the worker has no FCM credentials. The
// attempt is terminal (no retry); every other delivery channel is untouched.
var ErrFCMNotConfigured = errors.New("fcm delivery not configured")

const (
	fcmMessagingScope  = "https://www.googleapis.com/auth/firebase.messaging"
	defaultTokenURL    = "https://oauth2.googleapis.com/token"
	fcmEndpointPattern = "https://fcm.googleapis.com/v1/projects/%s/messages:send"
)

// serviceAccount is the subset of a Google service-account JSON key that the
// standard OAuth2 JWT bearer flow needs. Tests point tokenURI at a local
// httptest server so nothing ever reaches Google.
type serviceAccount struct {
	ProjectID   string `json:"project_id"`
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
}

// FCMSender delivers data-only messages through the FCM HTTP v1 API using the
// standard OAuth2 service-account (JWT bearer) flow — no Firebase admin SDK.
// The endpoint and HTTP client are injectable so tests stay fully mocked.
type FCMSender struct {
	projectID string
	endpoint  string
	client    *http.Client
}

// NewFCMSenderFromCredentials builds a sender from raw service-account JSON.
func NewFCMSenderFromCredentials(projectID string, credentialsJSON []byte) (*FCMSender, error) {
	if strings.TrimSpace(projectID) == "" || len(credentialsJSON) == 0 {
		return nil, ErrFCMNotConfigured
	}
	var sa serviceAccount
	if err := json.Unmarshal(credentialsJSON, &sa); err != nil {
		return nil, fmt.Errorf("parse fcm service account json: %w", err)
	}
	if sa.ClientEmail == "" || sa.PrivateKey == "" {
		return nil, errors.New("fcm service account json missing client_email or private_key")
	}
	tokenURL := sa.TokenURI
	if tokenURL == "" {
		tokenURL = defaultTokenURL
	}
	jwtCfg := &jwt.Config{
		Email:      sa.ClientEmail,
		PrivateKey: []byte(sa.PrivateKey),
		TokenURL:   tokenURL,
		Scopes:     []string{fcmMessagingScope},
	}
	client := jwtCfg.Client(context.Background())
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.Timeout = 20 * time.Second
	return &FCMSender{
		projectID: projectID,
		endpoint:  fmt.Sprintf(fcmEndpointPattern, projectID),
		client:    client,
	}, nil
}

// NewFCMSenderFromFile reads the service-account key file at path.
func NewFCMSenderFromFile(projectID, path string) (*FCMSender, error) {
	credentials, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read fcm credentials file: %w", err)
	}
	return NewFCMSenderFromCredentials(projectID, credentials)
}

// fcmSendRequest is the FCM v1 messages:send envelope. Messages are data-only
// so the Android client owns notification rendering and tap routing.
type fcmSendRequest struct {
	Message fcmMessage `json:"message"`
}

type fcmMessage struct {
	Token   string            `json:"token"`
	Data    map[string]string `json:"data"`
	Android *fcmAndroidConfig `json:"android,omitempty"`
}

type fcmAndroidConfig struct {
	Priority string `json:"priority"`
}

// Send pushes one data message to a device registration token.
func (s *FCMSender) Send(ctx context.Context, token string, data map[string]string, priority string) error {
	if s == nil || s.client == nil {
		return ErrFCMNotConfigured
	}
	if strings.TrimSpace(token) == "" {
		return ErrSubscriptionExpired
	}
	if data == nil {
		data = map[string]string{}
	}
	body, err := json.Marshal(fcmSendRequest{Message: fcmMessage{
		Token:   token,
		Data:    data,
		Android: &fcmAndroidConfig{Priority: fcmAndroidPriority(priority)},
	}})
	if err != nil {
		return fmt.Errorf("encode fcm request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("fcm request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	if fcmTokenInvalid(resp.StatusCode, payload) {
		return ErrSubscriptionExpired
	}
	return fmt.Errorf("fcm rejected notification (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(payload)))
}

// fcmTokenInvalid reports whether the FCM response proves the registration
// token itself is dead and must be unregistered instead of retried:
// UNREGISTERED / SENDER_ID_MISMATCH (token belongs to another sender), HTTP
// 410 Gone, or an INVALID_ARGUMENT that explicitly names an invalid
// registration token. Configuration and credential errors
// (THIRD_PARTY_AUTH_ERROR, PERMISSION_DENIED, bad payload, 5xx) are NOT
// token failures: they surface as ordinary errors so the worker retries
// without touching the stored token.
func fcmTokenInvalid(status int, body []byte) bool {
	if status == http.StatusGone {
		return true
	}
	for _, code := range []string{`"UNREGISTERED"`, `"SENDER_ID_MISMATCH"`} {
		if strings.Contains(string(body), code) {
			return true
		}
	}
	if status == http.StatusBadRequest && strings.Contains(strings.ToLower(string(body)), "registration token") {
		return true
	}
	return false
}

// fcmAndroidPriority maps Pulse priority onto FCM Android delivery priority.
// Android Doze defers "normal" priority FCM messages until the next maintenance
// window (often 15-60+ minutes or screen-on). Because Pulse delivers real-time
// user-visible notifications, all non-low priorities use "high" so sleeping
// devices wake immediately; only explicit "low" priority uses "normal".
func fcmAndroidPriority(priority string) string {
	switch strings.ToLower(strings.TrimSpace(priority)) {
	case "low":
		return "normal"
	default:
		return "high"
	}
}

// FCMDataFromPayload converts a marshalled push payload (flat JSON with string
// values) into the string map the FCM v1 data field requires.
func FCMDataFromPayload(payload []byte) (map[string]string, error) {
	var generic map[string]any
	if err := json.Unmarshal(payload, &generic); err != nil {
		return nil, fmt.Errorf("decode push payload: %w", err)
	}
	data := make(map[string]string, len(generic))
	for key, value := range generic {
		switch typed := value.(type) {
		case string:
			data[key] = typed
		case nil:
			data[key] = ""
		default:
			data[key] = fmt.Sprint(typed)
		}
	}
	return data, nil
}
