package httpapi

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// enqueueDeliveryAttempts fans a message out to every configured channel
// destination plus the Web Push subscriptions selected by the channel scope.
// FCM device fan-out only runs when the server has FCM configured, so an
// unconfigured deployment keeps its existing channels completely untouched.
func enqueueDeliveryAttempts(ctx context.Context, tx pgx.Tx, channelID, messageID uuid.UUID, priority string, tags []string, fcmEnabled bool) error {
	if tags == nil {
		tags = []string{}
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO delivery_attempts(message_id, subscription_id, status)
		 SELECT $1, p.id, 'pending'
		 FROM push_subscriptions p
		 JOIN devices d ON d.id = p.device_id
		 JOIN channels c ON c.id = $2
		 WHERE c.push_enabled
		   AND d.enabled AND d.revoked_at IS NULL
		   AND NOT (d.muted_tags && $4::text[])
		   AND (c.push_scope = 'all' OR EXISTS (
		       SELECT 1 FROM channel_push_devices cpd
		       WHERE cpd.channel_id = c.id AND cpd.device_id = d.id
		   ))
		   AND array_position(ARRAY['low','normal','high','critical']::varchar[], $3::varchar)
		       >= array_position(ARRAY['low','normal','high','critical']::varchar[], d.min_priority)
		   AND p.disabled_at IS NULL
		   AND (p.expiration_time IS NULL OR p.expiration_time > (extract(epoch FROM now())*1000)::bigint)`,
		messageID, channelID, priority, tags)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO delivery_attempts(message_id, destination_id, status)
		 SELECT $1, t.id, 'pending'
		 FROM channel_destinations t
		 WHERE t.channel_id = $2 AND t.enabled
		   AND array_position(ARRAY['low','normal','high','critical']::varchar[], $3::varchar)
		       >= array_position(ARRAY['low','normal','high','critical']::varchar[], t.min_priority)`,
		messageID, channelID, priority); err != nil {
		return err
	}
	if !fcmEnabled {
		return nil
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO delivery_attempts(message_id, device_id, status)
		 SELECT $1, d.id, 'pending'
		 FROM devices d
		 JOIN channels c ON c.id = $2
		 WHERE d.fcm_token IS NOT NULL AND d.fcm_disabled_at IS NULL
		   AND d.enabled AND d.revoked_at IS NULL
		   AND NOT (d.muted_tags && $4::text[])
		   AND c.push_enabled
		   AND (c.push_scope = 'all' OR EXISTS (
		       SELECT 1 FROM channel_push_devices cpd
		       WHERE cpd.channel_id = c.id AND cpd.device_id = d.id
		   ))
		   AND array_position(ARRAY['low','normal','high','critical']::varchar[], $3::varchar)
		       >= array_position(ARRAY['low','normal','high','critical']::varchar[], d.min_priority)`,
		messageID, channelID, priority, tags)
	return err
}
