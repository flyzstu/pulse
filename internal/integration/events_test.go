package integration

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulse/pulse-server/internal/httpapi"
	"github.com/pulse/pulse-server/internal/outbox"
)

func TestEventReplayTreatsSequenceGapsAsValid(t *testing.T) {
	pool := openTestDB(t)
	aggregate := uuid.New()
	first := insertEventFixture(t, pool, aggregate, "source.created")
	var gap int64
	if err := pool.QueryRow(context.Background(), `SELECT nextval('outbox_event_sequence')`).Scan(&gap); err != nil {
		t.Fatal(err)
	}
	second := insertEventFixture(t, pool, aggregate, "source.updated")
	if second.Sequence <= gap || gap <= first.Sequence {
		t.Fatalf("expected a sequence gap: first=%d gap=%d second=%d", first.Sequence, gap, second.Sequence)
	}
	server, session := eventTestServer(t, pool)
	defer server.Close()
	status, body := eventGET(t, server.URL, session, "/api/v1/events?after_sequence="+itoa(first.Sequence)+"&through_sequence="+itoa(second.Sequence))
	if status != http.StatusOK {
		t.Fatalf("replay status=%d body=%v", status, body)
	}
	items := body["data"].([]any)
	if len(items) != 1 {
		t.Fatalf("replay returned %d events across a sequence gap", len(items))
	}
	got := items[0].(map[string]any)
	if got["id"] != second.ID.String() {
		t.Fatalf("replayed event=%v want=%s", got["id"], second.ID)
	}
}

func TestReplayRacingRetentionReturnsPageOrGone(t *testing.T) {
	pool := openTestDB(t)
	aggregate := uuid.New()
	oldEvents := []outbox.Event{insertEventFixture(t, pool, aggregate, "source.created"), insertEventFixture(t, pool, aggregate, "source.updated")}
	for _, event := range oldEvents {
		if _, err := pool.Exec(context.Background(), `UPDATE outbox_events SET occurred_at=now()-interval '31 days' WHERE id=$1`, event.ID); err != nil {
			t.Fatal(err)
		}
	}
	server, session := eventTestServer(t, pool)
	defer server.Close()
	start := make(chan struct{})
	type result struct {
		status int
		body   map[string]any
		err    error
	}
	resultCh := make(chan result, 1)
	cleanupCh := make(chan error, 1)
	go func() {
		<-start
		req, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/events?after_sequence=0&limit=1", nil)
		req.AddCookie(&http.Cookie{Name: "pulse_session", Value: session})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			resultCh <- result{err: err}
			return
		}
		defer resp.Body.Close()
		var body map[string]any
		err = json.NewDecoder(resp.Body).Decode(&body)
		resultCh <- result{status: resp.StatusCode, body: body, err: err}
	}()
	go func() { <-start; cleanupCh <- expireEventsLikeWorker(context.Background(), pool) }()
	close(start)
	response := <-resultCh
	if response.err != nil {
		t.Fatal(response.err)
	}
	if err := <-cleanupCh; err != nil {
		t.Fatal(err)
	}
	switch response.status {
	case http.StatusGone:
		if response.body["error"] == nil {
			t.Fatalf("410 response lacks error body: %v", response.body)
		}
	case http.StatusOK:
		items, ok := response.body["data"].([]any)
		if !ok || len(items) != 1 {
			t.Fatalf("replay returned incomplete page: %v", response.body)
		}
		meta := response.body["meta"].(map[string]any)
		if meta["has_more"] != true {
			t.Fatalf("expected second event in next page: %v", meta)
		}
	default:
		t.Fatalf("replay status=%d body=%v; want complete page or 410", response.status, response.body)
	}
}

func insertEventFixture(t *testing.T, pool *pgxpool.Pool, aggregate uuid.UUID, eventType string) outbox.Event {
	t.Helper()
	tx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	event, err := outbox.Insert(context.Background(), tx, eventType, "source", aggregate, map[string]any{"id": aggregate})
	if err != nil {
		_ = tx.Rollback(context.Background())
		t.Fatal(err)
	}
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	return event
}

func eventTestServer(t *testing.T, pool *pgxpool.Pool) (*httptest.Server, string) {
	t.Helper()
	token := "event-session-" + uuid.NewString()
	hash := sha256.Sum256([]byte(token))
	if _, err := pool.Exec(context.Background(), `INSERT INTO sessions(token_hash,expires_at) VALUES($1,now()+interval '1 hour')`, hash[:]); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return httptest.NewServer(httpapi.NewRouter("integration", pool, "", "", "", "test-encryption-key-that-is-long-enough", nil, false, logger)), token
}

func eventGET(t *testing.T, base, session, path string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, base+path, nil)
	req.AddCookie(&http.Cookie{Name: "pulse_session", Value: session})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
}

func expireEventsLikeWorker(ctx context.Context, pool *pgxpool.Pool) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(73421001)`); err != nil {
		return err
	}
	var expired int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(sequence),0) FROM outbox_events WHERE occurred_at<now()-interval '30 days'`).Scan(&expired); err != nil {
		return err
	}
	if expired > 0 {
		if _, err := tx.Exec(ctx, `UPDATE event_retention SET expired_through_sequence=GREATEST(expired_through_sequence,$1),updated_at=now() WHERE singleton=true`, expired); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM outbox_events WHERE sequence<=$1 AND occurred_at<now()-interval '30 days'`, expired); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func itoa(value int64) string { return strconv.FormatInt(value, 10) }
