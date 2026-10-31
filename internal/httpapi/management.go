package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulse/pulse-server/internal/outbox"
)

type sourceRecord struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Type        string     `json:"type"`
	Description *string    `json:"description"`
	Enabled     bool       `json:"enabled"`
	KeyPrefix   *string    `json:"key_prefix"`
	LastSeenAt  *time.Time `json:"last_seen_at"`
	CreatedAt   time.Time  `json:"created_at"`
}
type channelRecord struct {
	ID          uuid.UUID `json:"id"`
	Slug        string    `json:"slug"`
	Name        string    `json:"name"`
	Description *string   `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
}
type deviceRecord struct {
	ID             uuid.UUID  `json:"id"`
	InstallationID string     `json:"installation_id"`
	Name           string     `json:"name"`
	Platform       string     `json:"platform"`
	UserAgent      *string    `json:"user_agent"`
	Enabled        bool       `json:"enabled"`
	LastSeenAt     *time.Time `json:"last_seen_at"`
	CreatedAt      time.Time  `json:"created_at"`
}
type pushRecord struct {
	ID             uuid.UUID `json:"id"`
	DeviceID       uuid.UUID `json:"device_id"`
	Endpoint       string    `json:"endpoint"`
	ExpirationTime *int64    `json:"expiration_time"`
	CreatedAt      time.Time `json:"created_at"`
}

func insertManagementEvent(r *http.Request, tx pgx.Tx, eventType, aggregateType string, id uuid.UUID, data map[string]any) error {
	_, err := outbox.Insert(r.Context(), tx, eventType, aggregateType, id, data)
	return err
}

func registerManagementRoutes(r chi.Router, db *pgxpool.Pool) {
	r.Get("/sources", func(w http.ResponseWriter, r *http.Request) { listSources(db, w, r) })
	r.Post("/sources", func(w http.ResponseWriter, r *http.Request) { createSource(db, w, r) })
	r.Get("/sources/{source_id}", func(w http.ResponseWriter, r *http.Request) { getSource(db, w, r) })
	r.Patch("/sources/{source_id}", func(w http.ResponseWriter, r *http.Request) { updateSource(db, w, r) })
	r.Delete("/sources/{source_id}", func(w http.ResponseWriter, r *http.Request) { deleteSource(db, w, r) })
	r.Post("/sources/{source_id}/rotate-key", func(w http.ResponseWriter, r *http.Request) { rotateSourceKey(db, w, r) })
	r.Get("/channels", func(w http.ResponseWriter, r *http.Request) { listChannels(db, w, r) })
	r.Post("/channels", func(w http.ResponseWriter, r *http.Request) { createChannel(db, w, r) })
	r.Patch("/channels/{channel_id}", func(w http.ResponseWriter, r *http.Request) { updateChannel(db, w, r) })
	r.Delete("/channels/{channel_id}", func(w http.ResponseWriter, r *http.Request) { deleteChannel(db, w, r) })
	r.Get("/devices", func(w http.ResponseWriter, r *http.Request) { listDevices(db, w, r) })
	r.Post("/devices/register", func(w http.ResponseWriter, r *http.Request) { registerDevice(db, w, r) })
	r.Delete("/devices/{device_id}", func(w http.ResponseWriter, r *http.Request) { revokeDevice(db, w, r) })
}

func listSources(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(r.Context(), `SELECT s.id,s.name,s.type,s.description,s.enabled,a.key_prefix,s.last_seen_at,s.created_at FROM sources s LEFT JOIN LATERAL(SELECT key_prefix FROM api_keys WHERE source_id=s.id AND revoked_at IS NULL ORDER BY created_at DESC LIMIT 1)a ON true WHERE s.deleted_at IS NULL ORDER BY s.created_at DESC`)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to list sources")
		return
	}
	defer rows.Close()
	items := []sourceRecord{}
	for rows.Next() {
		var x sourceRecord
		if err := rows.Scan(&x.ID, &x.Name, &x.Type, &x.Description, &x.Enabled, &x.KeyPrefix, &x.LastSeenAt, &x.CreatedAt); err != nil {
			writeError(w, r, 500, "internal_error", "Unable to list sources")
			return
		}
		items = append(items, x)
	}
	if rows.Err() != nil {
		writeError(w, r, 500, "internal_error", "Unable to list sources")
		return
	}
	writeJSON(w, 200, map[string]any{"data": items})
}
func createSource(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string  `json:"name"`
		Type        string  `json:"type"`
		Description *string `json:"description,omitempty"`
	}
	if decodeJSON(r, &req) != nil || strings.TrimSpace(req.Name) == "" || len(req.Name) > 100 || !contains([]string{"http", "websocket", "agent", "system"}, req.Type) {
		writeError(w, r, 422, "validation_failed", "Invalid source fields")
		return
	}
	token, err := newSecret("psk_")
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to create source")
		return
	}
	hash := sha256.Sum256([]byte(token))
	prefix := token[:min(len(token), 12)]
	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to create source")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	var x sourceRecord
	err = tx.QueryRow(r.Context(), `INSERT INTO sources(name,type,description) VALUES($1,$2,$3) RETURNING id,name,type,description,enabled,created_at`, req.Name, req.Type, req.Description).Scan(&x.ID, &x.Name, &x.Type, &x.Description, &x.Enabled, &x.CreatedAt)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to create source")
		return
	}
	if _, err := tx.Exec(r.Context(), `INSERT INTO api_keys(source_id,key_hash,key_prefix) VALUES($1,$2,$3)`, x.ID, hash[:], prefix); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to create source key")
		return
	}
	if err := insertManagementEvent(r, tx, "source.created", "source", x.ID, map[string]any{"id": x.ID, "name": x.Name, "type": x.Type}); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to record source event")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to create source")
		return
	}
	writeJSON(w, 201, map[string]any{"data": map[string]any{"id": x.ID, "name": x.Name, "type": x.Type, "description": x.Description, "enabled": x.Enabled, "key_prefix": prefix, "last_seen_at": nil, "created_at": x.CreatedAt, "api_key": token}})
}
func getSource(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "source_id")
	if !ok {
		return
	}
	var x sourceRecord
	err := db.QueryRow(r.Context(), `SELECT s.id,s.name,s.type,s.description,s.enabled,a.key_prefix,s.last_seen_at,s.created_at FROM sources s LEFT JOIN LATERAL(SELECT key_prefix FROM api_keys WHERE source_id=s.id AND revoked_at IS NULL ORDER BY created_at DESC LIMIT 1)a ON true WHERE s.id=$1 AND s.deleted_at IS NULL`, id).Scan(&x.ID, &x.Name, &x.Type, &x.Description, &x.Enabled, &x.KeyPrefix, &x.LastSeenAt, &x.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, 404, "not_found", "Source not found")
		return
	}
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to load source")
		return
	}
	writeJSON(w, 200, map[string]any{"data": x})
}
func updateSource(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "source_id")
	if !ok {
		return
	}
	var req struct {
		Name        *string `json:"name,omitempty"`
		Description *string `json:"description,omitempty"`
		Enabled     *bool   `json:"enabled,omitempty"`
	}
	if decodeJSON(r, &req) != nil || (req.Name == nil && req.Description == nil && req.Enabled == nil) {
		writeError(w, r, 400, "invalid_request", "At least one field is required")
		return
	}
	if req.Name != nil && (strings.TrimSpace(*req.Name) == "" || len(*req.Name) > 100) || req.Description != nil && len(*req.Description) > 500 {
		writeError(w, r, 422, "validation_failed", "Invalid source fields")
		return
	}
	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update source")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	var updated sourceRecord
	err = tx.QueryRow(r.Context(), `UPDATE sources SET name=COALESCE($2,name),description=COALESCE($3,description),enabled=COALESCE($4,enabled),updated_at=now() WHERE id=$1 AND deleted_at IS NULL RETURNING id,name,type,description,enabled,last_seen_at,created_at`, id, req.Name, req.Description, req.Enabled).Scan(&updated.ID, &updated.Name, &updated.Type, &updated.Description, &updated.Enabled, &updated.LastSeenAt, &updated.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, 404, "not_found", "Source not found")
		return
	}
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update source")
		return
	}
	if err := insertManagementEvent(r, tx, "source.updated", "source", id, map[string]any{"id": id, "name": updated.Name, "type": updated.Type, "enabled": updated.Enabled}); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to record source event")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update source")
		return
	}
	getSource(db, w, r)
}
func deleteSource(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "source_id")
	if !ok {
		return
	}
	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to disable source")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	tag, err := tx.Exec(r.Context(), `UPDATE sources SET enabled=false,deleted_at=now(),updated_at=now() WHERE id=$1 AND deleted_at IS NULL`, id)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to disable source")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, r, 404, "not_found", "Source not found")
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE api_keys SET revoked_at=now() WHERE source_id=$1 AND revoked_at IS NULL`, id); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to revoke source keys")
		return
	}
	if err := insertManagementEvent(r, tx, "source.deleted", "source", id, map[string]any{"id": id}); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to record source event")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to disable source")
		return
	}
	w.WriteHeader(204)
}
func rotateSourceKey(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "source_id")
	if !ok {
		return
	}
	token, err := newSecret("psk_")
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to rotate source key")
		return
	}
	hash := sha256.Sum256([]byte(token))
	prefix := token[:min(len(token), 12)]
	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to rotate source key")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	tag, err := tx.Exec(r.Context(), `UPDATE api_keys SET revoked_at=now() WHERE source_id=$1 AND revoked_at IS NULL`, id)
	if err != nil || tag.RowsAffected() == 0 {
		writeError(w, r, 404, "not_found", "Source not found")
		return
	}
	_, err = tx.Exec(r.Context(), `INSERT INTO api_keys(source_id,key_hash,key_prefix) SELECT id,$2,$3 FROM sources WHERE id=$1 AND enabled AND deleted_at IS NULL`, id, hash[:], prefix)
	if err != nil {
		writeError(w, r, 404, "not_found", "Source not found")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to rotate source key")
		return
	}
	writeJSON(w, 200, map[string]any{"data": map[string]string{"api_key": token, "key_prefix": prefix}})
}

func listChannels(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(r.Context(), `SELECT id,slug,name,description,created_at FROM channels ORDER BY slug`)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to list channels")
		return
	}
	defer rows.Close()
	items := []channelRecord{}
	for rows.Next() {
		var x channelRecord
		if err := rows.Scan(&x.ID, &x.Slug, &x.Name, &x.Description, &x.CreatedAt); err != nil {
			writeError(w, r, 500, "internal_error", "Unable to list channels")
			return
		}
		items = append(items, x)
	}
	writeJSON(w, 200, map[string]any{"data": items})
}
func createChannel(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	var req struct {
		Slug        string  `json:"slug"`
		Name        string  `json:"name"`
		Description *string `json:"description,omitempty"`
	}
	if decodeJSON(r, &req) != nil || !validSlug(req.Slug) || strings.TrimSpace(req.Name) == "" || len(req.Name) > 100 {
		writeError(w, r, 422, "validation_failed", "Invalid channel fields")
		return
	}
	var x channelRecord
	err := db.QueryRow(r.Context(), `INSERT INTO channels(slug,name,description) VALUES($1,$2,$3) RETURNING id,slug,name,description,created_at`, req.Slug, req.Name, req.Description).Scan(&x.ID, &x.Slug, &x.Name, &x.Description, &x.CreatedAt)
	if err != nil {
		writeError(w, r, 409, "conflict", "Channel slug already exists")
		return
	}
	writeJSON(w, 201, map[string]any{"data": x})
}
func updateChannel(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "channel_id")
	if !ok {
		return
	}
	var req struct {
		Name        *string `json:"name,omitempty"`
		Description *string `json:"description,omitempty"`
	}
	if decodeJSON(r, &req) != nil || (req.Name == nil && req.Description == nil) {
		writeError(w, r, 400, "invalid_request", "At least one field is required")
		return
	}
	var x channelRecord
	err := db.QueryRow(r.Context(), `UPDATE channels SET name=COALESCE($2,name),description=COALESCE($3,description),updated_at=now() WHERE id=$1 RETURNING id,slug,name,description,created_at`, id, req.Name, req.Description).Scan(&x.ID, &x.Slug, &x.Name, &x.Description, &x.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, 404, "not_found", "Channel not found")
		return
	}
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update channel")
		return
	}
	writeJSON(w, 200, map[string]any{"data": x})
}
func deleteChannel(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "channel_id")
	if !ok {
		return
	}
	var active bool
	err := db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM messages WHERE channel_id=$1 AND deleted_at IS NULL)`, id).Scan(&active)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to delete channel")
		return
	}
	if active {
		writeError(w, r, 409, "channel_in_use", "Reassign active messages before deleting channel")
		return
	}
	var isDefault bool
	if err := db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM user_settings WHERE default_channel_id=$1)`, id).Scan(&isDefault); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to delete channel")
		return
	}
	if isDefault {
		writeError(w, r, 409, "channel_in_use", "Select another default channel before deleting this channel")
		return
	}
	tag, err := db.Exec(r.Context(), `DELETE FROM channels WHERE id=$1 AND slug<>'general'`, id)
	if err != nil || tag.RowsAffected() == 0 {
		writeError(w, r, 404, "not_found", "Channel not found")
		return
	}
	w.WriteHeader(204)
}

func listDevices(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(r.Context(), `SELECT id,installation_id,name,platform,user_agent,enabled,last_seen_at,created_at FROM devices WHERE revoked_at IS NULL ORDER BY last_seen_at DESC`)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to list devices")
		return
	}
	defer rows.Close()
	items := []deviceRecord{}
	for rows.Next() {
		var x deviceRecord
		if err := rows.Scan(&x.ID, &x.InstallationID, &x.Name, &x.Platform, &x.UserAgent, &x.Enabled, &x.LastSeenAt, &x.CreatedAt); err != nil {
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
	}
	if decodeJSON(r, &req) != nil || len(req.InstallationID) < 8 || len(req.InstallationID) > 128 || strings.TrimSpace(req.Name) == "" || len(req.Name) > 100 || !contains([]string{"web", "ios_pwa", "android_pwa", "desktop_pwa", "unknown"}, req.Platform) {
		writeError(w, r, 422, "validation_failed", "Invalid device fields")
		return
	}
	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to register device")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	var x deviceRecord
	var created bool
	err = tx.QueryRow(r.Context(), `INSERT INTO devices(installation_id,name,platform,user_agent) VALUES($1,$2,$3,$4) ON CONFLICT(installation_id) DO UPDATE SET name=EXCLUDED.name,platform=EXCLUDED.platform,user_agent=EXCLUDED.user_agent,enabled=true,revoked_at=NULL,last_seen_at=now(),updated_at=now() RETURNING id,installation_id,name,platform,user_agent,enabled,last_seen_at,created_at,(xmax=0)`, req.InstallationID, req.Name, req.Platform, req.UserAgent).Scan(&x.ID, &x.InstallationID, &x.Name, &x.Platform, &x.UserAgent, &x.Enabled, &x.LastSeenAt, &x.CreatedAt, &created)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to register device")
		return
	}
	if err := insertManagementEvent(r, tx, "device.updated", "device", x.ID, map[string]any{"id": x.ID, "enabled": x.Enabled, "platform": x.Platform}); err != nil {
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

func getSettings(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	var theme, channel string
	var enabled bool
	var quiet []byte
	err := db.QueryRow(r.Context(), `SELECT s.theme,c.slug,s.push_enabled,s.quiet_hours FROM user_settings s JOIN channels c ON c.id=s.default_channel_id WHERE singleton=true`).Scan(&theme, &channel, &enabled, &quiet)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to load settings")
		return
	}
	var quietValue any
	if quiet != nil {
		_ = json.Unmarshal(quiet, &quietValue)
	}
	writeJSON(w, 200, map[string]any{"data": map[string]any{"theme": theme, "default_channel": channel, "push_enabled": enabled, "quiet_hours": quietValue}})
}
func updateSettings(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	var req map[string]json.RawMessage
	if decodeJSON(r, &req) != nil || len(req) == 0 {
		writeError(w, r, 400, "invalid_request", "At least one settings field is required")
		return
	}
	var theme, channel *string
	var push *bool
	var quiet any
	for key, value := range req {
		switch key {
		case "theme":
			var v string
			if json.Unmarshal(value, &v) != nil || !contains([]string{"system", "light", "dark"}, v) {
				writeError(w, r, 422, "validation_failed", "Invalid theme")
				return
			}
			theme = &v
		case "default_channel":
			var v string
			if json.Unmarshal(value, &v) != nil || len(v) > 64 {
				writeError(w, r, 422, "validation_failed", "Invalid default_channel")
				return
			}
			channel = &v
		case "push_enabled":
			var v bool
			if json.Unmarshal(value, &v) != nil {
				writeError(w, r, 422, "validation_failed", "Invalid push_enabled")
				return
			}
			push = &v
		case "quiet_hours":
			if string(value) != "null" {
				var v map[string]json.RawMessage
				if json.Unmarshal(value, &v) != nil {
					writeError(w, r, 422, "validation_failed", "Invalid quiet_hours")
					return
				}
				for field := range v {
					if !contains([]string{"enabled", "start", "end", "timezone"}, field) {
						writeError(w, r, 422, "validation_failed", "Invalid quiet_hours field")
						return
					}
				}
				if raw, ok := v["enabled"]; ok {
					var enabled bool
					if json.Unmarshal(raw, &enabled) != nil {
						writeError(w, r, 422, "validation_failed", "Invalid quiet_hours.enabled")
						return
					}
				}
				for _, field := range []string{"start", "end"} {
					if raw, ok := v[field]; ok {
						var clock string
						if json.Unmarshal(raw, &clock) != nil || !validClock(clock) {
							writeError(w, r, 422, "validation_failed", "quiet_hours times must use HH:MM")
							return
						}
					}
				}
				if raw, ok := v["timezone"]; ok {
					var zone string
					if json.Unmarshal(raw, &zone) != nil {
						writeError(w, r, 422, "validation_failed", "Invalid quiet_hours.timezone")
						return
					}
					if _, err := time.LoadLocation(zone); err != nil {
						writeError(w, r, 422, "validation_failed", "Invalid quiet_hours.timezone")
						return
					}
				}
				decoded := map[string]any{}
				if err := json.Unmarshal(value, &decoded); err != nil {
					writeError(w, r, 422, "validation_failed", "Invalid quiet_hours")
					return
				}
				quiet = decoded
			}
		default:
			writeError(w, r, 400, "invalid_request", "Unknown settings field")
			return
		}
	}
	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update settings")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	if channel != nil {
		var channelID uuid.UUID
		err = tx.QueryRow(r.Context(), `SELECT id FROM channels WHERE slug=$1`, *channel).Scan(&channelID)
		if err != nil {
			writeError(w, r, 422, "validation_failed", "Unknown default channel")
			return
		}
		_, err = tx.Exec(r.Context(), `UPDATE user_settings SET default_channel_id=$1 WHERE singleton=true`, channelID)
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to update settings")
			return
		}
	}
	var quietJSON any
	if _, ok := req["quiet_hours"]; ok {
		if quiet != nil {
			quietJSON, _ = json.Marshal(quiet)
		}
		_, err = tx.Exec(r.Context(), `UPDATE user_settings SET quiet_hours=$1 WHERE singleton=true`, quietJSON)
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to update settings")
			return
		}
	}
	_, err = tx.Exec(r.Context(), `UPDATE user_settings SET theme=COALESCE($1,theme),push_enabled=COALESCE($2,push_enabled),updated_at=now() WHERE singleton=true`, theme, push)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update settings")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update settings")
		return
	}
	getSettings(db, w, r)
}

func replayEvents(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for key := range q {
		if !contains([]string{"after_sequence", "through_sequence", "limit"}, key) {
			writeError(w, r, 400, "invalid_query", "Unknown event query parameter")
			return
		}
	}
	if q.Get("after_sequence") == "" {
		writeError(w, r, 400, "invalid_sequence", "after_sequence is required")
		return
	}
	after, err := parseInt64(q.Get("after_sequence"))
	if err != nil || after < 0 {
		writeError(w, r, 400, "invalid_sequence", "after_sequence must be a nonnegative integer")
		return
	}
	limit, err := parseLimit(q.Get("limit"), 200, 500)
	if err != nil {
		writeError(w, r, 400, "invalid_limit", "limit must be between 1 and 500")
		return
	}
	through := int64(-1)
	if raw := q.Get("through_sequence"); raw != "" {
		through, err = parseInt64(raw)
		if err != nil || through < 0 || through < after {
			writeError(w, r, 400, "invalid_sequence", "through_sequence must be at least after_sequence")
			return
		}
	}
	latest, through, events, expired, err := readEventReplayPage(r.Context(), db, after, through, limit+1)
	if errors.Is(err, errFutureEventSequence) {
		writeError(w, r, 400, "invalid_sequence", "Requested event sequence is newer than the current high watermark")
		return
	}
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to replay events")
		return
	}
	if expired {
		writeError(w, r, 410, "cursor_expired", "Event history cursor expired; perform a full resync")
		return
	}
	hasMore := len(events) > limit
	if hasMore {
		events = events[:limit]
	}
	writeJSON(w, 200, map[string]any{"data": events, "meta": map[string]any{"has_more": hasMore, "next_cursor": nil, "latest_sequence": latest, "through_sequence": through}})
}

var errFutureEventSequence = errors.New("event sequence is newer than the current high watermark")

func readEventReplayPage(ctx context.Context, db *pgxpool.Pool, after, requestedThrough int64, limit int) (int64, int64, []wsEvent, bool, error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return 0, 0, nil, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(73421001)`); err != nil {
		return 0, 0, nil, false, err
	}
	var latest, expiredThrough int64
	if err := tx.QueryRow(ctx, `SELECT CASE WHEN is_called THEN last_value ELSE 0 END FROM outbox_event_sequence`).Scan(&latest); err != nil {
		return 0, 0, nil, false, err
	}
	if err := tx.QueryRow(ctx, `SELECT expired_through_sequence FROM event_retention WHERE singleton=true`).Scan(&expiredThrough); err != nil {
		return 0, 0, nil, false, err
	}
	through := requestedThrough
	if through < 0 {
		through = latest
	}
	if after > latest || through > latest {
		return latest, through, nil, false, errFutureEventSequence
	}
	if after < expiredThrough {
		if err := tx.Commit(ctx); err != nil {
			return 0, 0, nil, false, err
		}
		return latest, through, nil, true, nil
	}
	events, err := queryWSEvents(ctx, tx, after, through, limit)
	if err != nil {
		return 0, 0, nil, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, 0, nil, false, err
	}
	return latest, through, events, false, nil
}

func createWSTicket(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	token, err := newSecret("wst_")
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to issue WebSocket ticket")
		return
	}
	hash := sha256.Sum256([]byte(token))
	var expires time.Time
	err = db.QueryRow(r.Context(), `INSERT INTO ws_tickets(token_hash,expires_at) VALUES($1,now()+interval '60 seconds') RETURNING expires_at`, hash[:]).Scan(&expires)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to issue WebSocket ticket")
		return
	}
	writeJSON(w, 201, map[string]any{"data": map[string]any{"ticket": token, "expires_at": expires.UTC().Format(time.RFC3339Nano)}})
}
func newSecret(prefix string) (string, error) {
	data := make([]byte, 32)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(data), nil
}
func validSlug(slug string) bool {
	if len(slug) < 1 || len(slug) > 64 {
		return false
	}
	for i, c := range slug {
		valid := c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || (i > 0 && (c == '_' || c == '-'))
		if !valid {
			return false
		}
	}
	return slug[0] >= 'a' && slug[0] <= 'z' || slug[0] >= '0' && slug[0] <= '9'
}
func validClock(value string) bool {
	if len(value) != 5 || value[2] != ':' {
		return false
	}
	if _, err := strconv.Atoi(value[:2]); err != nil {
		return false
	}
	if _, err := strconv.Atoi(value[3:]); err != nil {
		return false
	}
	hour, _ := strconv.Atoi(value[:2])
	minute, _ := strconv.Atoi(value[3:])
	return hour >= 0 && hour < 24 && minute >= 0 && minute < 60
}

func parseInt64(value string) (int64, error) {
	return strconv.ParseInt(value, 10, 64)
}
