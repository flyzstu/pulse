-- Channel-as-route migration, part 1: add channel tokens/destinations,
-- push scoping, and backfill from sources/devices/device_channel_subscriptions.

CREATE TABLE channel_tokens (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    label varchar(100) NOT NULL CHECK (length(label) BETWEEN 1 AND 100),
    key_hash bytea NOT NULL UNIQUE,
    key_prefix varchar(32) NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    revoked_at timestamptz,
    legacy_source_id uuid
);
CREATE INDEX channel_tokens_channel_active_idx ON channel_tokens(channel_id) WHERE revoked_at IS NULL;

CREATE TABLE channel_destinations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    name varchar(100) NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    type text NOT NULL CHECK (type IN ('bark', 'ntfy', 'webhook')),
    enabled boolean NOT NULL DEFAULT true,
    config jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(config) = 'object'),
    min_priority varchar(16) NOT NULL DEFAULT 'low' CHECK (min_priority IN ('low', 'normal', 'high', 'critical')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX channel_destinations_channel_idx ON channel_destinations(channel_id) WHERE enabled;

CREATE TABLE channel_push_devices (
    channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    device_id uuid NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    PRIMARY KEY (channel_id, device_id)
);

ALTER TABLE channels
    ADD COLUMN push_enabled boolean NOT NULL DEFAULT true,
    ADD COLUMN push_scope text NOT NULL DEFAULT 'all' CHECK (push_scope IN ('all', 'selected'));

ALTER TABLE devices
    ADD COLUMN min_priority varchar(16) NOT NULL DEFAULT 'low' CHECK (min_priority IN ('low', 'normal', 'high', 'critical'));

ALTER TABLE messages
    ADD COLUMN token_id uuid REFERENCES channel_tokens(id),
    ADD COLUMN source_label varchar(100);

ALTER TABLE idempotency_records
    ADD COLUMN token_id uuid;

ALTER TABLE delivery_attempts
    ADD COLUMN destination_id uuid REFERENCES channel_destinations(id) ON DELETE CASCADE;

-- The channel a legacy source used most often (ties broken by channel id).
CREATE TABLE legacy_source_channel_tmp AS
SELECT source_id, channel_id, row_number() OVER (PARTITION BY source_id ORDER BY n DESC, channel_id) AS rn
FROM (
    SELECT source_id, channel_id, count(*) AS n
    FROM messages
    GROUP BY source_id, channel_id
) ranked;

-- Copy every API key into a channel token; channel = most-used legacy channel.
INSERT INTO channel_tokens (channel_id, label, key_hash, key_prefix, created_at, last_used_at, revoked_at, legacy_source_id)
SELECT COALESCE(l.channel_id, (SELECT id FROM channels WHERE slug = 'general')),
       s.name, a.key_hash, a.key_prefix, a.created_at, s.last_seen_at, a.revoked_at, s.id
FROM api_keys a
JOIN sources s ON s.id = a.source_id
LEFT JOIN legacy_source_channel_tmp l ON l.source_id = s.id AND l.rn = 1;

-- Sources without any API key still need a token so message history keeps its FK.
INSERT INTO channel_tokens (channel_id, label, key_hash, key_prefix, created_at, legacy_source_id)
SELECT COALESCE(l.channel_id, (SELECT id FROM channels WHERE slug = 'general')),
       s.name, digest('legacy:' || s.id::text, 'sha256'), 'legacy', s.created_at, s.id
FROM sources s
LEFT JOIN legacy_source_channel_tmp l ON l.source_id = s.id AND l.rn = 1
WHERE NOT EXISTS (SELECT 1 FROM channel_tokens t WHERE t.legacy_source_id = s.id);

UPDATE messages m SET source_label = s.name FROM sources s WHERE s.id = m.source_id;

UPDATE messages m SET token_id = t.id
FROM (
    SELECT DISTINCT ON (legacy_source_id) legacy_source_id, id
    FROM channel_tokens
    WHERE legacy_source_id IS NOT NULL
    ORDER BY legacy_source_id, created_at, id
) t
WHERE t.legacy_source_id = m.source_id AND m.token_id IS NULL;

UPDATE idempotency_records r SET token_id = m.token_id
FROM messages m
WHERE m.id = r.message_id AND r.token_id IS NULL;

UPDATE idempotency_records r SET token_id = t.id
FROM (
    SELECT DISTINCT ON (legacy_source_id) legacy_source_id, id
    FROM channel_tokens
    WHERE legacy_source_id IS NOT NULL
    ORDER BY legacy_source_id, created_at, id
) t
WHERE r.token_id IS NULL AND t.legacy_source_id = r.source_id;

ALTER TABLE idempotency_records DROP CONSTRAINT idempotency_records_pkey;
ALTER TABLE idempotency_records ALTER COLUMN token_id SET NOT NULL;
ALTER TABLE idempotency_records ADD CONSTRAINT idempotency_records_pkey PRIMARY KEY (token_id, idempotency_key);

-- Device delivery configs become channel destinations. "all" expands to the
-- three endpoint types. min_priority falls back to low so nothing is suppressed.
INSERT INTO channel_destinations (channel_id, name, type, config, enabled, min_priority)
SELECT DISTINCT ON (s.channel_id, t.type, d.delivery_config::text)
       s.channel_id,
       left(d.name || ' · ' || t.type, 100),
       t.type,
       d.delivery_config,
       true,
       'low'
FROM devices d
JOIN device_channel_subscriptions s ON s.device_id = d.id AND s.enabled
CROSS JOIN LATERAL unnest(
    CASE
        WHEN 'all' = ANY(string_to_array(replace(d.delivery_type, ' ', ''), ','))
            THEN ARRAY['bark', 'ntfy', 'webhook']
        ELSE string_to_array(replace(d.delivery_type, ' ', ''), ',')
    END
) AS t(type)
WHERE t.type IN ('bark', 'ntfy', 'webhook')
  AND (
      (t.type = 'bark' AND (d.delivery_config ? 'bark_key' OR d.delivery_config ? 'device_key'))
      OR (t.type = 'ntfy' AND d.delivery_config ? 'topic')
      OR (t.type = 'webhook' AND (d.delivery_config ? 'webhook_url' OR d.delivery_config ? 'url'))
  )
ORDER BY s.channel_id, t.type, d.delivery_config::text, d.created_at;

-- Per-device channel subscriptions become a Web Push allowlist only for
-- channels that were not universally subscribed.
UPDATE channels c SET push_scope = 'selected'
WHERE EXISTS (
    SELECT 1
    FROM devices d
    WHERE d.enabled AND d.revoked_at IS NULL
      AND NOT EXISTS (
          SELECT 1 FROM device_channel_subscriptions s
          WHERE s.channel_id = c.id AND s.device_id = d.id AND s.enabled
      )
);

INSERT INTO channel_push_devices (channel_id, device_id)
SELECT s.channel_id, s.device_id
FROM device_channel_subscriptions s
JOIN devices d ON d.id = s.device_id AND d.enabled AND d.revoked_at IS NULL
JOIN channels c ON c.id = s.channel_id AND c.push_scope = 'selected'
WHERE s.enabled
ON CONFLICT DO NOTHING;

-- The old global push switch becomes the per-channel default.
UPDATE channels
SET push_enabled = COALESCE((SELECT push_enabled FROM user_settings WHERE singleton = true), true);

DROP TABLE legacy_source_channel_tmp;
ALTER TABLE channel_tokens DROP COLUMN legacy_source_id;
