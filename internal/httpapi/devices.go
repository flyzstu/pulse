package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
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
	ID             uuid.UUID  `json:"id"`
	InstallationID string     `json:"installation_id"`
	Name           string     `json:"name"`
	Identifier     string     `json:"identifier"`
	Platform       string     `json:"platform"`
	UserAgent      *string    `json:"user_agent"`
	Enabled        bool       `json:"enabled"`
	MinPriority    string     `json:"min_priority"`
	MutedTags      []string   `json:"muted_tags"`
	LastSeenAt     *time.Time `json:"last_seen_at"`
	CreatedAt      time.Time  `json:"created_at"`
	// FCMEnabled reports whether a usable FCM registration token is stored.
	// The token itself is never echoed back.
	FCMEnabled bool `json:"fcm_enabled"`
}

type updateDeviceRequest struct {
	Name        *string   `json:"name,omitempty"`
	Identifier  *string   `json:"identifier,omitempty"`
	MinPriority *string   `json:"min_priority,omitempty"`
	MutedTags   *[]string `json:"muted_tags,omitempty"`
}

const deviceSelect = `SELECT id, installation_id, name, identifier, platform, user_agent, enabled, min_priority, muted_tags, last_seen_at, created_at, (fcm_token IS NOT NULL AND fcm_disabled_at IS NULL) AS fcm_enabled FROM devices`

func scanDevice(row pgx.Row) (deviceRecord, error) {
	var x deviceRecord
	err := row.Scan(&x.ID, &x.InstallationID, &x.Name, &x.Identifier, &x.Platform, &x.UserAgent, &x.Enabled, &x.MinPriority, &x.MutedTags, &x.LastSeenAt, &x.CreatedAt, &x.FCMEnabled)
	if x.MutedTags == nil {
		x.MutedTags = []string{}
	}
	return x, err
}

func listDevices(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(r.Context(), deviceSelect+` WHERE revoked_at IS NULL ORDER BY last_seen_at DESC`)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to list devices")
		return
	}
	defer rows.Close()

	items := []deviceRecord{}
	for rows.Next() {
		x, err := scanDevice(rows)
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to list devices")
			return
		}
		items = append(items, x)
	}
	writeJSON(w, 200, map[string]any{"data": items})
}

func registerDevice(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	var req struct {
		InstallationID string  `json:"installation_id"`
		Name           string  `json:"name"`
		Platform       string  `json:"platform"`
		UserAgent      *string `json:"user_agent,omitempty"`
		Identifier     *string `json:"identifier,omitempty"`
		// FCMToken registers or rotates the FCM registration token for this
		// installation. Omitted on plain (web) registrations.
		FCMToken *string `json:"fcm_token,omitempty"`
	}
	if decodeJSON(r, &req) != nil || len(req.InstallationID) < 8 || len(req.InstallationID) > 128 || !contains([]string{"web", "ios_pwa", "android_pwa", "desktop_pwa", "unknown", "android", "ios"}, req.Platform) {
		writeError(w, r, 422, "validation_failed", "Invalid device fields")
		return
	}
	if req.FCMToken != nil {
		if err := validateFCMToken(*req.FCMToken); err != nil {
			writeError(w, r, 422, "validation_failed", err.Error())
			return
		}
		trimmed := strings.TrimSpace(*req.FCMToken)
		req.FCMToken = &trimmed
	}

	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to register device")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	var x deviceRecord
	var existingFound bool
	x, err = scanDevice(tx.QueryRow(r.Context(), deviceSelect+` WHERE installation_id=$1`, req.InstallationID))
	if err == nil {
		existingFound = true
	} else if !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, 500, "internal_error", "Unable to query device")
		return
	}

	var created bool
	if existingFound {
		// Refresh activity only; never overwrite user-configured name/identifier.
		err = tx.QueryRow(r.Context(),
			`UPDATE devices SET platform=$1,user_agent=$2,enabled=true,revoked_at=NULL,last_seen_at=now(),updated_at=now() WHERE installation_id=$3
			 RETURNING id, installation_id, name, identifier, platform, user_agent, enabled, min_priority, muted_tags, last_seen_at, created_at`,
			req.Platform, req.UserAgent, req.InstallationID).Scan(
			&x.ID, &x.InstallationID, &x.Name, &x.Identifier, &x.Platform, &x.UserAgent, &x.Enabled, &x.MinPriority, &x.MutedTags, &x.LastSeenAt, &x.CreatedAt)
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to refresh device")
			return
		}
	} else {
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
		err = tx.QueryRow(r.Context(),
			`INSERT INTO devices (installation_id, name, identifier, platform, user_agent) VALUES ($1,$2,$3,$4,$5)
			 RETURNING id, installation_id, name, identifier, platform, user_agent, enabled, min_priority, muted_tags, last_seen_at, created_at`,
			req.InstallationID, name, identifier, req.Platform, req.UserAgent).Scan(
			&x.ID, &x.InstallationID, &x.Name, &x.Identifier, &x.Platform, &x.UserAgent, &x.Enabled, &x.MinPriority, &x.MutedTags, &x.LastSeenAt, &x.CreatedAt)
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to register new device")
			return
		}
		created = true
	}
	if x.MutedTags == nil {
		x.MutedTags = []string{}
	}

	// Register or rotate the FCM token. The same installation_id posting a new
	// token is a rotation: it replaces the stored token and re-arms delivery
	// (clears any server-side fcm_disabled_at from an earlier expiry).
	if req.FCMToken != nil {
		if _, err := tx.Exec(r.Context(),
			`UPDATE devices SET fcm_token=$1,fcm_token_updated_at=now(),fcm_disabled_at=NULL,updated_at=now() WHERE id=$2`,
			*req.FCMToken, x.ID); err != nil {
			writeError(w, r, 500, "internal_error", "Unable to store FCM token")
			return
		}
		x.FCMEnabled = true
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
	if req.Name == nil && req.Identifier == nil && req.MinPriority == nil && req.MutedTags == nil {
		writeError(w, r, 400, "invalid_request", "At least one field is required")
		return
	}

	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update device")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	var x deviceRecord
	x, err = scanDevice(tx.QueryRow(r.Context(), deviceSelect+` WHERE id=$1 AND revoked_at IS NULL FOR UPDATE`, id))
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
	if req.MinPriority != nil {
		priority := strings.ToLower(strings.TrimSpace(*req.MinPriority))
		if !contains([]string{"low", "normal", "high", "critical"}, priority) {
			writeError(w, r, 422, "validation_failed", "Invalid min_priority")
			return
		}
		x.MinPriority = priority
	}
	if req.MutedTags != nil {
		normalized, err := normalizeTags(*req.MutedTags)
		if err != nil {
			writeError(w, r, 422, "validation_failed", err.Error())
			return
		}
		x.MutedTags = normalized
	}

	err = tx.QueryRow(r.Context(),
		`UPDATE devices SET name=$1,identifier=$2,min_priority=$3,muted_tags=$4,updated_at=now() WHERE id=$5 RETURNING updated_at`,
		x.Name, x.Identifier, x.MinPriority, x.MutedTags, x.ID).Scan(new(time.Time))
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update device")
		return
	}

	if err := insertManagementEvent(r, tx, "device.updated", "device", x.ID, map[string]any{"id": x.ID, "name": x.Name, "identifier": x.Identifier}); err != nil {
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

	tag, err := tx.Exec(r.Context(), `UPDATE devices SET enabled=false,revoked_at=now(),fcm_token=NULL,fcm_disabled_at=now(),updated_at=now() WHERE id=$1 AND revoked_at IS NULL`, id)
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

func testDevice(db *pgxpool.Pool, vapidPublicKey, vapidPrivateKey, vapidSubject, dataEncryptionKey string, fcmSender *push.FCMSender, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "device_id")
	if !ok {
		return
	}
	var dev deviceRecord
	dev, err := scanDevice(db.QueryRow(r.Context(), deviceSelect+` WHERE id=$1 AND revoked_at IS NULL`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusNotFound, "not_found", "Device not found")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to load device")
		return
	}

	title := "Pulse 测试通知"
	body := "这是一条来自 Pulse 的接收端联通性测试消息。"
	priority := "normal"
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Prefer FCM when this device carries an active FCM registration token.
	var fcmToken string
	fcmErr := db.QueryRow(r.Context(),
		`SELECT fcm_token FROM devices WHERE id=$1 AND revoked_at IS NULL AND fcm_token IS NOT NULL AND fcm_disabled_at IS NULL`, dev.ID).Scan(&fcmToken)
	if fcmErr == nil && fcmToken != "" {
		if fcmSender == nil {
			writeError(w, r, 422, "test_failed", "服务端未配置 FCM 推送凭据")
			return
		}
		err := fcmSender.Send(ctx, fcmToken, map[string]string{
			"message_id": uuid.NewString(),
			"title":      title,
			"body":       body,
			"priority":   priority,
			"channel":    "test",
		}, priority)
		if err != nil {
			slog.Warn("device test fcm push failed", "device_id", dev.ID, "error", err)
			if errors.Is(err, push.ErrSubscriptionExpired) {
				_, _ = db.Exec(r.Context(), `UPDATE devices SET fcm_disabled_at=now(),updated_at=now() WHERE id=$1`, dev.ID)
				writeError(w, r, 422, "test_failed", "FCM 推送令牌已失效，请在手机端重新打开或登录 App")
			} else {
				writeError(w, r, 422, "test_failed", "FCM 测试发送失败，请检查服务端日志或网络连接")
			}
			return
		}
		writeJSON(w, 200, map[string]any{"data": map[string]any{"success": true, "message": "FCM 测试通知已成功发送"}})
		return
	}
	if fcmErr != nil && !errors.Is(fcmErr, pgx.ErrNoRows) {
		writeError(w, r, 500, "internal_error", "Unable to load device FCM token")
		return
	}

	var endpoint, p256dhEnc, authEnc string
	err = db.QueryRow(r.Context(),
		`SELECT endpoint,p256dh,auth FROM push_subscriptions WHERE device_id=$1 AND disabled_at IS NULL ORDER BY created_at DESC LIMIT 1`, dev.ID).Scan(&endpoint, &p256dhEnc, &authEnc)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, 422, "test_failed", "本机尚未开启推送或订阅已失效，请在浏览器中开启推送")
		return
	}
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to load push subscription")
		return
	}
	if vapidPublicKey == "" || vapidPrivateKey == "" {
		writeError(w, r, 422, "test_failed", "服务端未配置 VAPID 密钥")
		return
	}
	p256dh, err := security.Decrypt(dataEncryptionKey, p256dhEnc)
	if err != nil {
		writeError(w, r, 422, "test_failed", "无法解密订阅密钥")
		return
	}
	auth, err := security.Decrypt(dataEncryptionKey, authEnc)
	if err != nil {
		writeError(w, r, 422, "test_failed", "无法解密订阅密钥")
		return
	}
	payloadBytes, _ := json.Marshal(map[string]any{
		"message_id": uuid.NewString(),
		"title":      title,
		"body":       body,
		"priority":   priority,
		"channel":    "test",
	})
	if err := push.Send(ctx, endpoint, p256dh, auth, string(payloadBytes), vapidSubject, vapidPublicKey, vapidPrivateKey); err != nil {
		slog.Warn("device test push failed", "device_id", dev.ID, "error", err)
		if errors.Is(err, push.ErrSubscriptionExpired) || strings.Contains(err.Error(), "subscription expired") {
			writeError(w, r, 422, "test_failed", "推送订阅已失效，请在浏览器中重新开启推送")
		} else {
			writeError(w, r, 422, "test_failed", "Web Push 测试发送失败，请检查推送订阅状态或服务端日志")
		}
		return
	}
	writeJSON(w, 200, map[string]any{"data": map[string]any{"success": true, "message": "测试通知已成功发送"}})
}

// validateFCMToken checks an FCM registration token before it is stored.
// Tokens are long opaque ASCII strings; reject empty, oversized or control
// byte payloads so nothing unexpected reaches the FCM API.
func validateFCMToken(token string) error {
	trimmed := strings.TrimSpace(token)
	if len(trimmed) < 10 || len(trimmed) > 4096 {
		return errors.New("fcm_token must be 10 to 4096 characters")
	}
	for _, r := range trimmed {
		if r < 0x20 || r > 0x7e {
			return errors.New("fcm_token must be printable ASCII")
		}
	}
	return nil
}

// unregisterDeviceFCM clears the stored FCM registration token (logout /
// uninstall). The device row itself stays; delivery simply stops.
func unregisterDeviceFCM(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "device_id")
	if !ok {
		return
	}
	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to unregister FCM token")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	tag, err := tx.Exec(r.Context(), `UPDATE devices SET fcm_token=NULL,fcm_disabled_at=NULL,updated_at=now() WHERE id=$1 AND revoked_at IS NULL`, id)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to unregister FCM token")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, r, 404, "not_found", "Device not found")
		return
	}
	if err := insertManagementEvent(r, tx, "device.updated", "device", id, map[string]any{"id": id, "fcm_enabled": false}); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to record device event")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to unregister FCM token")
		return
	}
	writeJSON(w, 200, map[string]any{"data": map[string]any{"id": id, "fcm_enabled": false}})
}
