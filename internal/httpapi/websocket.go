package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type wsFrame struct {
	Type      string          `json:"type"`
	RequestID string          `json:"request_id,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
}

type wsEvent struct {
	ID         uuid.UUID      `json:"id"`
	Type       string         `json:"type"`
	Version    int            `json:"version"`
	OccurredAt time.Time      `json:"occurred_at"`
	Sequence   int64          `json:"sequence"`
	Aggregate  map[string]any `json:"aggregate"`
	Data       map[string]any `json:"data"`
}

type filterVersion struct {
	afterSequence int64
	channels      []string
}
type subscriptionFilter struct {
	mu       sync.RWMutex
	versions []filterVersion
}

func newSubscriptionFilter() *subscriptionFilter {
	return &subscriptionFilter{versions: []filterVersion{{afterSequence: -1}}}
}

func (f *subscriptionFilter) update(channels []string, highWatermark int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	copyChannels := append([]string(nil), channels...)
	f.versions = append(f.versions, filterVersion{afterSequence: highWatermark, channels: copyChannels})
}

func (f *subscriptionFilter) matches(event wsEvent) bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	var channels []string
	for _, version := range f.versions {
		if event.Sequence <= version.afterSequence {
			break
		}
		channels = version.channels
	}
	return matchesChannels(event, channels)
}

func websocketEndpoint(db *pgxpool.Pool, allowedOrigins []string, w http.ResponseWriter, r *http.Request) {
	// Origin check BEFORE consuming the single-use ticket: a rejected
	// cross-site handshake must not burn the caller's ticket.
	if r.Header.Get("Origin") != "" && !sameOrigin(r, allowedOrigins) {
		writeError(w, r, http.StatusForbidden, "csrf_failed", "Origin not allowed")
		return
	}
	ticket := r.URL.Query().Get("ticket")
	if ticket == "" {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "WebSocket ticket required")
		return
	}
	hash := sha256.Sum256([]byte(ticket))
	tag, err := db.Exec(r.Context(), `UPDATE ws_tickets SET consumed_at=now() WHERE token_hash=$1 AND consumed_at IS NULL AND expires_at>now()`, hash[:])
	if err != nil || tag.RowsAffected() != 1 {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "WebSocket ticket is invalid or expired")
		return
	}
	// Origin policy: sameOrigin() pre-check above enforces the same allowlist
	// as the REST CSRF check (before the ticket is consumed); OriginPatterns
	// keeps coder/websocket's own origin verification consistent with it.
	originPatterns := make([]string, 0, len(allowedOrigins))
	for _, o := range allowedOrigins {
		if u, err := url.Parse(o); err == nil && u.Host != "" {
			originPatterns = append(originPatterns, u.Host)
		}
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: originPatterns})
	if err != nil {
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "closed")
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	latest, err := lockedHighWatermark(ctx, db)
	if err != nil {
		_ = conn.Close(websocket.StatusInternalError, "storage unavailable")
		return
	}
	outbound := make(chan any, 256)
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		for {
			select {
			case <-ctx.Done():
				return
			case frame := <-outbound:
				if err := writeWS(ctx, conn, frame); err != nil {
					cancel()
					return
				}
			}
		}
	}()
	defer func() {
		cancel()
		<-writerDone
	}()
	if !queueWS(ctx, outbound, map[string]any{"type": "server.connected", "data": map[string]any{"connection_id": uuid.NewString(), "heartbeat_interval_seconds": 30, "server_time": time.Now().UTC().Format(time.RFC3339Nano), "latest_sequence": latest}}) {
		return
	}
	conn.SetReadLimit(1 << 20)
	var streamCancel context.CancelFunc
	var streamDone chan struct{}
	var replayComplete chan struct{}
	filter := newSubscriptionFilter()
	cancelStream := func() {
		if streamCancel != nil {
			streamCancel()
			<-streamDone
			streamCancel = nil
			streamDone = nil
		}
	}
	defer cancelStream()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var frame wsFrame
		if decodeWSFrame(data, &frame) != nil || frame.Type == "" || frame.RequestID == "" || len(frame.RequestID) > 128 || len(frame.Data) == 0 {
			queueWSError(ctx, outbound, "invalid_frame", "Frame does not match the protocol", false, nil)
			continue
		}
		switch frame.Type {
		case "client.ping":
			if !emptyObject(frame.Data) {
				queueWSError(ctx, outbound, "invalid_frame", "client.ping data must be an empty object", false, &frame.RequestID)
				continue
			}
			queueWS(ctx, outbound, map[string]any{"type": "server.pong", "request_id": frame.RequestID, "data": map[string]any{"server_time": time.Now().UTC().Format(time.RFC3339Nano)}})
		case "client.subscribe":
			var payload struct {
				Channels []string `json:"channels"`
			}
			if decodeWSFrame(frame.Data, &payload) != nil || payload.Channels == nil || len(payload.Channels) > 100 || !uniqueChannels(payload.Channels) {
				queueWSError(ctx, outbound, "invalid_channels", "Invalid channel subscription", false, &frame.RequestID)
				continue
			}
			highWatermark, err := lockedHighWatermark(ctx, db)
			if err != nil {
				queueWSError(ctx, outbound, "storage_error", "Unable to subscribe to live events", true, &frame.RequestID)
				continue
			}
			filter.update(payload.Channels, highWatermark)
			subscriptionAck := map[string]any{"type": "server.subscribed", "request_id": frame.RequestID, "data": map[string]any{"channels": payload.Channels}}
			if replayComplete != nil {
				done := replayComplete
				go func() {
					select {
					case <-done:
						queueWS(ctx, outbound, subscriptionAck)
					case <-ctx.Done():
					}
				}()
			} else if !queueWS(ctx, outbound, subscriptionAck) {
				return
			}
			if streamCancel == nil {
				streamCtx, stopStream := context.WithCancel(ctx)
				streamCancel = stopStream
				streamDone = make(chan struct{})
				go func(done chan struct{}) {
					defer close(done)
					streamLiveEvents(streamCtx, db, outbound, filter, highWatermark)
				}(streamDone)
			}
		case "client.resume":
			var payload struct {
				After int64 `json:"after_sequence"`
			}
			if decodeWSFrame(frame.Data, &payload) != nil || payload.After < 0 {
				queueWSError(ctx, outbound, "invalid_sequence", "after_sequence must be nonnegative", false, &frame.RequestID)
				continue
			}
			cancelStream()
			streamCtx, stopStream := context.WithCancel(ctx)
			streamCancel = stopStream
			streamDone = make(chan struct{})
			replayComplete = make(chan struct{})
			go func(done chan struct{}, replayDone chan struct{}) {
				defer close(done)
				resumeEvents(streamCtx, db, outbound, frame.RequestID, payload.After, filter, replayDone)
			}(streamDone, replayComplete)
		default:
			queueWSError(ctx, outbound, "unsupported_frame", "Unsupported client frame", false, &frame.RequestID)
		}
	}
}

func resumeEvents(ctx context.Context, db *pgxpool.Pool, outbound chan<- any, requestID string, after int64, filter *subscriptionFilter, replayComplete chan struct{}) {
	defer func() {
		if replayComplete != nil {
			close(replayComplete)
		}
	}()
	through, events, oldest, more, err := captureReplayPage(ctx, db, after)
	if err != nil {
		queueWSError(ctx, outbound, "internal_error", "Unable to read event history", true, &requestID)
		return
	}
	if after > through {
		queueWSError(ctx, outbound, "invalid_sequence", "after_sequence is newer than the current high watermark", false, &requestID)
		return
	}
	if events == nil && after < oldest {
		queueWS(ctx, outbound, map[string]any{"type": "server.resync_required", "data": map[string]any{"reason": "cursor_expired", "requested_after_sequence": after, "oldest_available_sequence": oldest, "latest_sequence": through}})
		return
	}
	last := after
	for {
		for _, event := range events {
			if filter.matches(event) && !queueWS(ctx, outbound, event) {
				return
			}
			last = event.Sequence
		}
		if !more {
			break
		}
		through, events, oldest, more, err = captureReplayPageAt(ctx, db, last, &through)
		if err != nil {
			queueWSError(ctx, outbound, "internal_error", "Unable to replay event page", true, &requestID)
			return
		}
		if events == nil && last < oldest {
			queueWS(ctx, outbound, map[string]any{"type": "server.resync_required", "data": map[string]any{"reason": "cursor_expired", "requested_after_sequence": last, "oldest_available_sequence": oldest, "latest_sequence": through}})
			return
		}
	}
	last = through
	if !queueWS(ctx, outbound, map[string]any{"type": "server.resumed", "request_id": requestID, "data": map[string]any{"after_sequence": after, "through_sequence": through, "latest_sequence": through, "has_more": false}}) {
		return
	}
	close(replayComplete)
	replayComplete = nil
	poll := time.NewTicker(500 * time.Millisecond)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
			current, err := queryLatest(ctx, db)
			if err != nil {
				queueWSError(ctx, outbound, "storage_error", "Unable to read new events", true, nil)
				return
			}
			if current <= last {
				continue
			}
			events, err := queryWSEvents(ctx, db, last, current, 500)
			if err != nil {
				queueWSError(ctx, outbound, "storage_error", "Unable to read new events", true, nil)
				return
			}
			for _, event := range events {
				if filter.matches(event) && !queueWS(ctx, outbound, event) {
					return
				}
				last = event.Sequence
			}
		}
	}
}

func streamLiveEvents(ctx context.Context, db *pgxpool.Pool, outbound chan<- any, filter *subscriptionFilter, last int64) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			current, err := queryLatest(ctx, db)
			if err != nil {
				queueWSError(ctx, outbound, "storage_error", "Unable to read live events", true, nil)
				return
			}
			if current <= last {
				continue
			}
			events, err := queryWSEvents(ctx, db, last, current, 500)
			if err != nil {
				queueWSError(ctx, outbound, "storage_error", "Unable to read live events", true, nil)
				return
			}
			for _, event := range events {
				if filter.matches(event) && !queueWS(ctx, outbound, event) {
					return
				}
				last = event.Sequence
			}
		}
	}
}

func captureReplayPage(ctx context.Context, db *pgxpool.Pool, after int64) (int64, []wsEvent, int64, bool, error) {
	return captureReplayPageAt(ctx, db, after, nil)
}

func captureReplayPageAt(ctx context.Context, db *pgxpool.Pool, after int64, fixedThrough *int64) (int64, []wsEvent, int64, bool, error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return 0, nil, 0, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(73421001)`); err != nil {
		return 0, nil, 0, false, err
	}
	var current, through, expiredThrough, oldest int64
	if err := tx.QueryRow(ctx, `SELECT CASE WHEN is_called THEN last_value ELSE 0 END FROM outbox_event_sequence`).Scan(&current); err != nil {
		return 0, nil, 0, false, err
	}
	through = current
	if fixedThrough != nil {
		if *fixedThrough > current {
			return 0, nil, 0, false, errors.New("fixed replay watermark exceeds current sequence")
		}
		through = *fixedThrough
	}
	if err := tx.QueryRow(ctx, `SELECT expired_through_sequence FROM event_retention WHERE singleton=true`).Scan(&expiredThrough); err != nil {
		return 0, nil, 0, false, err
	}
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MIN(sequence),0) FROM outbox_events`).Scan(&oldest); err != nil {
		return 0, nil, 0, false, err
	}
	if after < expiredThrough {
		if err := tx.Commit(ctx); err != nil {
			return 0, nil, 0, false, err
		}
		return through, nil, oldest, false, nil
	}
	events, err := queryWSEvents(ctx, tx, after, through, 201)
	if err != nil {
		return 0, nil, 0, false, err
	}
	more := len(events) > 200
	if more {
		events = events[:200]
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, nil, 0, false, err
	}
	return through, events, oldest, more, nil
}

func lockedHighWatermark(ctx context.Context, db *pgxpool.Pool) (int64, error) {
	through, _, _, _, err := captureReplayPage(ctx, db, 0)
	return through, err
}

func queryOldest(ctx context.Context, db *pgxpool.Pool) (int64, error) {
	var sequence int64
	err := db.QueryRow(ctx, `SELECT COALESCE(MIN(sequence),0) FROM outbox_events`).Scan(&sequence)
	return sequence, err
}

func queryLatest(ctx context.Context, db *pgxpool.Pool) (int64, error) {
	var sequence int64
	err := db.QueryRow(ctx, `SELECT CASE WHEN is_called THEN last_value ELSE 0 END FROM outbox_event_sequence`).Scan(&sequence)
	return sequence, err
}

type eventQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func queryWSEvents(ctx context.Context, db eventQuerier, after, through int64, limit int) ([]wsEvent, error) {
	rows, err := db.Query(ctx, `SELECT e.id,e.type,e.version,e.occurred_at,e.sequence,e.aggregate_type,e.aggregate_id,e.data FROM outbox_events e WHERE e.sequence>$1 AND e.sequence<=$2 AND NOT (e.aggregate_type='message' AND EXISTS (SELECT 1 FROM messages m WHERE m.id=e.aggregate_id AND m.deleted_at IS NOT NULL)) ORDER BY e.sequence LIMIT $3`, after, through, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []wsEvent{}
	for rows.Next() {
		var event wsEvent
		var aggregateType string
		var aggregateID uuid.UUID
		var raw []byte
		if err := rows.Scan(&event.ID, &event.Type, &event.Version, &event.OccurredAt, &event.Sequence, &aggregateType, &aggregateID, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &event.Data); err != nil {
			return nil, errors.New("invalid event data")
		}
		event.Aggregate = map[string]any{"type": aggregateType, "id": aggregateID}
		event.OccurredAt = event.OccurredAt.UTC()
		events = append(events, event)
	}
	return events, rows.Err()
}

func decodeWSFrame(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}

func emptyObject(data json.RawMessage) bool {
	var value map[string]json.RawMessage
	return json.Unmarshal(data, &value) == nil && len(value) == 0
}

func matchesChannels(event wsEvent, channels []string) bool {
	if len(channels) == 0 {
		return true
	}
	messageData, ok := event.Data["message"].(map[string]any)
	if !ok {
		return true
	}
	channel, _ := messageData["channel"].(string)
	if channel == "" {
		return true
	}
	for _, candidate := range channels {
		if candidate == channel {
			return true
		}
	}
	return false
}

func queueWS(ctx context.Context, outbound chan<- any, frame any) bool {
	select {
	case outbound <- frame:
		return true
	case <-ctx.Done():
		return false
	}
}

func queueWSError(ctx context.Context, outbound chan<- any, code, message string, retryable bool, requestID *string) bool {
	var id any
	if requestID != nil {
		id = *requestID
	}
	return queueWS(ctx, outbound, map[string]any{"type": "server.error", "data": map[string]any{"code": code, "message": message, "retryable": retryable, "request_id": id}})
}

func writeWS(ctx context.Context, conn *websocket.Conn, frame any) error {
	encoded, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	writeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return conn.Write(writeCtx, websocket.MessageText, encoded)
}

func uniqueChannels(channels []string) bool {
	seen := map[string]bool{}
	for _, channel := range channels {
		if len(channel) < 1 || len(channel) > 64 || seen[channel] {
			return false
		}
		seen[channel] = true
	}
	return true
}
