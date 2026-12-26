package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulse/pulse-server/internal/database"
	"github.com/pulse/pulse-server/internal/httpapi"
	"github.com/pulse/pulse-server/internal/security"
)

const testEncryptionKey = "test-encryption-key-that-is-long-enough"

type apiResult struct {
	status int
	body   map[string]any
}

type testRig struct {
	t             *testing.T
	pool          *pgxpool.Pool
	server        *httptest.Server
	channelID     uuid.UUID
	tokenID       uuid.UUID
	slug          string
	apiKey        string
	sessionToken  string
	csrf          string
	encryptionKey string
	deviceIDs     []uuid.UUID
}

func openTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	connectionString := os.Getenv("PULSE_TEST_DATABASE_URL")
	if connectionString == "" {
		t.Skip("PULSE_TEST_DATABASE_URL is not set; refusing to use the application database URL")
	}
	parsed, err := url.Parse(connectionString)
	if err != nil || !strings.Contains(strings.ToLower(parsed.Path), "test") {
		t.Fatalf("PULSE_TEST_DATABASE_URL must point to an explicitly test-named database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, connectionString)
	if err != nil {
		t.Fatalf("connect test PostgreSQL: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("ping test PostgreSQL: %v", err)
	}
	if err := database.ApplyMigrations(connectionString, "../../migrations"); err != nil {
		pool.Close()
		t.Fatalf("apply migrations: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func newTestRig(t *testing.T) *testRig {
	t.Helper()
	pool := openTestDB(t)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	slug := "it-" + suffix
	apiKey := "test_" + suffix
	hash := sha256.Sum256([]byte(apiKey))
	prefix := apiKey[:12]

	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var channelID, tokenID uuid.UUID
	if err := tx.QueryRow(ctx,
		`INSERT INTO channels(slug,name,push_enabled,push_scope) VALUES($1,$2,true,'all') RETURNING id`,
		slug, "Integration "+suffix).Scan(&channelID); err != nil {
		t.Fatalf("create test channel: %v", err)
	}
	if err := tx.QueryRow(ctx,
		`INSERT INTO channel_tokens(channel_id,label,key_hash,key_prefix) VALUES($1,$2,$3,$4) RETURNING id`,
		channelID, "integration", hash[:], prefix).Scan(&tokenID); err != nil {
		t.Fatalf("create test token: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	sessionToken := "it-session-" + suffix
	sessionHash := sha256.Sum256([]byte(sessionToken))
	if _, err := pool.Exec(ctx, `INSERT INTO sessions(token_hash,expires_at) VALUES($1,now()+interval '1 hour') ON CONFLICT DO NOTHING`, sessionHash[:]); err != nil {
		t.Fatalf("create test session: %v", err)
	}
	csrfHash := sha256.Sum256([]byte("pulse-csrf:" + sessionToken))

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := httptest.NewServer(httpapi.NewRouter("integration", pool, "", "", "", testEncryptionKey, []string{"http://localhost:5173"}, false, logger))
	rig := &testRig{
		t: t, pool: pool, server: server,
		channelID: channelID, tokenID: tokenID, slug: slug, apiKey: apiKey,
		sessionToken: sessionToken, csrf: hexString(csrfHash[:]), encryptionKey: testEncryptionKey,
	}
	t.Cleanup(func() {
		server.Close()
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM delivery_attempts WHERE message_id IN (SELECT id FROM messages WHERE channel_id=$1)`, channelID)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM idempotency_records WHERE token_id=$1`, tokenID)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM outbox_events WHERE aggregate_type='message' AND aggregate_id IN (SELECT id FROM messages WHERE channel_id=$1)`, channelID)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM messages WHERE channel_id=$1`, channelID)
		for _, deviceID := range rig.deviceIDs {
			_, _ = pool.Exec(cleanupCtx, `DELETE FROM delivery_attempts WHERE subscription_id IN (SELECT id FROM push_subscriptions WHERE device_id=$1)`, deviceID)
			_, _ = pool.Exec(cleanupCtx, `DELETE FROM push_subscriptions WHERE device_id=$1`, deviceID)
			_, _ = pool.Exec(cleanupCtx, `DELETE FROM channel_push_devices WHERE device_id=$1`, deviceID)
			_, _ = pool.Exec(cleanupCtx, `DELETE FROM devices WHERE id=$1`, deviceID)
		}
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM channel_destinations WHERE channel_id=$1`, channelID)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM channel_push_devices WHERE channel_id=$1`, channelID)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM channel_tokens WHERE channel_id=$1`, channelID)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM channels WHERE id=$1`, channelID)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM sessions WHERE token_hash=$1`, sessionHash[:])
	})
	return rig
}

func (r *testRig) addDevice(minPriority string) (uuid.UUID, string) {
	r.t.Helper()
	suffix := fmt.Sprintf("%d-%d", time.Now().UnixNano(), len(r.deviceIDs))
	identifier := "dev-" + suffix
	installation := "inst-" + suffix
	var id uuid.UUID
	err := r.pool.QueryRow(context.Background(),
		`INSERT INTO devices(installation_id,name,identifier,platform,min_priority) VALUES($1,$2,$3,'web',$4) RETURNING id`,
		installation, "Device "+suffix, identifier, minPriority).Scan(&id)
	if err != nil {
		r.t.Fatalf("create test device: %v", err)
	}
	r.deviceIDs = append(r.deviceIDs, id)
	return id, identifier
}

func (r *testRig) addSubscription(deviceID uuid.UUID) uuid.UUID {
	r.t.Helper()
	p256dh, err := security.Encrypt(r.encryptionKey, "test-p256dh-"+time.Now().String())
	if err != nil {
		r.t.Fatal(err)
	}
	auth, err := security.Encrypt(r.encryptionKey, "test-auth-"+time.Now().String())
	if err != nil {
		r.t.Fatal(err)
	}
	var id uuid.UUID
	err = r.pool.QueryRow(context.Background(),
		`INSERT INTO push_subscriptions(device_id,endpoint,p256dh,auth) VALUES($1,$2,$3,$4) RETURNING id`,
		deviceID, "https://push.example.com/"+uuid.NewString(), p256dh, auth).Scan(&id)
	if err != nil {
		r.t.Fatalf("create test push subscription: %v", err)
	}
	return id
}

func (r *testRig) addDestination(typ, configJSON, minPriority string) uuid.UUID {
	r.t.Helper()
	var id uuid.UUID
	err := r.pool.QueryRow(context.Background(),
		`INSERT INTO channel_destinations(channel_id,name,type,config,min_priority) VALUES($1,$2,$3,$4::jsonb,$5) RETURNING id`,
		r.channelID, typ+" destination", typ, configJSON, minPriority).Scan(&id)
	if err != nil {
		r.t.Fatalf("create test destination: %v", err)
	}
	return id
}

func (r *testRig) postMessage(apiKey, idempotencyKey, body string) apiResult {
	r.t.Helper()
	return r.postRaw(apiKey, idempotencyKey, body)
}

func (r *testRig) postRaw(apiKey, idempotencyKey, body string) apiResult {
	r.t.Helper()
	req, _ := http.NewRequest(http.MethodPost, r.server.URL+"/api/v1/messages", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+apiKey)
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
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

func (r *testRig) dashboard(method, path, body string) (int, map[string]any, []byte) {
	r.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = bytes.NewBufferString(body)
	}
	req, _ := http.NewRequest(method, r.server.URL+path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Cookie", "pulse_session="+r.sessionToken+"; pulse_csrf="+r.csrf)
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("X-CSRF-Token", r.csrf)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var decoded map[string]any
	_ = json.Unmarshal(raw, &decoded)
	return resp.StatusCode, decoded, raw
}

func (r *testRig) messageID(result apiResult) uuid.UUID {
	r.t.Helper()
	data, _ := result.body["data"].(map[string]any)
	id, _ := data["id"].(string)
	if id == "" {
		r.t.Fatalf("response has no message id: %v", result.body)
	}
	return mustUUID(r.t, id)
}

func (r *testRig) attemptCounts(messageID uuid.UUID) (subscriptions, destinations int) {
	r.t.Helper()
	err := r.pool.QueryRow(context.Background(),
		`SELECT count(*) FILTER (WHERE subscription_id IS NOT NULL), count(*) FILTER (WHERE destination_id IS NOT NULL)
		 FROM delivery_attempts WHERE message_id=$1`, messageID).Scan(&subscriptions, &destinations)
	if err != nil {
		r.t.Fatal(err)
	}
	return subscriptions, destinations
}

func mustUUID(t *testing.T, value string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(value)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func hexString(value []byte) string {
	const digits = "0123456789abcdef"
	encoded := make([]byte, len(value)*2)
	for i, b := range value {
		encoded[i*2] = digits[b>>4]
		encoded[i*2+1] = digits[b&15]
	}
	return string(encoded)
}

func (r *testRig) replyWithToken(apiKey string, parent string, body string) (int, map[string]any, []byte) {
	r.t.Helper()
	req, _ := http.NewRequest(http.MethodPost, r.server.URL+"/api/v1/messages/"+string(parent)+"/replies", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatalf("reply: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var decoded map[string]any
	_ = json.Unmarshal(raw, &decoded)
	return resp.StatusCode, decoded, raw
}

func (r *testRig) replyListWithToken(apiKey string, parent string, query string) (int, map[string]any, []byte) {
	r.t.Helper()
	req, _ := http.NewRequest(http.MethodGet, r.server.URL+"/api/v1/messages/"+string(parent)+"/replies?"+query, nil)
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatalf("reply list: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var decoded map[string]any
	_ = json.Unmarshal(raw, &decoded)
	return resp.StatusCode, decoded, raw
}
