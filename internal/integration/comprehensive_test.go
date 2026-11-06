package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulse/pulse-server/internal/httpapi"
	"github.com/pulse/pulse-server/internal/security"
	"github.com/pulse/pulse-server/internal/worker"
)

const (
	testEncryptionKey = "test-encryption-key-that-is-long-enough-32b"
	testVapidPublic   = "test-vapid-public"
	testVapidPrivate  = "test-vapid-private"
	testVapidSubject  = "mailto:admin@pulse.test"
)

type testRig struct {
	pool      *pgxpool.Pool
	server    *httptest.Server
	worker    *worker.Worker
	apiKey    string
	sourceID  string
	session   string
	csrfToken string
}

func newTestRig(t *testing.T) *testRig {
	t.Helper()
	pool := openTestDB(t)
	sourceID, apiKey := createSourceFixture(t, pool)

	// Create test session
	sessionToken := fmt.Sprintf("test_session_%d", time.Now().UnixNano())
	csrfToken := fmt.Sprintf("test_csrf_%d", time.Now().UnixNano())
	sHash := sha256.Sum256([]byte(sessionToken))
	cHash := sha256.Sum256([]byte(csrfToken))
	_, err := pool.Exec(context.Background(),
		`INSERT INTO sessions (token_hash, csrf_token_hash, expires_at) VALUES ($1, $2, now() + interval '1 day')`,
		sHash[:], cHash[:])
	if err != nil {
		t.Fatalf("create test session: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := httpapi.NewRouter("test-v1", pool, testVapidPublic, testVapidPrivate, testVapidSubject, testEncryptionKey, nil, logger)
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)

	w := worker.New(pool, logger, testVapidPublic, testVapidPrivate, testVapidSubject, testEncryptionKey)

	// Clean up messages and devices after test
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = pool.Exec(ctx, `DELETE FROM delivery_attempts WHERE message_id IN (SELECT id FROM messages WHERE source_id=$1)`, sourceID)
		_, _ = pool.Exec(ctx, `DELETE FROM messages WHERE source_id=$1`, sourceID)
	})

	return &testRig{
		pool:      pool,
		server:    ts,
		worker:    w,
		apiKey:    apiKey,
		sourceID:  sourceID,
		session:   sessionToken,
		csrfToken: csrfToken,
	}
}

func (r *testRig) postMessage(t *testing.T, payload map[string]any, idempotencyKey string) (int, map[string]any) {
	t.Helper()
	bodyBytes, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, r.server.URL+"/api/v1/messages", bytes.NewReader(bodyBytes))
	req.Header.Set("Authorization", "Bearer "+r.apiKey)
	req.Header.Set("Content-Type", "application/json")
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("postMessage error: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var result map[string]any
	_ = json.Unmarshal(raw, &result)
	return resp.StatusCode, result
}

func (r *testRig) createDevice(t *testing.T, name, identifier, deliveryType string, config map[string]any) uuid.UUID {
	t.Helper()
	configJSON, _ := json.Marshal(config)
	var id uuid.UUID
	installID := fmt.Sprintf("inst_%d_%s", time.Now().UnixNano(), identifier)
	err := r.pool.QueryRow(context.Background(),
		`INSERT INTO devices (name, identifier, platform, installation_id, delivery_type, delivery_config)
		 VALUES ($1, $2, 'web', $3, $4, $5)
		 RETURNING id`,
		name, identifier, installID, deliveryType, configJSON).Scan(&id)
	if err != nil {
		t.Fatalf("createDevice error: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = r.pool.Exec(ctx, `DELETE FROM delivery_attempts WHERE device_id=$1`, id)
		_, _ = r.pool.Exec(ctx, `DELETE FROM push_subscriptions WHERE device_id=$1`, id)
		_, _ = r.pool.Exec(ctx, `DELETE FROM device_channel_subscriptions WHERE device_id=$1`, id)
		_, _ = r.pool.Exec(ctx, `DELETE FROM devices WHERE id=$1`, id)
	})
	return id
}

func (r *testRig) createPushSubscription(t *testing.T, deviceID uuid.UUID, endpoint string) uuid.UUID {
	t.Helper()
	p256dhEnc, _ := security.Encrypt(testEncryptionKey, "test-p256dh")
	authEnc, _ := security.Encrypt(testEncryptionKey, "test-auth")
	var id uuid.UUID
	err := r.pool.QueryRow(context.Background(),
		`INSERT INTO push_subscriptions (device_id, endpoint, p256dh, auth)
		 VALUES ($1, $2, $3, $4)
		 RETURNING id`,
		deviceID, endpoint, p256dhEnc, authEnc).Scan(&id)
	if err != nil {
		t.Fatalf("createPushSubscription error: %v", err)
	}
	return id
}


func (r *testRig) subscribeChannel(t *testing.T, deviceID uuid.UUID, channelSlug, minPriority string, enabled bool) {
	t.Helper()
	var channelID uuid.UUID
	err := r.pool.QueryRow(context.Background(), `SELECT id FROM channels WHERE slug=$1`, channelSlug).Scan(&channelID)
	if err != nil {
		t.Fatalf("find channel %s: %v", channelSlug, err)
	}
	_, err = r.pool.Exec(context.Background(),
		`INSERT INTO device_channel_subscriptions (device_id, channel_id, min_priority, enabled)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (device_id, channel_id) DO UPDATE SET min_priority=$3, enabled=$4`,
		deviceID, channelID, minPriority, enabled)
	if err != nil {
		t.Fatalf("subscribeChannel error: %v", err)
	}
}

// ---------------------------------------------------------------------
// Category 1: Message Ingestion & Basic Routing (Tests 1 - 5)
// ---------------------------------------------------------------------

func Test01_Ingestion_DefaultGeneralChannel(t *testing.T) {
	rig := newTestRig(t)
	status, res := rig.postMessage(t, map[string]any{"title": "test 1"}, uuid.NewString())
	if status != http.StatusCreated {
		t.Fatalf("status = %d, want 201", status)
	}
	data := res["data"].(map[string]any)
	if data["channel"] != "general" {
		t.Fatalf("channel = %v, want general", data["channel"])
	}
}

func Test02_Ingestion_CustomChannelAlerts(t *testing.T) {
	rig := newTestRig(t)
	_, _ = rig.pool.Exec(context.Background(), `INSERT INTO channels (slug, name) VALUES ('alerts', 'Alerts') ON CONFLICT DO NOTHING`)
	status, res := rig.postMessage(t, map[string]any{"title": "test 2", "channel": "alerts"}, uuid.NewString())
	if status != http.StatusCreated {
		t.Fatalf("status = %d, want 201", status)
	}
	data := res["data"].(map[string]any)
	if data["channel"] != "alerts" {
		t.Fatalf("channel = %v, want alerts", data["channel"])
	}
}

func Test03_Ingestion_InvalidChannel422(t *testing.T) {
	rig := newTestRig(t)
	status, _ := rig.postMessage(t, map[string]any{"title": "test 3", "channel": "non_existent_channel_xyz"}, uuid.NewString())
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", status)
	}
}

func Test04_Ingestion_PriorityLevels(t *testing.T) {
	rig := newTestRig(t)
	for _, p := range []string{"low", "normal", "high", "critical"} {
		status, res := rig.postMessage(t, map[string]any{"title": "p-test", "priority": p}, uuid.NewString())
		if status != http.StatusCreated {
			t.Fatalf("priority %s status = %d, want 201", p, status)
		}
		data := res["data"].(map[string]any)
		if data["priority"] != p {
			t.Fatalf("priority = %v, want %s", data["priority"], p)
		}
	}
}

func Test05_Ingestion_InvalidPriority422(t *testing.T) {
	rig := newTestRig(t)
	status, _ := rig.postMessage(t, map[string]any{"title": "invalid p", "priority": "urgent"}, uuid.NewString())
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", status)
	}
}

// ---------------------------------------------------------------------
// Category 2: Idempotency & Concurrency (Tests 6 - 10)
// ---------------------------------------------------------------------

func Test06_Ingestion_IdempotencySamePayloadReplay(t *testing.T) {
	rig := newTestRig(t)
	key := uuid.NewString()
	payload := map[string]any{"title": "idem-1", "body": "same body"}

	status1, res1 := rig.postMessage(t, payload, key)
	if status1 != http.StatusCreated {
		t.Fatalf("first status = %d, want 201", status1)
	}
	id1 := res1["data"].(map[string]any)["id"]

	status2, res2 := rig.postMessage(t, payload, key)
	if status2 != http.StatusOK {
		t.Fatalf("second status = %d, want 200 replay", status2)
	}
	id2 := res2["data"].(map[string]any)["id"]
	if id1 != id2 {
		t.Fatalf("replay id %v != original %v", id2, id1)
	}
}

func Test07_Ingestion_IdempotencyDifferentPayloadConflict409(t *testing.T) {
	rig := newTestRig(t)
	key := uuid.NewString()
	rig.postMessage(t, map[string]any{"title": "msg A"}, key)
	status2, _ := rig.postMessage(t, map[string]any{"title": "msg B (changed)"}, key)
	if status2 != http.StatusConflict {
		t.Fatalf("status2 = %d, want 409 conflict", status2)
	}
}

func Test08_Ingestion_IdempotencyMissingKey400(t *testing.T) {
	rig := newTestRig(t)
	status, _ := rig.postMessage(t, map[string]any{"title": "no key"}, "")
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", status)
	}
}

func Test09_Ingestion_IdempotencyKeyLengthBounds(t *testing.T) {
	rig := newTestRig(t)
	// Too short (< 8)
	status1, _ := rig.postMessage(t, map[string]any{"title": "short"}, "short")
	if status1 != http.StatusBadRequest {
		t.Fatalf("short key status = %d, want 400", status1)
	}
	// Too long (> 128)
	longKey := strings.Repeat("x", 129)
	status2, _ := rig.postMessage(t, map[string]any{"title": "long"}, longKey)
	if status2 != http.StatusBadRequest {
		t.Fatalf("long key status = %d, want 400", status2)
	}
}

func Test10_Ingestion_ConcurrentRequests(t *testing.T) {
	rig := newTestRig(t)
	key := uuid.NewString()
	payload := map[string]any{"title": "concurrent test"}
	var wg sync.WaitGroup
	results := make([]int, 5)

	for i := range 5 {
		wg.Add(1)
		idx := i
		go func() {
			defer wg.Done()
			code, _ := rig.postMessage(t, payload, key)
			results[idx] = code
		}()
	}
	wg.Wait()

	for _, code := range results {
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("concurrent code = %d, want 201 or 200 replay", code)
		}
	}
}

// ---------------------------------------------------------------------
// Category 3: Authentication & Security (Tests 11 - 15)
// ---------------------------------------------------------------------

func Test11_Ingestion_AuthValidKey200(t *testing.T) {
	rig := newTestRig(t)
	status, _ := rig.postMessage(t, map[string]any{"title": "auth valid"}, uuid.NewString())
	if status != http.StatusCreated {
		t.Fatalf("status = %d, want 201", status)
	}
}

func Test12_Ingestion_AuthInvalidKey401(t *testing.T) {
	rig := newTestRig(t)
	bodyBytes, _ := json.Marshal(map[string]any{"title": "auth invalid"})
	req, _ := http.NewRequest(http.MethodPost, rig.server.URL+"/api/v1/messages", bytes.NewReader(bodyBytes))
	req.Header.Set("Authorization", "Bearer invalid-key-12345")
	req.Header.Set("Idempotency-Key", uuid.NewString())
	resp, _ := http.DefaultClient.Do(req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func Test13_Ingestion_AuthRevokedKey401(t *testing.T) {
	rig := newTestRig(t)
	hash := sha256.Sum256([]byte(rig.apiKey))
	_, _ = rig.pool.Exec(context.Background(), `UPDATE api_keys SET revoked_at=now() WHERE key_hash=$1`, hash[:])
	status, _ := rig.postMessage(t, map[string]any{"title": "revoked key"}, uuid.NewString())
	if status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", status)
	}
}

func Test14_Ingestion_AuthDisabledSource401(t *testing.T) {
	rig := newTestRig(t)
	_, _ = rig.pool.Exec(context.Background(), `UPDATE sources SET enabled=false WHERE id=$1`, rig.sourceID)
	status, _ := rig.postMessage(t, map[string]any{"title": "disabled source"}, uuid.NewString())
	if status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", status)
	}
}

func Test15_Ingestion_PayloadPreservation(t *testing.T) {
	rig := newTestRig(t)
	customData := map[string]any{"env": "prod", "cluster": "fly97", "count": float64(42)}
	status, res := rig.postMessage(t, map[string]any{
		"title":   "payload test",
		"payload": customData,
	}, uuid.NewString())
	if status != http.StatusCreated {
		t.Fatalf("status = %d, want 201", status)
	}
	data := res["data"].(map[string]any)
	payloadOut := data["payload"].(map[string]any)
	if payloadOut["env"] != "prod" || payloadOut["count"] != float64(42) {
		t.Fatalf("payload mismatch: %v", payloadOut)
	}
}

// ---------------------------------------------------------------------
// Category 4: Routing & Channel Subscriptions (Tests 16 - 21)
// ---------------------------------------------------------------------

func Test16_Routing_ChannelSubscriptionFiltering(t *testing.T) {
	rig := newTestRig(t)
	_, _ = rig.pool.Exec(context.Background(), `INSERT INTO channels (slug, name) VALUES ('finance', 'Finance') ON CONFLICT DO NOTHING`)

	devA := rig.createDevice(t, "Dev A", "dev-a-sub", "webpush", nil)
	devB := rig.createDevice(t, "Dev B", "dev-b-sub", "webpush", nil)
	rig.createPushSubscription(t, devA, "https://push.example.com/subA")
	rig.createPushSubscription(t, devB, "https://push.example.com/subB")

	rig.subscribeChannel(t, devA, "finance", "normal", true)
	rig.subscribeChannel(t, devB, "general", "normal", true) // Not subscribed to finance

	status, res := rig.postMessage(t, map[string]any{"title": "finance news", "channel": "finance"}, uuid.NewString())
	if status != http.StatusCreated {
		t.Fatalf("status = %d, want 201", status)
	}
	msgID := res["data"].(map[string]any)["id"].(string)

	var countA, countB int
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2`, msgID, devA).Scan(&countA)
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2`, msgID, devB).Scan(&countB)

	if countA != 1 || countB != 0 {
		t.Fatalf("expected countA=1, countB=0, got countA=%d, countB=%d", countA, countB)
	}
}

func Test17_Routing_PriorityThresholdSuppression(t *testing.T) {
	rig := newTestRig(t)
	dev := rig.createDevice(t, "Dev HighOnly", "dev-high-only", "webpush", nil)
	rig.createPushSubscription(t, dev, "https://push.example.com/subHigh")
	rig.subscribeChannel(t, dev, "general", "high", true) // min_priority = high

	// 1. Post normal message -> should be suppressed
	_, res1 := rig.postMessage(t, map[string]any{"title": "low p", "priority": "normal"}, uuid.NewString())
	msg1ID := res1["data"].(map[string]any)["id"].(string)
	var count1 int
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2`, msg1ID, dev).Scan(&count1)
	if count1 != 0 {
		t.Fatalf("expected normal message suppressed, got %d attempts", count1)
	}

	// 2. Post high message -> should be queued
	_, res2 := rig.postMessage(t, map[string]any{"title": "high p", "priority": "high"}, uuid.NewString())
	msg2ID := res2["data"].(map[string]any)["id"].(string)
	var count2 int
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2`, msg2ID, dev).Scan(&count2)
	if count2 != 1 {
		t.Fatalf("expected high message queued, got %d attempts", count2)
	}
}

func Test18_Routing_TargetedDeviceByIdentifier(t *testing.T) {
	rig := newTestRig(t)
	devTarget := rig.createDevice(t, "Target Dev", "target-dev-ident", "webpush", nil)
	devOther := rig.createDevice(t, "Other Dev", "other-dev-ident", "webpush", nil)
	rig.createPushSubscription(t, devTarget, "https://push.example.com/subTarget")
	rig.createPushSubscription(t, devOther, "https://push.example.com/subOther")

	status, res := rig.postMessage(t, map[string]any{
		"title":   "targeted",
		"devices": []string{"target-dev-ident"},
	}, uuid.NewString())
	if status != http.StatusCreated {
		t.Fatalf("status = %d, want 201", status)
	}
	msgID := res["data"].(map[string]any)["id"].(string)

	var countT, countO int
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2`, msgID, devTarget).Scan(&countT)
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2`, msgID, devOther).Scan(&countO)
	if countT != 1 || countO != 0 {
		t.Fatalf("target=%d other=%d, want target=1 other=0", countT, countO)
	}
}

func Test19_Routing_TargetedDeviceByUUID(t *testing.T) {
	rig := newTestRig(t)
	dev := rig.createDevice(t, "Target UUID Dev", "target-uuid-dev", "webpush", nil)
	rig.createPushSubscription(t, dev, "https://push.example.com/subUUID")

	status, res := rig.postMessage(t, map[string]any{
		"title":   "targeted by uuid",
		"devices": []string{dev.String()},
	}, uuid.NewString())
	if status != http.StatusCreated {
		t.Fatalf("status = %d, want 201", status)
	}
	msgID := res["data"].(map[string]any)["id"].(string)

	var count int
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2`, msgID, dev).Scan(&count)
	if count != 1 {
		t.Fatalf("expected 1 attempt, got %d", count)
	}
}

func Test20_Routing_TargetedMultipleDevices(t *testing.T) {
	rig := newTestRig(t)
	dev1 := rig.createDevice(t, "Dev 1", "multi-1", "webpush", nil)
	dev2 := rig.createDevice(t, "Dev 2", "multi-2", "webpush", nil)
	dev3 := rig.createDevice(t, "Dev 3", "multi-3", "webpush", nil)
	rig.createPushSubscription(t, dev1, "https://push.example.com/sub1")
	rig.createPushSubscription(t, dev2, "https://push.example.com/sub2")
	rig.createPushSubscription(t, dev3, "https://push.example.com/sub3")

	status, res := rig.postMessage(t, map[string]any{
		"title":   "targeted multi",
		"devices": []string{"multi-1", "multi-2"},
	}, uuid.NewString())
	if status != http.StatusCreated {
		t.Fatalf("status = %d, want 201", status)
	}
	msgID := res["data"].(map[string]any)["id"].(string)

	var c1, c2, c3 int
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2`, msgID, dev1).Scan(&c1)
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2`, msgID, dev2).Scan(&c2)
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2`, msgID, dev3).Scan(&c3)
	if c1 != 1 || c2 != 1 || c3 != 0 {
		t.Fatalf("c1=%d, c2=%d, c3=%d, want 1, 1, 0", c1, c2, c3)
	}
}

func Test21_Routing_TargetedBypassesChannelSubscription(t *testing.T) {
	rig := newTestRig(t)
	dev := rig.createDevice(t, "Unsubscribed Dev", "unsub-target", "webpush", nil)
	rig.createPushSubscription(t, dev, "https://push.example.com/subUnsub")
	// Note: device is NOT subscribed to any channel

	status, res := rig.postMessage(t, map[string]any{
		"title":   "targeted bypass",
		"devices": []string{"unsub-target"},
	}, uuid.NewString())
	if status != http.StatusCreated {
		t.Fatalf("status = %d, want 201", status)
	}
	msgID := res["data"].(map[string]any)["id"].(string)

	var count int
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2`, msgID, dev).Scan(&count)
	if count != 1 {
		t.Fatalf("targeted device should bypass channel subscription, got %d", count)
	}
}

// ---------------------------------------------------------------------
// Category 5: Multi-Channel Queueing & Delivery Types (Tests 22 - 28)
// ---------------------------------------------------------------------

func Test22_Routing_TargetedNonexistentDevice(t *testing.T) {
	rig := newTestRig(t)
	status, res := rig.postMessage(t, map[string]any{
		"title":   "target non-existent",
		"devices": []string{"does-not-exist-identifier"},
	}, uuid.NewString())
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", status)
	}
	errObj, _ := res["error"].(map[string]any)
	if errObj["code"] != "invalid_device" {
		t.Fatalf("expected error code invalid_device, got %v", errObj["code"])
	}
}

func Test23_Routing_DisabledDeviceSuppressed(t *testing.T) {
	rig := newTestRig(t)
	dev := rig.createDevice(t, "Disabled Dev", "disabled-dev", "webpush", nil)
	rig.createPushSubscription(t, dev, "https://push.example.com/subDisabled")
	rig.subscribeChannel(t, dev, "general", "low", true)
	_, _ = rig.pool.Exec(context.Background(), `UPDATE devices SET enabled=false WHERE id=$1`, dev)

	_, res := rig.postMessage(t, map[string]any{"title": "to disabled"}, uuid.NewString())
	msgID := res["data"].(map[string]any)["id"].(string)
	var count int
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2`, msgID, dev).Scan(&count)
	if count != 0 {
		t.Fatalf("disabled device received attempts: %d", count)
	}
}

func Test24_Routing_DisabledSubscriptionSuppressed(t *testing.T) {
	rig := newTestRig(t)
	dev := rig.createDevice(t, "Dev Disabled Sub", "dev-dis-sub", "webpush", nil)
	subID := rig.createPushSubscription(t, dev, "https://push.example.com/subDis")
	rig.subscribeChannel(t, dev, "general", "low", true)
	_, _ = rig.pool.Exec(context.Background(), `UPDATE push_subscriptions SET disabled_at=now() WHERE id=$1`, subID)

	_, res := rig.postMessage(t, map[string]any{"title": "to dis sub"}, uuid.NewString())
	msgID := res["data"].(map[string]any)["id"].(string)
	var count int
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2`, msgID, dev).Scan(&count)
	if count != 0 {
		t.Fatalf("disabled subscription received attempts: %d", count)
	}
}

func Test25_Routing_PushEnabledSettingOff(t *testing.T) {
	rig := newTestRig(t)
	dev := rig.createDevice(t, "Dev PushOff", "dev-push-off", "webpush", nil)
	rig.createPushSubscription(t, dev, "https://push.example.com/subPushOff")
	rig.subscribeChannel(t, dev, "general", "low", true)

	// Turn push_enabled off globally
	_, _ = rig.pool.Exec(context.Background(), `UPDATE user_settings SET push_enabled=false WHERE singleton=true`)
	defer func() {
		_, _ = rig.pool.Exec(context.Background(), `UPDATE user_settings SET push_enabled=true WHERE singleton=true`)
	}()

	_, res := rig.postMessage(t, map[string]any{"title": "push off"}, uuid.NewString())
	msgID := res["data"].(map[string]any)["id"].(string)
	var count int
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2`, msgID, dev).Scan(&count)
	if count != 0 {
		t.Fatalf("push_enabled=false should suppress webpush attempts, got %d", count)
	}
}

func Test26_Routing_MultiChannelQueueingWebPushAndBark(t *testing.T) {
	rig := newTestRig(t)
	dev := rig.createDevice(t, "Hybrid Dev", "hybrid-dev", "webpush,bark", map[string]any{"bark_key": "bark_xyz"})
	rig.createPushSubscription(t, dev, "https://push.example.com/subHybrid")
	rig.subscribeChannel(t, dev, "general", "low", true)

	_, res := rig.postMessage(t, map[string]any{"title": "hybrid msg"}, uuid.NewString())
	msgID := res["data"].(map[string]any)["id"].(string)

	var subAttempts, devAttempts int
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2 AND subscription_id IS NOT NULL`, msgID, dev).Scan(&subAttempts)
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2 AND subscription_id IS NULL`, msgID, dev).Scan(&devAttempts)

	if subAttempts != 1 || devAttempts != 1 {
		t.Fatalf("expected 1 webpush attempt and 1 bark attempt, got sub=%d, dev=%d", subAttempts, devAttempts)
	}
}

func Test27_Routing_MultiChannelQueueingBarkAndNtfy(t *testing.T) {
	rig := newTestRig(t)
	dev := rig.createDevice(t, "Bark Ntfy Dev", "bark-ntfy-dev", "bark,ntfy", map[string]any{"bark_key": "bk123", "topic": "ntfy_topic"})
	rig.subscribeChannel(t, dev, "general", "low", true)

	_, res := rig.postMessage(t, map[string]any{"title": "bark ntfy msg"}, uuid.NewString())
	msgID := res["data"].(map[string]any)["id"].(string)

	var totalAttempts int
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND device_id=$2`, msgID, dev).Scan(&totalAttempts)
	if totalAttempts != 1 {
		t.Fatalf("expected 1 device delivery attempt for bark+ntfy, got %d", totalAttempts)
	}
}

func Test28_Routing_MultiChannelQueueingAllChannels(t *testing.T) {
	rig := newTestRig(t)
	dev := rig.createDevice(t, "All Dev", "all-dev", "all", map[string]any{
		"bark_key":    "bkAll",
		"topic":       "ntfyAll",
		"webhook_url": "https://example.com/hook",
	})
	rig.createPushSubscription(t, dev, "https://push.example.com/subAll")
	rig.subscribeChannel(t, dev, "general", "low", true)

	_, res := rig.postMessage(t, map[string]any{"title": "all msg"}, uuid.NewString())
	msgID := res["data"].(map[string]any)["id"].(string)

	var subCount, devCount int
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND subscription_id IS NOT NULL`, msgID).Scan(&subCount)
	_ = rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM delivery_attempts WHERE message_id=$1 AND subscription_id IS NULL`, msgID).Scan(&devCount)
	if subCount != 1 || devCount != 1 {
		t.Fatalf("all-channels queueing mismatch: sub=%d dev=%d", subCount, devCount)
	}
}

// ---------------------------------------------------------------------
// Category 6: Worker Delivery Execution & Critical Precedence (Tests 29 - 36)
// ---------------------------------------------------------------------

func Test29_Worker_WebPushDeliverySuccess(t *testing.T) {
	rig := newTestRig(t)
	dev := rig.createDevice(t, "WP Exec Dev", "wp-exec-dev", "webpush", nil)
	rig.createPushSubscription(t, dev, "https://push.example.com/subExec")
	rig.subscribeChannel(t, dev, "general", "low", true)

	var pushCalled atomic.Bool
	rig.worker.SetPushSender(func(ctx context.Context, endpoint, p256dh, auth, payload, subject, publicKey, privateKey string) error {
		pushCalled.Store(true)
		if endpoint != "https://push.example.com/subExec" {
			return errors.New("unexpected endpoint")
		}
		return nil
	})

	_, res := rig.postMessage(t, map[string]any{"title": "wp exec"}, uuid.NewString())
	msgID := res["data"].(map[string]any)["id"].(string)

	if err := rig.worker.ProcessDeliveriesOnce(context.Background()); err != nil {
		t.Fatalf("processDeliveries error: %v", err)
	}

	if !pushCalled.Load() {
		t.Fatal("expected pushSender to be called for web push delivery")
	}

	var status string
	var respStatus int
	_ = rig.pool.QueryRow(context.Background(),
		`SELECT status, response_status FROM delivery_attempts WHERE message_id=$1`, msgID).Scan(&status, &respStatus)
	if status != "sent" || respStatus != 201 {
		t.Fatalf("status=%s respStatus=%d, want sent / 201", status, respStatus)
	}
}

func Test30_Worker_WebPushDeliveryPrecedenceOverDeviceID(t *testing.T) {
	// THIS TESTS THE EXACT PRECEDENCE BUG FIXED EARLIER!
	rig := newTestRig(t)
	dev := rig.createDevice(t, "Precedence Dev", "precedence-dev", "webpush", nil)
	rig.createPushSubscription(t, dev, "https://push.example.com/subPrecedence")
	rig.subscribeChannel(t, dev, "general", "low", true)

	var pushCalled atomic.Bool
	rig.worker.SetPushSender(func(ctx context.Context, endpoint, p256dh, auth, payload, subject, publicKey, privateKey string) error {
		pushCalled.Store(true)
		return nil
	})

	_, res := rig.postMessage(t, map[string]any{"title": "precedence check"}, uuid.NewString())
	msgID := res["data"].(map[string]any)["id"].(string)

	if err := rig.worker.ProcessDeliveriesOnce(context.Background()); err != nil {
		t.Fatalf("processDeliveries error: %v", err)
	}

	if !pushCalled.Load() {
		t.Fatal("Web Push was bypassed due to DeviceID precedence!")
	}

	var respStatus int
	_ = rig.pool.QueryRow(context.Background(),
		`SELECT response_status FROM delivery_attempts WHERE message_id=$1`, msgID).Scan(&respStatus)
	if respStatus != 201 {
		t.Fatalf("response_status = %d, want 201 (got hardcoded 200 indicating bug regression)", respStatus)
	}
}

func Test31_Worker_DeviceBarkDeliverySuccess(t *testing.T) {
	rig := newTestRig(t)
	var barkReceived atomic.Bool
	barkServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		barkReceived.Store(true)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"code": 200, "message": "success"}`))
	}))
	defer barkServer.Close()

	dev := rig.createDevice(t, "Bark Test Dev", "bark-test-dev", "bark", map[string]any{
		"bark_key":    "test_key_123",
		"bark_server": barkServer.URL,
	})
	rig.subscribeChannel(t, dev, "general", "low", true)

	_, res := rig.postMessage(t, map[string]any{"title": "bark test"}, uuid.NewString())
	msgID := res["data"].(map[string]any)["id"].(string)

	if err := rig.worker.ProcessDeliveriesOnce(context.Background()); err != nil {
		t.Fatalf("processDeliveries error: %v", err)
	}

	if !barkReceived.Load() {
		t.Fatal("Bark server did not receive request")
	}

	var status string
	_ = rig.pool.QueryRow(context.Background(),
		`SELECT status FROM delivery_attempts WHERE message_id=$1`, msgID).Scan(&status)
	if status != "sent" {
		t.Fatalf("expected delivery status sent, got %s", status)
	}
}

func Test32_Worker_DeviceNtfyDeliverySuccess(t *testing.T) {
	rig := newTestRig(t)
	var ntfyReceived atomic.Bool
	ntfyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ntfyReceived.Store(true)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id": "msg_ntfy"}`))
	}))
	defer ntfyServer.Close()

	dev := rig.createDevice(t, "Ntfy Test Dev", "ntfy-test-dev", "ntfy", map[string]any{
		"topic":  "test_topic",
		"server": ntfyServer.URL,
	})
	rig.subscribeChannel(t, dev, "general", "low", true)

	_, res := rig.postMessage(t, map[string]any{"title": "ntfy test"}, uuid.NewString())
	msgID := res["data"].(map[string]any)["id"].(string)

	if err := rig.worker.ProcessDeliveriesOnce(context.Background()); err != nil {
		t.Fatalf("processDeliveries error: %v", err)
	}

	if !ntfyReceived.Load() {
		t.Fatal("ntfy server did not receive request")
	}

	var status string
	_ = rig.pool.QueryRow(context.Background(),
		`SELECT status FROM delivery_attempts WHERE message_id=$1`, msgID).Scan(&status)
	if status != "sent" {
		t.Fatalf("expected delivery status sent, got %s", status)
	}
}

func Test33_Worker_DeviceWebhookDeliverySuccess(t *testing.T) {
	rig := newTestRig(t)
	var hookReceived atomic.Bool
	hookServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hookReceived.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer hookServer.Close()

	dev := rig.createDevice(t, "Hook Test Dev", "hook-test-dev", "webhook", map[string]any{
		"webhook_url": hookServer.URL,
	})
	rig.subscribeChannel(t, dev, "general", "low", true)

	_, res := rig.postMessage(t, map[string]any{"title": "hook test"}, uuid.NewString())
	msgID := res["data"].(map[string]any)["id"].(string)

	if err := rig.worker.ProcessDeliveriesOnce(context.Background()); err != nil {
		t.Fatalf("processDeliveries error: %v", err)
	}

	if !hookReceived.Load() {
		t.Fatal("webhook server did not receive request")
	}

	var status string
	_ = rig.pool.QueryRow(context.Background(),
		`SELECT status FROM delivery_attempts WHERE message_id=$1`, msgID).Scan(&status)
	if status != "sent" {
		t.Fatalf("expected delivery status sent, got %s", status)
	}
}

func Test34_Worker_DeviceMultiChannelBarkAndNtfy(t *testing.T) {
	rig := newTestRig(t)
	var barkHit, ntfyHit atomic.Bool
	barkServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		barkHit.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer barkServer.Close()
	ntfyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ntfyHit.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer ntfyServer.Close()

	dev := rig.createDevice(t, "Dual Dev", "dual-dev", "bark,ntfy", map[string]any{
		"bark_key":    "keyDual",
		"bark_server": barkServer.URL,
		"topic":       "dualTopic",
		"server":      ntfyServer.URL,
	})
	rig.subscribeChannel(t, dev, "general", "low", true)

	_, _ = rig.postMessage(t, map[string]any{"title": "dual send"}, uuid.NewString())
	if err := rig.worker.ProcessDeliveriesOnce(context.Background()); err != nil {
		t.Fatalf("processDeliveries error: %v", err)
	}

	if !barkHit.Load() || !ntfyHit.Load() {
		t.Fatalf("both channels should be hit: bark=%v ntfy=%v", barkHit.Load(), ntfyHit.Load())
	}
}

func Test35_Worker_DeviceMultiChannelErrorsJoined(t *testing.T) {
	rig := newTestRig(t)
	// Bark succeeds, ntfy fails with 500
	barkServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer barkServer.Close()
	ntfyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`ntfy error`))
	}))
	defer ntfyServer.Close()

	dev := rig.createDevice(t, "Partial Fail Dev", "part-fail-dev", "bark,ntfy", map[string]any{
		"bark_key":    "keyP",
		"bark_server": barkServer.URL,
		"topic":       "topP",
		"server":      ntfyServer.URL,
	})
	rig.subscribeChannel(t, dev, "general", "low", true)

	_, res := rig.postMessage(t, map[string]any{"title": "partial fail"}, uuid.NewString())
	msgID := res["data"].(map[string]any)["id"].(string)

	if err := rig.worker.ProcessDeliveriesOnce(context.Background()); err != nil {
		t.Fatalf("processDeliveries error: %v", err)
	}

	var status, errText string
	var attemptNum int
	_ = rig.pool.QueryRow(context.Background(),
		`SELECT status, attempt_number, error FROM delivery_attempts WHERE message_id=$1`, msgID).Scan(&status, &attemptNum, &errText)

	if status != "pending" || attemptNum != 1 || !strings.Contains(errText, "ntfy:") {
		t.Fatalf("expected status=pending, attempt=1 with joined ntfy error, got status=%s, attempts=%d, err=%s", status, attemptNum, errText)
	}
}

func Test36_Worker_DeviceMissingConfigHandled(t *testing.T) {
	rig := newTestRig(t)
	dev := rig.createDevice(t, "No Config Dev", "no-config-dev", "bark", map[string]any{})
	rig.subscribeChannel(t, dev, "general", "low", true)

	_, res := rig.postMessage(t, map[string]any{"title": "no config"}, uuid.NewString())
	msgID := res["data"].(map[string]any)["id"].(string)

	var count int
	_ = rig.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM delivery_attempts WHERE message_id=$1`, msgID).Scan(&count)
	if count != 0 {
		t.Fatalf("device with no valid config keys should not receive attempts, got %d", count)
	}
}

// ---------------------------------------------------------------------
// Category 7: Payloads & Formatting (Tests 37 - 40)
// ---------------------------------------------------------------------

func Test37_Worker_PayloadBodyTruncation500(t *testing.T) {
	rig := newTestRig(t)
	dev := rig.createDevice(t, "Trunc Dev", "trunc-dev", "bark", nil)
	var bodySent string
	barkServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		bodySent, _ = req["body"].(string)
		w.WriteHeader(http.StatusOK)
	}))
	defer barkServer.Close()
	_, _ = rig.pool.Exec(context.Background(), `UPDATE devices SET delivery_config=$1 WHERE id=$2`,
		fmt.Sprintf(`{"bark_key": "k", "bark_server": "%s"}`, barkServer.URL), dev)
	rig.subscribeChannel(t, dev, "general", "low", true)

	hugeBody := strings.Repeat("中文字符测试超长文本截断safeguard", 50) // ~850 chars
	rig.postMessage(t, map[string]any{"title": "huge msg", "body": hugeBody}, uuid.NewString())

	_ = rig.worker.ProcessDeliveriesOnce(context.Background())
	runes := []rune(bodySent)
	if len(runes) > 505 || !strings.HasSuffix(bodySent, "…") {
		t.Fatalf("body not truncated: length=%d", len(runes))
	}
}

func Test38_Worker_PayloadClickURLGeneration(t *testing.T) {
	rig := newTestRig(t)
	dev := rig.createDevice(t, "Click Dev", "click-dev", "bark", nil)
	var urlSent string
	barkServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		urlSent, _ = req["url"].(string)
		w.WriteHeader(http.StatusOK)
	}))
	defer barkServer.Close()
	_, _ = rig.pool.Exec(context.Background(), `UPDATE devices SET delivery_config=$1 WHERE id=$2`,
		fmt.Sprintf(`{"bark_key": "k", "bark_server": "%s"}`, barkServer.URL), dev)
	rig.subscribeChannel(t, dev, "general", "low", true)

	_, res := rig.postMessage(t, map[string]any{"title": "click url test"}, uuid.NewString())
	msgID := res["data"].(map[string]any)["id"].(string)

	_ = rig.worker.ProcessDeliveriesOnce(context.Background())
	expectedURL := "https://pulse.fly97.fun:8443/inbox/" + msgID
	if urlSent != expectedURL {
		t.Fatalf("expected url %s, got %s", expectedURL, urlSent)
	}
}

func Test39_Worker_PayloadBarkAdvancedFields(t *testing.T) {
	rig := newTestRig(t)
	dev := rig.createDevice(t, "Adv Bark Dev", "adv-bark-dev", "bark", nil)
	var captured map[string]any
	barkServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&captured)
		w.WriteHeader(http.StatusOK)
	}))
	defer barkServer.Close()
	_, _ = rig.pool.Exec(context.Background(), `UPDATE devices SET delivery_config=$1 WHERE id=$2`,
		fmt.Sprintf(`{"bark_key": "k", "bark_server": "%s"}`, barkServer.URL), dev)
	rig.subscribeChannel(t, dev, "general", "low", true)

	rig.postMessage(t, map[string]any{
		"title": "adv bark",
		"payload": map[string]any{
			"bark": map[string]any{
				"sound": "alarm.caf",
				"call":  "1",
				"badge": float64(5),
				"group": "P0-Alerts",
			},
		},
	}, uuid.NewString())

	_ = rig.worker.ProcessDeliveriesOnce(context.Background())
	if captured["sound"] != "alarm.caf" || captured["call"] != "1" || captured["group"] != "P0-Alerts" {
		t.Fatalf("bark advanced fields missing: %v", captured)
	}
}

func Test40_Worker_PayloadNtfyAdvancedFields(t *testing.T) {
	rig := newTestRig(t)
	dev := rig.createDevice(t, "Adv Ntfy Dev", "adv-ntfy-dev", "ntfy", nil)
	var captured map[string]any
	ntfyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&captured)
		w.WriteHeader(http.StatusOK)
	}))
	defer ntfyServer.Close()
	_, _ = rig.pool.Exec(context.Background(), `UPDATE devices SET delivery_config=$1 WHERE id=$2`,
		fmt.Sprintf(`{"topic": "t", "server": "%s"}`, ntfyServer.URL), dev)
	rig.subscribeChannel(t, dev, "general", "low", true)

	rig.postMessage(t, map[string]any{
		"title": "adv ntfy",
		"payload": map[string]any{
			"ntfy": map[string]any{
				"tags": []string{"warning", "skull"},
			},
		},
	}, uuid.NewString())

	_ = rig.worker.ProcessDeliveriesOnce(context.Background())
	tags, ok := captured["tags"].([]any)
	if !ok || len(tags) != 2 || tags[0] != "warning" {
		t.Fatalf("ntfy tags not captured: %v", captured)
	}
}

// ---------------------------------------------------------------------
// Category 8: Management REST APIs & CRUD (Tests 41 - 46)
// ---------------------------------------------------------------------

func (r *testRig) dashboardRequest(method, path string, body any) (int, map[string]any) {
	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, r.server.URL+path, reader)
	req.Header.Set("Cookie", fmt.Sprintf("pulse_session=%s; pulse_csrf=%s", r.session, r.csrfToken))
	req.Header.Set("X-CSRF-Token", r.csrfToken)
	req.Header.Set("Origin", r.server.URL)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var decoded map[string]any
	_ = json.Unmarshal(raw, &decoded)
	return resp.StatusCode, decoded
}

func Test41_Management_DeviceRegisterAndUpsert(t *testing.T) {
	rig := newTestRig(t)
	code, res := rig.dashboardRequest(http.MethodPost, "/api/v1/devices/register", map[string]any{
		"installation_id": "inst_crud_12345678",
		"platform":        "web",
		"name":            "CRUD Laptop",
		"delivery_type":   "webpush",
	})
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("register device status = %d", code)
	}
	data := res["data"].(map[string]any)
	if data["name"] != "CRUD Laptop" {
		t.Fatalf("device name mismatch: %v", data["name"])
	}
}

func Test42_Management_DevicePatchChannels(t *testing.T) {
	rig := newTestRig(t)
	dev := rig.createDevice(t, "Patch Dev", "patch-dev", "webpush", nil)
	code, res := rig.dashboardRequest(http.MethodPatch, fmt.Sprintf("/api/v1/devices/%s", dev), map[string]any{
		"name":          "Renamed Dev",
		"delivery_type": "bark,ntfy",
		"delivery_config": map[string]any{
			"bark_key": "newBkKey",
			"topic":    "newTopic",
		},
	})
	if code != http.StatusOK {
		t.Fatalf("patch device status = %d", code)
	}
	data := res["data"].(map[string]any)
	if data["name"] != "Renamed Dev" || data["delivery_type"] != "bark,ntfy" {
		t.Fatalf("patch result mismatch: %v", data)
	}
}

func Test43_Management_DeviceTestAllChannels(t *testing.T) {
	rig := newTestRig(t)
	barkServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer barkServer.Close()

	dev := rig.createDevice(t, "Test All Dev", "test-all-dev", "bark", map[string]any{
		"bark_key":    "bk123",
		"bark_server": barkServer.URL,
	})

	code, res := rig.dashboardRequest(http.MethodPost, fmt.Sprintf("/api/v1/devices/%s/test", dev), nil)
	if code != http.StatusOK {
		t.Fatalf("test device status = %d: %v", code, res)
	}
	data := res["data"].(map[string]any)
	if data["success"] != true {
		t.Fatalf("expected success true, got %v", data)
	}
}

func Test44_Management_ChannelCreateAndList(t *testing.T) {
	rig := newTestRig(t)
	slug := fmt.Sprintf("chan-%d", time.Now().UnixNano())
	code, res := rig.dashboardRequest(http.MethodPost, "/api/v1/channels", map[string]any{
		"slug": slug,
		"name": "Test Channel",
	})
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("create channel status = %d: %v", code, res)
	}
	data := res["data"].(map[string]any)
	if data["slug"] != slug {
		t.Fatalf("slug mismatch: %v", data["slug"])
	}

	codeList, resList := rig.dashboardRequest(http.MethodGet, "/api/v1/channels", nil)
	if codeList != http.StatusOK {
		t.Fatalf("list channels status = %d", codeList)
	}
	items := resList["data"].([]any)
	found := false
	for _, item := range items {
		m := item.(map[string]any)
		if m["slug"] == slug {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("created channel %s not found in list", slug)
	}
}

func Test45_Management_ChannelDeleteCascade(t *testing.T) {
	rig := newTestRig(t)
	slug := fmt.Sprintf("del-%d", time.Now().UnixNano())
	_, res := rig.dashboardRequest(http.MethodPost, "/api/v1/channels", map[string]any{
		"slug": slug,
		"name": "To Delete",
	})
	chanID := res["data"].(map[string]any)["id"].(string)

	// Send a message to this channel then delete message
	rig.postMessage(t, map[string]any{"title": "msg in chan", "channel": slug}, uuid.NewString())
	_, _ = rig.pool.Exec(context.Background(), `UPDATE messages SET deleted_at=now() WHERE channel_id=$1`, chanID)

	codeDel, _ := rig.dashboardRequest(http.MethodDelete, fmt.Sprintf("/api/v1/channels/%s", chanID), nil)
	if codeDel != http.StatusNoContent && codeDel != http.StatusOK {
		t.Fatalf("delete channel status = %d, want 204 or 200", codeDel)
	}
}

func Test46_Management_ChannelDefaultProtected(t *testing.T) {
	rig := newTestRig(t)
	var genID uuid.UUID
	_ = rig.pool.QueryRow(context.Background(), `SELECT id FROM channels WHERE slug='general'`).Scan(&genID)
	code, _ := rig.dashboardRequest(http.MethodDelete, fmt.Sprintf("/api/v1/channels/%s", genID), nil)
	if code != http.StatusConflict {
		t.Fatalf("deleting default general channel status = %d, want 409", code)
	}
}

// ---------------------------------------------------------------------
// Category 9: Source Lifecycle & Settings (Tests 47 - 48)
// ---------------------------------------------------------------------

func Test47_Management_SourceCreateAndKeyRotation(t *testing.T) {
	rig := newTestRig(t)
	code, res := rig.dashboardRequest(http.MethodPost, "/api/v1/sources", map[string]any{
		"name": "Rot Source",
		"type": "agent",
	})
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("create source status = %d", code)
	}
	sData := res["data"].(map[string]any)
	srcID := sData["id"].(string)
	oldKey := sData["api_key"].(string)

	// Ingest with oldKey
	bBytes, _ := json.Marshal(map[string]any{"title": "old key msg"})
	req1, _ := http.NewRequest(http.MethodPost, rig.server.URL+"/api/v1/messages", bytes.NewReader(bBytes))
	req1.Header.Set("Authorization", "Bearer "+oldKey)
	req1.Header.Set("Idempotency-Key", uuid.NewString())
	resp1, _ := http.DefaultClient.Do(req1)
	if resp1.StatusCode != http.StatusCreated {
		t.Fatalf("ingest with old key failed: %d", resp1.StatusCode)
	}

	// Rotate key
	codeRot, resRot := rig.dashboardRequest(http.MethodPost, fmt.Sprintf("/api/v1/sources/%s/rotate-key", srcID), nil)
	if codeRot != http.StatusOK {
		t.Fatalf("rotate-key failed: %d", codeRot)
	}
	newKey := resRot["data"].(map[string]any)["api_key"].(string)

	// Old key must be 401
	reqOld, _ := http.NewRequest(http.MethodPost, rig.server.URL+"/api/v1/messages", bytes.NewReader(bBytes))
	reqOld.Header.Set("Authorization", "Bearer "+oldKey)
	reqOld.Header.Set("Idempotency-Key", uuid.NewString())
	respOld, _ := http.DefaultClient.Do(reqOld)
	if respOld.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old key after rotation status = %d, want 401", respOld.StatusCode)
	}

	// New key must be 200
	reqNew, _ := http.NewRequest(http.MethodPost, rig.server.URL+"/api/v1/messages", bytes.NewReader(bBytes))
	reqNew.Header.Set("Authorization", "Bearer "+newKey)
	reqNew.Header.Set("Idempotency-Key", uuid.NewString())
	respNew, _ := http.DefaultClient.Do(reqNew)
	if respNew.StatusCode != http.StatusCreated {
		t.Fatalf("new key status = %d, want 201", respNew.StatusCode)
	}
}

func Test48_Management_SettingsGetAndPatch(t *testing.T) {
	rig := newTestRig(t)
	code, res := rig.dashboardRequest(http.MethodGet, "/api/v1/settings", nil)
	if code != http.StatusOK {
		t.Fatalf("get settings status = %d", code)
	}
	data := res["data"].(map[string]any)
	if _, ok := data["theme"]; !ok {
		t.Fatalf("theme missing from settings: %v", data)
	}

	codePatch, resPatch := rig.dashboardRequest(http.MethodPatch, "/api/v1/settings", map[string]any{
		"theme": "dark",
	})
	if codePatch != http.StatusOK {
		t.Fatalf("patch settings status = %d", codePatch)
	}
	if resPatch["data"].(map[string]any)["theme"] != "dark" {
		t.Fatalf("theme not dark: %v", resPatch)
	}
}

// ---------------------------------------------------------------------
// Category 10: Outbox & Transactional Event Consistency (Tests 49 - 50)
// ---------------------------------------------------------------------

func Test49_Outbox_GlobalEventSequence(t *testing.T) {
	rig := newTestRig(t)
	rig.postMessage(t, map[string]any{"title": "seq 1"}, uuid.NewString())
	rig.postMessage(t, map[string]any{"title": "seq 2"}, uuid.NewString())

	rows, err := rig.pool.Query(context.Background(),
		`SELECT sequence, type FROM outbox_events WHERE aggregate_type='message' ORDER BY sequence DESC LIMIT 2`)
	if err != nil {
		t.Fatalf("query outbox: %v", err)
	}
	defer rows.Close()
	var seqs []int64
	for rows.Next() {
		var s int64
		var typ string
		_ = rows.Scan(&s, &typ)
		seqs = append(seqs, s)
	}
	if len(seqs) == 2 && seqs[0] <= seqs[1] {
		t.Fatalf("outbox sequences must strictly increase: %v", seqs)
	}
}

func Test50_Outbox_TransactionalConsistency(t *testing.T) {
	rig := newTestRig(t)
	_, res := rig.postMessage(t, map[string]any{"title": "tx consistency"}, uuid.NewString())
	msgID := res["data"].(map[string]any)["id"].(string)

	var outboxCount int
	_ = rig.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM outbox_events WHERE aggregate_id=$1 AND type='message.created'`, msgID).Scan(&outboxCount)
	if outboxCount != 1 {
		t.Fatalf("message must commit with exactly 1 outbox event in same tx, got %d", outboxCount)
	}
}
