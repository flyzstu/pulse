-- Channel-as-route migration, part 2: drop the legacy routing columns.

DELETE FROM delivery_attempts a
USING delivery_attempts b
WHERE a.id > b.id
  AND a.message_id = b.message_id
  AND a.destination_id IS NOT NULL
  AND a.destination_id = b.destination_id;

DELETE FROM delivery_attempts a
USING delivery_attempts b
WHERE a.id > b.id
  AND a.message_id = b.message_id
  AND a.subscription_id IS NOT NULL
  AND a.subscription_id = b.subscription_id;

ALTER TABLE delivery_attempts DROP COLUMN IF EXISTS target_id;
ALTER TABLE delivery_attempts DROP COLUMN IF EXISTS device_id;
DROP TABLE IF EXISTS delivery_targets;

ALTER TABLE messages ALTER COLUMN token_id SET NOT NULL;
ALTER TABLE messages ALTER COLUMN source_label SET NOT NULL;
ALTER TABLE messages DROP COLUMN IF EXISTS source_id;
ALTER TABLE messages DROP COLUMN IF EXISTS target_devices;

ALTER TABLE idempotency_records
    ADD CONSTRAINT idempotency_records_token_id_fkey
    FOREIGN KEY (token_id) REFERENCES channel_tokens(id) ON DELETE CASCADE;
ALTER TABLE idempotency_records DROP COLUMN IF EXISTS source_id;

DROP TABLE IF EXISTS device_channel_subscriptions;
ALTER TABLE devices DROP COLUMN IF EXISTS delivery_type;
ALTER TABLE devices DROP COLUMN IF EXISTS delivery_config;
ALTER TABLE user_settings DROP COLUMN IF EXISTS push_enabled;

DROP TABLE IF EXISTS api_keys;
DROP TABLE IF EXISTS sources;

CREATE UNIQUE INDEX delivery_attempts_msg_dest_uniq
    ON delivery_attempts(message_id, destination_id) WHERE destination_id IS NOT NULL;
CREATE UNIQUE INDEX delivery_attempts_msg_sub_uniq
    ON delivery_attempts(message_id, subscription_id) WHERE subscription_id IS NOT NULL;
