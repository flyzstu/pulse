-- Reverse 000014: drop the FCM device delivery path again.
--
-- Native platform rows cannot satisfy the original 000001 platform whitelist,
-- so they are remapped to their closest PWA equivalent instead of failing the
-- constraint re-add (token columns are dropped with the rest regardless).
ALTER TABLE delivery_attempts DROP CONSTRAINT IF EXISTS delivery_attempts_single_target;
DROP INDEX IF EXISTS delivery_attempts_device_idx;
ALTER TABLE delivery_attempts DROP COLUMN IF EXISTS device_id;

UPDATE devices SET platform = 'android_pwa' WHERE platform = 'android';
UPDATE devices SET platform = 'ios_pwa' WHERE platform = 'ios';

ALTER TABLE devices DROP CONSTRAINT IF EXISTS devices_platform_check;
ALTER TABLE devices ADD CONSTRAINT devices_platform_check
  CHECK (platform IN ('web', 'ios_pwa', 'android_pwa', 'desktop_pwa', 'unknown'));

DROP INDEX IF EXISTS devices_fcm_active_idx;
ALTER TABLE devices
  DROP COLUMN IF EXISTS fcm_token,
  DROP COLUMN IF EXISTS fcm_token_updated_at,
  DROP COLUMN IF EXISTS fcm_disabled_at;
