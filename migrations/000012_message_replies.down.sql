DROP TABLE IF EXISTS message_replies;
ALTER TABLE outbox_events DROP CONSTRAINT outbox_events_type_check;
ALTER TABLE outbox_events ADD CONSTRAINT outbox_events_type_check
    CHECK (type = ANY (ARRAY['message.created'::text, 'message.updated'::text, 'message.read'::text, 'message.unread'::text, 'message.starred'::text, 'message.unstarred'::text, 'message.archived'::text, 'message.restored'::text, 'message.deleted'::text, 'source.created'::text, 'source.updated'::text, 'source.deleted'::text, 'device.updated'::text, 'delivery.updated'::text]));
