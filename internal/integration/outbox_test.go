package integration

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pulse/pulse-server/internal/outbox"
	"github.com/pulse/pulse-server/internal/worker"
)

func TestOutboxSequenceLockOrdersConcurrentCommitters(t *testing.T) {
	pool := openTestDB(t)
	firstTx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	first, err := outbox.Insert(context.Background(), firstTx, "source.created", "source", uuid.New(), map[string]any{"order": 1})
	if err != nil {
		_ = firstTx.Rollback(context.Background())
		t.Fatal(err)
	}
	type result struct {
		tx    pgx.Tx
		event outbox.Event
		err   error
	}
	started := make(chan struct{})
	inserted := make(chan result, 1)
	go func() {
		tx, err := pool.Begin(context.Background())
		if err != nil {
			inserted <- result{err: err}
			return
		}
		close(started)
		event, err := outbox.Insert(context.Background(), tx, "source.updated", "source", uuid.New(), map[string]any{"order": 2})
		inserted <- result{tx: tx, event: event, err: err}
	}()
	<-started
	select {
	case next := <-inserted:
		if next.tx != nil {
			_ = next.tx.Rollback(context.Background())
		}
		_ = firstTx.Rollback(context.Background())
		t.Fatalf("second event acquired sequence lock before first transaction committed: %v", next.err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := firstTx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	second := <-inserted
	if second.err != nil {
		t.Fatal(second.err)
	}
	defer second.tx.Rollback(context.Background())
	if second.event.Sequence <= first.Sequence {
		t.Fatalf("second sequence=%d, first=%d", second.event.Sequence, first.Sequence)
	}
	if err := second.tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestOutboxInsertRollsBackWithBusinessTransaction(t *testing.T) {
	pool := openTestDB(t)
	aggregateID := uuid.New()
	tx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	event, err := outbox.Insert(context.Background(), tx, "source.created", "source", aggregateID, map[string]any{"id": aggregateID})
	if err != nil {
		_ = tx.Rollback(context.Background())
		t.Fatal(err)
	}
	if err := tx.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox_events WHERE id=$1`, event.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("rolled-back outbox event persisted: count=%d", count)
	}
}

func TestOutboxWorkerProcessesPreviouslyCommittedEvent(t *testing.T) {
	pool := openTestDB(t)
	tx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	aggregateID := uuid.New()
	event, err := outbox.Insert(context.Background(), tx, "source.created", "source", aggregateID, map[string]any{"id": aggregateID})
	if err != nil {
		_ = tx.Rollback(context.Background())
		t.Fatal(err)
	}
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	listener, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Release()
	if _, err := listener.Exec(context.Background(), `LISTEN pulse_outbox`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	w := worker.New(pool, slog.New(slog.NewTextHandler(io.Discard, nil)), "", "", "mailto:test@example.com", "")
	go func() { defer close(done); w.Run(ctx) }()
	waitCtx, stopWait := context.WithTimeout(context.Background(), 10*time.Second)
	defer stopWait()
	seen := false
	for !seen {
		notification, err := listener.Conn().WaitForNotification(waitCtx)
		if err != nil {
			cancel()
			<-done
			t.Fatalf("wait for outbox notification: %v", err)
		}
		seen = notification.Payload == event.ID.String()
	}
	cancel()
	<-done
	var published bool
	if err := pool.QueryRow(context.Background(), `SELECT published_at IS NOT NULL FROM outbox_events WHERE id=$1`, event.ID).Scan(&published); err != nil {
		t.Fatal(err)
	}
	if !published {
		t.Fatal("worker notification committed without durable published state")
	}
	var persisted int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox_events WHERE id=$1`, event.ID).Scan(&persisted); err != nil {
		t.Fatal(err)
	}
	if persisted != 1 {
		t.Fatalf("durable event count=%d, want 1", persisted)
	}
}
