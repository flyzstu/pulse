DROP INDEX IF EXISTS devices_fcm_active_idx;

ALTER TABLE devices
  DROP COLUMN IF EXISTS fcm_token,
  DROP COLUMN IF EXISTS fcm_token_updated_at,
  DROP COLUMN IF EXISTS fcm_disabled_at;
