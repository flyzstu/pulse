package push

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeFCM stands up one local httptest server that plays both the OAuth2
// token endpoint (/token) and the FCM v1 endpoint (/send), wired into a real
// FCMSender. Nothing ever reaches Google.
type fakeFCM struct {
	sender     *FCMSender
	tokenCalls int
	sendAuth   string
	sendBody   []byte
	sendStatus int
}

func newFakeFCM(t *testing.T, fcmStatus int, fcmBody string) *fakeFCM {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})

	fake := &fakeFCM{sendStatus: fcmStatus}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			fake.tokenCalls++
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), "grant_type=urn%3Aietf%3Aparams%3Aoauth%3Agrant-type%3Ajw") {
				t.Errorf("token request grant_type/assertion wrong: %s", body)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"access_token":"fake-access-token","token_type":"Bearer","expires_in":3600}`)
		case "/send":
			fake.sendAuth = r.Header.Get("Authorization")
			fake.sendBody, _ = io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(fcmStatus)
			_, _ = io.WriteString(w, fcmBody)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	credentials := map[string]any{
		"project_id":   "test-project",
		"client_email": "tester@test-project.iam.gserviceaccount.com",
		"private_key":  string(pemKey),
		"token_uri":    server.URL + "/token",
	}
	raw, err := json.Marshal(credentials)
	if err != nil {
		t.Fatal(err)
	}
	sender, err := NewFCMSenderFromCredentials("test-project", raw)
	if err != nil {
		t.Fatalf("NewFCMSenderFromCredentials: %v", err)
	}
	sender.endpoint = server.URL + "/send"
	fake.sender = sender
	return fake
}

func TestFCMSenderSendsDataOnlyMessageWithOAuth(t *testing.T) {
	fake := newFakeFCM(t, http.StatusOK, `{"name":"projects/test-project/messages/1"}`)

	data := map[string]string{
		"message_id": "11111111-2222-3333-4444-555555555555",
		"title":      "构建完成",
		"body":       "pipeline #42 passed",
		"priority":   "critical",
		"channel":    "ci",
		"click_url":  "https://pulse.example.com/inbox/11111111-2222-3333-4444-555555555555",
	}
	if err := fake.sender.Send(context.Background(), "tok-abc123", data, "critical"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if fake.tokenCalls != 1 {
		t.Fatalf("token endpoint calls = %d, want 1 (standard OAuth2 client-credentials flow)", fake.tokenCalls)
	}
	if fake.sendAuth != "Bearer fake-access-token" {
		t.Fatalf("Authorization = %q, want bearer access token", fake.sendAuth)
	}

	var request struct {
		Message struct {
			Token   string            `json:"token"`
			Data    map[string]string `json:"data"`
			Android struct {
				Priority string `json:"priority"`
			} `json:"android"`
			Notification any `json:"notification"`
		} `json:"message"`
	}
	if err := json.Unmarshal(fake.sendBody, &request); err != nil {
		t.Fatalf("decode fcm request: %v (%s)", err, fake.sendBody)
	}
	if request.Message.Token != "tok-abc123" {
		t.Fatalf("message.token = %q", request.Message.Token)
	}
	if request.Message.Data["message_id"] != data["message_id"] || request.Message.Data["click_url"] != data["click_url"] {
		t.Fatalf("data = %#v", request.Message.Data)
	}
	if request.Message.Android.Priority != "high" {
		t.Fatalf("android priority = %q, want high for critical", request.Message.Android.Priority)
	}
	if request.Message.Notification != nil {
		t.Fatal("messages must be data-only (client owns notification rendering); notification block present")
	}
}

func TestFCMSenderMapsExpiredToken(t *testing.T) {
	fake := newFakeFCM(t, http.StatusNotFound,
		`{"error":{"code":404,"message":"Requested entity was not found.","status":"NOT_FOUND","details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"UNREGISTERED"}]}}`)
	err := fake.sender.Send(context.Background(), "dead-token", map[string]string{"title": "x"}, "normal")
	if err != ErrSubscriptionExpired {
		t.Fatalf("Send err = %v, want ErrSubscriptionExpired", err)
	}
}

func TestFCMSenderMapsInvalidTokenArgument(t *testing.T) {
	fake := newFakeFCM(t, http.StatusBadRequest,
		`{"error":{"code":400,"message":"The registration token is not valid.","status":"INVALID_ARGUMENT"}}`)
	err := fake.sender.Send(context.Background(), "bad-token", map[string]string{"title": "x"}, "normal")
	if err != ErrSubscriptionExpired {
		t.Fatalf("Send err = %v, want ErrSubscriptionExpired", err)
	}
}

func TestFCMSenderKeepsServerErrorsRetryable(t *testing.T) {
	fake := newFakeFCM(t, http.StatusServiceUnavailable, `{"error":{"status":"UNAVAILABLE"}}`)
	err := fake.sender.Send(context.Background(), "tok", map[string]string{"title": "x"}, "normal")
	if err == nil {
		t.Fatal("503 must be an error")
	}
	if err == ErrSubscriptionExpired || err == ErrFCMNotConfigured {
		t.Fatalf("503 misclassified as %v", err)
	}
}

// THIRD_PARTY_AUTH_ERROR is a service-account/credential configuration
// problem, not a dead registration token: the worker must retry without
// clearing the stored token.
func TestFCMSenderKeepsConfigErrorsRetryable(t *testing.T) {
	fake := newFakeFCM(t, http.StatusForbidden,
		`{"error":{"code":403,"message":"Third-party auth error.","status":"PERMISSION_DENIED","details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"THIRD_PARTY_AUTH_ERROR"}]}}`)
	err := fake.sender.Send(context.Background(), "tok", map[string]string{"title": "x"}, "normal")
	if err == nil {
		t.Fatal("403 THIRD_PARTY_AUTH_ERROR must be an error")
	}
	if err == ErrSubscriptionExpired {
		t.Fatal("config error must not be classified as dead token (would clear it)")
	}
}

func TestFCMSenderWithoutCredentials(t *testing.T) {
	if _, err := NewFCMSenderFromCredentials("", []byte(`{}`)); err != ErrFCMNotConfigured {
		t.Fatalf("empty project: err = %v, want ErrFCMNotConfigured", err)
	}
	var nilSender *FCMSender
	if err := nilSender.Send(context.Background(), "tok", nil, "normal"); err != ErrFCMNotConfigured {
		t.Fatalf("nil sender: err = %v, want ErrFCMNotConfigured", err)
	}
	if _, err := NewFCMSenderFromCredentials("p", []byte("not-json")); err == nil {
		t.Fatal("invalid json accepted")
	}
	if _, err := NewFCMSenderFromCredentials("p", []byte(`{"client_email":"","private_key":""}`)); err == nil {
		t.Fatal("service account without key accepted")
	}
}

func TestFCMTokenInvalidClassification(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"404 unregistered", 404, `{"error":{"status":"NOT_FOUND","details":[{"errorCode":"UNREGISTERED"}]}}`, true},
		{"410 gone", 410, `gone`, true},
		{"sender mismatch", 400, `{"error":{"status":"INVALID_ARGUMENT","details":[{"errorCode":"SENDER_ID_MISMATCH"}]}}`, true},
		{"third party auth is config error not token death", 403, `{"error":{"status":"PERMISSION_DENIED","details":[{"errorCode":"THIRD_PARTY_AUTH_ERROR"}]}}`, false},
		{"permission denied keeps token", 403, `{"error":{"status":"PERMISSION_DENIED","message":"Service account has no permission."}}`, false},
		{"invalid token argument", 400, `{"error":{"message":"The registration token is not valid."}}`, true},
		{"bad argument unrelated", 400, `{"error":{"message":"Invalid data payload supplied."}}`, false},
		{"project not found", 404, `{"error":{"message":"Project 'x' was not found."}}`, false},
		{"server error", 500, `oops`, false},
	}
	for _, tc := range cases {
		if got := fcmTokenInvalid(tc.status, []byte(tc.body)); got != tc.want {
			t.Errorf("%s: fcmTokenInvalid(%d, %s) = %v, want %v", tc.name, tc.status, tc.body, got, tc.want)
		}
	}
}

func TestFCMAndroidPriorityMapping(t *testing.T) {
	for _, p := range []string{"critical", "high", "normal", "", "other"} {
		if got := fcmAndroidPriority(p); got != "high" {
			t.Fatalf("fcmAndroidPriority(%q) = %q, want high", p, got)
		}
	}
	if got := fcmAndroidPriority("low"); got != "normal" {
		t.Fatalf("fcmAndroidPriority(%q) = %q, want normal", "low", got)
	}
}

func TestFCMDataFromPayload(t *testing.T) {
	payload := []byte(`{"message_id":"m1","title":"t","body":"b","priority":"high","channel":"c","click_url":"https://x/i/m1"}`)
	data, err := FCMDataFromPayload(payload)
	if err != nil {
		t.Fatal(err)
	}
	if data["message_id"] != "m1" || data["click_url"] != "https://x/i/m1" || data["priority"] != "high" {
		t.Fatalf("data = %#v", data)
	}
	if _, err := FCMDataFromPayload([]byte("not json")); err == nil {
		t.Fatal("invalid payload accepted")
	}
}
