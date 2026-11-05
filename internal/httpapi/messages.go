package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

type message struct {
	ID         uuid.UUID      `json:"id"`
	Title      string         `json:"title"`
	Body       *string        `json:"body"`
	Source     sourceSummary  `json:"source"`
	Channel    string         `json:"channel"`
	Priority   string         `json:"priority"`
	Status     string         `json:"status"`
	Starred    bool           `json:"starred"`
	DedupKey   *string        `json:"dedup_key"`
	Payload    map[string]any `json:"payload"`
	CreatedAt  time.Time      `json:"created_at"`
	ReadAt     *time.Time     `json:"read_at"`
	ArchivedAt    *time.Time     `json:"archived_at"`
	TargetDevices []string       `json:"target_devices,omitempty"`
}

type sourceSummary struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Type string    `json:"type"`
}

type createMessageRequest struct {
	Title    string         `json:"title"`
	Body     *string        `json:"body,omitempty"`
	Channel  string         `json:"channel,omitempty"`
	Priority string         `json:"priority,omitempty"`
	DedupKey *string        `json:"dedup_key,omitempty"`
	Payload  map[string]any `json:"payload,omitempty"`
	Devices  []string       `json:"devices,omitempty"`
}

type updateMessageRequest struct {
	Status  *string `json:"status,omitempty"`
	Starred *bool   `json:"starred,omitempty"`
}

func createMessage(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	identity, _ := r.Context().Value(authContextKey{}).(authIdentity)
	if !identity.isSource {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "Source API key required")
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 128 {
		writeError(w, r, http.StatusBadRequest, "invalid_idempotency_key", "Idempotency-Key must be 8 to 128 characters")
		return
	}
	var req createMessageRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request body")
		return
	}
	if err := validateCreateMessage(&req); err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", err.Error())
		return
	}
	if req.Channel == "" {
		req.Channel = "general"
	}
	if req.Priority == "" {
		req.Priority = "normal"
	}
	if req.Payload == nil {
		req.Payload = map[string]any{}
	}
	canonical, _ := json.Marshal(req)
	requestHash := sha256.Sum256(canonical)

	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to create message")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	if _, err := tx.Exec(r.Context(), `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, identity.sourceID+":"+key); err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to create message")
		return
	}
	var existingHash []byte
	var existingSnapshot []byte
	err = tx.QueryRow(r.Context(), `SELECT request_hash,response_snapshot FROM idempotency_records WHERE source_id=$1 AND idempotency_key=$2`, identity.sourceID, key).Scan(&existingHash, &existingSnapshot)
	if err == nil {
		if !equalBytes(existingHash, requestHash[:]) {
			writeError(w, r, http.StatusConflict, "idempotency_conflict", "Idempotency-Key was already used with a different request")
			return
		}
		if err := tx.Commit(r.Context()); err != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to replay message")
			return
		}
		var snapshot message
		if err := json.Unmarshal(existingSnapshot, &snapshot); err != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to replay message")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": snapshot})
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to create message")
		return
	}
	var channelID uuid.UUID
	if err := tx.QueryRow(r.Context(), `SELECT id FROM channels WHERE slug=$1`, req.Channel).Scan(&channelID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusUnprocessableEntity, "invalid_channel", "Unknown channel")
		} else {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to create message")
		}
		return
	}
	var targetDeviceIDs []uuid.UUID
	cleanDevices := []string{}
	if len(req.Devices) > 0 {
		for _, d := range req.Devices {
			trimmed := strings.ToLower(strings.TrimSpace(d))
			if trimmed != "" {
				cleanDevices = append(cleanDevices, trimmed)
			}
		}
		if len(cleanDevices) > 0 {
			rows, err := tx.Query(r.Context(),
				`SELECT id FROM devices WHERE (identifier = ANY($1) OR id::text = ANY($1)) AND revoked_at IS NULL AND enabled = true`,
				cleanDevices)
			if err != nil {
				writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to query target devices")
				return
			}
			defer rows.Close()
			for rows.Next() {
				var devID uuid.UUID
				if err := rows.Scan(&devID); err == nil {
					targetDeviceIDs = append(targetDeviceIDs, devID)
				}
			}
			if len(targetDeviceIDs) == 0 {
				writeError(w, r, http.StatusUnprocessableEntity, "invalid_device", "No enabled target devices matched")
				return
			}
		}
	}

	var createdID uuid.UUID
	err = tx.QueryRow(r.Context(),
		`INSERT INTO messages (source_id, channel_id, title, body, priority, dedup_key, payload, target_devices) 
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`,
		identity.sourceID, channelID, req.Title, req.Body, req.Priority, req.DedupKey, req.Payload, cleanDevices).Scan(&createdID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to create message")
		return
	}
	msg, err := loadMessageTx(r, tx, createdID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to create message")
		return
	}
	if err := insertOutbox(r, tx, "message.created", "message", createdID, map[string]any{"message": msg}); err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to record message event")
		return
	}

	if len(targetDeviceIDs) > 0 {
		// Targeted mode: route only to target devices
		_, err = tx.Exec(r.Context(),
			`INSERT INTO delivery_attempts(message_id, subscription_id, device_id, status)
			 SELECT $1, p.id, d.id, 'pending'
			 FROM push_subscriptions p
			 JOIN devices d ON d.id=p.device_id
			 JOIN user_settings s ON s.singleton=true
			 WHERE d.id = ANY($2) AND d.enabled AND s.push_enabled AND d.delivery_type IN ('webpush', 'all')
			   AND p.disabled_at IS NULL
			   AND (p.expiration_time IS NULL OR p.expiration_time>(extract(epoch FROM now())*1000)::bigint)`,
			createdID, targetDeviceIDs)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to queue targeted push delivery")
			return
		}
		_, err = tx.Exec(r.Context(),
			`INSERT INTO delivery_attempts(message_id, device_id, status)
			 SELECT $1, d.id, 'pending'
			 FROM devices d
			 WHERE d.id = ANY($2) AND d.enabled AND d.delivery_type IN ('bark', 'webhook', 'all')
			   AND (d.delivery_config->>'bark_key' IS NOT NULL OR d.delivery_config->>'device_key' IS NOT NULL OR d.delivery_config->>'webhook_url' IS NOT NULL)`,
			createdID, targetDeviceIDs)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to queue targeted device delivery")
			return
		}
	} else {
		// Broadcast mode: route to devices subscribed to channel
		_, err = tx.Exec(r.Context(),
			`INSERT INTO delivery_attempts(message_id, subscription_id, device_id, status)
			 SELECT $1, p.id, d.id, 'pending'
			 FROM push_subscriptions p
			 JOIN devices d ON d.id=p.device_id
			 JOIN user_settings s ON s.singleton=true
			 JOIN device_channel_subscriptions sub ON sub.device_id=d.id AND sub.channel_id=$2
			 WHERE p.disabled_at IS NULL AND d.enabled AND s.push_enabled AND sub.enabled
			   AND d.delivery_type IN ('webpush', 'all')
			   AND array_position(ARRAY['low', 'normal', 'high', 'critical']::varchar[], $3::varchar) >= array_position(ARRAY['low', 'normal', 'high', 'critical']::varchar[], sub.min_priority)
			   AND (p.expiration_time IS NULL OR p.expiration_time>(extract(epoch FROM now())*1000)::bigint)`,
			createdID, channelID, req.Priority)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to queue push delivery")
			return
		}
		_, err = tx.Exec(r.Context(),
			`INSERT INTO delivery_attempts(message_id, device_id, status)
			 SELECT $1, d.id, 'pending'
			 FROM devices d
			 JOIN device_channel_subscriptions sub ON sub.device_id=d.id AND sub.channel_id=$2
			 WHERE d.enabled AND sub.enabled AND d.delivery_type IN ('bark', 'webhook', 'all')
			   AND array_position(ARRAY['low', 'normal', 'high', 'critical']::varchar[], $3::varchar) >= array_position(ARRAY['low', 'normal', 'high', 'critical']::varchar[], sub.min_priority)
			   AND (d.delivery_config->>'bark_key' IS NOT NULL OR d.delivery_config->>'device_key' IS NOT NULL OR d.delivery_config->>'webhook_url' IS NOT NULL)`,
			createdID, channelID, req.Priority)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to queue device delivery")
			return
		}
		// Global delivery targets
		_, err = tx.Exec(r.Context(),
			`INSERT INTO delivery_attempts(message_id, target_id, status)
			 SELECT $1, t.id, 'pending'
			 FROM delivery_targets t
			 WHERE t.enabled=true AND $2=ANY(t.priorities) AND (cardinality(t.channel_slugs)=0 OR $3=ANY(t.channel_slugs))`,
			createdID, req.Priority, req.Channel)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to queue target delivery")
			return
		}
	}
	snapshot, err := json.Marshal(msg)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to encode idempotency response")
		return
	}
	if _, err := tx.Exec(r.Context(), `INSERT INTO idempotency_records (source_id,idempotency_key,request_hash,message_id,response_snapshot) VALUES ($1,$2,$3,$4,$5)`, identity.sourceID, key, requestHash[:], createdID, snapshot); err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to record idempotency key")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to create message")
		return
	}
	w.Header().Set("Location", "/api/v1/messages/"+createdID.String())
	writeJSON(w, http.StatusCreated, map[string]any{"data": msg})
}

func validateCreateMessage(req *createMessageRequest) error {
	if strings.TrimSpace(req.Title) == "" || len(req.Title) > 200 {
		return errors.New("title must be 1 to 200 characters")
	}
	if req.Body != nil && len(*req.Body) > 20000 {
		return errors.New("body must not exceed 20000 characters")
	}
	if len(req.Channel) > 64 || (req.Channel != "" && len(req.Channel) < 1) {
		return errors.New("channel must be 1 to 64 characters")
	}
	if req.Priority != "" && !contains([]string{"low", "normal", "high", "critical"}, req.Priority) {
		return errors.New("invalid priority")
	}
	if req.DedupKey != nil && len(*req.DedupKey) > 256 {
		return errors.New("dedup_key must not exceed 256 characters")
	}
	if len(req.Devices) > 100 {
		return errors.New("devices cannot exceed 100 items")
	}
	return nil
}

func listMessages(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	limit, err := parseLimit(values.Get("limit"), 30, 100)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 100")
		return
	}
	for key := range values {
		if !contains([]string{"limit", "cursor", "status", "priority", "channel", "source_id", "starred", "q", "created_after", "created_before"}, key) {
			writeError(w, r, http.StatusBadRequest, "invalid_query", "Unknown message list parameter")
			return
		}
	}
	filter := map[string]string{}
	for _, name := range []string{"status", "priority", "channel", "source_id", "starred", "q", "created_after", "created_before"} {
		filter[name] = values.Get(name)
	}
	if filter["status"] != "" && !contains([]string{"unread", "read", "archived"}, filter["status"]) {
		writeError(w, r, http.StatusBadRequest, "invalid_status", "Invalid status")
		return
	}
	if filter["priority"] != "" && !contains([]string{"low", "normal", "high", "critical"}, filter["priority"]) {
		writeError(w, r, http.StatusBadRequest, "invalid_priority", "Invalid priority")
		return
	}
	if filter["source_id"] != "" {
		if _, err := uuid.Parse(filter["source_id"]); err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_source_id", "source_id must be a UUID")
			return
		}
	}
	if filter["starred"] != "" {
		if _, err := strconv.ParseBool(filter["starred"]); err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_starred", "starred must be boolean")
			return
		}
	}
	if len(filter["channel"]) > 64 || len(filter["q"]) > 200 {
		writeError(w, r, 400, "invalid_filter", "channel or q exceeds the contract limit")
		return
	}
	fingerprintData, _ := json.Marshal(filter)
	fingerprint := sha256.Sum256(fingerprintData)
	var before time.Time
	var beforeID uuid.UUID
	cursor := values.Get("cursor")
	if cursor != "" {
		if len(cursor) > 2048 {
			writeError(w, r, 400, "invalid_cursor", "Cursor is too long")
			return
		}
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_cursor", "Invalid cursor")
			return
		}
		var payload struct {
			CreatedAt   time.Time `json:"created_at"`
			ID          uuid.UUID `json:"id"`
			Fingerprint string    `json:"filter"`
		}
		if json.Unmarshal(decoded, &payload) != nil || payload.Fingerprint != fmtHex(fingerprint[:]) || payload.ID == uuid.Nil || payload.CreatedAt.IsZero() {
			writeError(w, r, http.StatusBadRequest, "invalid_cursor", "Cursor does not match request filters")
			return
		}
		before, beforeID = payload.CreatedAt, payload.ID
	}
	query := `SELECT m.id,m.title,m.body,s.id,s.name,s.type,c.slug,m.priority,m.status,m.starred,m.dedup_key,m.payload,m.created_at,m.read_at,m.archived_at,m.target_devices FROM messages m JOIN sources s ON s.id=m.source_id JOIN channels c ON c.id=m.channel_id WHERE m.deleted_at IS NULL`
	args := []any{}
	add := func(condition string, value any) {
		args = append(args, value)
		query += fmt.Sprintf(" AND "+condition, len(args))
	}
	if filter["status"] != "" {
		add("m.status=$%d", filter["status"])
	}
	if filter["priority"] != "" {
		add("m.priority=$%d", filter["priority"])
	}
	if filter["channel"] != "" {
		add("c.slug=$%d", filter["channel"])
	}
	if filter["source_id"] != "" {
		add("m.source_id=$%d", filter["source_id"])
	}
	if filter["starred"] != "" {
		starred, _ := strconv.ParseBool(filter["starred"])
		add("m.starred=$%d", starred)
	}
	if filter["q"] != "" {
		args = append(args, "%"+filter["q"]+"%")
		query += fmt.Sprintf(" AND (m.title ILIKE $%d OR coalesce(m.body,'') ILIKE $%d)", len(args), len(args))
	}
	if filter["created_after"] != "" {
		parsed, err := time.Parse(time.RFC3339, filter["created_after"])
		if err != nil {
			writeError(w, r, 400, "invalid_created_after", "Invalid created_after")
			return
		}
		add("m.created_at >= $%d", parsed)
	}
	if filter["created_before"] != "" {
		parsed, err := time.Parse(time.RFC3339, filter["created_before"])
		if err != nil {
			writeError(w, r, 400, "invalid_created_before", "Invalid created_before")
			return
		}
		add("m.created_at <= $%d", parsed)
	}
	if !before.IsZero() {
		args = append(args, before, beforeID)
		query += fmt.Sprintf(" AND (m.created_at,m.id) < ($%d,$%d)", len(args)-1, len(args))
	}
	args = append(args, limit+1)
	query += fmt.Sprintf(" ORDER BY m.created_at DESC,m.id DESC LIMIT $%d", len(args))
	rows, err := db.Query(r.Context(), query, args...)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to list messages")
		return
	}
	defer rows.Close()
	items := make([]message, 0, limit+1)
	for rows.Next() {
		var item message
		if err := scanMessage(rows, &item); err != nil {
			writeError(w, r, 500, "internal_error", "Unable to list messages")
			return
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		writeError(w, r, 500, "internal_error", "Unable to list messages")
		return
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	var next any
	if hasMore && len(items) > 0 {
		last := items[len(items)-1]
		data, _ := json.Marshal(map[string]any{"created_at": last.CreatedAt, "id": last.ID, "filter": fmtHex(fingerprint[:])})
		next = base64.RawURLEncoding.EncodeToString(data)
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items, "meta": map[string]any{"has_more": hasMore, "next_cursor": next}})
}

func getMessage(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "message_id")
	if !ok {
		return
	}
	item, err := loadMessage(r, db, id)
	if err != nil {
		writeError(w, r, http.StatusNotFound, "not_found", "Message not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}

func updateMessage(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "message_id")
	if !ok {
		return
	}
	var req updateMessageRequest
	if err := decodeJSON(r, &req); err != nil || (req.Status == nil && req.Starred == nil) {
		writeError(w, r, 400, "invalid_request", "At least one valid field is required")
		return
	}
	if req.Status != nil && !contains([]string{"unread", "read", "archived"}, *req.Status) {
		writeError(w, r, 422, "invalid_status", "Invalid message status")
		return
	}
	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update message")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	var oldStatus string
	var oldStarred bool
	err = tx.QueryRow(r.Context(), `SELECT status,starred FROM messages WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&oldStatus, &oldStarred)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, 404, "not_found", "Message not found")
		return
	}
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update message")
		return
	}
	newStatus := oldStatus
	if req.Status != nil {
		newStatus = *req.Status
	}
	if oldStatus != newStatus && !allowedTransition(oldStatus, newStatus) {
		writeError(w, r, 409, "invalid_transition", "Message status transition is not allowed")
		return
	}
	newStarred := oldStarred
	if req.Starred != nil {
		newStarred = *req.Starred
	}
	_, err = tx.Exec(r.Context(), `UPDATE messages SET status=$2,starred=$3,read_at=CASE WHEN $2='read' THEN COALESCE(read_at,now()) WHEN $2='unread' THEN NULL ELSE read_at END,archived_at=CASE WHEN $2='archived' THEN COALESCE(archived_at,now()) ELSE NULL END,updated_at=now() WHERE id=$1`, id, newStatus, newStarred)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update message")
		return
	}
	item, err := loadMessageTx(r, tx, id)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update message")
		return
	}
	eventType := "message.updated"
	if oldStatus != newStatus {
		switch newStatus {
		case "read":
			eventType = "message.read"
		case "unread":
			if oldStatus == "archived" {
				eventType = "message.restored"
			} else {
				eventType = "message.unread"
			}
		case "archived":
			eventType = "message.archived"
		}
	} else if oldStarred != newStarred {
		if newStarred {
			eventType = "message.starred"
		} else {
			eventType = "message.unstarred"
		}
	}
	if err := insertOutbox(r, tx, eventType, "message", id, map[string]any{"message": item}); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to record message event")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update message")
		return
	}
	writeJSON(w, 200, map[string]any{"data": item})
}

func deleteMessage(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "message_id")
	if !ok {
		return
	}
	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to delete message")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	tag, err := tx.Exec(r.Context(), `UPDATE messages SET deleted_at=now(),updated_at=now() WHERE id=$1 AND deleted_at IS NULL`, id)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to delete message")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, r, 404, "not_found", "Message not found")
		return
	}
	if err := insertOutbox(r, tx, "message.deleted", "message", id, map[string]any{"id": id}); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to record message event")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to delete message")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func getStats(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	var unread, total, archived, critical int64
	err := db.QueryRow(r.Context(), `SELECT count(*) FILTER(WHERE status='unread'),count(*),count(*) FILTER(WHERE status='archived'),count(*) FILTER(WHERE status='unread' AND priority='critical') FROM messages WHERE deleted_at IS NULL`).Scan(&unread, &total, &archived, &critical)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to load statistics")
		return
	}
	writeJSON(w, 200, map[string]any{"data": map[string]any{"unread": unread, "total": total, "archived": archived, "critical_unread": critical}})
}

func allowedTransition(from, to string) bool {
	switch from {
	case "unread":
		return to == "read" || to == "archived"
	case "read":
		return to == "unread" || to == "archived"
	case "archived":
		return to == "unread" || to == "read"
	}
	return false
}
func loadMessage(r *http.Request, db *pgxpool.Pool, id uuid.UUID) (message, error) {
	return loadMessageQuery(r, db, id)
}
func loadMessageTx(r *http.Request, tx pgx.Tx, id uuid.UUID) (message, error) {
	return loadMessageQuery(r, tx, id)
}

type messageQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func loadMessageQuery(r *http.Request, q messageQuerier, id uuid.UUID) (message, error) {
	var item message
	err := scanMessage(q.QueryRow(r.Context(), `SELECT m.id,m.title,m.body,s.id,s.name,s.type,c.slug,m.priority,m.status,m.starred,m.dedup_key,m.payload,m.created_at,m.read_at,m.archived_at,m.target_devices FROM messages m JOIN sources s ON s.id=m.source_id JOIN channels c ON c.id=m.channel_id WHERE m.id=$1 AND m.deleted_at IS NULL`, id), &item)
	return item, err
}
func scanMessage(row pgx.Row, item *message) error {
	var payload []byte
	err := row.Scan(&item.ID, &item.Title, &item.Body, &item.Source.ID, &item.Source.Name, &item.Source.Type, &item.Channel, &item.Priority, &item.Status, &item.Starred, &item.DedupKey, &payload, &item.CreatedAt, &item.ReadAt, &item.ArchivedAt, &item.TargetDevices)
	if err != nil {
		return err
	}
	return json.Unmarshal(payload, &item.Payload)
}
func insertOutbox(r *http.Request, tx pgx.Tx, typ, aggregate string, id uuid.UUID, data map[string]any) error {
	_, err := outbox.Insert(r.Context(), tx, typ, aggregate, id, data)
	return err
}
func decodeJSON(r *http.Request, dst any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, (2<<20)+1))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("request body must contain one JSON value")
	}
	return nil
}
func pathUUID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		writeError(w, r, 400, "invalid_id", name+" must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}
func parseLimit(raw string, defaultValue, max int) (int, error) {
	if raw == "" {
		return defaultValue, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > max {
		return 0, errors.New("invalid limit")
	}
	return n, nil
}
func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}
func equalBytes(a, b []byte) bool     { return len(a) == len(b) && subtleCompare(a, b) }
func subtleCompare(a, b []byte) bool  { return fmt.Sprintf("%x", a) == fmt.Sprintf("%x", b) }
func sha256Bytes(value []byte) []byte { sum := sha256.Sum256(value); return sum[:] }
func parseOptionalTime(v string) (*time.Time, error) {
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return nil, err
	}
	return &t, nil
}
