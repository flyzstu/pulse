package outbox

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const sequenceLockID int64 = 73421001

type Event struct {
	ID         uuid.UUID      `json:"id"`
	Type       string         `json:"type"`
	Version    int            `json:"version"`
	OccurredAt time.Time      `json:"occurred_at"`
	Sequence   int64          `json:"sequence"`
	Aggregate  Aggregate      `json:"aggregate"`
	Data       map[string]any `json:"data"`
}

type Aggregate struct {
	Type string    `json:"type"`
	ID   uuid.UUID `json:"id"`
}

func Insert(ctx context.Context, tx pgx.Tx, eventType, aggregateType string, aggregateID uuid.UUID, data map[string]any) (Event, error) {
	if data == nil {
		data = map[string]any{}
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		return Event{}, fmt.Errorf("encode event data: %w", err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, sequenceLockID); err != nil {
		return Event{}, fmt.Errorf("lock global event sequence: %w", err)
	}
	event := Event{ID: uuid.New(), Type: eventType, Version: 1, Aggregate: Aggregate{Type: aggregateType, ID: aggregateID}, Data: data}
	if err := tx.QueryRow(ctx, `INSERT INTO outbox_events(id,type,aggregate_type,aggregate_id,data) VALUES($1,$2,$3,$4,$5) RETURNING sequence,occurred_at`, event.ID, eventType, aggregateType, aggregateID, encoded).Scan(&event.Sequence, &event.OccurredAt); err != nil {
		return Event{}, fmt.Errorf("insert outbox event: %w", err)
	}
	return event, nil
}

func HighWatermark(ctx context.Context, tx pgx.Tx) (int64, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, sequenceLockID); err != nil {
		return 0, fmt.Errorf("lock global event sequence: %w", err)
	}
	var sequence int64
	if err := tx.QueryRow(ctx, `SELECT CASE WHEN is_called THEN last_value ELSE 0 END FROM outbox_event_sequence`).Scan(&sequence); err != nil {
		return 0, fmt.Errorf("read global event sequence: %w", err)
	}
	return sequence, nil
}
