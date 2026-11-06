ALTER TABLE idempotency_records
  DROP CONSTRAINT IF EXISTS idempotency_records_message_id_fkey,
  ADD CONSTRAINT idempotency_records_message_id_fkey
    FOREIGN KEY (message_id)
    REFERENCES messages(id)
    ON DELETE RESTRICT;

ALTER TABLE messages
  DROP CONSTRAINT IF EXISTS messages_channel_id_fkey,
  ADD CONSTRAINT messages_channel_id_fkey
    FOREIGN KEY (channel_id)
    REFERENCES channels(id)
    ON DELETE RESTRICT;
