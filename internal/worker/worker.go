package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulse/pulse-server/internal/outbox"
	"github.com/pulse/pulse-server/internal/push"
	"github.com/pulse/pulse-server/internal/security"
)

const (
	maxDeliveryAttempts = 10
	deliveryConcurrency = 8
	defaultCleanupEvery = 15 * time.Minute
)

// FCMSender delivers one data message to a device registration token. The
// concrete *push.FCMSender implements it; tests inject fakes.
type FCMSender interface {
	Send(ctx context.Context, token string, data map[string]string, priority string) error
}

// errDeviceUnavailable reports a device that exists but must not receive this
// attempt (disabled or revoked). Terminal without retries and without touching
// the stored token: re-enabling the device keeps its token intact.
var errDeviceUnavailable = errors.New("device push unavailable (disabled or revoked)")

type Worker struct {
	db                *pgxpool.Pool
	logger            *slog.Logger
	poll              time.Duration
	cleanupEvery      time.Duration
	vapidPublic       string
	vapidPrivate      string
	vapidSubject      string
	publicBaseURL     string
	dataEncryptionKey string
	pushSender        func(ctx context.Context, endpoint, p256dh, auth, payload, subject, publicKey, privateKey string) error
	fcm               FCMSender
}

type delivery struct {
	ID                uuid.UUID
	MessageID         *uuid.UUID
	SubscriptionID    *uuid.UUID
	DestinationID     *uuid.UUID
	DeviceID          *uuid.UUID
	FCMToken          string
	DeviceEnabled     bool
	DeviceRevoked     bool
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
	ClickURL string
}

const (
	maxClickURLLength   = 2048
	// Web Push (RFC 8291) caps encrypted records at 4096 bytes (~103 bytes
	// framing/AEAD overhead). Keep serialized JSON safely under that ceiling so
	// click_url + multibyte text never causes deterministic push failures.
	maxPushPayloadBytes = 3800
)

// extractClickURL returns a safe click target from message.payload["click_url"]
// when present. Only http(s) and allowlisted custom app schemes are permitted.
func extractClickURL(payload map[string]any) string {
	if payload == nil {
		return ""
	}
	raw, ok := payload["click_url"].(string)
	if !ok {
		return ""
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxClickURLLength {
		return ""
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return ""
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		if u.Host == "" {
			return ""
		}
		return raw
	case "t3code", "t3code-dev", "t3code-preview":
		if u.Host == "" {
			return ""
		}
		return raw
	default:
		return ""
	}
}

func marshalPushPayload(message pushMessage) ([]byte, error) {
	body := ""
	if message.Body != nil {
		body = notificationBody(*message.Body)
	}
	build := func(b, clickURL string) ([]byte, error) {
		out := map[string]any{
			"message_id": message.ID.String(),
			"title":      message.Title,
			"body":       b,
			"priority":   message.Priority,
			"channel":    message.Channel,
		}
		if clickURL != "" {
			out["click_url"] = clickURL
		}
		return json.Marshal(out)
	}

	fitBody := func(b, clickURL string) ([]byte, bool, error) {
		raw, err := build(b, clickURL)
		if err != nil || len(raw) <= maxPushPayloadBytes {
			return raw, err == nil, err
		}
		runes := []rune(b)
		if len(runes) == 0 {
			return raw, false, nil
		}
		// Binary search the longest rune prefix (+ "…") that fits within budget.
		lo, hi := 0, len(runes)-1
		var best []byte
		for lo <= hi {
			mid := (lo + hi) / 2
			candidate := ""
			if mid > 0 {
				candidate = string(runes[:mid]) + "…"
			}
			cRaw, err := build(candidate, clickURL)
			if err != nil {
				return nil, false, err
			}
			if len(cRaw) <= maxPushPayloadBytes {
				best = cRaw
				lo = mid + 1
			} else {
				hi = mid - 1
			}
		}
		if best != nil {
			return best, true, nil
		}
		return raw, false, nil
	}

	raw, ok, err := fitBody(body, message.ClickURL)
	if err != nil || ok {
		return raw, err
	}
	// If trimming body to empty still exceeds budget (e.g., long click_url +
	// multibyte title), drop click_url so the core notification still delivers.
	if message.ClickURL != "" {
		raw, _, err = fitBody(body, "")
		return raw, err
	}
	return raw, nil
}

const notificationBodyLimit = 500

var (
	mdHTMLComment   = regexp.MustCompile(`(?s)<!--.*?-->`)
	mdFence         = regexp.MustCompile("^\\s{0,3}(?:`{3,}|~{3,})")
	mdRule          = regexp.MustCompile(`^\s{0,3}(?:\*\s*){3,}$|^\s{0,3}(?:-\s*){3,}$|^\s{0,3}(?:_\s*){3,}$`)
	mdSetext        = regexp.MustCompile(`^\s{0,3}(?:=+|-+)\s*$`)
	mdTableDivider  = regexp.MustCompile(`^\s*\|?(?:\s*:?-+:?\s*\|)+\s*:?-*:?\s*$`)
	mdReferenceDef  = regexp.MustCompile(`^\s{0,3}\[[^\]]+\]:\s+\S.*$`)
	mdHeading       = regexp.MustCompile(`^\s{0,3}#{1,6}\s+`)
	mdHeadingClose  = regexp.MustCompile(`\s+#+\s*$`)
	mdBlockquote    = regexp.MustCompile(`^\s{0,3}>\s?`)
	mdListMarker    = regexp.MustCompile(`^\s{0,3}(?:[-*+]|\d{1,9}[.)])\s+`)
	mdTaskBox       = regexp.MustCompile(`^\[[ xX]\]\s+`)
	mdEscape        = regexp.MustCompile("\\\\([\\\\`*_{}\\[\\]()#+\\-.!>~|])")
	mdImage         = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	mdLink          = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	mdReferenceLink = regexp.MustCompile(`\[([^\]]+)\]\[[^\]]*\]`)
	mdURLAutolink   = regexp.MustCompile(`<((?:https?://|mailto:)[^>\s]+)>`)
	mdEmailAutolink = regexp.MustCompile(`<([^>\s]+@[^>\s]+)>`)
	mdHTMLTag       = regexp.MustCompile(`</?[A-Za-z][^>]*>`)
	mdCodeSpan      = regexp.MustCompile("`+([^`]+)`+")
	mdBoldItalic    = regexp.MustCompile(`\*\*\*(\S(?:.*?\S)?)\*\*\*`)
	mdBold          = regexp.MustCompile(`\*\*(\S(?:.*?\S)?)\*\*`)
	mdItalic        = regexp.MustCompile(`\*(\S(?:.*?\S)?)\*`)
	mdStrike        = regexp.MustCompile(`~~(\S(?:.*?\S)?)~~`)
	mdBoldUnders    = regexp.MustCompile(`___([^\s_](?:[^_]*?[^\s_])?)___`)
	mdItalicUnders  = regexp.MustCompile(`__([^\s_](?:[^_]*?[^\s_])?)__`)
	mdWordUnders    = regexp.MustCompile(`(^|[^\p{L}\p{N}_])_(\S(?:.*?\S)?)_([^\p{L}\p{N}_]|$)`)
)

// notificationBody derives display-oriented plain text from a Markdown message
// body for the Web Push payload (push-payload-v1 derivation rule): strip
// Markdown syntax, collapse whitespace, truncate. The service worker renders
// this string verbatim, so no Markdown may survive.
func notificationBody(markdown string) string {
	text := strings.ReplaceAll(markdown, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = mdHTMLComment.ReplaceAllString(text, " ")

	lines := strings.Split(text, "\n")
	plain := make([]string, 0, len(lines))
	inFence := false
	for _, line := range lines {
		if mdFence.MatchString(line) {
			inFence = !inFence
			continue
		}
		if !inFence {
			if mdRule.MatchString(line) || mdSetext.MatchString(line) || mdTableDivider.MatchString(line) || mdReferenceDef.MatchString(line) {
				continue
			}
			line = mdHeading.ReplaceAllString(line, "")
			line = mdHeadingClose.ReplaceAllString(line, "")
			for mdBlockquote.MatchString(line) {
				line = mdBlockquote.ReplaceAllString(line, "")
			}
			line = mdListMarker.ReplaceAllString(line, "")
			line = mdTaskBox.ReplaceAllString(line, "")
			line = strings.ReplaceAll(line, "|", " ")
		}
		plain = append(plain, line)
	}

	text = strings.Join(plain, " ")
	text = mdEscape.ReplaceAllString(text, "$1")
	text = mdImage.ReplaceAllString(text, "$1")
	text = mdLink.ReplaceAllString(text, "$1")
	text = mdReferenceLink.ReplaceAllString(text, "$1")
	text = mdURLAutolink.ReplaceAllString(text, "$1")
	text = mdEmailAutolink.ReplaceAllString(text, "$1")
	text = mdHTMLTag.ReplaceAllString(text, " ")
	text = mdCodeSpan.ReplaceAllString(text, "$1")
	text = mdBoldItalic.ReplaceAllString(text, "$1")
	text = mdBold.ReplaceAllString(text, "$1")
	text = mdItalic.ReplaceAllString(text, "$1")
	text = mdStrike.ReplaceAllString(text, "$1")
	text = mdBoldUnders.ReplaceAllString(text, "$1")
	text = mdItalicUnders.ReplaceAllString(text, "$1")
	text = mdWordUnders.ReplaceAllString(text, "${1}${2}${3}")
	text = strings.Join(strings.Fields(text), " ")

	if runes := []rune(text); len(runes) > notificationBodyLimit {
		text = string(runes[:notificationBodyLimit]) + "…"
	}
	return text
}

func New(db *pgxpool.Pool, logger *slog.Logger, vapidPublic, vapidPrivate, vapidSubject, dataEncryptionKey string) *Worker {
	return &Worker{
		db:                db,
		logger:            logger,
		poll:              time.Second,
		cleanupEvery:      defaultCleanupEvery,
		vapidPublic:       vapidPublic,
		vapidPrivate:      vapidPrivate,
		vapidSubject:      vapidSubject,
		dataEncryptionKey: dataEncryptionKey,
	}
}

func (w *Worker) Run(ctx context.Context) {
	poll := w.poll
	if poll <= 0 {
		poll = time.Second
	}
	cleanupEvery := w.cleanupEvery
	if cleanupEvery <= 0 {
		cleanupEvery = defaultCleanupEvery
	}

	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	cleanupTicker := time.NewTicker(cleanupEvery)
	defer cleanupTicker.Stop()

	// Run one cleanup pass at startup, then at low frequency (default 15m) so
	// retention/pruning queries never contend with the 1s delivery loop.
	w.runCleanups(ctx)

	for {
		if err := w.processOutbox(ctx); err != nil && ctx.Err() == nil {
			w.logger.ErrorContext(ctx, "outbox worker batch failed", "error", err)
		}
		if err := w.processDeliveries(ctx); err != nil && ctx.Err() == nil {
			w.logger.ErrorContext(ctx, "push delivery batch failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-cleanupTicker.C:
			w.runCleanups(ctx)
		case <-ticker.C:
		}
	}
}

func (w *Worker) runCleanups(ctx context.Context) {
	if err := w.cleanupExpiredSubscriptions(ctx); err != nil && ctx.Err() == nil {
		w.logger.ErrorContext(ctx, "subscription cleanup failed", "error", err)
	}
	if err := w.cleanupExpiredSessions(ctx); err != nil && ctx.Err() == nil {
		w.logger.ErrorContext(ctx, "session cleanup failed", "error", err)
	}
	if err := w.cleanupExpiredWSTickets(ctx); err != nil && ctx.Err() == nil {
		w.logger.ErrorContext(ctx, "ws ticket cleanup failed", "error", err)
	}
	if err := w.cleanupExpiredIdempotencyRecords(ctx); err != nil && ctx.Err() == nil {
		w.logger.ErrorContext(ctx, "idempotency record cleanup failed", "error", err)
	}
	if err := w.cleanupExpiredEvents(ctx); err != nil && ctx.Err() == nil {
		w.logger.ErrorContext(ctx, "event retention cleanup failed", "error", err)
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

// SetFCMSender enables FCM delivery. Leaving it unset keeps FCM disabled and
// every existing delivery channel unaffected.
func (w *Worker) SetFCMSender(sender FCMSender) {
	w.fcm = sender
}

func (w *Worker) SetPublicBaseURL(baseURL string) {
	w.publicBaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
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
	if len(batch) == 0 {
		return nil
	}

	sem := make(chan struct{}, deliveryConcurrency)
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for _, item := range batch {
		item := item
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if err := w.deliverOne(ctx, item); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// resolveClickURL returns the payload's click_url, falling back to the
// canonical in-app inbox link for the message.
func (w *Worker) resolveClickURL(item delivery) string {
	clickURL := extractClickURL(item.MessagePayload)
	if clickURL == "" && item.MessageID != nil {
		base := w.publicBaseURL
		if base == "" {
			base = "https://pulse.fly97.fun:8443"
		}
		clickURL = base + "/inbox/" + item.MessageID.String()
	}
	return clickURL
}

func (w *Worker) deliverOne(ctx context.Context, item delivery) error {
	var resultErr error
	status := 0
	bodyStr := ""
	if item.Body != nil {
		bodyStr = notificationBody(*item.Body)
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
	case item.DeviceID != nil:
		if w.fcm == nil {
			resultErr = push.ErrFCMNotConfigured
			break
		}
		if item.FCMToken == "" {
			// Token was cleared (logout/unregister/expiry) after this attempt
			// was enqueued: the message is undeliverable, terminate it. The
			// expiry update below matches on the delivered token, so this is a
			// no-op against any newly rotated token.
			resultErr = push.ErrSubscriptionExpired
			break
		}
		if !item.DeviceEnabled || item.DeviceRevoked {
			resultErr = errDeviceUnavailable
			break
		}
		data, dataErr := push.FCMDataFromPayload(item.Payload)
		if dataErr != nil {
			resultErr = fmt.Errorf("decode push payload: %w", dataErr)
			break
		}
		if _, ok := data["click_url"]; !ok {
			if clickURL := w.resolveClickURL(item); clickURL != "" {
				data["click_url"] = clickURL
			}
		}
		resultErr = w.fcm.Send(ctx, item.FCMToken, data, item.Priority)
		if resultErr == nil {
			status = 200
		}
	case item.DestinationID != nil:
		clickURL := w.resolveClickURL(item)
		decryptedConfig, decryptErr := func() ([]byte, error) {
			var cfgMap map[string]any
			if err := json.Unmarshal(item.DestinationConfig, &cfgMap); err != nil {
				return nil, err
			}
			dec, err := decryptDestinationConfig(w.dataEncryptionKey, cfgMap)
			if err != nil {
				return nil, err
			}
			return json.Marshal(dec)
		}()
		if decryptErr != nil {
			resultErr = fmt.Errorf("unable to decrypt destination config: %w", decryptErr)
			break
		}
		switch item.DestinationType {
		case "bark":
			resultErr = push.SendBark(ctx, decryptedConfig, item.Title, bodyStr, item.Priority, item.ChannelSlug, clickURL, item.MessagePayload)
		case "ntfy":
			resultErr = push.SendNtfy(ctx, decryptedConfig, item.Title, bodyStr, item.Priority, item.ChannelSlug, clickURL, item.MessagePayload)
		case "webhook":
			resultErr = push.SendWebhook(ctx, decryptedConfig, item.MessageID.String(), item.Title, bodyStr, item.Priority, item.ChannelSlug, item.MessagePayload)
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
		return w.recordDeliveryState(ctx, item, "sent", nil, nil, &status)
	}
	if errors.Is(resultErr, push.ErrSubscriptionExpired) || strings.Contains(resultErr.Error(), "subscription expired") {
		return w.recordDeliveryState(ctx, item, "expired", resultErr, nil, nil)
	}
	if errors.Is(resultErr, push.ErrFCMNotConfigured) || errors.Is(resultErr, errDeviceUnavailable) {
		// Terminal by design: retrying cannot succeed (no credentials, or the
		// device is disabled/revoked). The stored token is left untouched.
		return w.recordDeliveryState(ctx, item, "failed", resultErr, nil, nil)
	}
	var attempts int
	if err := w.db.QueryRow(ctx, `SELECT attempt_number FROM delivery_attempts WHERE id=$1`, item.ID).Scan(&attempts); err != nil {
		return err
	}
	if attempts+1 >= maxDeliveryAttempts {
		return w.recordDeliveryState(ctx, item, "failed", resultErr, nil, nil)
	}
	delay := retryDelay(attempts)
	return w.recordDeliveryState(ctx, item, "failed_retry", resultErr, &delay, nil)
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
		if err == nil && item.DeviceID != nil && item.FCMToken != "" {
			// FCM token is gone for good (UNREGISTERED/invalid): disable it
			// instead of retrying, mirroring the subscription expiry path.
			// Match on the token this attempt actually delivered to: if the
			// device rotated to a new token meanwhile, the UPDATE is a no-op
			// and the freshly rotated token stays active.
			_, err = tx.Exec(ctx, `UPDATE devices SET fcm_token=NULL,fcm_disabled_at=now(),updated_at=now() WHERE id=$1 AND fcm_token=$2`, *item.DeviceID, item.FCMToken)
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
	// Device attempts are claimed even when the token was cleared or the
	// device was disabled/revoked after enqueueing: deliverOne terminates
	// them instead of leaving rows pending forever.
	rows, err := tx.Query(ctx, `SELECT d.id, d.message_id, d.subscription_id, d.destination_id, d.device_id,
		COALESCE(p.endpoint, ''), COALESCE(p.p256dh, ''), COALESCE(p.auth, ''),
		COALESCE(t.type, ''), COALESCE(t.config, '{}'::jsonb),
		m.title, m.body, m.priority, m.payload, c.slug,
		COALESCE(dm.fcm_token, ''), COALESCE(dm.enabled, false), dm.revoked_at IS NOT NULL
		FROM delivery_attempts d
		JOIN messages m ON m.id=d.message_id
		JOIN channels c ON c.id=m.channel_id
		LEFT JOIN push_subscriptions p ON p.id=d.subscription_id
		LEFT JOIN channel_destinations t ON t.id=d.destination_id
		LEFT JOIN devices dm ON dm.id=d.device_id
		WHERE d.status='pending' AND d.next_attempt_at<=now() AND (d.claimed_until IS NULL OR d.claimed_until<now())
		  AND (d.subscription_id IS NULL OR p.disabled_at IS NULL)
		  AND (d.destination_id IS NULL OR t.enabled)
		  AND (d.device_id IS NULL OR dm.id IS NOT NULL)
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
		if err := rows.Scan(&item.ID, &item.MessageID, &item.SubscriptionID, &item.DestinationID, &item.DeviceID,
			&item.Endpoint, &item.P256DH, &item.Auth,
			&item.DestinationType, &item.DestinationConfig,
			&item.Title, &item.Body, &item.Priority, &rawPayload, &item.ChannelSlug,
			&item.FCMToken, &item.DeviceEnabled, &item.DeviceRevoked); err != nil {
			return nil, err
		}
		if item.MessageID == nil {
			return nil, errors.New("delivery attempt has no message id")
		}
		if len(rawPayload) > 0 {
			_ = json.Unmarshal(rawPayload, &item.MessagePayload)
		}
		if item.SubscriptionID != nil || item.DeviceID != nil {
			payload, err := marshalPushPayload(pushMessage{
				ID:       *item.MessageID,
				Title:    item.Title,
				Body:     item.Body,
				Priority: item.Priority,
				Channel:  item.ChannelSlug,
				ClickURL: extractClickURL(item.MessagePayload),
			})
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
		if _, err := tx.Exec(ctx, `UPDATE delivery_attempts SET claimed_until=now()+interval '10 minutes' WHERE id=$1`, item.ID); err != nil {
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

func (w *Worker) cleanupExpiredWSTickets(ctx context.Context) error {
	_, err := w.db.Exec(ctx, `DELETE FROM ws_tickets WHERE expires_at < now() - interval '1 hour'`)
	return err
}

func (w *Worker) cleanupExpiredIdempotencyRecords(ctx context.Context) error {
	_, err := w.db.Exec(ctx, `DELETE FROM idempotency_records WHERE created_at < now() - interval '30 days'`)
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

const destEncPrefix = "enc:v1:"

// decryptDestinationConfig decrypts every enc:v1:-prefixed string value in
// the stored destination config, passing legacy plaintext through unchanged.
func decryptDestinationConfig(dataKey string, cfg map[string]any) (map[string]any, error) {
	if dataKey == "" {
		return cfg, nil
	}
	out := make(map[string]any, len(cfg))
	for k, v := range cfg {
		if s, ok := v.(string); ok && strings.HasPrefix(s, destEncPrefix) {
			dec, err := security.Decrypt(dataKey, strings.TrimPrefix(s, destEncPrefix))
			if err != nil {
				return nil, fmt.Errorf("decrypt config field %q: %w", k, err)
			}
			out[k] = dec
			continue
		}
		out[k] = v
	}
	if headers, ok := out["headers"].(map[string]any); ok {
		newHeaders := make(map[string]any, len(headers))
		for hk, hv := range headers {
			if s, ok := hv.(string); ok && strings.HasPrefix(s, destEncPrefix) {
				dec, err := security.Decrypt(dataKey, strings.TrimPrefix(s, destEncPrefix))
				if err != nil {
					return nil, fmt.Errorf("decrypt header %q: %w", hk, err)
				}
				newHeaders[hk] = dec
			} else {
				newHeaders[hk] = hv
			}
		}
		out["headers"] = newHeaders
	}
	return out, nil
}
