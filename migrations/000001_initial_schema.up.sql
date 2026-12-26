CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE sources (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name varchar(100) NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    type text NOT NULL CHECK (type IN ('http', 'websocket', 'agent', 'system')),
    description varchar(500),
    enabled boolean NOT NULL DEFAULT true,
    last_seen_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz
);

CREATE TABLE api_keys (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id uuid NOT NULL REFERENCES sources(id),
    key_hash bytea NOT NULL UNIQUE,
    key_prefix varchar(32) NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    revoked_at timestamptz
);
CREATE INDEX api_keys_source_active_idx ON api_keys(source_id) WHERE revoked_at IS NULL;

CREATE TABLE channels (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    slug varchar(64) NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9_-]{0,63}$'),
    name varchar(100) NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    description varchar(500),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO channels (slug, name) VALUES ('general', 'General');

CREATE TABLE messages (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id uuid NOT NULL REFERENCES sources(id),
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE RESTRICT,
    title varchar(200) NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
    body text CHECK (body IS NULL OR length(body) <= 20000),
    priority text NOT NULL DEFAULT 'normal' CHECK (priority IN ('low', 'normal', 'high', 'critical')),
    status text NOT NULL DEFAULT 'unread' CHECK (status IN ('unread', 'read', 'archived')),
    starred boolean NOT NULL DEFAULT false,
    dedup_key varchar(256),
    payload jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(payload) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    read_at timestamptz,
    archived_at timestamptz,
    deleted_at timestamptz
);
CREATE INDEX messages_cursor_idx ON messages(created_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX messages_status_cursor_idx ON messages(status, created_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX messages_channel_cursor_idx ON messages(channel_id, created_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX messages_source_cursor_idx ON messages(source_id, created_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX messages_priority_cursor_idx ON messages(priority, created_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX messages_starred_cursor_idx ON messages(starred, created_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX messages_search_idx ON messages USING gin (to_tsvector('simple', coalesce(title, '') || ' ' || coalesce(body, ''))) WHERE deleted_at IS NULL;

CREATE TABLE idempotency_records (
    source_id uuid NOT NULL REFERENCES sources(id),
    idempotency_key varchar(128) NOT NULL CHECK (length(idempotency_key) BETWEEN 8 AND 128),
    request_hash bytea NOT NULL,
    message_id uuid NOT NULL REFERENCES messages(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (source_id, idempotency_key)
);
CREATE INDEX idempotency_message_idx ON idempotency_records(message_id);

CREATE TABLE devices (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    installation_id varchar(128) NOT NULL UNIQUE CHECK (length(installation_id) BETWEEN 8 AND 128),
    name varchar(100) NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    platform text NOT NULL CHECK (platform IN ('web', 'ios_pwa', 'android_pwa', 'desktop_pwa', 'unknown')),
    user_agent varchar(500),
    enabled boolean NOT NULL DEFAULT true,
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    revoked_at timestamptz
);

CREATE TABLE push_subscriptions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id uuid NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    endpoint text NOT NULL UNIQUE,
    p256dh text NOT NULL,
    auth text NOT NULL,
    expiration_time bigint,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    disabled_at timestamptz
);
CREATE INDEX push_subscriptions_device_idx ON push_subscriptions(device_id) WHERE disabled_at IS NULL;
CREATE INDEX push_subscriptions_expiration_idx ON push_subscriptions(expiration_time) WHERE expiration_time IS NOT NULL;

CREATE SEQUENCE outbox_event_sequence AS bigint;
CREATE TABLE outbox_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    sequence bigint NOT NULL UNIQUE DEFAULT nextval('outbox_event_sequence'),
    type text NOT NULL CHECK (type IN ('message.created', 'message.updated', 'message.read', 'message.unread', 'message.starred', 'message.unstarred', 'message.archived', 'message.restored', 'message.deleted', 'source.created', 'source.updated', 'source.deleted', 'device.updated', 'delivery.updated')),
    version integer NOT NULL DEFAULT 1 CHECK (version >= 1),
    occurred_at timestamptz NOT NULL DEFAULT now(),
    aggregate_type text NOT NULL,
    aggregate_id uuid NOT NULL,
    data jsonb NOT NULL CHECK (jsonb_typeof(data) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    attempts integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    claimed_until timestamptz,
    published_at timestamptz,
    last_error text
);
CREATE INDEX outbox_events_sequence_idx ON outbox_events(sequence);
CREATE INDEX outbox_events_pending_idx ON outbox_events(next_attempt_at, sequence) WHERE published_at IS NULL;

CREATE TABLE delivery_attempts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    message_id uuid REFERENCES messages(id) ON DELETE SET NULL,
    subscription_id uuid REFERENCES push_subscriptions(id) ON DELETE SET NULL,
    status text NOT NULL CHECK (status IN ('pending', 'sent', 'failed', 'expired')),
    attempt_number integer NOT NULL DEFAULT 0 CHECK (attempt_number >= 0),
    response_status integer,
    error text,
    created_at timestamptz NOT NULL DEFAULT now(),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz
);
CREATE INDEX delivery_attempts_pending_idx ON delivery_attempts(next_attempt_at) WHERE status = 'pending';

CREATE TABLE user_settings (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    theme text NOT NULL DEFAULT 'system' CHECK (theme IN ('system', 'light', 'dark')),
    default_channel_id uuid NOT NULL REFERENCES channels(id),
    push_enabled boolean NOT NULL DEFAULT true,
    quiet_hours jsonb CHECK (quiet_hours IS NULL OR jsonb_typeof(quiet_hours) = 'object'),
    updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO user_settings (singleton, default_channel_id)
SELECT true, id FROM channels WHERE slug = 'general';

CREATE TABLE sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash bytea NOT NULL UNIQUE,
    csrf_token_hash bytea,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    last_seen_at timestamptz
);
CREATE INDEX sessions_active_idx ON sessions(expires_at) WHERE revoked_at IS NULL;

CREATE TABLE ws_tickets (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash bytea NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz
);
CREATE INDEX ws_tickets_expiry_idx ON ws_tickets(expires_at);
