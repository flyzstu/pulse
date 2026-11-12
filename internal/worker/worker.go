package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulse/pulse-server/internal/outbox"
	"github.com/pulse/pulse-server/internal/push"
	"github.com/pulse/pulse-server/internal/security"
)

const maxDeliveryAttempts = 10

type Worker struct {
	db                *pgxpool.Pool
	logger            *slog.Logger
	poll              time.Duration
	vapidPublic       string
	vapidPrivate      string
	vapidSubject      string
	dataEncryptionKey string
	pushSender        func(ctx context.Context, endpoint, p256dh, auth, payload, subject, publicKey, privateKey string) error
}

type delivery struct {
	ID                uuid.UUID
	MessageID         *uuid.UUID
	SubscriptionID    *uuid.UUID
	DestinationID     *uuid.UUID
	Endpoint          string
	P256DH            string
	Auth              string
	DestinationType   string
	DestinationConfig []byte
	Title             string
	Body              *string
	Priority          string
	ChannelSlug       string
	MessagePayload    map[string]any
	Payload           []byte
}

type pushMessage struct {
	ID       uuid.UUID
	Title    string
	Body     *string
	Priority string
	Channel  string
}

func marshalPushPayload(message pushMessage) ([]byte, error) {
	body := ""
	if message.Body != nil {
		body = *message.Body
		runes := []rune(body)
		if len(runes) > 500 {
			body = string(runes[:500]) + "…"
		}
	}
	return json.Marshal(map[string]any{
		"message_id": message.ID.String(),
		"title":      message.Title,
		"body":       body,
		"priority":   message.Priority,
		"channel":    message.Channel,
	})
}

func New(db *pgxpool.Pool, logger *slog.Logger, vapidPublic, vapidPrivate, vapidSubject, dataEncryptionKey string) *Worker {
	return &Worker{db: db, logger: logger, poll: time.Second, vapidPublic: vapidPublic, vapidPrivate: vapidPrivate, vapidSubject: vapidSubject, dataEncryptionKey: dataEncryptionKey}
}

func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.poll)
	defer ticker.Stop()
	for {
		if err := w.processOutbox(ctx); err != nil && ctx.Err() == nil {
			w.logger.ErrorContext(ctx, "outbox worker batch failed", "error", err)
		}
		if err := w.processDeliveries(ctx); err != nil && ctx.Err() == nil {
			w.logger.ErrorContext(ctx, "push delivery batch failed", "error", err)
		}
		if err := w.cleanupExpiredSubscriptions(ctx); err != nil && ctx.Err() == nil {
			w.logger.ErrorContext(ctx, "subscription cleanup failed", "error", err)
		}
		if err := w.cleanupExpiredSessions(ctx); err != nil && ctx.Err() == nil {
			w.logger.ErrorContext(ctx, "session cleanup failed", "error", err)
		}
		if err := w.cleanupExpiredEvents(ctx); err != nil && ctx.Err() == nil {
			w.logger.ErrorContext(ctx, "event retention cleanup failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (w *Worker) ProcessDeliveriesOnce(ctx context.Context) error {
	return w.processDeliveries(ctx)
}

func (w *Worker) ProcessOutboxOnce(ctx context.Context) error {
	return w.processOutbox(ctx)
}
func (w *Worker) SetPushSender(fn func(ctx context.Context, endpoint, p256dh, auth, payload, subject, publicKey, privateKey string) error) {
	w.pushSender = fn
}

func (w *Worker) processOutbox(ctx context.Context) error {
	tx, err := w.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `SELECT id,sequence FROM outbox_events WHERE published_at IS NULL AND next_attempt_at<=now() AND (claimed_until IS NULL OR claimed_until<now()) ORDER BY sequence LIMIT 100 FOR UPDATE SKIP LOCKED`)
	if err != nil {
		return err
	}
	type event struct {
		id       uuid.UUID
		sequence int64
	}
	batch := make([]event, 0, 100)
	for rows.Next() {
		var e event
		if err := rows.Scan(&e.id, &e.sequence); err != nil {
			rows.Close()
			return err
		}
		batch = append(batch, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, e := range batch {
		if _, err := tx.Exec(ctx, `SELECT pg_notify('pulse_outbox', $1)`, e.id.String()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE outbox_events SET published_at=now(),claimed_until=NULL,last_error=NULL WHERE id=$1`, e.id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (w *Worker) processDeliveries(ctx context.Context) error {
	batch, err := w.claimDeliveries(ctx, 100)
	if err != nil {
		return err
	}
	for _, item := range batch {
		var resultErr error
		status := 0
		bodyStr := ""
		if item.Body != nil {
			bodyStr = *item.Body
		}

		switch {
		case item.SubscriptionID != nil:
			if w.vapidPublic == "" || w.vapidPrivate == "" {
				resultErr = errors.New("VAPID keys are not configured")
				break
			}
			p256dh, decryptErr := security.Decrypt(w.dataEncryptionKey, item.P256DH)
			if decryptErr != nil {
				resultErr = errors.New("unable to decrypt push subscription")
				break
			}
			auth, decryptErr := security.Decrypt(w.dataEncryptionKey, item.Auth)
			if decryptErr != nil {
				resultErr = errors.New("unable to decrypt push subscription")
				break
			}
			sendFn := w.pushSender
			if sendFn == nil {
				sendFn = push.Send
			}
			resultErr = sendFn(ctx, item.Endpoint, p256dh, auth, string(item.Payload), w.vapidSubject, w.vapidPublic, w.vapidPrivate)
			if resultErr == nil {
				status = 201
			}
		case item.DestinationID != nil:
			clickURL := ""
			if item.MessageID != nil {
				clickURL = "https://pulse.fly97.fun:8443/inbox/" + item.MessageID.String()
			}
			switch item.DestinationType {
			case "bark":
				resultErr = push.SendBark(ctx, item.DestinationConfig, item.Title, bodyStr, item.Priority, item.ChannelSlug, clickURL, item.MessagePayload)
			case "ntfy":
				resultErr = push.SendNtfy(ctx, item.DestinationConfig, item.Title, bodyStr, item.Priority, item.ChannelSlug, clickURL, item.MessagePayload)
			case "webhook":
				resultErr = push.SendWebhook(ctx, item.DestinationConfig, item.Title, bodyStr, item.Priority, item.ChannelSlug, item.MessagePayload)
			default:
				resultErr = fmt.Errorf("unsupported destination type %q", item.DestinationType)
			}
			if resultErr == nil {
				status = 200
			}
		default:
			resultErr = errors.New("delivery attempt has no subscription or destination")
		}

		if resultErr == nil {
			if err := w.recordDeliveryState(ctx, item, "sent", nil, nil, &status); err != nil {
				return err
			}
			continue
		}
		if strings.Contains(resultErr.Error(), "subscription expired") {
			if err := w.recordDeliveryState(ctx, item, "expired", resultErr, nil, nil); err != nil {
				return err
			}
			continue
		}
		var attempts int
		if err := w.db.QueryRow(ctx, `SELECT attempt_number FROM delivery_attempts WHERE id=$1`, item.ID).Scan(&attempts); err != nil {
			return err
		}
		if attempts+1 >= maxDeliveryAttempts {
			if err := w.recordDeliveryState(ctx, item, "failed", resultErr, nil, nil); err != nil {
				return err
			}
			continue
		}
		delay := retryDelay(attempts)
		if err := w.recordDeliveryState(ctx, item, "failed_retry", resultErr, &delay, nil); err != nil {
			return err
		}
	}
	return nil
}

func (w *Worker) recordDeliveryState(ctx context.Context, item delivery, state string, cause error, delay *time.Duration, responseStatus *int) error {
	tx, err := w.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var errorText any
	if cause != nil {
		errorText = safeError(cause)
	}
	switch state {
	case "sent":
		_, err = tx.Exec(ctx, `UPDATE delivery_attempts SET status='sent',attempt_number=attempt_number+1,response_status=$2,completed_at=now(),error=NULL,claimed_until=NULL WHERE id=$1`, item.ID, *responseStatus)
	case "expired":
		_, err = tx.Exec(ctx, `UPDATE delivery_attempts SET status='expired',attempt_number=attempt_number+1,error=$2,completed_at=now(),claimed_until=NULL WHERE id=$1`, item.ID, errorText)
		if err == nil && item.SubscriptionID != nil {
			_, err = tx.Exec(ctx, `UPDATE push_subscriptions SET disabled_at=now(),updated_at=now() WHERE id=$1`, *item.SubscriptionID)
		}
	case "failed":
		_, err = tx.Exec(ctx, `UPDATE delivery_attempts SET status='failed',attempt_number=attempt_number+1,error=$2,completed_at=now(),claimed_until=NULL WHERE id=$1`, item.ID, errorText)
	default:
		_, err = tx.Exec(ctx, `UPDATE delivery_attempts SET attempt_number=attempt_number+1,error=$2,next_attempt_at=now()+$3::interval,claimed_until=NULL WHERE id=$1`, item.ID, errorText, delay.String())
	}
	if err != nil {
		return err
	}
	eventStatus := state
	if state == "failed_retry" {
		eventStatus = "failed"
	}
	if _, err = outbox.Insert(ctx, tx, "delivery.updated", "delivery", item.ID, map[string]any{"id": item.ID, "message_id": item.MessageID, "status": eventStatus}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (w *Worker) claimDeliveries(ctx context.Context, limit int) ([]delivery, error) {
	tx, err := w.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `SELECT d.id, d.message_id, d.subscription_id, d.destination_id,
		COALESCE(p.endpoint, ''), COALESCE(p.p256dh, ''), COALESCE(p.auth, ''),
		COALESCE(t.type, ''), COALESCE(t.config, '{}'::jsonb),
		m.title, m.body, m.priority, m.payload, c.slug
		FROM delivery_attempts d
		JOIN messages m ON m.id=d.message_id
		JOIN channels c ON c.id=m.channel_id
		LEFT JOIN push_subscriptions p ON p.id=d.subscription_id
		LEFT JOIN channel_destinations t ON t.id=d.destination_id
		WHERE d.status='pending' AND d.next_attempt_at<=now() AND (d.claimed_until IS NULL OR d.claimed_until<now())
		  AND (d.subscription_id IS NULL OR p.disabled_at IS NULL)
		  AND (d.destination_id IS NULL OR t.enabled)
		  AND m.deleted_at IS NULL
		ORDER BY d.created_at LIMIT $1 FOR UPDATE OF d SKIP LOCKED`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	batch := []delivery{}
	for rows.Next() {
		var item delivery
		var rawPayload []byte
		if err := rows.Scan(&item.ID, &item.MessageID, &item.SubscriptionID, &item.DestinationID,
			&item.Endpoint, &item.P256DH, &item.Auth,
			&item.DestinationType, &item.DestinationConfig,
			&item.Title, &item.Body, &item.Priority, &rawPayload, &item.ChannelSlug); err != nil {
			return nil, err
		}
		if item.MessageID == nil {
			return nil, errors.New("delivery attempt has no message id")
		}
		if len(rawPayload) > 0 {
			_ = json.Unmarshal(rawPayload, &item.MessagePayload)
		}
		if item.SubscriptionID != nil {
			payload, err := marshalPushPayload(pushMessage{ID: *item.MessageID, Title: item.Title, Body: item.Body, Priority: item.Priority, Channel: item.ChannelSlug})
			if err != nil {
				return nil, fmt.Errorf("marshal push payload: %w", err)
			}
			item.Payload = payload
		}
		batch = append(batch, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, item := range batch {
		if _, err := tx.Exec(ctx, `UPDATE delivery_attempts SET claimed_until=now()+interval '2 minutes' WHERE id=$1`, item.ID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return batch, nil
}

func (w *Worker) cleanupExpiredSubscriptions(ctx context.Context) error {
	_, err := w.db.Exec(ctx, `UPDATE push_subscriptions SET disabled_at=now(),updated_at=now() WHERE disabled_at IS NULL AND expiration_time IS NOT NULL AND expiration_time < (extract(epoch FROM now())*1000)::bigint`)
	return err
}

func (w *Worker) cleanupExpiredSessions(ctx context.Context) error {
	_, err := w.db.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now() - interval '7 days'`)
	return err
}

func (w *Worker) cleanupExpiredEvents(ctx context.Context) error {
	tx, err := w.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(73421001)`); err != nil {
		return err
	}
	var expiredThrough int64
	err = tx.QueryRow(ctx, `SELECT COALESCE(MAX(sequence),0) FROM outbox_events WHERE occurred_at < now()-interval '30 days'`).Scan(&expiredThrough)
	if err != nil {
		return err
	}
	if expiredThrough > 0 {
		if _, err := tx.Exec(ctx, `UPDATE event_retention SET expired_through_sequence=GREATEST(expired_through_sequence,$1),updated_at=now() WHERE singleton=true`, expiredThrough); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM outbox_events WHERE sequence<=$1 AND occurred_at < now()-interval '30 days'`, expiredThrough); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
func retryDelay(attempt int) time.Duration {
	seconds := math.Min(math.Pow(2, float64(attempt+1)), 3600)
	return time.Duration(seconds*float64(time.Second)) + time.Duration(rand.Int64N(int64(time.Second*5)))
}
func safeError(err error) string {
	if err == nil {
		return ""
	}
	message := err.Error()
	if len(message) > 500 {
		return message[:500]
	}
	return message
}
