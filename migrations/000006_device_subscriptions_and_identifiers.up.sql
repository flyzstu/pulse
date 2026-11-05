-- 1. Devices enhancements: identifier, delivery_type, delivery_config
ALTER TABLE devices
  ADD COLUMN identifier varchar(64) CHECK (identifier ~ '^[a-z0-9][a-z0-9_-]{0,63}$'),
  ADD COLUMN delivery_type varchar(32) NOT NULL DEFAULT 'webpush' CHECK (delivery_type IN ('webpush', 'bark', 'webhook', 'all')),
  ADD COLUMN delivery_config jsonb NOT NULL DEFAULT '{}'::jsonb;

-- Backfill identifier for existing devices
UPDATE devices
  SET identifier = 'device-' || substr(replace(id::text, '-', ''), 1, 8)
  WHERE identifier IS NULL;

ALTER TABLE devices
  ALTER COLUMN identifier SET NOT NULL,
  ADD CONSTRAINT uq_devices_identifier UNIQUE (identifier);

-- 2. Device Channel Subscriptions table
CREATE TABLE device_channel_subscriptions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  device_id uuid NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  channel_id uuid NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
  enabled boolean NOT NULL DEFAULT true,
  min_priority varchar(16) NOT NULL DEFAULT 'low' CHECK (min_priority IN ('low', 'normal', 'high', 'critical')),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT uq_device_channel_subscription UNIQUE (device_id, channel_id)
);

CREATE INDEX device_channel_subscriptions_device_idx ON device_channel_subscriptions(device_id);
CREATE INDEX device_channel_subscriptions_channel_idx ON device_channel_subscriptions(channel_id);

-- Backfill: existing devices subscribe to all existing channels
INSERT INTO device_channel_subscriptions (device_id, channel_id, enabled, min_priority)
SELECT d.id, c.id, true, 'low'
FROM devices d CROSS JOIN channels c
ON CONFLICT (device_id, channel_id) DO NOTHING;

-- 3. Targeted messages & delivery attempts correlation
ALTER TABLE messages
  ADD COLUMN target_devices text[];

ALTER TABLE delivery_attempts
  ADD COLUMN device_id uuid REFERENCES devices(id) ON DELETE CASCADE;

CREATE INDEX delivery_attempts_device_idx ON delivery_attempts(device_id) WHERE device_id IS NOT NULL;
