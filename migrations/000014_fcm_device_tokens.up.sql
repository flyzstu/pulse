-- P4 FCM (HTTP v1) delivery.
--
-- 000010 dropped delivery_attempts.device_id (legacy routing cleanup) while the
-- FCM device delivery path needs it back: re-add the column, its FK and index,
-- restore the devices.platform whitelist for native app platforms, and enforce
-- target mutual exclusion across subscription/destination/device.

-- 1. Device FCM token state.
ALTER TABLE devices
  ADD COLUMN fcm_token text,
  ADD COLUMN fcm_token_updated_at timestamptz,
  ADD COLUMN fcm_disabled_at timestamptz;

-- Partial index: only devices that can actually receive FCM deliveries.
CREATE INDEX devices_fcm_active_idx ON devices(id) WHERE fcm_token IS NOT NULL;

-- 2. devices.platform was CHECKed against the PWA-only list in 000001; the
-- API registration whitelist also accepts native 'android'/'ios' now.
ALTER TABLE devices DROP CONSTRAINT IF EXISTS devices_platform_check;
ALTER TABLE devices ADD CONSTRAINT devices_platform_check
  CHECK (platform IN ('web', 'ios_pwa', 'android_pwa', 'desktop_pwa', 'android', 'ios', 'unknown'));

-- 3. Restore the device delivery target dropped by 000010 (worker claim/scan
-- selects d.device_id / dm.fcm_token). CASCADE matches 000006: deleting a
-- device removes its attempts instead of stranding them.
ALTER TABLE delivery_attempts
  ADD COLUMN device_id uuid REFERENCES devices(id) ON DELETE CASCADE;
CREATE INDEX delivery_attempts_device_idx ON delivery_attempts(device_id) WHERE device_id IS NOT NULL;

-- 4. Target mutual exclusion: a delivery attempt may target at most one of
-- subscription / destination / device (<=1 keeps pre-existing zero-target
-- rows from failing the migration while forbidding multi-target rows).
ALTER TABLE delivery_attempts ADD CONSTRAINT delivery_attempts_single_target
  CHECK (num_nonnulls(subscription_id, destination_id, device_id) <= 1);
