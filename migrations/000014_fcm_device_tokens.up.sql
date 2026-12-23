-- Optional FCM (HTTP v1) delivery: keep the registration token on the device
-- row. Deliveries reuse the existing delivery_attempts.device_id path and the
-- worker's retry/expiry handling (token invalidation clears fcm_token).
ALTER TABLE devices
  ADD COLUMN fcm_token text,
  ADD COLUMN fcm_token_updated_at timestamptz,
  ADD COLUMN fcm_disabled_at timestamptz;

-- Partial index: only devices that can actually receive FCM deliveries.
CREATE INDEX devices_fcm_active_idx ON devices(id) WHERE fcm_token IS NOT NULL;
