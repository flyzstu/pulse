DROP INDEX IF EXISTS messages_tags_gin_idx;

ALTER TABLE messages
  DROP COLUMN IF EXISTS tags;
