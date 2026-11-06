package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/pulse/pulse-server/internal/httpapi"
)

type apiResult struct {
	status int
	body   map[string]any
}

func TestMessageIdempotencyConcurrentAndSourceScoped(t *testing.T) {
	pool := openTestDB(t)
	sourceID, apiKey := createSourceFixture(t, pool)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := httptest.NewServer(httpapi.NewRouter("integration", pool, "", "", "", "test-encryption-key-that-is-long-enough", nil, logger))
	defer server.Close()

	body := []byte(`{"title":"concurrent create","priority":"high"}`)
	makeRequest := func() apiResult {
		req, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/messages", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("Idempotency-Key", "integration-concurrent-key")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Errorf("create request: %v", err)
			return apiResult{}
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var decoded map[string]any
		_ = json.Unmarshal(raw, &decoded)
		return apiResult{status: resp.StatusCode, body: decoded}
	}
	start := make(chan struct{})
	results := make(chan apiResult, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; results <- makeRequest() }()
	}
	close(start)
	wg.Wait()
	close(results)
	ids := map[string]bool{}
	statuses := map[int]int{}
	for result := range results {
		statuses[result.status]++
		data, _ := result.body["data"].(map[string]any)
		id, _ := data["id"].(string)
		ids[id] = true
	}
	if len(ids) != 1 || statuses[201] != 1 || statuses[200] != 1 {
		t.Fatalf("same-key concurrent results have ids=%v statuses=%v", ids, statuses)
	}
	var messageCount, eventCount, idempotencyCount int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM messages WHERE source_id=$1`, sourceID).Scan(&messageCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox_events WHERE aggregate_type='message' AND aggregate_id=$1`, mustUUID(t, firstID(ids))).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM idempotency_records WHERE source_id=$1 AND idempotency_key=$2`, sourceID, "integration-concurrent-key").Scan(&idempotencyCount); err != nil {
		t.Fatal(err)
	}
	if messageCount != 1 || eventCount != 1 || idempotencyCount != 1 {
		t.Fatalf("persisted counts messages=%d events=%d idempotency=%d", messageCount, eventCount, idempotencyCount)
	}

	different := []byte(`{"title":"different body","priority":"high"}`)
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/messages", bytes.NewReader(different))
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Idempotency-Key", "integration-concurrent-key")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("different payload status=%d response=%s", resp.StatusCode, raw)
	}
	resp.Body.Close()
	_, otherKey := createSourceFixture(t, pool)
	otherReq, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/messages", bytes.NewReader(body))
	otherReq.Header.Set("Authorization", "Bearer "+otherKey)
	otherReq.Header.Set("Idempotency-Key", "integration-concurrent-key")
	otherReq.Header.Set("Content-Type", "application/json")
	otherResp, err := http.DefaultClient.Do(otherReq)
	if err != nil {
		t.Fatal(err)
	}
	defer otherResp.Body.Close()
	if otherResp.StatusCode != http.StatusCreated {
		raw, _ := io.ReadAll(otherResp.Body)
		t.Fatalf("same key from another source status=%d response=%s", otherResp.StatusCode, raw)
	}
}

func TestGlobalMessageStateAndSoftDelete(t *testing.T) {
	pool := openTestDB(t)
	_, apiKey := createSourceFixture(t, pool)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := httptest.NewServer(httpapi.NewRouter("integration", pool, "", "", "", "test-encryption-key-that-is-long-enough", []string{"http://localhost:5173"}, logger))
	defer server.Close()
	createReq, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/messages", bytes.NewBufferString(`{"title":"global state"}`))
	createReq.Header.Set("Authorization", "Bearer "+apiKey)
	createReq.Header.Set("Idempotency-Key", "integration-state-key")
	createReq.Header.Set("Content-Type", "application/json")
	created, err := http.DefaultClient.Do(createReq)
	if err != nil {
		t.Fatal(err)
	}
	var createdBody map[string]any
	_ = json.NewDecoder(created.Body).Decode(&createdBody)
	created.Body.Close()
	if created.StatusCode != http.StatusCreated {
		t.Fatalf("create status %d", created.StatusCode)
	}
	messageData := createdBody["data"].(map[string]any)
	id := messageData["id"].(string)
	parsed, _ := uuid.Parse(id)
	sessionToken := "integration-session-token-unique"
	hash := sha256.Sum256([]byte(sessionToken))
	if _, err := pool.Exec(context.Background(), `INSERT INTO sessions(token_hash,expires_at) VALUES($1,now()+interval '1 hour')`, hash[:]); err != nil {
		t.Fatal(err)
	}
	csrf := sha256.Sum256([]byte("pulse-csrf:" + sessionToken))
	csrfHex := hexString(csrf[:])
	patchReq, _ := http.NewRequest(http.MethodPatch, server.URL+"/api/v1/messages/"+id, bytes.NewBufferString(`{"status":"read","starred":true}`))
	patchReq.Header.Set("Content-Type", "application/json")
	patchReq.Header.Set("Cookie", "pulse_session="+sessionToken+"; pulse_csrf="+csrfHex)
	patchReq.Header.Set("Origin", "http://localhost:5173")
	patchReq.Header.Set("X-CSRF-Token", csrfHex)
	patched, err := http.DefaultClient.Do(patchReq)
	if err != nil {
		t.Fatal(err)
	}
	if patched.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(patched.Body)
		patched.Body.Close()
		t.Fatalf("patch status=%d %s", patched.StatusCode, raw)
	}
	patched.Body.Close()
	var status string
	var starred bool
	if err := pool.QueryRow(context.Background(), `SELECT status,starred FROM messages WHERE id=$1`, parsed).Scan(&status, &starred); err != nil {
		t.Fatal(err)
	}
	if status != "read" || !starred {
		t.Fatalf("shared persisted state status=%s starred=%v", status, starred)
	}
	deleteReq, _ := http.NewRequest(http.MethodDelete, server.URL+"/api/v1/messages/"+id, nil)
	deleteReq.Header.Set("Cookie", "pulse_session="+sessionToken+"; pulse_csrf="+csrfHex)
	deleteReq.Header.Set("Origin", "http://localhost:5173")
	deleteReq.Header.Set("X-CSRF-Token", csrfHex)
	deleted, err := http.DefaultClient.Do(deleteReq)
	if err != nil {
		t.Fatal(err)
	}
	deleted.Body.Close()
	if deleted.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status=%d", deleted.StatusCode)
	}
	var deletedAt any
	if err := pool.QueryRow(context.Background(), `SELECT deleted_at FROM messages WHERE id=$1`, parsed).Scan(&deletedAt); err != nil {
		t.Fatal(err)
	}
	if deletedAt == nil {
		t.Fatal("message DELETE did not set soft-delete timestamp")
	}
	var archived int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM messages WHERE id=$1 AND status='archived'`, parsed).Scan(&archived); err != nil {
		t.Fatal(err)
	}
	if archived != 0 {
		t.Fatal("soft deletion changed archive status")
	}
	var latest, expiredThrough int64
	if err := pool.QueryRow(context.Background(), `SELECT CASE WHEN is_called THEN last_value ELSE 0 END FROM outbox_event_sequence`).Scan(&latest); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(context.Background(), `SELECT expired_through_sequence FROM event_retention WHERE singleton=true`).Scan(&expiredThrough); err != nil {
		t.Fatal(err)
	}
	statusCode, replay := eventGET(t, server.URL, sessionToken, "/api/v1/events?after_sequence="+strconv.FormatInt(expiredThrough, 10)+"&through_sequence="+strconv.FormatInt(latest, 10)+"&limit=500")
	if statusCode != http.StatusOK {
		t.Fatalf("event replay status=%d: %v", statusCode, replay)
	}
	for _, entry := range replay["data"].([]any) {
		aggregate := entry.(map[string]any)["aggregate"].(map[string]any)
		if aggregate["id"] == id {
			t.Fatalf("soft-deleted message event leaked through replay: %v", entry)
		}
	}
}

func firstID(values map[string]bool) string {
	for value := range values {
		return value
	}
	return ""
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
func mustUUID(t *testing.T, value string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(value)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
