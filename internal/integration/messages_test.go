package integration

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestMessageIdempotencyConcurrentAndTokenScoped(t *testing.T) {
	rig := newTestRig(t)
	body := `{"title":"concurrent create","priority":"high"}`

	start := make(chan struct{})
	results := make(chan apiResult, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results <- rig.postMessage(rig.apiKey, "integration-concurrent-key", body)
		}()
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
	ctx := context.Background()
	if err := rig.pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE channel_id=$1`, rig.channelID).Scan(&messageCount); err != nil {
		t.Fatal(err)
	}
	if err := rig.pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE aggregate_type='message' AND aggregate_id=$1`, mustUUID(t, firstID(ids))).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if err := rig.pool.QueryRow(ctx, `SELECT count(*) FROM idempotency_records WHERE token_id=$1 AND idempotency_key=$2`, rig.tokenID, "integration-concurrent-key").Scan(&idempotencyCount); err != nil {
		t.Fatal(err)
	}
	if messageCount != 1 || eventCount != 1 || idempotencyCount != 1 {
		t.Fatalf("persisted counts messages=%d events=%d idempotency=%d", messageCount, eventCount, idempotencyCount)
	}

	if different := rig.postMessage(rig.apiKey, "integration-concurrent-key", `{"title":"different body"}`); different.status != http.StatusConflict {
		t.Fatalf("different payload status=%d response=%v", different.status, different.body)
	}

	// A second token may reuse the same key: idempotency is token-scoped.
	secondKey := "test_second_" + fmt.Sprintf("%d", time.Now().UnixNano())
	hash := sha256.Sum256([]byte(secondKey))
	var secondTokenID uuid.UUID
	if err := rig.pool.QueryRow(ctx,
		`INSERT INTO channel_tokens(channel_id,label,key_hash,key_prefix) VALUES($1,'second',$2,'test_second') RETURNING id`,
		rig.channelID, hash[:]).Scan(&secondTokenID); err != nil {
		t.Fatal(err)
	}
	if other := rig.postMessage(secondKey, "integration-concurrent-key", body); other.status != http.StatusCreated {
		t.Fatalf("same key from another token status=%d response=%v", other.status, other.body)
	}
}

func TestGlobalMessageStateAndSoftDelete(t *testing.T) {
	rig := newTestRig(t)
	created := rig.postMessage(rig.apiKey, "integration-state-key", `{"title":"global state"}`)
	if created.status != http.StatusCreated {
		t.Fatalf("create status %d: %v", created.status, created.body)
	}
	data := created.body["data"].(map[string]any)
	id := data["id"].(string)
	parsed := mustUUID(t, id)

	status, _, raw := rig.dashboard(http.MethodPatch, "/api/v1/messages/"+id, `{"status":"read","starred":true}`)
	if status != http.StatusOK {
		t.Fatalf("patch status=%d %s", status, raw)
	}
	var currentStatus string
	var starred bool
	if err := rig.pool.QueryRow(context.Background(), `SELECT status,starred FROM messages WHERE id=$1`, parsed).Scan(&currentStatus, &starred); err != nil {
		t.Fatal(err)
	}
	if currentStatus != "read" || !starred {
		t.Fatalf("shared persisted state status=%s starred=%v", currentStatus, starred)
	}

	status, _, raw = rig.dashboard(http.MethodDelete, "/api/v1/messages/"+id, "")
	if status != http.StatusNoContent {
		t.Fatalf("delete status=%d %s", status, raw)
	}
	var deletedAt any
	if err := rig.pool.QueryRow(context.Background(), `SELECT deleted_at FROM messages WHERE id=$1`, parsed).Scan(&deletedAt); err != nil {
		t.Fatal(err)
	}
	if deletedAt == nil {
		t.Fatal("message DELETE did not set soft-delete timestamp")
	}
	var archived int
	if err := rig.pool.QueryRow(context.Background(), `SELECT count(*) FROM messages WHERE id=$1 AND status='archived'`, parsed).Scan(&archived); err != nil {
		t.Fatal(err)
	}
	if archived != 0 {
		t.Fatal("soft deletion changed archive status")
	}

	var latest, expiredThrough int64
	if err := rig.pool.QueryRow(context.Background(), `SELECT CASE WHEN is_called THEN last_value ELSE 0 END FROM outbox_event_sequence`).Scan(&latest); err != nil {
		t.Fatal(err)
	}
	if err := rig.pool.QueryRow(context.Background(), `SELECT expired_through_sequence FROM event_retention WHERE singleton=true`).Scan(&expiredThrough); err != nil {
		t.Fatal(err)
	}
	statusCode, replay := eventGET(t, rig.server.URL, rig.sessionToken, "/api/v1/events?after_sequence="+strconv.FormatInt(expiredThrough, 10)+"&through_sequence="+strconv.FormatInt(latest, 10)+"&limit=500")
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
