DROP INDEX IF EXISTS delivery_attempts_device_idx;
ALTER TABLE delivery_attempts DROP COLUMN IF EXISTS device_id;
ALTER TABLE messages DROP COLUMN IF EXISTS target_devices;

DROP TABLE IF EXISTS device_channel_subscriptions;

ALTER TABLE devices
  DROP CONSTRAINT IF EXISTS uq_devices_identifier,
  DROP COLUMN IF EXISTS delivery_config,
  DROP COLUMN IF EXISTS delivery_type,
  DROP COLUMN IF EXISTS identifier;
