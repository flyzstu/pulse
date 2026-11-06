package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulse/pulse-server/internal/push"
	"github.com/pulse/pulse-server/internal/security"
)

type deviceRecord struct {
	ID             uuid.UUID       `json:"id"`
	InstallationID string          `json:"installation_id"`
	Name           string          `json:"name"`
	Identifier     string          `json:"identifier"`
	Platform       string          `json:"platform"`
	UserAgent      *string         `json:"user_agent"`
	Enabled        bool            `json:"enabled"`
	DeliveryType   string          `json:"delivery_type"`
	DeliveryConfig json.RawMessage `json:"delivery_config"`
	LastSeenAt     *time.Time      `json:"last_seen_at"`
	CreatedAt      time.Time       `json:"created_at"`
}

type updateDeviceRequest struct {
	Name           *string          `json:"name"`
	Identifier     *string          `json:"identifier"`
	DeliveryType   *string          `json:"delivery_type"`
	DeliveryConfig *json.RawMessage `json:"delivery_config"`
}

type deviceChannelSubscription struct {
	ChannelID   uuid.UUID `json:"channel_id"`
	ChannelSlug string    `json:"channel_slug"`
	ChannelName string    `json:"channel_name"`
	Enabled     bool      `json:"enabled"`
	MinPriority string    `json:"min_priority"`
}

type updateDeviceSubscriptionsRequest struct {
	Subscriptions []struct {
		ChannelSlug string  `json:"channel_slug"`
		Enabled     bool    `json:"enabled"`
		MinPriority *string `json:"min_priority"`
	} `json:"subscriptions"`
}

func listDevices(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(r.Context(),
		`SELECT id, installation_id, name, identifier, platform, user_agent, enabled, delivery_type, delivery_config, last_seen_at, created_at 
		 FROM devices 
		 WHERE revoked_at IS NULL 
		 ORDER BY last_seen_at DESC`)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to list devices")
		return
	}
	defer rows.Close()

	items := []deviceRecord{}
	for rows.Next() {
		var x deviceRecord
		if err := rows.Scan(&x.ID, &x.InstallationID, &x.Name, &x.Identifier, &x.Platform, &x.UserAgent, &x.Enabled, &x.DeliveryType, &x.DeliveryConfig, &x.LastSeenAt, &x.CreatedAt); err != nil {
			writeError(w, r, 500, "internal_error", "Unable to list devices")
			return
		}
		items = append(items, x)
	}
	writeJSON(w, 200, map[string]any{"data": items})
}

func registerDevice(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	var req struct {
		InstallationID string           `json:"installation_id"`
		Name           string           `json:"name"`
		Platform       string           `json:"platform"`
		UserAgent      *string          `json:"user_agent,omitempty"`
		Identifier     *string          `json:"identifier,omitempty"`
		DeliveryType   *string          `json:"delivery_type,omitempty"`
		DeliveryConfig *json.RawMessage `json:"delivery_config,omitempty"`
	}
	if decodeJSON(r, &req) != nil || len(req.InstallationID) < 8 || len(req.InstallationID) > 128 || !contains([]string{"web", "ios_pwa", "android_pwa", "desktop_pwa", "unknown"}, req.Platform) {
		writeError(w, r, 422, "validation_failed", "Invalid device fields")
		return
	}

	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to register device")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	// 1. Check if device already exists by installation_id
	var x deviceRecord
	var existingFound bool
	err = tx.QueryRow(r.Context(),
		`SELECT id, installation_id, name, identifier, platform, user_agent, enabled, delivery_type, delivery_config, last_seen_at, created_at 
		 FROM devices 
		 WHERE installation_id = $1`, req.InstallationID).Scan(
		&x.ID, &x.InstallationID, &x.Name, &x.Identifier, &x.Platform, &x.UserAgent, &x.Enabled, &x.DeliveryType, &x.DeliveryConfig, &x.LastSeenAt, &x.CreatedAt)

	if err == nil {
		existingFound = true
	} else if !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, 500, "internal_error", "Unable to query device")
		return
	}

	var created bool
	if existingFound {
		// Existing device: refresh activity & platform only. NEVER overwrite user-configured name or identifier!
		err = tx.QueryRow(r.Context(),
			`UPDATE devices 
			 SET platform=$1, user_agent=$2, enabled=true, revoked_at=NULL, last_seen_at=now(), updated_at=now() 
			 WHERE installation_id=$3 
			 RETURNING id, installation_id, name, identifier, platform, user_agent, enabled, delivery_type, delivery_config, last_seen_at, created_at`,
			req.Platform, req.UserAgent, req.InstallationID).Scan(
			&x.ID, &x.InstallationID, &x.Name, &x.Identifier, &x.Platform, &x.UserAgent, &x.Enabled, &x.DeliveryType, &x.DeliveryConfig, &x.LastSeenAt, &x.CreatedAt)
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to refresh device")
			return
		}
	} else {
		// New device: generate friendly name & identifier if missing or generic
		friendlyName, identifier := generateFriendlyDeviceName(req.Platform)
		if req.Identifier != nil && identifierRegex.MatchString(*req.Identifier) {
			identifier = strings.ToLower(strings.TrimSpace(*req.Identifier))
		}
		name := strings.TrimSpace(req.Name)
		if name == "" || strings.Contains(name, "Pulse Web") {
			name = friendlyName
		}
		if len(name) > 100 {
			name = name[:100]
		}

		deliveryType := "webpush"
		if req.DeliveryType != nil {
			deliveryType = strings.ToLower(strings.TrimSpace(*req.DeliveryType))
		}
		deliveryConfig := json.RawMessage("{}")
		if req.DeliveryConfig != nil && len(*req.DeliveryConfig) > 0 {
			var testMap map[string]any
			if json.Unmarshal(*req.DeliveryConfig, &testMap) == nil {
				deliveryConfig = *req.DeliveryConfig
			}
		}

		err = tx.QueryRow(r.Context(),
			`INSERT INTO devices (installation_id, name, identifier, platform, user_agent, delivery_type, delivery_config) 
			 VALUES ($1, $2, $3, $4, $5, $6, $7) 
			 RETURNING id, installation_id, name, identifier, platform, user_agent, enabled, delivery_type, delivery_config, last_seen_at, created_at`,
			req.InstallationID, name, identifier, req.Platform, req.UserAgent, deliveryType, deliveryConfig).Scan(
			&x.ID, &x.InstallationID, &x.Name, &x.Identifier, &x.Platform, &x.UserAgent, &x.Enabled, &x.DeliveryType, &x.DeliveryConfig, &x.LastSeenAt, &x.CreatedAt)
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to register new device")
			return
		}
		created = true

		// Auto-subscribe new device to all existing channels
		_, _ = tx.Exec(r.Context(),
			`INSERT INTO device_channel_subscriptions (device_id, channel_id, enabled, min_priority)
			 SELECT $1, id, true, 'low' FROM channels
			 ON CONFLICT (device_id, channel_id) DO NOTHING`, x.ID)
	}

	if err := insertManagementEvent(r, tx, "device.updated", "device", x.ID, map[string]any{"id": x.ID, "enabled": x.Enabled, "platform": x.Platform, "identifier": x.Identifier}); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to record device event")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to register device")
		return
	}

	status := 200
	if created {
		status = 201
	}
	writeJSON(w, status, map[string]any{"data": x})
}

func updateDevice(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "device_id")
	if !ok {
		return
	}

	var req updateDeviceRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, 400, "invalid_request", "Invalid request body: "+err.Error())
		return
	}

	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update device")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	var x deviceRecord
	err = tx.QueryRow(r.Context(),
		`SELECT id, installation_id, name, identifier, platform, user_agent, enabled, delivery_type, delivery_config, last_seen_at, created_at 
		 FROM devices 
		 WHERE id = $1 AND revoked_at IS NULL FOR UPDATE`, id).Scan(
		&x.ID, &x.InstallationID, &x.Name, &x.Identifier, &x.Platform, &x.UserAgent, &x.Enabled, &x.DeliveryType, &x.DeliveryConfig, &x.LastSeenAt, &x.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, 404, "not_found", "Device not found")
		} else {
			writeError(w, r, 500, "internal_error", "Unable to load device")
		}
		return
	}

	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		if len(trimmed) < 1 || len(trimmed) > 100 {
			writeError(w, r, 422, "validation_failed", "Name must be between 1 and 100 characters")
			return
		}
		x.Name = trimmed
	}

	if req.Identifier != nil {
		ident := strings.ToLower(strings.TrimSpace(*req.Identifier))
		if !identifierRegex.MatchString(ident) {
			writeError(w, r, 422, "validation_failed", "Identifier must be lowercase alphanumeric with dash or underscore (1-64 chars)")
			return
		}
		var exists bool
		_ = tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM devices WHERE identifier = $1 AND id != $2)`, ident, id).Scan(&exists)
		if exists {
			writeError(w, r, 409, "conflict", "Device identifier already in use")
			return
		}
		x.Identifier = ident
	}

	if req.DeliveryType != nil {
		raw := strings.ToLower(strings.TrimSpace(*req.DeliveryType))
		parts := strings.Split(raw, ",")
		valid := true
		for _, p := range parts {
			trimmed := strings.TrimSpace(p)
			if trimmed != "" && !contains([]string{"webpush", "bark", "ntfy", "webhook", "all"}, trimmed) {
				valid = false
				break
			}
		}
		if !valid {
			writeError(w, r, 422, "validation_failed", "delivery_type must contain valid channels ('webpush', 'bark', 'ntfy', 'webhook')")
			return
		}
		x.DeliveryType = raw
	}

	if req.DeliveryConfig != nil {
		var testMap map[string]any
		if err := json.Unmarshal(*req.DeliveryConfig, &testMap); err != nil {
			writeError(w, r, 422, "validation_failed", "delivery_config must be a valid JSON object")
			return
		}
		x.DeliveryConfig = *req.DeliveryConfig
	}

	err = tx.QueryRow(r.Context(),
		`UPDATE devices 
		 SET name=$1, identifier=$2, delivery_type=$3, delivery_config=$4, updated_at=now() 
		 WHERE id=$5 
		 RETURNING updated_at`,
		x.Name, x.Identifier, x.DeliveryType, x.DeliveryConfig, x.ID).Scan(new(time.Time))
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update device")
		return
	}

	if err := insertManagementEvent(r, tx, "device.updated", "device", x.ID, map[string]any{"id": x.ID, "name": x.Name, "identifier": x.Identifier, "delivery_type": x.DeliveryType}); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to record device event")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update device")
		return
	}

	writeJSON(w, 200, map[string]any{"data": x})
}

func revokeDevice(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "device_id")
	if !ok {
		return
	}
	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to revoke device")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	tag, err := tx.Exec(r.Context(), `UPDATE devices SET enabled=false,revoked_at=now(),updated_at=now() WHERE id=$1 AND revoked_at IS NULL`, id)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to revoke device")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, r, 404, "not_found", "Device not found")
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE push_subscriptions SET disabled_at=now(),updated_at=now() WHERE device_id=$1 AND disabled_at IS NULL`, id); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to revoke device subscriptions")
		return
	}
	if err := insertManagementEvent(r, tx, "device.updated", "device", id, map[string]any{"id": id, "enabled": false}); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to record device event")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to revoke device")
		return
	}
	w.WriteHeader(204)
}

func getDeviceSubscriptions(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	deviceID, ok := pathUUID(w, r, "device_id")
	if !ok {
		return
	}

	rows, err := db.Query(r.Context(),
		`SELECT c.id, c.slug, c.name, COALESCE(s.enabled, true), COALESCE(s.min_priority, 'low')
		 FROM channels c
		 LEFT JOIN device_channel_subscriptions s ON s.channel_id = c.id AND s.device_id = $1
		 ORDER BY c.slug ASC`, deviceID)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to load device subscriptions")
		return
	}
	defer rows.Close()

	items := []deviceChannelSubscription{}
	for rows.Next() {
		var sub deviceChannelSubscription
		if err := rows.Scan(&sub.ChannelID, &sub.ChannelSlug, &sub.ChannelName, &sub.Enabled, &sub.MinPriority); err != nil {
			writeError(w, r, 500, "internal_error", "Unable to scan subscription")
			return
		}
		items = append(items, sub)
	}
	writeJSON(w, 200, map[string]any{"data": items})
}

func updateDeviceSubscriptions(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	deviceID, ok := pathUUID(w, r, "device_id")
	if !ok {
		return
	}

	var req updateDeviceSubscriptionsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, 400, "invalid_request", "Invalid request body: "+err.Error())
		return
	}

	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update subscriptions")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	for _, sub := range req.Subscriptions {
		minPri := "low"
		if sub.MinPriority != nil {
			pri := strings.ToLower(strings.TrimSpace(*sub.MinPriority))
			if !contains([]string{"low", "normal", "high", "critical"}, pri) {
				writeError(w, r, 422, "validation_failed", "Invalid min_priority: "+pri)
				return
			}
			minPri = pri
		}

		var channelID uuid.UUID
		err := tx.QueryRow(r.Context(), `SELECT id FROM channels WHERE slug = $1`, sub.ChannelSlug).Scan(&channelID)
		if err != nil {
			continue // ignore unknown channels gracefully
		}

		_, err = tx.Exec(r.Context(),
			`INSERT INTO device_channel_subscriptions (device_id, channel_id, enabled, min_priority, updated_at) 
			 VALUES ($1, $2, $3, $4, now()) 
			 ON CONFLICT (device_id, channel_id) 
			 DO UPDATE SET enabled=EXCLUDED.enabled, min_priority=EXCLUDED.min_priority, updated_at=now()`,
			deviceID, channelID, sub.Enabled, minPri)
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to save subscription")
			return
		}
	}

	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to save subscriptions")
		return
	}

	// Return full list
	getDeviceSubscriptions(db, w, r)
}

func testDevice(db *pgxpool.Pool, vapidPublicKey, vapidPrivateKey, vapidSubject, dataEncryptionKey string, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "device_id")
	if !ok {
		return
	}
	var dev deviceRecord
	err := db.QueryRow(r.Context(),
		`SELECT id, installation_id, name, identifier, platform, user_agent, enabled, delivery_type, delivery_config, last_seen_at, created_at 
		 FROM devices 
		 WHERE id = $1 AND revoked_at IS NULL`, id).Scan(
		&dev.ID, &dev.InstallationID, &dev.Name, &dev.Identifier, &dev.Platform, &dev.UserAgent, &dev.Enabled, &dev.DeliveryType, &dev.DeliveryConfig, &dev.LastSeenAt, &dev.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "not_found", "Device not found")
		} else {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to load device")
		}
		return
	}

	title := "Pulse 测试通知"
	body := "这是一条来自 Pulse 的接收端联通性测试消息。"
	priority := "normal"

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	var sendErr error
	types := strings.Split(dev.DeliveryType, ",")

	hasBark := dev.DeliveryType == "bark" || dev.DeliveryType == "all" || contains(types, "bark")
	hasWebhook := dev.DeliveryType == "webhook" || dev.DeliveryType == "all" || contains(types, "webhook")
	hasNtfy := dev.DeliveryType == "ntfy" || dev.DeliveryType == "all" || contains(types, "ntfy")
	hasWebPush := dev.DeliveryType == "webpush" || dev.DeliveryType == "all" || contains(types, "webpush")

	var errs []error
	testedAny := false

	if hasBark {
		testedAny = true
		if err := push.SendBark(ctx, dev.DeliveryConfig, title, body, priority, "test", "", nil); err != nil {
			errs = append(errs, fmt.Errorf("Bark 测试失败: %w", err))
		}
	}
	if hasNtfy {
		testedAny = true
		if err := push.SendNtfy(ctx, dev.DeliveryConfig, title, body, priority, "test", "", nil); err != nil {
			errs = append(errs, fmt.Errorf("ntfy 测试失败: %w", err))
		}
	}
	if hasWebhook {
		testedAny = true
		if err := push.SendWebhook(ctx, dev.DeliveryConfig, title, body, priority, "test", map[string]any{"test": true}); err != nil {
			errs = append(errs, fmt.Errorf("Webhook 测试失败: %w", err))
		}
	}
	if hasWebPush {
		testedAny = true
		var endpoint, p256dhEnc, authEnc string
		err := db.QueryRow(r.Context(),
			`SELECT endpoint, p256dh, auth FROM push_subscriptions WHERE device_id=$1 AND disabled_at IS NULL ORDER BY created_at DESC LIMIT 1`, dev.ID).Scan(&endpoint, &p256dhEnc, &authEnc)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				errs = append(errs, errors.New("Web Push 测试失败: 本机尚未开启推送或订阅已失效，请在浏览器中开启推送"))
			} else {
				errs = append(errs, fmt.Errorf("Web Push 测试失败: %w", err))
			}
		} else if vapidPublicKey == "" || vapidPrivateKey == "" {
			errs = append(errs, errors.New("Web Push 测试失败: 服务端未配置 VAPID 密钥"))
		} else {
			p256dh, err1 := security.Decrypt(dataEncryptionKey, p256dhEnc)
			auth, err2 := security.Decrypt(dataEncryptionKey, authEnc)
			if err1 != nil || err2 != nil {
				errs = append(errs, errors.New("Web Push 测试失败: 无法解密订阅密钥"))
			} else {
				payloadBytes, _ := json.Marshal(map[string]any{
					"message_id": uuid.NewString(),
					"title":      title,
					"body":       body,
					"priority":   priority,
					"channel":    "general",
				})
				if err := push.Send(ctx, endpoint, p256dh, auth, string(payloadBytes), vapidSubject, vapidPublicKey, vapidPrivateKey); err != nil {
					errs = append(errs, fmt.Errorf("Web Push 测试失败: %w", err))
				}
			}
		}
	}

	if !testedAny {
		sendErr = errors.New("未检测到启用的通知渠道")
	} else {
		sendErr = errors.Join(errs...)
	}

	if sendErr != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "test_failed", sendErr.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"success": true, "message": "测试通知已成功发送"}})
}
