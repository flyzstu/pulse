CREATE INDEX IF NOT EXISTS outbox_events_occurred_at_idx ON outbox_events(occurred_at);
CREATE INDEX IF NOT EXISTS idempotency_records_created_at_idx ON idempotency_records(created_at);
DROP INDEX IF EXISTS messages_search_idx;
