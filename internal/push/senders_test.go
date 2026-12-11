package push

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSendBark(t *testing.T) {
	t.Setenv("PULSE_ALLOWED_OUTBOUND_HOSTS", "127.0.0.1,localhost")
	var receivedBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/push" {
			t.Errorf("expected /push, got %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&receivedBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "message": "success"})
	}))
	defer server.Close()

	cfg := map[string]any{
		"server":     server.URL,
		"device_key": "test_device_key",
		"call":       true,
		"volume":     10,
	}
	cfgBytes, _ := json.Marshal(cfg)

	extraPayload := map[string]any{
		"bark": map[string]any{
			"copy":  "123456",
			"sound": "alarm.caf",
		},
	}
	err := SendBark(context.Background(), cfgBytes, "Critical Alert", "Database is down", "critical", "alerts", "https://pulse.fly97.fun:8443/inbox/123", extraPayload)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if receivedBody["copy"] != "123456" {
		t.Errorf("expected copy 123456, got %v", receivedBody["copy"])
	}
	if receivedBody["sound"] != "alarm.caf" {
		t.Errorf("expected sound alarm.caf, got %v", receivedBody["sound"])
	}
	if receivedBody["url"] != "https://pulse.fly97.fun:8443/inbox/123" {
		t.Errorf("expected url in bark payload, got %v", receivedBody["url"])
	}

	if receivedBody["device_key"] != "test_device_key" {
		t.Errorf("expected device_key test_device_key, got %v", receivedBody["device_key"])
	}
	if receivedBody["level"] != "critical" {
		t.Errorf("expected level critical, got %v", receivedBody["level"])
	}
	if receivedBody["call"] != "1" {
		t.Errorf("expected call 1, got %v", receivedBody["call"])
	}
	if receivedBody["volume"] != float64(10) {
		t.Errorf("expected volume 10, got %v", receivedBody["volume"])
	}
}

func TestSendNtfy(t *testing.T) {
	t.Setenv("PULSE_ALLOWED_OUTBOUND_HOSTS", "127.0.0.1,localhost")
	var receivedBody map[string]any
	var authHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&receivedBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"123","time":123456789}`))
	}))
	defer server.Close()

	cfg := map[string]any{
		"server": server.URL,
		"topic":  "my-alerts",
		"token":  "tk_secret123",
	}
	cfgBytes, _ := json.Marshal(cfg)

	extraPayload := map[string]any{
		"ntfy": map[string]any{
			"tags": []string{"fire", "skull"},
			"actions": []map[string]any{
				{"action": "view", "label": "Open Grafana", "url": "https://grafana.example.com"},
			},
		},
	}
	err := SendNtfy(context.Background(), cfgBytes, "High Warning", "Memory 90%", "high", "general", "https://pulse.fly97.fun:8443/inbox/123", extraPayload)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if receivedBody["click"] != "https://pulse.fly97.fun:8443/inbox/123" {
		t.Errorf("expected click url, got %v", receivedBody["click"])
	}
	if actions, ok := receivedBody["actions"].([]any); !ok || len(actions) != 1 {
		t.Errorf("expected actions to be passed through, got %v", receivedBody["actions"])
	}

	if authHeader != "Bearer tk_secret123" {
		t.Errorf("expected Bearer token, got %s", authHeader)
	}
	if receivedBody["topic"] != "my-alerts" {
		t.Errorf("expected topic my-alerts, got %v", receivedBody["topic"])
	}
	if receivedBody["priority"] != float64(4) {
		t.Errorf("expected priority 4, got %v", receivedBody["priority"])
	}
}

func TestSendWebhook(t *testing.T) {
	t.Setenv("PULSE_ALLOWED_OUTBOUND_HOSTS", "127.0.0.1,localhost")
	var receivedBody map[string]any
	var customHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		customHeader = r.Header.Get("X-Custom-Secret")
		_ = json.NewDecoder(r.Body).Decode(&receivedBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	cfg := map[string]any{
		"url": server.URL,
		"headers": map[string]string{
			"X-Custom-Secret": "secret_abc",
		},
	}
	cfgBytes, _ := json.Marshal(cfg)

	err := SendWebhook(context.Background(), cfgBytes, "0b5b2f5e-0d5c-4f0a-9f5e-1a2b3c4d5e6f", "Task Done", "Worker finished", "normal", "tasks", map[string]any{"task_id": 42})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if customHeader != "secret_abc" {
		t.Errorf("expected custom header secret_abc, got %s", customHeader)
	}
	msg, ok := receivedBody["message"].(map[string]any)
	if !ok {
		t.Fatalf("payload missing message object: %v", receivedBody)
	}
	if msg["id"] != "0b5b2f5e-0d5c-4f0a-9f5e-1a2b3c4d5e6f" {
		t.Errorf("expected message id in payload, got %v", msg["id"])
	}
	if !ok || msg["title"] != "Task Done" {
		t.Errorf("expected message.title Task Done, got %v", receivedBody)
	}
}

// SSRF: without PULSE_ALLOWED_OUTBOUND_HOSTS, destinations on loopback,
// cloud metadata, and RFC1918 addresses must be rejected before dialing.
func TestSSRFBlockedHosts(t *testing.T) {
	t.Setenv("PULSE_ALLOWED_OUTBOUND_HOSTS", "")
	cases := []struct {
		name string
		url  string
	}{
		{"loopback", "http://127.0.0.1:8080/hook"},
		{"loopback-v6", "http://[::1]:8080/hook"},
		{"metadata", "http://169.254.169.254/latest/meta-data/"},
		{"rfc1918", "http://10.0.0.1/hook"},
		{"rfc1918-class-c", "http://192.168.1.1/hook"},
		{"cgnat", "http://100.64.0.1/hook"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, _ := json.Marshal(map[string]any{"url": tc.url})
			err := SendWebhook(context.Background(), cfg, "id", "t", "b", "normal", "test", nil)
			if err == nil {
				t.Fatalf("expected SSRF rejection for %s", tc.url)
			}
			if !strings.Contains(err.Error(), "blocked") {
				t.Errorf("expected blocked-address error, got %v", err)
			}
		})
	}
}

// Redirects must not be followed (the client returns the 3xx itself).
func TestSSRFRedirectNotFollowed(t *testing.T) {
	t.Setenv("PULSE_ALLOWED_OUTBOUND_HOSTS", "127.0.0.1,localhost")
	var hitTarget bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitTarget = true
	}))
	defer target.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/internal", http.StatusFound)
	}))
	defer redirector.Close()

	cfg, _ := json.Marshal(map[string]any{"url": redirector.URL})
	err := SendWebhook(context.Background(), cfg, "id", "t", "b", "normal", "test", nil)
	if err == nil {
		t.Fatal("expected error on redirect response")
	}
	if hitTarget {
		t.Fatal("redirect target must not be followed")
	}
	if !strings.Contains(err.Error(), "HTTP 302") {
		t.Errorf("expected HTTP 302 in error, got %v", err)
	}
}
