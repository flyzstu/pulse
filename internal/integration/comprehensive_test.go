package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pulse/pulse-server/internal/worker"
)

func newWorkerFor(rig *testRig) *worker.Worker {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return worker.New(rig.pool, logger, "vapid-public", "vapid-private", "mailto:test@example.com", rig.encryptionKey)
}

func TestTokenAuth(t *testing.T) {
	rig := newTestRig(t)
	if result := rig.postMessage(rig.apiKey, "token-auth-1", `{"title":"valid"}`); result.status != http.StatusCreated {
		t.Fatalf("valid token status=%d: %v", result.status, result.body)
	}
	if result := rig.postMessage("invalid-key", "token-auth-2", `{"title":"invalid"}`); result.status != http.StatusUnauthorized {
		t.Fatalf("invalid token status=%d: %v", result.status, result.body)
	}
	if _, err := rig.pool.Exec(context.Background(), `UPDATE channel_tokens SET revoked_at=now() WHERE id=$1`, rig.tokenID); err != nil {
		t.Fatal(err)
	}
	if result := rig.postMessage(rig.apiKey, "token-auth-3", `{"title":"revoked"}`); result.status != http.StatusUnauthorized {
		t.Fatalf("revoked token status=%d: %v", result.status, result.body)
	}
}

func TestChannelIsImpliedByToken(t *testing.T) {
	rig := newTestRig(t)
	plain := rig.postMessage(rig.apiKey, "implied-1", `{"title":"no channel"}`)
	if plain.status != http.StatusCreated {
		t.Fatalf("no channel status=%d: %v", plain.status, plain.body)
	}
	data := plain.body["data"].(map[string]any)
	if data["channel"] != rig.slug {
		t.Fatalf("channel=%v want %s", data["channel"], rig.slug)
	}

	if result := rig.postMessage(rig.apiKey, "implied-2", `{"title":"wrong channel","channel":"not-this-one"}`); result.status != http.StatusConflict {
		t.Fatalf("wrong channel status=%d: %v", result.status, result.body)
	}
	if result := rig.postMessage(rig.apiKey, "implied-3", fmt.Sprintf(`{"title":"matching channel","channel":%q}`, rig.slug)); result.status != http.StatusCreated {
		t.Fatalf("matching channel status=%d: %v", result.status, result.body)
	}
}

func TestFanOutCreatesOneAttemptPerDestination(t *testing.T) {
	rig := newTestRig(t)
	rig.addDestination("bark", `{"device_key":"k"}`, "low")
	rig.addDestination("webhook", `{"url":"https://example.com/hook"}`, "low")
	result := rig.postMessage(rig.apiKey, "fanout-1", `{"title":"fanout"}`)
	subs, dests := rig.attemptCounts(rig.messageID(result))
	if subs != 0 || dests != 2 {
		t.Fatalf("attempts subscriptions=%d destinations=%d, want 0/2", subs, dests)
	}
}

func TestPushScopeAllSelectedAndDisabled(t *testing.T) {
	rig := newTestRig(t)
	devA, _ := rig.addDevice("low")
	devB, _ := rig.addDevice("low")
	rig.addSubscription(devA)
	rig.addSubscription(devB)

	all := rig.postMessage(rig.apiKey, "scope-all", `{"title":"all"}`)
	if subs, _ := rig.attemptCounts(rig.messageID(all)); subs != 2 {
		t.Fatalf("push_scope=all subscriptions=%d want 2", subs)
	}

	if _, err := rig.pool.Exec(context.Background(),
		`UPDATE channels SET push_scope='selected' WHERE id=$1`, rig.channelID); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.pool.Exec(context.Background(),
		`INSERT INTO channel_push_devices(channel_id,device_id) VALUES($1,$2)`, rig.channelID, devA); err != nil {
		t.Fatal(err)
	}
	selected := rig.postMessage(rig.apiKey, "scope-selected", `{"title":"selected"}`)
	if subs, _ := rig.attemptCounts(rig.messageID(selected)); subs != 1 {
		t.Fatalf("push_scope=selected subscriptions=%d want 1", subs)
	}
	status, body, raw := rig.dashboard(http.MethodGet, "/api/v1/channels/"+rig.channelID.String(), "")
	if status != http.StatusOK {
		t.Fatalf("get channel status=%d %s", status, raw)
	}
	channelData := body["data"].(map[string]any)["channel"].(map[string]any)
	ids, _ := channelData["push_device_ids"].([]any)
	if len(ids) != 1 || ids[0] != devA.String() {
		t.Fatalf("push_device_ids=%v want [%s]", ids, devA)
	}

	if _, err := rig.pool.Exec(context.Background(),
		`UPDATE channels SET push_enabled=false WHERE id=$1`, rig.channelID); err != nil {
		t.Fatal(err)
	}
	disabled := rig.postMessage(rig.apiKey, "scope-off", `{"title":"off"}`)
	if subs, _ := rig.attemptCounts(rig.messageID(disabled)); subs != 0 {
		t.Fatalf("push_enabled=false subscriptions=%d want 0", subs)
	}
}

func TestPriorityThresholds(t *testing.T) {
	rig := newTestRig(t)
	rig.addDestination("bark", `{"device_key":"k"}`, "high")

	normal := rig.postMessage(rig.apiKey, "priority-normal", `{"title":"normal","priority":"normal"}`)
	if _, dests := rig.attemptCounts(rig.messageID(normal)); dests != 0 {
		t.Fatalf("normal below destination threshold created %d attempts", dests)
	}
	high := rig.postMessage(rig.apiKey, "priority-high", `{"title":"high","priority":"high"}`)
	if _, dests := rig.attemptCounts(rig.messageID(high)); dests != 1 {
		t.Fatalf("high at destination threshold created %d attempts", dests)
	}

	device, _ := rig.addDevice("high")
	rig.addSubscription(device)
	normalPush := rig.postMessage(rig.apiKey, "device-priority-normal", `{"title":"device normal","priority":"normal"}`)
	if subs, _ := rig.attemptCounts(rig.messageID(normalPush)); subs != 0 {
		t.Fatalf("normal below device threshold created %d push attempts", subs)
	}
	highPush := rig.postMessage(rig.apiKey, "device-priority-high", `{"title":"device high","priority":"high"}`)
	if subs, _ := rig.attemptCounts(rig.messageID(highPush)); subs != 1 {
		t.Fatalf("high at device threshold created %d push attempts", subs)
	}
}

func TestWorkerDestinationDeliveries(t *testing.T) {
	cases := []struct {
		name   string
		typ    string
		config func(url string) string
		path   string
	}{
		{"bark", "bark", func(url string) string { return fmt.Sprintf(`{"device_key":"k","server":%q}`, url) }, "/push"},
		{"ntfy", "ntfy", func(url string) string { return fmt.Sprintf(`{"topic":"t","server":%q}`, url) }, "/"},
		{"webhook", "webhook", func(url string) string { return fmt.Sprintf(`{"url":%q}`, url) }, "/"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rig := newTestRig(t)
			var hits int32
			var lastPath string
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				atomic.AddInt32(&hits, 1)
				lastPath = r.URL.Path
				w.WriteHeader(http.StatusOK)
			}))
			defer target.Close()

			rig.addDestination(tc.typ, tc.config(target.URL), "low")
			created := rig.postMessage(rig.apiKey, "worker-"+tc.name, `{"title":"deliver"}`)
			messageID := rig.messageID(created)

			if err := newWorkerFor(rig).ProcessDeliveriesOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
			var status string
			var responseStatus *int
			if err := rig.pool.QueryRow(context.Background(),
				`SELECT status,response_status FROM delivery_attempts WHERE message_id=$1 AND destination_id IS NOT NULL`, messageID).Scan(&status, &responseStatus); err != nil {
				t.Fatal(err)
			}
			if status != "sent" || responseStatus == nil || *responseStatus != 200 {
				t.Fatalf("status=%s response=%v hits=%d", status, responseStatus, hits)
			}
			if hits != 1 || lastPath != tc.path {
				t.Fatalf("hits=%d path=%s want 1/%s", hits, lastPath, tc.path)
			}
		})
	}
}

func TestWorkerPartialFailureRetriesOnlyFailedDestination(t *testing.T) {
	rig := newTestRig(t)
	okServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer okServer.Close()
	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
	defer badServer.Close()

	rig.addDestination("bark", fmt.Sprintf(`{"device_key":"k","server":%q}`, okServer.URL), "low")
	rig.addDestination("ntfy", fmt.Sprintf(`{"topic":"t","server":%q}`, badServer.URL), "low")
	created := rig.postMessage(rig.apiKey, "partial-failure", `{"title":"partial"}`)
	messageID := rig.messageID(created)

	if err := newWorkerFor(rig).ProcessDeliveriesOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, err := rig.pool.Query(context.Background(),
		`SELECT t.type,d.status,d.attempt_number FROM delivery_attempts d JOIN channel_destinations t ON t.id=d.destination_id
		 WHERE d.message_id=$1 ORDER BY t.type`, messageID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var typ, status string
		var attempts int
		if err := rows.Scan(&typ, &status, &attempts); err != nil {
			t.Fatal(err)
		}
		got[typ] = status
	}
	if got["bark"] != "sent" || got["ntfy"] != "pending" {
		t.Fatalf("statuses=%v want bark=sent ntfy=pending", got)
	}
}

func TestWorkerMaxAttemptsMarksFailed(t *testing.T) {
	rig := newTestRig(t)
	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
	defer badServer.Close()
	rig.addDestination("webhook", fmt.Sprintf(`{"url":%q}`, badServer.URL), "low")
	created := rig.postMessage(rig.apiKey, "max-attempts", `{"title":"fail"}`)
	messageID := rig.messageID(created)
	if _, err := rig.pool.Exec(context.Background(),
		`UPDATE delivery_attempts SET attempt_number=9 WHERE message_id=$1`, messageID); err != nil {
		t.Fatal(err)
	}
	if err := newWorkerFor(rig).ProcessDeliveriesOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var status string
	var completedAt *time.Time
	if err := rig.pool.QueryRow(context.Background(),
		`SELECT status,completed_at FROM delivery_attempts WHERE message_id=$1`, messageID).Scan(&status, &completedAt); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || completedAt == nil {
		t.Fatalf("status=%s completed=%v want failed/completed", status, completedAt)
	}
}

func TestDestinationTestEndpoint(t *testing.T) {
	rig := newTestRig(t)
	okServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer okServer.Close()
	destinationID := rig.addDestination("bark", fmt.Sprintf(`{"device_key":"k","server":%q}`, okServer.URL), "low")
	status, body, raw := rig.dashboard(http.MethodPost, fmt.Sprintf("/api/v1/channels/%s/destinations/%s/test", rig.channelID, destinationID), `{}`)
	if status != http.StatusOK {
		t.Fatalf("test status=%d %s", status, raw)
	}
	if data, _ := body["data"].(map[string]any); data["success"] != true {
		t.Fatalf("test response=%v", body)
	}

	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer badServer.Close()
	badID := rig.addDestination("webhook", fmt.Sprintf(`{"url":%q}`, badServer.URL), "low")
	status, _, _ = rig.dashboard(http.MethodPost, fmt.Sprintf("/api/v1/channels/%s/destinations/%s/test", rig.channelID, badID), `{}`)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("failing destination test status=%d want 422", status)
	}
}

func TestCreateChannelNestedAndIssueToken(t *testing.T) {
	rig := newTestRig(t)
	slug := "nested-" + fmt.Sprintf("%d", time.Now().UnixNano())
	payload := fmt.Sprintf(`{
		"slug": %q,
		"name": "Nested channel",
		"push_enabled": true,
		"push_scope": "all",
		"destinations": [
			{"name":"b","type":"bark","config":{"device_key":"k"}},
			{"name":"n","type":"ntfy","config":{"topic":"t"},"min_priority":"high"}
		],
		"issue_token": {"label":"nested-sender"}
	}`, slug)
	status, body, raw := rig.dashboard(http.MethodPost, "/api/v1/channels", payload)
	if status != http.StatusCreated {
		t.Fatalf("create channel status=%d %s", status, raw)
	}
	data := body["data"].(map[string]any)
	channel := data["channel"].(map[string]any)
	destinations := data["destinations"].([]any)
	token := data["token"].(map[string]any)
	if channel["slug"] != slug || len(destinations) != 2 || token["key"] == "" {
		t.Fatalf("unexpected create response: %v", data)
	}
	if channel["token_count"].(float64) != 1 || channel["destination_count"].(float64) != 2 {
		t.Fatalf("counts: %v", channel)
	}
	key := token["key"].(string)
	result := rig.postMessage(key, "nested-send", `{"title":"from nested token"}`)
	if result.status != http.StatusCreated {
		t.Fatalf("nested token ingest status=%d: %v", result.status, result.body)
	}
	if result.body["data"].(map[string]any)["channel"] != slug {
		t.Fatalf("message channel=%v want %s", result.body["data"].(map[string]any)["channel"], slug)
	}

	// Clean up the extra channel created through the API.
	nestedMessageID := result.body["data"].(map[string]any)["id"].(string)
	if status, _, raw := rig.dashboard(http.MethodDelete, "/api/v1/messages/"+nestedMessageID, ""); status != http.StatusNoContent {
		t.Fatalf("nested message cleanup status=%d %s", status, raw)
	}
	deleteStatus, _, deleteRaw := rig.dashboard(http.MethodDelete, "/api/v1/channels/"+channel["id"].(string), "")
	if deleteStatus != http.StatusNoContent {
		t.Fatalf("cleanup delete status=%d %s", deleteStatus, deleteRaw)
	}
}

func TestTokenRotateAndRevoke(t *testing.T) {
	rig := newTestRig(t)
	status, body, raw := rig.dashboard(http.MethodPost, fmt.Sprintf("/api/v1/channels/%s/tokens", rig.channelID), `{"label":"rotating"}`)
	if status != http.StatusCreated {
		t.Fatalf("create token status=%d %s", status, raw)
	}
	created := body["data"].(map[string]any)
	key := created["key"].(string)
	tokenID := created["id"].(string)
	if result := rig.postMessage(key, "rotate-old", `{"title":"old"}`); result.status != http.StatusCreated {
		t.Fatalf("new token ingest status=%d: %v", result.status, result.body)
	}

	status, body, raw = rig.dashboard(http.MethodPost, fmt.Sprintf("/api/v1/channels/%s/tokens/%s/rotate", rig.channelID, tokenID), "")
	if status != http.StatusOK {
		t.Fatalf("rotate status=%d %s", status, raw)
	}
	rotated := body["data"].(map[string]any)["key"].(string)
	if result := rig.postMessage(key, "rotate-after", `{"title":"after"}`); result.status != http.StatusUnauthorized {
		t.Fatalf("old token status=%d want 401", result.status)
	}
	if result := rig.postMessage(rotated, "rotate-new", `{"title":"new"}`); result.status != http.StatusCreated {
		t.Fatalf("rotated token status=%d: %v", result.status, result.body)
	}

	rotatedID := body["data"].(map[string]any)["id"].(string)
	if status, _, raw := rig.dashboard(http.MethodDelete, fmt.Sprintf("/api/v1/channels/%s/tokens/%s", rig.channelID, rotatedID), ""); status != http.StatusNoContent {
		t.Fatalf("revoke status=%d %s", status, raw)
	}
	if result := rig.postMessage(rotated, "revoke-check", `{"title":"revoked"}`); result.status != http.StatusUnauthorized {
		t.Fatalf("revoked token status=%d want 401", result.status)
	}
}

func TestChannelDeleteGuardedAndCascades(t *testing.T) {
	rig := newTestRig(t)
	rig.addDestination("bark", `{"device_key":"k"}`, "low")
	created := rig.postMessage(rig.apiKey, "delete-guard", `{"title":"keep"}`)
	messageID := rig.messageID(created)

	status, _, _ := rig.dashboard(http.MethodDelete, "/api/v1/channels/"+rig.channelID.String(), "")
	if status != http.StatusConflict {
		t.Fatalf("delete with active message status=%d want 409", status)
	}
	if status, _, raw := rig.dashboard(http.MethodDelete, "/api/v1/messages/"+messageID.String(), ""); status != http.StatusNoContent {
		t.Fatalf("soft delete status=%d %s", status, raw)
	}
	if status, _, raw := rig.dashboard(http.MethodDelete, "/api/v1/channels/"+rig.channelID.String(), ""); status != http.StatusNoContent {
		t.Fatalf("channel delete status=%d %s", status, raw)
	}
	var tokens, destinations int
	if err := rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM channel_tokens WHERE channel_id=$1`, rig.channelID).Scan(&tokens); err != nil {
		t.Fatal(err)
	}
	if err := rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM channel_destinations WHERE channel_id=$1`, rig.channelID).Scan(&destinations); err != nil {
		t.Fatal(err)
	}
	if tokens != 0 || destinations != 0 {
		t.Fatalf("cascade left tokens=%d destinations=%d", tokens, destinations)
	}
}

func TestDeviceRegisterAndPriority(t *testing.T) {
	rig := newTestRig(t)
	installation := "inst-api-" + fmt.Sprintf("%d", time.Now().UnixNano())
	status, body, raw := rig.dashboard(http.MethodPost, "/api/v1/devices/register",
		fmt.Sprintf(`{"installation_id":%q,"name":"Browser","platform":"web","user_agent":"test"}`, installation))
	if status != http.StatusCreated {
		t.Fatalf("register status=%d %s", status, raw)
	}
	device := body["data"].(map[string]any)
	deviceID := device["id"].(string)
	t.Cleanup(func() {
		_, _ = rig.pool.Exec(context.Background(), `DELETE FROM push_subscriptions WHERE device_id=$1`, deviceID)
		_, _ = rig.pool.Exec(context.Background(), `DELETE FROM channel_push_devices WHERE device_id=$1`, deviceID)
		_, _ = rig.pool.Exec(context.Background(), `DELETE FROM devices WHERE id=$1`, deviceID)
	})
	if device["min_priority"] != "low" {
		t.Fatalf("default min_priority=%v", device["min_priority"])
	}

	status, body, raw = rig.dashboard(http.MethodPatch, "/api/v1/devices/"+deviceID, `{"min_priority":"high"}`)
	if status != http.StatusOK {
		t.Fatalf("patch device status=%d %s", status, raw)
	}
	if body["data"].(map[string]any)["min_priority"] != "high" {
		t.Fatalf("updated min_priority=%v", body["data"].(map[string]any)["min_priority"])
	}

	// Re-registering refreshes activity but must not overwrite user settings.
	status, body, _ = rig.dashboard(http.MethodPost, "/api/v1/devices/register",
		fmt.Sprintf(`{"installation_id":%q,"name":"Renamed","platform":"web"}`, installation))
	if status != http.StatusOK || body["data"].(map[string]any)["name"] == "Renamed" {
		t.Fatalf("re-register status=%d name=%v", status, body["data"].(map[string]any)["name"])
	}
}

func TestSettingsDoesNotExposePushEnabled(t *testing.T) {
	rig := newTestRig(t)
	status, body, raw := rig.dashboard(http.MethodGet, "/api/v1/settings", "")
	if status != http.StatusOK {
		t.Fatalf("settings status=%d %s", status, raw)
	}
	data := body["data"].(map[string]any)
	if _, exists := data["push_enabled"]; exists {
		t.Fatalf("settings still expose push_enabled: %v", data)
	}
	if data["theme"] == nil || data["default_channel"] == nil {
		t.Fatalf("settings missing required fields: %v", data)
	}
}

func TestWorkerWebPushDelivery(t *testing.T) {
	rig := newTestRig(t)
	device, _ := rig.addDevice("low")
	rig.addSubscription(device)
	created := rig.postMessage(rig.apiKey, "webpush-worker", `{"title":"webpush"}`)
	messageID := rig.messageID(created)

	w := newWorkerFor(rig)
	var called int32
	w.SetPushSender(func(ctx context.Context, endpoint, p256dh, auth, payload, subject, publicKey, privateKey string) error {
		atomic.AddInt32(&called, 1)
		var decoded map[string]any
		if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
			t.Errorf("push payload is not JSON: %v", err)
		}
		if decoded["message_id"] != messageID.String() {
			t.Errorf("push message_id=%v want %s", decoded["message_id"], messageID)
		}
		if decoded["channel"] != rig.slug {
			t.Errorf("push channel=%v want %s", decoded["channel"], rig.slug)
		}
		return nil
	})
	if err := w.ProcessDeliveriesOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var status string
	var responseStatus *int
	if err := rig.pool.QueryRow(context.Background(),
		`SELECT status,response_status FROM delivery_attempts WHERE message_id=$1 AND subscription_id IS NOT NULL`, messageID).Scan(&status, &responseStatus); err != nil {
		t.Fatal(err)
	}
	if status != "sent" || responseStatus == nil || *responseStatus != 201 || called != 1 {
		t.Fatalf("status=%s response=%v called=%d", status, responseStatus, called)
	}
}

func TestMessageCreatedEventIsTransactional(t *testing.T) {
	rig := newTestRig(t)
	created := rig.postMessage(rig.apiKey, "event-transaction", `{"title":"event"}`)
	messageID := rig.messageID(created)
	var count int
	if err := rig.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM outbox_events WHERE type='message.created' AND aggregate_type='message' AND aggregate_id=$1`,
		messageID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("message.created events=%d want 1", count)
	}
	var payload string
	if err := rig.pool.QueryRow(context.Background(),
		`SELECT data::text FROM outbox_events WHERE type='message.created' AND aggregate_id=$1`, messageID).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload, rig.slug) {
		t.Fatalf("event payload does not contain channel slug: %s", payload)
	}
}
