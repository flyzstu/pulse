-- Message replies: conversation threads under an ingested message.
-- Replies are NOT messages: they never fan out to destinations or Web Push
-- and never create inbox entries. author_kind='agent' marks channel-token
-- replies (the token label is snapshotted); 'user' marks dashboard replies.
-- An agent reply flips its parent back to unread so new activity resurfaces.

ALTER TABLE outbox_events DROP CONSTRAINT outbox_events_type_check;
ALTER TABLE outbox_events ADD CONSTRAINT outbox_events_type_check
    CHECK (type = ANY (ARRAY['message.created'::text, 'message.updated'::text, 'message.read'::text, 'message.unread'::text, 'message.starred'::text, 'message.unstarred'::text, 'message.archived'::text, 'message.restored'::text, 'message.deleted'::text, 'message.replied'::text, 'source.created'::text, 'source.updated'::text, 'source.deleted'::text, 'device.updated'::text, 'delivery.updated'::text]));

CREATE TABLE message_replies (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    message_id uuid NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    author_kind text NOT NULL CHECK (author_kind IN ('agent', 'user')),
    author_label varchar(100) NOT NULL CHECK (length(author_label) BETWEEN 1 AND 100),
    body text NOT NULL CHECK (length(body) BETWEEN 1 AND 20000),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX message_replies_thread_idx ON message_replies(message_id, created_at ASC, id ASC);
