package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulse/pulse-server/internal/httpapi"
	"github.com/pulse/pulse-server/internal/push"
	"github.com/pulse/pulse-server/internal/worker"
)

// ---------------------------------------------------------------------------
// fakes & helpers
// ---------------------------------------------------------------------------

type fakeFCMCall struct {
	token    string
	data     map[string]string
	priority string
}

// fakeFCMSender implements worker.FCMSender so worker delivery can be asserted
// without any real FCM endpoint.
type fakeFCMSender struct {
	mu      sync.Mutex
	calls   []fakeFCMCall
	respond func(call fakeFCMCall) error
}

func (f *fakeFCMSender) Send(_ context.Context, token string, data map[string]string, priority string) error {
	call := fakeFCMCall{token: token, data: data, priority: priority}
	f.mu.Lock()
	f.calls = append(f.calls, call)
	respond := f.respond
	f.mu.Unlock()
	if respond != nil {
		return respond(call)
	}
	return nil
}

func (f *fakeFCMSender) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// addFCMDevice inserts a native-platform device that carries an FCM token and
// registers it for rig cleanup.
func (r *testRig) addFCMDevice(installation, token string) uuid.UUID {
	r.t.Helper()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	var id uuid.UUID
	err := r.pool.QueryRow(context.Background(),
		`INSERT INTO devices(installation_id,name,identifier,platform,fcm_token,fcm_token_updated_at) VALUES($1,$2,$3,'android',$4,now()) RETURNING id`,
		installation, "Pulse Android "+suffix, "fcm-"+suffix, token).Scan(&id)
	if err != nil {
		r.t.Fatalf("create fcm device: %v", err)
	}
	r.deviceIDs = append(r.deviceIDs, id)
	return id
}

// newFCMEnabledServer builds a second router against the same pool with FCM
// fan-out enabled (the shared rig server runs with fcmEnabled=false).
func newFCMEnabledServer(t *testing.T, pool *pgxpool.Pool) *httptest.Server {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := httptest.NewServer(httpapi.NewRouter("integration", pool, "", "", "", testEncryptionKey, []string{"http://localhost:5173"}, true, logger))
	t.Cleanup(server.Close)
	return server
}

// postMessageTo sends a channel-token message through an arbitrary rig server.
func (r *testRig) postMessageTo(server *httptest.Server, idempotencyKey, body string) apiResult {
	r.t.Helper()
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/messages", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+r.apiKey)
	req.Header.Set("Idempotency-Key", idempotencyKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatalf("create message: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var decoded map[string]any
	_ = json.Unmarshal(raw, &decoded)
	return apiResult{status: resp.StatusCode, body: decoded}
}

// attemptStats counts delivery attempts for one message by target kind.
func attemptStats(t *testing.T, pool *pgxpool.Pool, messageID uuid.UUID) (subs, dests, devs, sent int) {
	t.Helper()
	err := pool.QueryRow(context.Background(),
		`SELECT count(*) FILTER (WHERE subscription_id IS NOT NULL),
		        count(*) FILTER (WHERE destination_id IS NOT NULL),
		        count(*) FILTER (WHERE device_id IS NOT NULL),
		        count(*) FILTER (WHERE status='sent')
		 FROM delivery_attempts WHERE message_id=$1`, messageID).Scan(&subs, &dests, &devs, &sent)
	if err != nil {
		t.Fatal(err)
	}
	return
}

// deviceAttemptStatus reports the attempts of ONE specific device on a
// message: devices are global to the rig, so every enabled token-bearing
// device receives a fan-out row per message.
func deviceAttemptStatus(t *testing.T, pool *pgxpool.Pool, messageID, deviceID uuid.UUID) (status string, attempts int, errMsg string) {
	t.Helper()
	err := pool.QueryRow(context.Background(),
		`SELECT COALESCE(string_agg(status, ','), ''), count(*), COALESCE(string_agg(COALESCE(error,''), '; '), '')
		 FROM delivery_attempts WHERE message_id=$1 AND device_id=$2`, messageID, deviceID).Scan(&status, &attempts, &errMsg)
	if err != nil {
		t.Fatal(err)
	}
	return
}

func attemptStatus(t *testing.T, pool *pgxpool.Pool, messageID uuid.UUID, target string) (status string, attempts int, errMsg string) {
	t.Helper()
	targetClause := map[string]string{
		"subscription": "subscription_id IS NOT NULL",
		"destination":  "destination_id IS NOT NULL",
		"device":       "device_id IS NOT NULL",
	}[target]
	err := pool.QueryRow(context.Background(),
		`SELECT COALESCE(string_agg(status, ','), ''), count(*), COALESCE(string_agg(COALESCE(error,''), '; '), '')
		 FROM delivery_attempts WHERE message_id=$1 AND `+targetClause, messageID).Scan(&status, &attempts, &errMsg)
	if err != nil {
		t.Fatal(err)
	}
	return
}

func deviceRow(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) (token *string, disabled *time.Time, enabled bool, revoked *time.Time) {
	t.Helper()
	err := pool.QueryRow(context.Background(),
		`SELECT fcm_token, fcm_disabled_at, enabled, revoked_at FROM devices WHERE id=$1`, id).
		Scan(&token, &disabled, &enabled, &revoked)
	if err != nil {
		t.Fatal(err)
	}
	return
}

func newDeliveryWorker(pool *pgxpool.Pool, encKey string) *worker.Worker {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return worker.New(pool, logger, "vapid-public", "vapid-private", "mailto:test@example.com", encKey)
}

// ---------------------------------------------------------------------------
// migration v13 -> v14 (up), down, up again on an isolated database
// ---------------------------------------------------------------------------

func TestMigrationV13ToV14FCMDevicePath(t *testing.T) {
	baseDSN := os.Getenv("PULSE_TEST_DATABASE_URL")
	if baseDSN == "" {
		t.Skip("PULSE_TEST_DATABASE_URL is not set; refusing to use the application database URL")
	}
	parsed, err := url.Parse(baseDSN)
	if err != nil || !strings.Contains(strings.ToLower(parsed.Path), "test") {
		t.Fatalf("PULSE_TEST_DATABASE_URL must point to an explicitly test-named database: %v", baseDSN)
	}

	dbName := fmt.Sprintf("pulse_fcm_mig_test_%d", time.Now().UnixNano())
	adminDSN := *parsed
	adminDSN.Path = "/postgres"
	ctx := context.Background()

	admin, err := pgx.Connect(ctx, adminDSN.String())
	if err != nil {
		t.Fatalf("connect admin database: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+dbName); err != nil {
		_ = admin.Close(ctx)
		t.Fatalf("create migration database: %v", err)
	}
	_ = admin.Close(ctx)
	defer func() {
		drop, err := pgx.Connect(ctx, adminDSN.String())
		if err != nil {
			return
		}
		_, _ = drop.Exec(ctx, "DROP DATABASE IF EXISTS "+dbName+" WITH (FORCE)")
		_ = drop.Close(ctx)
	}()

	migDSN := *parsed
	migDSN.Path = "/" + dbName
	absMigrations, err := filepath.Abs("../../migrations")
	if err != nil {
		t.Fatal(err)
	}
	migrator, err := migrate.New("file://"+filepath.ToSlash(absMigrations), migDSN.String())
	if err != nil {
		t.Fatalf("new migrator: %v", err)
	}
	defer func() { _, _ = migrator.Close() }()

	probe, err := pgx.Connect(ctx, migDSN.String())
	if err != nil {
		t.Fatalf("connect migration database: %v", err)
	}
	defer probe.Close(ctx)

	assertColumn := func(phase string, table, column string, wantPresent bool) {
		t.Helper()
		var found bool
		if err := probe.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_name=$1 AND column_name=$2)`, table, column).Scan(&found); err != nil {
			t.Fatalf("%s: inspect column: %v", phase, err)
		}
		if found != wantPresent {
			t.Fatalf("%s: column %s.%s present=%v, want %v", phase, table, column, found, wantPresent)
		}
	}
	platformInsert := func(platform string) error {
		conn, err := pgx.Connect(ctx, migDSN.String())
		if err != nil {
			return err
		}
		defer conn.Close(ctx)
		suffix := platform + "-" + fmt.Sprint(time.Now().UnixNano())
		_, err = conn.Exec(ctx,
			`INSERT INTO devices(installation_id,name,identifier,platform) VALUES($1,'probe',$2,$3)`,
			"inst-probe-"+suffix, "probe-"+suffix, platform)
		return err
	}
	expectPlatformRejected := func(phase, platform string) {
		t.Helper()
		err := platformInsert(platform)
		if err == nil {
			t.Fatalf("%s: devices.platform CHECK accepted %q", phase, platform)
		}
		if !strings.Contains(err.Error(), "devices_platform_check") {
			t.Fatalf("%s: %q rejected for the wrong reason: %v", phase, platform, err)
		}
	}

	// --- migrate to v13 (the schema P4 shipped against) ---
	if err := migrator.Migrate(13); err != nil {
		t.Fatalf("migrate to v13: %v", err)
	}
	assertColumn("v13", "delivery_attempts", "device_id", false)
	assertColumn("v13", "devices", "fcm_token", false)
	expectPlatformRejected("v13", "android")

	// --- v13 -> v14 ---
	if err := migrator.Migrate(14); err != nil {
		t.Fatalf("migrate v13 -> v14: %v", err)
	}
	assertColumn("v14", "delivery_attempts", "device_id", true)
	assertColumn("v14", "devices", "fcm_token", true)
	assertColumn("v14", "devices", "fcm_disabled_at", true)

	// platform whitelist now accepts native platforms, still rejects others
	if err := platformInsert("android"); err != nil {
		t.Fatalf("v14: devices.platform CHECK rejected 'android': %v", err)
	}
	expectPlatformRejected("v14", "windows")

	// FK with cascade + both indexes exist
	conn := probe
	var fkDef string
	if err := conn.QueryRow(ctx,
		`SELECT pg_get_constraintdef(oid) FROM pg_constraint
		 WHERE conrelid='delivery_attempts'::regclass AND contype='f'
		   AND pg_get_constraintdef(oid) LIKE '%device_id%'`).Scan(&fkDef); err != nil {
		t.Fatalf("v14: device_id FK missing: %v", err)
	}
	if !strings.Contains(fkDef, "ON DELETE CASCADE") {
		t.Fatalf("v14: device_id FK must cascade, got %s", fkDef)
	}
	var indexCount int
	if err := conn.QueryRow(ctx,
		`SELECT count(*) FROM pg_indexes WHERE indexname IN ('delivery_attempts_device_idx','devices_fcm_active_idx')`).
		Scan(&indexCount); err != nil || indexCount != 2 {
		t.Fatalf("v14: expected 2 fcm indexes, got %d (err=%v)", indexCount, err)
	}

	// seed minimal rows for the mutual-exclusion probe
	var channelID, deviceID uuid.UUID
	if err := conn.QueryRow(ctx, `INSERT INTO channels(slug,name) VALUES($1,'Mig Channel') RETURNING id`,
		"mig-"+fmt.Sprint(time.Now().UnixNano())).Scan(&channelID); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx,
		`INSERT INTO devices(installation_id,name,identifier,platform) VALUES($1,'Mig Device',$2,'android') RETURNING id`,
		"inst-mig-"+fmt.Sprint(time.Now().UnixNano()), "mig-dev-"+fmt.Sprint(time.Now().UnixNano())).Scan(&deviceID); err != nil {
		t.Fatal(err)
	}
	var destID uuid.UUID
	if err := conn.QueryRow(ctx,
		`INSERT INTO channel_destinations(channel_id,name,type,config) VALUES($1,'d','webhook','{}'::jsonb) RETURNING id`,
		channelID).Scan(&destID); err != nil {
		t.Fatal(err)
	}
	// single target row: legal
	if _, err := conn.Exec(ctx, `INSERT INTO delivery_attempts(status, device_id) VALUES('pending',$1)`, deviceID); err != nil {
		t.Fatalf("v14: single-target device row rejected: %v", err)
	}
	// two targets in one row: must violate delivery_attempts_single_target
	if _, err := conn.Exec(ctx, `INSERT INTO delivery_attempts(status, destination_id, device_id) VALUES('pending',$1,$2)`, destID, deviceID); err == nil {
		t.Fatal("v14: multi-target delivery attempt accepted; mutual exclusion missing")
	} else if !strings.Contains(err.Error(), "delivery_attempts_single_target") {
		t.Fatalf("v14: wrong error for multi-target row: %v", err)
	}

	// --- down to v13 (000014.down) ---
	if err := migrator.Migrate(13); err != nil {
		t.Fatalf("down v14 -> v13: %v", err)
	}
	assertColumn("v13-after-down", "delivery_attempts", "device_id", false)
	assertColumn("v13-after-down", "devices", "fcm_token", false)
	expectPlatformRejected("v13-after-down", "android")
	var indexLeft int
	if err := conn.QueryRow(ctx,
		`SELECT count(*) FROM pg_indexes WHERE indexname IN ('delivery_attempts_device_idx','devices_fcm_active_idx')`).
		Scan(&indexLeft); err != nil || indexLeft != 0 {
		t.Fatalf("v13-after-down: fcm indexes still present (count=%d, err=%v)", indexLeft, err)
	}

	// --- up again: final state is v14 ---
	if err := migrator.Migrate(14); err != nil {
		t.Fatalf("re-up v13 -> v14: %v", err)
	}
	assertColumn("v14-final", "delivery_attempts", "device_id", true)
	if err := platformInsert("ios"); err != nil {
		t.Fatalf("v14-final: platform CHECK rejected 'ios': %v", err)
	}
}

// ---------------------------------------------------------------------------
// device registration / rotation / unbind over the real API
// ---------------------------------------------------------------------------

func TestFCMDeviceRegistrationRotationUnbind(t *testing.T) {
	rig := newTestRig(t)
	installation := "inst-fcm-life-" + fmt.Sprint(time.Now().UnixNano())

	// register with an FCM token (session + CSRF protected)
	status, body, raw := rig.dashboard(http.MethodPost, "/api/v1/devices",
		fmt.Sprintf(`{"installation_id":%q,"name":"Pulse Android","platform":"android","fcm_token":"token-AAAA-0123456789abcdef"}`, installation))
	if status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("register status=%d body=%s", status, raw)
	}
	data := body["data"].(map[string]any)
	if data["fcm_enabled"] != true {
		t.Fatalf("fcm_enabled = %v, want true (%s)", data["fcm_enabled"], raw)
	}
	if strings.Contains(string(raw), "token-AAAA") {
		t.Fatalf("response echoes the fcm token: %s", raw)
	}
	deviceID := mustUUID(t, data["id"].(string))
	// API-registered devices must be cleaned up too (rig.deviceIDs drives it).
	rig.deviceIDs = append(rig.deviceIDs, deviceID)

	token, disabled, _, _ := deviceRow(t, rig.pool, deviceID)
	if token == nil || *token != "token-AAAA-0123456789abcdef" || disabled != nil {
		t.Fatalf("stored token=%v disabled=%v after register", token, disabled)
	}

	// simulate a prior server-side expiry, then rotate: same installation_id
	if _, err := rig.pool.Exec(context.Background(),
		`UPDATE devices SET fcm_disabled_at=now() WHERE id=$1`, deviceID); err != nil {
		t.Fatal(err)
	}
	status, body, raw = rig.dashboard(http.MethodPost, "/api/v1/devices",
		fmt.Sprintf(`{"installation_id":%q,"name":"Pulse Android","platform":"android","fcm_token":"token-BBBB-0123456789abcdef"}`, installation))
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("rotate status=%d body=%s", status, raw)
	}
	if body["data"].(map[string]any)["id"].(string) != deviceID.String() {
		t.Fatalf("rotation created a new device row: %v", body)
	}
	token, disabled, _, _ = deviceRow(t, rig.pool, deviceID)
	if token == nil || *token != "token-BBBB-0123456789abcdef" {
		t.Fatalf("rotated token = %v", token)
	}
	if disabled != nil {
		t.Fatal("rotation must clear fcm_disabled_at (re-arm delivery)")
	}

	// invalid tokens rejected before touching the database
	status, _, raw = rig.dashboard(http.MethodPost, "/api/v1/devices",
		fmt.Sprintf(`{"installation_id":%q,"name":"Pulse Android","platform":"android","fcm_token":"short"}`, installation))
	if status != 422 {
		t.Fatalf("short token status=%d, want 422 (%s)", status, raw)
	}

	// unbind clears the token, keeps the device
	status, body, raw = rig.dashboard(http.MethodDelete, "/api/v1/devices/"+deviceID.String()+"/fcm", "")
	if status != http.StatusOK {
		t.Fatalf("unbind status=%d body=%s", status, raw)
	}
	if body["data"].(map[string]any)["fcm_enabled"] != false {
		t.Fatalf("unbind response fcm_enabled = %v (%s)", body["data"], raw)
	}
	token, _, _, _ = deviceRow(t, rig.pool, deviceID)
	if token != nil {
		t.Fatalf("token survived unbind: %v", *token)
	}

	// re-register after unbind works again
	status, _, raw = rig.dashboard(http.MethodPost, "/api/v1/devices",
		fmt.Sprintf(`{"installation_id":%q,"name":"Pulse Android","platform":"android","fcm_token":"token-CCCC-0123456789abcdef"}`, installation))
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("re-register status=%d body=%s", status, raw)
	}
	token, _, _, _ = deviceRow(t, rig.pool, deviceID)
	if token == nil || *token != "token-CCCC-0123456789abcdef" {
		t.Fatalf("re-register token = %v", token)
	}

	// unbind of unknown device -> 404
	status, _, _ = rig.dashboard(http.MethodDelete, "/api/v1/devices/"+uuid.NewString()+"/fcm", "")
	if status != http.StatusNotFound {
		t.Fatalf("unknown device unbind status=%d, want 404", status)
	}
}

// ---------------------------------------------------------------------------
// FCM fan-out gate + worker claim/delivery + Web Push regression
// ---------------------------------------------------------------------------

func TestFCMEnqueueClaimWorkerAndWebPushRegression(t *testing.T) {
	rig := newTestRig(t)
	ctx := context.Background()

	// allow the local webhook destination (SSRF allowlist is env-driven)
	t.Setenv("PULSE_ALLOWED_OUTBOUND_HOSTS", "127.0.0.1")
	webhookHits := 0
	webhook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webhookHits++
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(webhook.Close)

	deviceID := rig.addFCMDevice("inst-fcm-worker-"+fmt.Sprint(time.Now().UnixNano()), "tok-worker-000001")
	rig.addSubscription(deviceID)
	rig.addDestination("webhook", fmt.Sprintf(`{"url":%q}`, webhook.URL), "low")

	fcmEnabled := newFCMEnabledServer(t, rig.pool)

	// message through the FCM-enabled router: device + subscription + destination
	withFCM := rig.postMessageTo(fcmEnabled, "fcm-enq-on-"+fmt.Sprint(time.Now().UnixNano()),
		`{"title":"fcm fanout","priority":"high"}`)
	if withFCM.status != http.StatusCreated {
		t.Fatalf("fcm-enabled message status=%d body=%v", withFCM.status, withFCM.body)
	}
	onID := rig.messageID(withFCM)
	subs, dests, devs, _ := attemptStats(t, rig.pool, onID)
	if subs != 1 || dests != 1 || devs != 1 {
		t.Fatalf("fcm-enabled attempts sub=%d dest=%d dev=%d, want 1/1/1", subs, dests, devs)
	}

	// message through the shared (FCM-disabled) rig router: no device attempt
	withoutFCM := rig.postMessage(rig.apiKey, "fcm-enq-off-"+fmt.Sprint(time.Now().UnixNano()),
		`{"title":"no fcm fanout","priority":"high"}`)
	if withoutFCM.status != http.StatusCreated {
		t.Fatalf("fcm-disabled message status=%d body=%v", withoutFCM.status, withoutFCM.body)
	}
	offID := rig.messageID(withoutFCM)
	subs, dests, devs, _ = attemptStats(t, rig.pool, offID)
	if devs != 0 {
		t.Fatalf("fcm-disabled router enqueued %d device attempts, want 0", devs)
	}
	if subs != 1 || dests != 1 {
		t.Fatalf("fcm-disabled router must keep web push + destination fan-out, got sub=%d dest=%d", subs, dests)
	}

	// worker with fake senders: claims all three target kinds and delivers
	fakeFCM := &fakeFCMSender{}
	pushCalls := 0
	w := newDeliveryWorker(rig.pool, rig.encryptionKey)
	w.SetFCMSender(fakeFCM)
	w.SetPushSender(func(context.Context, string, string, string, string, string, string, string) error {
		pushCalls++
		return nil
	})
	if err := w.ProcessDeliveriesOnce(ctx); err != nil {
		t.Fatalf("process deliveries: %v", err)
	}

	if fakeFCM.count() != 1 {
		t.Fatalf("fcm sender calls = %d, want 1 (only the fcm-enabled message)", fakeFCM.count())
	}
	call := fakeFCM.calls[0]
	if call.token != "tok-worker-000001" {
		t.Fatalf("delivered token = %q", call.token)
	}
	if call.data["message_id"] != onID.String() {
		t.Fatalf("data.message_id = %q, want %s", call.data["message_id"], onID)
	}
	if call.priority != "high" {
		t.Fatalf("priority = %q, want high", call.priority)
	}
	if pushCalls != 2 {
		t.Fatalf("web push sender calls = %d, want 2 (one per message)", pushCalls)
	}
	if webhookHits != 2 {
		t.Fatalf("webhook hits = %d, want 2", webhookHits)
	}

	// every attempt for both messages must be terminal 'sent'
	for _, id := range []uuid.UUID{onID, offID} {
		status, attempts, errMsg := attemptStatus(t, rig.pool, id, "device")
		if id == offID {
			if attempts != 0 {
				t.Fatalf("disabled message has %d device attempts", attempts)
			}
			continue
		}
		if status != "sent" || attempts != 1 {
			t.Fatalf("device attempt status=%q attempts=%d err=%q, want sent", status, attempts, errMsg)
		}
	}
	if status, attempts, _ := attemptStatus(t, rig.pool, onID, "subscription"); status != "sent" || attempts != 1 {
		t.Fatalf("subscription attempt status=%q attempts=%d, want sent (web push regression)", status, attempts)
	}
	if status, attempts, _ := attemptStatus(t, rig.pool, onID, "destination"); status != "sent" || attempts != 1 {
		t.Fatalf("destination attempt status=%q attempts=%d, want sent", status, attempts)
	}
	if status, attempts, _ := attemptStatus(t, rig.pool, offID, "subscription"); status != "sent" || attempts != 1 {
		t.Fatalf("off-message subscription attempt status=%q attempts=%d, want sent", status, attempts)
	}
}

// ---------------------------------------------------------------------------
// expiry handling: token match on rotation, config errors, pending cleanup
// ---------------------------------------------------------------------------

func TestFCMExpiryRotationAndPendingCleanup(t *testing.T) {
	rig := newTestRig(t)
	ctx := context.Background()
	fcmEnabled := newFCMEnabledServer(t, rig.pool)
	suffix := fmt.Sprint(time.Now().UnixNano())

	enqueue := func(name, token string) (uuid.UUID, uuid.UUID) {
		deviceID := rig.addFCMDevice("inst-"+name+"-"+suffix, token)
		result := rig.postMessageTo(fcmEnabled, "fcm-"+name+"-"+suffix, `{"title":"`+name+`","priority":"critical"}`)
		if result.status != http.StatusCreated {
			t.Fatalf("%s: message status=%d body=%v", name, result.status, result.body)
		}
		return deviceID, rig.messageID(result)
	}
	runWorker := func(fake *fakeFCMSender) *worker.Worker {
		w := newDeliveryWorker(rig.pool, rig.encryptionKey)
		w.SetFCMSender(fake)
		if err := w.ProcessDeliveriesOnce(ctx); err != nil {
			t.Fatalf("process deliveries: %v", err)
		}
		return w
	}

	t.Run("expired token is cleared", func(t *testing.T) {
		deviceID, msgID := enqueue("expired", "tok-expired-000001")
		runWorker(&fakeFCMSender{respond: func(fakeFCMCall) error { return push.ErrSubscriptionExpired }})
		status, _, errMsg := deviceAttemptStatus(t, rig.pool, msgID, deviceID)
		if status != "expired" {
			t.Fatalf("attempt status=%q err=%q, want expired", status, errMsg)
		}
		token, disabled, _, _ := deviceRow(t, rig.pool, deviceID)
		if token != nil || disabled == nil {
			t.Fatalf("token=%v disabled=%v, want cleared+disabled", token, disabled)
		}
	})

	t.Run("rotation race keeps the new token", func(t *testing.T) {
		deviceID, msgID := enqueue("rotate", "tok-old-0000000001")
		fake := &fakeFCMSender{respond: func(fakeFCMCall) error {
			// the device rotates to a fresh token between claim and expiry
			if _, err := rig.pool.Exec(ctx,
				`UPDATE devices SET fcm_token='tok-new-rotated-0001',fcm_token_updated_at=now() WHERE id=$1`, deviceID); err != nil {
				t.Fatalf("rotate mid-flight: %v", err)
			}
			return push.ErrSubscriptionExpired
		}}
		runWorker(fake)
		status, _, _ := deviceAttemptStatus(t, rig.pool, msgID, deviceID)
		if status != "expired" {
			t.Fatalf("attempt status=%q, want expired", status)
		}
		token, disabled, _, _ := deviceRow(t, rig.pool, deviceID)
		if token == nil || *token != "tok-new-rotated-0001" {
			t.Fatalf("rotated token was clobbered: %v", token)
		}
		if disabled != nil {
			t.Fatal("new token must not be disabled by the old token's expiry")
		}
	})

	t.Run("config error retries without clearing the token", func(t *testing.T) {
		deviceID, msgID := enqueue("cfgerr", "tok-cfgerr-000001")
		fake := &fakeFCMSender{respond: func(fakeFCMCall) error {
			return errors.New(`fcm rejected notification (HTTP 403): {"error":{"status":"PERMISSION_DENIED","details":[{"errorCode":"THIRD_PARTY_AUTH_ERROR"}]}}`)
		}}
		runWorker(fake)
		status, attempts, errMsg := deviceAttemptStatus(t, rig.pool, msgID, deviceID)
		if status != "pending" || attempts != 1 || !strings.Contains(errMsg, "THIRD_PARTY_AUTH_ERROR") {
			t.Fatalf("attempt status=%q attempts=%d err=%q, want pending retry", status, attempts, errMsg)
		}
		token, disabled, _, _ := deviceRow(t, rig.pool, deviceID)
		if token == nil || *token != "tok-cfgerr-000001" || disabled != nil {
			t.Fatalf("config error must keep the token: token=%v disabled=%v", token, disabled)
		}
	})

	t.Run("disabled device attempt terminates without touching the token", func(t *testing.T) {
		deviceID, msgID := enqueue("disabled", "tok-disabled-0001")
		if _, err := rig.pool.Exec(ctx, `UPDATE devices SET enabled=false WHERE id=$1`, deviceID); err != nil {
			t.Fatal(err)
		}
		runWorker(&fakeFCMSender{})
		status, _, errMsg := deviceAttemptStatus(t, rig.pool, msgID, deviceID)
		if status != "failed" || !strings.Contains(errMsg, "unavailable") {
			t.Fatalf("attempt status=%q err=%q, want failed/unavailable", status, errMsg)
		}
		token, _, enabled, _ := deviceRow(t, rig.pool, deviceID)
		if token == nil || *token != "tok-disabled-0001" || enabled {
			t.Fatalf("token=%v enabled=%v, want token kept and device disabled", token, enabled)
		}
	})

	t.Run("unbound pending attempt terminates instead of sticking", func(t *testing.T) {
		deviceID, msgID := enqueue("unbound", "tok-unbound-000001")
		if _, err := rig.pool.Exec(ctx, `UPDATE devices SET fcm_token=NULL WHERE id=$1`, deviceID); err != nil {
			t.Fatal(err)
		}
		runWorker(&fakeFCMSender{})
		status, attempts, _ := deviceAttemptStatus(t, rig.pool, msgID, deviceID)
		if status != "expired" || attempts != 1 {
			t.Fatalf("attempt status=%q attempts=%d, want terminal expired", status, attempts)
		}
	})

	t.Run("unconfigured worker terminates without retry storm", func(t *testing.T) {
		deviceID, msgID := enqueue("unconf", "tok-unconf-0000001")
		w := newDeliveryWorker(rig.pool, rig.encryptionKey) // no SetFCMSender
		if err := w.ProcessDeliveriesOnce(ctx); err != nil {
			t.Fatal(err)
		}
		status, attempts, errMsg := deviceAttemptStatus(t, rig.pool, msgID, deviceID)
		if status != "failed" || attempts != 1 || !strings.Contains(errMsg, "not configured") {
			t.Fatalf("attempt status=%q attempts=%d err=%q, want failed/not configured", status, attempts, errMsg)
		}
	})

	// no device attempt may be left pending after the terminal cases above
	// (the config-error retry is intentionally pending with a future time).
	var stranded int
	if err := rig.pool.QueryRow(ctx,
		`SELECT count(*) FROM delivery_attempts d
		 WHERE d.device_id IS NOT NULL AND d.status='pending' AND d.attempt_number=0
		   AND d.next_attempt_at <= now() AND (d.claimed_until IS NULL OR d.claimed_until < now())`).
		Scan(&stranded); err != nil {
		t.Fatal(err)
	}
	if stranded != 0 {
		t.Fatalf("%d device attempts never claimed and stranded as pending", stranded)
	}
}
