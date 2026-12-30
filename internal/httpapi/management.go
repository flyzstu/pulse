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
	"github.com/pulse/pulse-server/internal/push"
)

type channelRecord struct {
	ID               uuid.UUID `json:"id"`
	Slug             string    `json:"slug"`
	Name             string    `json:"name"`
	Description      *string   `json:"description"`
	PushEnabled      bool      `json:"push_enabled"`
	PushScope        string    `json:"push_scope"`
	PushDeviceIDs    []string  `json:"push_device_ids"`
	TokenCount       int       `json:"token_count"`
	DestinationCount int       `json:"destination_count"`
	CreatedAt        time.Time `json:"created_at"`
}
type pushRecord struct {
	ID             uuid.UUID `json:"id"`
	DeviceID       uuid.UUID `json:"device_id"`
	Endpoint       string    `json:"endpoint"`
	ExpirationTime *int64    `json:"expiration_time"`
	CreatedAt      time.Time `json:"created_at"`
}

type createChannelRequest struct {
	Slug          string             `json:"slug"`
	Name          string             `json:"name"`
	Description   *string            `json:"description,omitempty"`
	PushEnabled   *bool              `json:"push_enabled,omitempty"`
	PushScope     string             `json:"push_scope,omitempty"`
	PushDeviceIDs []string           `json:"push_device_ids,omitempty"`
	Destinations  []destinationInput `json:"destinations,omitempty"`
	IssueToken    *issueTokenInput   `json:"issue_token,omitempty"`
}

type updateChannelRequest struct {
	Name          *string   `json:"name,omitempty"`
	Description   *string   `json:"description,omitempty"`
	PushEnabled   *bool     `json:"push_enabled,omitempty"`
	PushScope     *string   `json:"push_scope,omitempty"`
	PushDeviceIDs *[]string `json:"push_device_ids,omitempty"`
}

type mergeChannelRequest struct {
	TargetChannelID string  `json:"target_channel_id"`
	AddTag          *string `json:"add_tag,omitempty"`
	MoveTokens      *bool   `json:"move_tokens,omitempty"`
	DeleteSource    *bool   `json:"delete_source,omitempty"`
}

func insertManagementEvent(r *http.Request, tx pgx.Tx, eventType, aggregateType string, id uuid.UUID, data map[string]any) error {
	_, err := outbox.Insert(r.Context(), tx, eventType, aggregateType, id, data)
	return err
}

func registerManagementRoutes(r chi.Router, db *pgxpool.Pool, vapidPublicKey, vapidPrivateKey, vapidSubject, dataEncryptionKey string, fcmSender *push.FCMSender) {
	r.Get("/channels", func(w http.ResponseWriter, r *http.Request) { listChannels(db, w, r) })
	r.Post("/channels", func(w http.ResponseWriter, r *http.Request) { createChannel(db, dataEncryptionKey, w, r) })
	r.Get("/channels/{channel_id}", func(w http.ResponseWriter, r *http.Request) { getChannel(db, dataEncryptionKey, w, r) })
	r.Patch("/channels/{channel_id}", func(w http.ResponseWriter, r *http.Request) { updateChannel(db, dataEncryptionKey, w, r) })
	r.Delete("/channels/{channel_id}", func(w http.ResponseWriter, r *http.Request) { deleteChannel(db, w, r) })
	r.Post("/channels/{channel_id}/merge", func(w http.ResponseWriter, r *http.Request) { mergeChannel(db, w, r) })
	registerChannelTokenRoutes(r, db)
	registerChannelDestinationRoutes(r, db, dataEncryptionKey)
	r.Get("/devices", func(w http.ResponseWriter, r *http.Request) { listDevices(db, w, r) })
	r.Post("/devices/register", func(w http.ResponseWriter, r *http.Request) { registerDevice(db, w, r) })
	r.Post("/devices", func(w http.ResponseWriter, r *http.Request) { registerDevice(db, w, r) })
	r.Patch("/devices/{device_id}", func(w http.ResponseWriter, r *http.Request) { updateDevice(db, w, r) })
	r.Delete("/devices/{device_id}", func(w http.ResponseWriter, r *http.Request) { revokeDevice(db, w, r) })
	r.Delete("/devices/{device_id}/fcm", func(w http.ResponseWriter, r *http.Request) { unregisterDeviceFCM(db, w, r) })
	r.Post("/devices/{device_id}/test", func(w http.ResponseWriter, r *http.Request) {
		testDevice(db, vapidPublicKey, vapidPrivateKey, vapidSubject, dataEncryptionKey, fcmSender, w, r)
	})
}

const channelSelect = `SELECT c.id,c.slug,c.name,c.description,c.push_enabled,c.push_scope,c.created_at,
	(SELECT count(*)::int FROM channel_tokens t WHERE t.channel_id=c.id AND t.revoked_at IS NULL),
	(SELECT count(*)::int FROM channel_destinations d WHERE d.channel_id=c.id),
	COALESCE((SELECT array_agg(cpd.device_id::text) FROM channel_push_devices cpd WHERE cpd.channel_id=c.id), '{}')
	FROM channels c`

type channelQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

func scanChannel(row pgx.Row) (channelRecord, error) {
	var x channelRecord
	err := row.Scan(&x.ID, &x.Slug, &x.Name, &x.Description, &x.PushEnabled, &x.PushScope, &x.CreatedAt, &x.TokenCount, &x.DestinationCount, &x.PushDeviceIDs)
	return x, err
}

func listChannels(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(r.Context(), channelSelect+` ORDER BY c.slug`)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to list channels")
		return
	}
	defer rows.Close()
	items := []channelRecord{}
	for rows.Next() {
		x, err := scanChannel(rows)
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to list channels")
			return
		}
		items = append(items, x)
	}
	if rows.Err() != nil {
		writeError(w, r, 500, "internal_error", "Unable to list channels")
		return
	}
	writeJSON(w, 200, map[string]any{"data": items})
}

func getChannel(db *pgxpool.Pool, dataEncryptionKey string, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "channel_id")
	if !ok {
		return
	}
	x, err := loadChannel(r.Context(), db, id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, 404, "not_found", "Channel not found")
		return
	}
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to load channel")
		return
	}
	destinations, err := listChannelDestinationRecords(r.Context(), db, dataEncryptionKey, id)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to load destinations")
		return
	}
	writeJSON(w, 200, map[string]any{"data": map[string]any{"channel": x, "destinations": destinations}})
}

func loadChannel(ctx context.Context, q channelQuerier, id uuid.UUID) (channelRecord, error) {
	return scanChannel(q.QueryRow(ctx, channelSelect+` WHERE c.id=$1`, id))
}

func createChannel(db *pgxpool.Pool, dataEncryptionKey string, w http.ResponseWriter, r *http.Request) {
	var req createChannelRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, 400, "invalid_request", "Invalid request body: "+err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if !validSlug(req.Slug) || req.Name == "" || len(req.Name) > 100 || (req.Description != nil && len(*req.Description) > 500) {
		writeError(w, r, 422, "validation_failed", "Invalid channel fields")
		return
	}
	pushEnabled := true
	if req.PushEnabled != nil {
		pushEnabled = *req.PushEnabled
	}
	scope := strings.ToLower(strings.TrimSpace(req.PushScope))
	if scope == "" {
		scope = "all"
	}
	if scope != "all" && scope != "selected" {
		writeError(w, r, 422, "validation_failed", "push_scope must be all or selected")
		return
	}
	for _, input := range req.Destinations {
		if _, err := normalizeDestinationInput(input); err != nil {
			writeError(w, r, 422, "validation_failed", err.Error())
			return
		}
	}

	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to create channel")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	var id uuid.UUID
	err = tx.QueryRow(r.Context(),
		`INSERT INTO channels(slug,name,description,push_enabled,push_scope) VALUES($1,$2,$3,$4,$5) RETURNING id`,
		req.Slug, req.Name, req.Description, pushEnabled, scope).Scan(&id)
	if err != nil {
		writeError(w, r, 409, "conflict", "Channel slug already exists")
		return
	}
	if scope == "selected" {
		if err := replaceChannelPushDevices(r.Context(), tx, id, req.PushDeviceIDs); err != nil {
			writeError(w, r, 422, "validation_failed", err.Error())
			return
		}
	}
	for _, input := range req.Destinations {
		if _, err := insertDestination(r.Context(), tx, dataEncryptionKey, id, input); err != nil {
			writeError(w, r, 422, "validation_failed", err.Error())
			return
		}
	}
	var issued *createdChannelToken
	if req.IssueToken != nil {
		label := strings.TrimSpace(req.IssueToken.Label)
		if label == "" {
			label = req.Name + " sender"
		}
		if len(label) > 100 {
			label = label[:100]
		}
		issued, err = issueChannelToken(r.Context(), tx, id, label)
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to issue channel token")
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to create channel")
		return
	}

	channel, err := loadChannel(r.Context(), db, id)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to load channel")
		return
	}
	destinations, _ := listChannelDestinationRecords(r.Context(), db, dataEncryptionKey, id)
	data := map[string]any{"channel": channel, "destinations": destinations}
	if issued != nil {
		data["token"] = issued
	}
	writeJSON(w, 201, map[string]any{"data": data})
}

func updateChannel(db *pgxpool.Pool, dataEncryptionKey string, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "channel_id")
	if !ok {
		return
	}
	var req updateChannelRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, 400, "invalid_request", "Invalid request body: "+err.Error())
		return
	}
	if req.Name == nil && req.Description == nil && req.PushEnabled == nil && req.PushScope == nil && req.PushDeviceIDs == nil {
		writeError(w, r, 400, "invalid_request", "At least one field is required")
		return
	}
	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		if trimmed == "" || len(trimmed) > 100 {
			writeError(w, r, 422, "validation_failed", "Name must be between 1 and 100 characters")
			return
		}
		*req.Name = trimmed
	}
	if req.Description != nil && len(*req.Description) > 500 {
		writeError(w, r, 422, "validation_failed", "Description must not exceed 500 characters")
		return
	}
	if req.PushScope != nil {
		scope := strings.ToLower(strings.TrimSpace(*req.PushScope))
		if scope != "all" && scope != "selected" {
			writeError(w, r, 422, "validation_failed", "push_scope must be all or selected")
			return
		}
		*req.PushScope = scope
	}

	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update channel")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	var currentScope string
	err = tx.QueryRow(r.Context(),
		`UPDATE channels SET name=COALESCE($2,name),description=COALESCE($3,description),push_enabled=COALESCE($4,push_enabled),push_scope=COALESCE($5,push_scope),updated_at=now() WHERE id=$1 RETURNING push_scope`,
		id, req.Name, req.Description, req.PushEnabled, req.PushScope).Scan(&currentScope)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, 404, "not_found", "Channel not found")
		return
	}
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update channel")
		return
	}
	if req.PushScope != nil && *req.PushScope == "all" {
		if _, err := tx.Exec(r.Context(), `DELETE FROM channel_push_devices WHERE channel_id=$1`, id); err != nil {
			writeError(w, r, 500, "internal_error", "Unable to update push devices")
			return
		}
	}
	if currentScope == "selected" && req.PushDeviceIDs != nil {
		if err := replaceChannelPushDevices(r.Context(), tx, id, *req.PushDeviceIDs); err != nil {
			writeError(w, r, 422, "validation_failed", err.Error())
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update channel")
		return
	}
	getChannel(db, dataEncryptionKey, w, r)
}

func replaceChannelPushDevices(ctx context.Context, tx pgx.Tx, channelID uuid.UUID, raw []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM channel_push_devices WHERE channel_id=$1`, channelID); err != nil {
		return err
	}
	seen := map[uuid.UUID]bool{}
	for _, value := range raw {
		deviceID, err := uuid.Parse(strings.TrimSpace(value))
		if err != nil {
			return errors.New("push_device_ids must contain UUIDs")
		}
		if seen[deviceID] {
			continue
		}
		seen[deviceID] = true
		// Disabled devices are tolerated here: delivery routing already skips
		// them (d.enabled), and rejecting the whole list made saving a channel
		// impossible whenever a previously subscribed device was disabled.
		tag, err := tx.Exec(ctx,
			`INSERT INTO channel_push_devices(channel_id,device_id) SELECT $1,id FROM devices WHERE id=$2 AND revoked_at IS NULL`,
			channelID, deviceID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errors.New("push_device_ids contains an unknown or revoked device")
		}
	}
	return nil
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
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to delete channel: "+err.Error())
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, r, 404, "not_found", "Channel not found")
		return
	}
	w.WriteHeader(204)
}

func mergeChannel(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	sourceID, ok := pathUUID(w, r, "channel_id")
	if !ok {
		return
	}
	var req mergeChannelRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request body: "+err.Error())
		return
	}
	targetID, err := uuid.Parse(strings.TrimSpace(req.TargetChannelID))
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "target_channel_id must be a valid UUID")
		return
	}
	if sourceID == targetID {
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "Source and target channels must be different")
		return
	}

	moveTokens := true
	if req.MoveTokens != nil {
		moveTokens = *req.MoveTokens
	}
	deleteSource := true
	if req.DeleteSource != nil {
		deleteSource = *req.DeleteSource
	}

	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to merge channel")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	var sourceSlug, targetSlug string
	if err := tx.QueryRow(r.Context(), `SELECT slug FROM channels WHERE id=$1 FOR UPDATE`, sourceID).Scan(&sourceSlug); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "not_found", "Source channel not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to load source channel")
		return
	}
	if err := tx.QueryRow(r.Context(), `SELECT slug FROM channels WHERE id=$1 FOR UPDATE`, targetID).Scan(&targetSlug); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "not_found", "Target channel not found")
			return
		}
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to load target channel")
		return
	}

	addedTag := ""
	if req.AddTag == nil {
		normalized, err := normalizeSingleTag(sourceSlug)
		if err != nil {
			writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", err.Error())
			return
		}
		addedTag = normalized
	} else if strings.TrimSpace(*req.AddTag) != "" {
		normalized, err := normalizeSingleTag(*req.AddTag)
		if err != nil {
			writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", err.Error())
			return
		}
		addedTag = normalized
	}

	if addedTag != "" {
		if _, err := tx.Exec(r.Context(),
			`UPDATE messages
			 SET tags = ARRAY(SELECT DISTINCT t FROM unnest(tags || ARRAY[$2]::text[]) AS t ORDER BY t),
			     updated_at = now()
			 WHERE channel_id = $1 AND deleted_at IS NULL`,
			sourceID, addedTag); err != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to tag source messages")
			return
		}
	}

	msgTag, err := tx.Exec(r.Context(),
		`UPDATE messages SET channel_id = $2, updated_at = now() WHERE channel_id = $1`,
		sourceID, targetID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to move messages")
		return
	}
	movedMessages := msgTag.RowsAffected()

	var movedTokens int64
	if moveTokens {
		var tokTagErr error
		if addedTag != "" {
			tokTag, err := tx.Exec(r.Context(),
				`UPDATE channel_tokens
				 SET channel_id = $2,
				     default_tags = ARRAY(SELECT DISTINCT t FROM unnest(default_tags || ARRAY[$3]::text[]) AS t ORDER BY t)
				 WHERE channel_id = $1 AND revoked_at IS NULL`,
				sourceID, targetID, addedTag)
			tokTagErr = err
			if err == nil {
				movedTokens = tokTag.RowsAffected()
			}
		} else {
			tokTag, err := tx.Exec(r.Context(),
				`UPDATE channel_tokens SET channel_id = $2 WHERE channel_id = $1 AND revoked_at IS NULL`,
				sourceID, targetID)
			tokTagErr = err
			if err == nil {
				movedTokens = tokTag.RowsAffected()
			}
		}
		if tokTagErr != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to move channel tokens")
			return
		}
	}

	if _, err := tx.Exec(r.Context(),
		`UPDATE user_settings SET default_channel_id = $2 WHERE default_channel_id = $1`,
		sourceID, targetID); err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to update default channel")
		return
	}

	sourceDeleted := false
	if deleteSource && sourceSlug != "general" {
		delTag, err := tx.Exec(r.Context(), `DELETE FROM channels WHERE id = $1 AND slug <> 'general'`, sourceID)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to delete source channel")
			return
		}
		sourceDeleted = delTag.RowsAffected() > 0
	}

	result := map[string]any{
		"source_channel_id":   sourceID,
		"source_channel_slug": sourceSlug,
		"target_channel_id":   targetID,
		"target_channel_slug": targetSlug,
		"moved_messages":      movedMessages,
		"moved_tokens":        movedTokens,
		"added_tag":           addedTag,
		"source_deleted":      sourceDeleted,
	}
	if movedMessages > 0 {
		if err := insertManagementEvent(r, tx, "message.updated", "message", uuid.Nil, result); err != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to record merge event")
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to commit channel merge")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": result})
}

func getSettings(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	var theme, channel string
	var quiet []byte
	err := db.QueryRow(r.Context(), `SELECT s.theme,COALESCE(c.slug,'general'),s.quiet_hours FROM user_settings s LEFT JOIN channels c ON c.id=s.default_channel_id WHERE singleton=true`).Scan(&theme, &channel, &quiet)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to load settings")
		return
	}
	var quietValue any
	if quiet != nil {
		_ = json.Unmarshal(quiet, &quietValue)
	}
	writeJSON(w, 200, map[string]any{"data": map[string]any{"theme": theme, "default_channel": channel, "quiet_hours": quietValue}})
}

func updateSettings(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	var req map[string]json.RawMessage
	if decodeJSON(r, &req) != nil || len(req) == 0 {
		writeError(w, r, 400, "invalid_request", "At least one settings field is required")
		return
	}
	var theme, channel *string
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
	_, err = tx.Exec(r.Context(), `UPDATE user_settings SET theme=COALESCE($1,theme),updated_at=now() WHERE singleton=true`, theme)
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
