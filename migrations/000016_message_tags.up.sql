-- Native message tags for lightweight cross-channel aggregation.

ALTER TABLE messages
  ADD COLUMN IF NOT EXISTS tags TEXT[] NOT NULL DEFAULT '{}';

CREATE INDEX IF NOT EXISTS messages_tags_gin_idx
  ON messages USING GIN (tags);
