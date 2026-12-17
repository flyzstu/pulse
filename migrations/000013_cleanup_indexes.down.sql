CREATE INDEX IF NOT EXISTS messages_search_idx ON messages USING gin (to_tsvector('simple', coalesce(title, '') || ' ' || coalesce(body, ''))) WHERE deleted_at IS NULL;
DROP INDEX IF EXISTS idempotency_records_created_at_idx;
DROP INDEX IF EXISTS outbox_events_occurred_at_idx;
