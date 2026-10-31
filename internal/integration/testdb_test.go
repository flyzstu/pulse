package integration

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulse/pulse-server/internal/database"
)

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

func createSourceFixture(t *testing.T, pool *pgxpool.Pool) (sourceID, apiKey string) {
	t.Helper()
	apiKey = fmt.Sprintf("test_%d_%d", time.Now().UnixNano(), os.Getpid())
	hash := sha256.Sum256([]byte(apiKey))
	err := pool.QueryRow(context.Background(), `INSERT INTO sources(name,type) VALUES($1,'agent') RETURNING id::text`, fmt.Sprintf("integration-%d", time.Now().UnixNano())).Scan(&sourceID)
	if err != nil {
		t.Fatalf("create test source: %v", err)
	}
	prefix := apiKey
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	if _, err := pool.Exec(context.Background(), `INSERT INTO api_keys(source_id,key_hash,key_prefix) VALUES($1,$2,$3)`, sourceID, hash[:], prefix); err != nil {
		t.Fatalf("create source key: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = pool.Exec(ctx, `DELETE FROM idempotency_records WHERE source_id=$1`, sourceID)
		_, _ = pool.Exec(ctx, `DELETE FROM outbox_events WHERE aggregate_id IN (SELECT id FROM messages WHERE source_id=$1)`, sourceID)
		_, _ = pool.Exec(ctx, `DELETE FROM delivery_attempts WHERE message_id IN (SELECT id FROM messages WHERE source_id=$1)`, sourceID)
		_, _ = pool.Exec(ctx, `DELETE FROM messages WHERE source_id=$1`, sourceID)
		_, _ = pool.Exec(ctx, `DELETE FROM api_keys WHERE source_id=$1`, sourceID)
		_, _ = pool.Exec(ctx, `DELETE FROM outbox_events WHERE aggregate_id=$1`, sourceID)
		_, _ = pool.Exec(ctx, `DELETE FROM sources WHERE id=$1`, sourceID)
	})
	return sourceID, apiKey
}
