-- Device-level muted tags: skip Web Push / FCM fan-out when message tags overlap.

ALTER TABLE devices
  ADD COLUMN IF NOT EXISTS muted_tags TEXT[] NOT NULL DEFAULT '{}';
