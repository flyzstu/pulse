package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulse/pulse-server/internal/outbox"
)

var (
	ErrNotFound = errors.New("resource not found")
	ErrConflict = errors.New("resource conflict")
	ErrInvalid  = errors.New("invalid request")
	ErrExpired  = errors.New("event replay cursor expired")
)

type Service struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Service { return &Service{db: db} }

type Event struct {
	ID         uuid.UUID      `json:"id"`
	Type       string         `json:"type"`
	Version    int            `json:"version"`
	OccurredAt time.Time      `json:"occurred_at"`
	Sequence   int64          `json:"sequence"`
	Aggregate  EventAggregate `json:"aggregate"`
	Data       map[string]any `json:"data"`
}

type EventAggregate struct {
	Type string    `json:"type"`
	ID   uuid.UUID `json:"id"`
}

func (s *Service) BootstrapSession(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	hash := sha256.Sum256([]byte(token))
	_, err := s.db.Exec(ctx, `INSERT INTO sessions (token_hash, expires_at) VALUES ($1, now() + interval '365 days') ON CONFLICT (token_hash) DO NOTHING`, hash[:])
	if err != nil {
		return fmt.Errorf("bootstrap dashboard session: %w", err)
	}
	return nil
}

func (s *Service) AuthenticateSession(ctx context.Context, token string) bool {
	hash := sha256.Sum256([]byte(token))
	var exists bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sessions WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > now())`, hash[:]).Scan(&exists)
	return err == nil && exists
}

func (s *Service) Logout(ctx context.Context, token string) error {
	hash := sha256.Sum256([]byte(token))
	_, err := s.db.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE token_hash = $1 AND revoked_at IS NULL`, hash[:])
	return err
}

func (s *Service) AuthenticateSource(ctx context.Context, token string) (uuid.UUID, error) {
	hash := sha256.Sum256([]byte(token))
	var sourceID uuid.UUID
	err := s.db.QueryRow(ctx, `SELECT a.source_id FROM api_keys a JOIN sources s ON s.id = a.source_id WHERE a.key_hash = $1 AND a.revoked_at IS NULL AND s.enabled AND s.deleted_at IS NULL`, hash[:]).Scan(&sourceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	_, _ = s.db.Exec(ctx, `UPDATE sources SET last_seen_at = now() WHERE id = $1`, sourceID)
	return sourceID, nil
}

func (s *Service) InsertEvent(ctx context.Context, tx pgx.Tx, eventType, aggregateType string, aggregateID uuid.UUID, data map[string]any) (Event, error) {
	event, err := outbox.Insert(ctx, tx, eventType, aggregateType, aggregateID, data)
	if err != nil {
		return Event{}, err
	}
	return Event{ID: event.ID, Type: event.Type, Version: event.Version, OccurredAt: event.OccurredAt, Sequence: event.Sequence, Aggregate: EventAggregate{Type: event.Aggregate.Type, ID: event.Aggregate.ID}, Data: event.Data}, nil
}

func (s *Service) LatestSequence(ctx context.Context) (int64, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	sequence, err := outbox.HighWatermark(ctx, tx)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return sequence, nil
}

func (s *Service) OldestSequence(ctx context.Context) (int64, error) {
	var sequence int64
	err := s.db.QueryRow(ctx, `SELECT COALESCE(MIN(sequence), 0) FROM outbox_events`).Scan(&sequence)
	return sequence, err
}

func (s *Service) ReplayEvents(ctx context.Context, after, through int64, limit int) ([]Event, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	latest, err := outbox.HighWatermark(ctx, tx)
	if err != nil {
		return nil, err
	}
	if after < 0 || through < after || after > latest || through > latest || limit < 1 {
		return nil, ErrInvalid
	}
	var expiredThrough int64
	if err := tx.QueryRow(ctx, `SELECT expired_through_sequence FROM event_retention WHERE singleton=true`).Scan(&expiredThrough); err != nil {
		return nil, err
	}
	if after < expiredThrough {
		return nil, ErrExpired
	}
	rows, err := tx.Query(ctx, `SELECT e.id,e.type,e.version,e.occurred_at,e.sequence,e.aggregate_type,e.aggregate_id,e.data FROM outbox_events e WHERE e.sequence > $1 AND e.sequence <= $2 AND NOT (e.aggregate_type='message' AND EXISTS (SELECT 1 FROM messages m WHERE m.id=e.aggregate_id AND m.deleted_at IS NOT NULL)) ORDER BY e.sequence ASC LIMIT $3`, after, through, limit)
	if err != nil {
		return nil, err
	}
	var events []Event
	for rows.Next() {
		var event Event
		var data []byte
		if err := rows.Scan(&event.ID, &event.Type, &event.Version, &event.OccurredAt, &event.Sequence, &event.Aggregate.Type, &event.Aggregate.ID, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &event.Data); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	rowErr := rows.Err()
	rows.Close()
	if rowErr != nil {
		return nil, rowErr
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return events, nil
}

func (s *Service) WithTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
