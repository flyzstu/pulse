-- Per-token default tags automatically attached to messages created with that token.

ALTER TABLE channel_tokens
  ADD COLUMN IF NOT EXISTS default_tags TEXT[] NOT NULL DEFAULT '{}';
