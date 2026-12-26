package integration

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/pulse/pulse-server/internal/httpapi"
	"github.com/pulse/pulse-server/internal/outbox"
)

func TestWebSocketResumeDrainsPagesAndTicketIsSingleUse(t *testing.T) {
	pool := openTestDB(t)
	var afterSequence int64
	if err := pool.QueryRow(context.Background(), `SELECT expired_through_sequence FROM event_retention WHERE singleton=true`).Scan(&afterSequence); err != nil {
		t.Fatal(err)
	}
	aggregateID := uuid.New()
	const expected = 250
	tx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < expected; i++ {
		if _, err := outbox.Insert(context.Background(), tx, "source.updated", "source", aggregateID, map[string]any{"index": i}); err != nil {
			_ = tx.Rollback(context.Background())
			t.Fatalf("insert event %d: %v", i, err)
		}
	}
	unmatchedID := uuid.New()
	if _, err := outbox.Insert(context.Background(), tx, "message.created", "message", unmatchedID, map[string]any{"message": map[string]any{"id": unmatchedID, "title": "before subscribe", "channel": "other"}}); err != nil {
		_ = tx.Rollback(context.Background())
		t.Fatal(err)
	}
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	var expectedHighWatermark int64
	if err := pool.QueryRow(context.Background(), `SELECT last_value FROM outbox_event_sequence`).Scan(&expectedHighWatermark); err != nil {
		t.Fatal(err)
	}

	ticket := fmt.Sprintf("integration-ws-%s", uuid.NewString())
	ticketHash := sha256.Sum256([]byte(ticket))
	if _, err := pool.Exec(context.Background(), `INSERT INTO ws_tickets(token_hash,expires_at) VALUES($1,now()+interval '1 minute')`, ticketHash[:]); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.NewRouter("integration", pool, "", "", "", "test-encryption-key-that-is-long-enough", nil, false, slog.New(slog.NewTextHandler(io.Discard, nil))))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/ws?ticket=" + ticket
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "test complete")
	_, frame, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var connected struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(frame, &connected) != nil || connected.Type != "server.connected" {
		t.Fatalf("first frame=%s", frame)
	}
	resume := []byte(fmt.Sprintf(`{"type":"client.resume","request_id":"resume-pages","data":{"after_sequence":%d}}`, afterSequence))
	if err := conn.Write(ctx, websocket.MessageText, resume); err != nil {
		t.Fatal(err)
	}
	subscribe := []byte(`{"type":"client.subscribe","request_id":"subscribe-live","data":{"channels":["alerts"]}}`)
	if err := conn.Write(ctx, websocket.MessageText, subscribe); err != nil {
		t.Fatal(err)
	}
	seen := map[uuid.UUID]bool{}
	eventCount := 0
	resumed := false
	for !resumed {
		_, raw, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("read resume frame after %d events: %v", eventCount, err)
		}
		var header struct {
			Type      string    `json:"type"`
			ID        uuid.UUID `json:"id"`
			Sequence  int64     `json:"sequence"`
			Aggregate struct {
				ID uuid.UUID `json:"id"`
			} `json:"aggregate"`
			RequestID string `json:"request_id"`
			Data      struct {
				HasMore bool  `json:"has_more"`
				Through int64 `json:"through_sequence"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &header); err != nil {
			t.Fatal(err)
		}
		switch header.Type {
		case "source.updated":
			if header.Aggregate.ID != aggregateID {
				continue
			}
			if seen[header.ID] {
				t.Fatalf("duplicate event %s", header.ID)
			}
			seen[header.ID] = true
			eventCount++
		case "message.created":
			if header.Aggregate.ID == unmatchedID {
				eventCount++
			}
		case "server.subscribed":
			if resumed {
				t.Fatal("subscribe acknowledgement should follow replay completion")
			}
			if header.RequestID != "subscribe-live" {
				t.Fatalf("subscribed request_id=%s", header.RequestID)
			}
		case "server.resumed":
			resumed = true
			if header.Data.HasMore {
				t.Fatal("server stopped before draining replay pages")
			}
			if header.Data.Through < expectedHighWatermark {
				t.Fatalf("through_sequence=%d is below captured high watermark %d", header.Data.Through, expectedHighWatermark)
			}
		case "server.error", "server.resync_required":
			t.Fatalf("unexpected resume frame %s", raw)
		}
	}
	if eventCount != expected+1 {
		t.Fatalf("replayed event count=%d want=%d including the pre-subscribe unmatched-channel event", eventCount, expected+1)
	}
	_, ackRaw, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read subscribed acknowledgement: %v", err)
	}
	var ack struct {
		Type      string `json:"type"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(ackRaw, &ack); err != nil {
		t.Fatal(err)
	}
	if ack.Type != "server.subscribed" || ack.RequestID != "subscribe-live" {
		t.Fatalf("frame after replay completion=%s", ackRaw)
	}
	liveOther, liveMatch := uuid.New(), uuid.New()
	liveTx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := outbox.Insert(ctx, liveTx, "message.created", "message", liveOther, map[string]any{"message": map[string]any{"id": liveOther, "title": "filtered", "channel": "other"}}); err != nil {
		_ = liveTx.Rollback(ctx)
		t.Fatal(err)
	}
	if _, err := outbox.Insert(ctx, liveTx, "message.created", "message", liveMatch, map[string]any{"message": map[string]any{"id": liveMatch, "title": "delivered", "channel": "alerts"}}); err != nil {
		_ = liveTx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := liveTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	liveReceived := false
	for !liveReceived {
		_, raw, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("read live event: %v", err)
		}
		var event struct {
			Type      string `json:"type"`
			Aggregate struct {
				ID uuid.UUID `json:"id"`
			} `json:"aggregate"`
		}
		if err := json.Unmarshal(raw, &event); err != nil {
			t.Fatal(err)
		}
		if event.Type == "message.created" {
			if event.Aggregate.ID != liveMatch {
				t.Fatalf("live subscription delivered unmatched event %s", event.Aggregate.ID)
			}
			liveReceived = true
		}
	}
	if _, _, err := websocket.Dial(ctx, wsURL, nil); err == nil {
		t.Fatal("single-use ticket accepted a second connection")
	}
}
