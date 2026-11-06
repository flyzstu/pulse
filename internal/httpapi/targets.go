package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulse/pulse-server/internal/push"
)

type deliveryTarget struct {
	ID           uuid.UUID       `json:"id"`
	Name         string          `json:"name"`
	Type         string          `json:"type"`
	Enabled      bool            `json:"enabled"`
	Config       json.RawMessage `json:"config"`
	Priorities   []string        `json:"priorities"`
	ChannelSlugs []string        `json:"channel_slugs"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

type createDeliveryTargetRequest struct {
	Name         string          `json:"name"`
	Type         string          `json:"type"`
	Enabled      *bool           `json:"enabled"`
	Config       json.RawMessage `json:"config"`
	Priorities   []string        `json:"priorities"`
	ChannelSlugs []string        `json:"channel_slugs"`
}

type updateDeliveryTargetRequest struct {
	Name         *string          `json:"name"`
	Type         *string          `json:"type"`
	Enabled      *bool            `json:"enabled"`
	Config       *json.RawMessage `json:"config"`
	Priorities   *[]string        `json:"priorities"`
	ChannelSlugs *[]string        `json:"channel_slugs"`
}

func registerDeliveryTargetRoutes(r chi.Router, db *pgxpool.Pool) {
	r.Get("/delivery-targets", func(w http.ResponseWriter, r *http.Request) { listDeliveryTargets(db, w, r) })
	r.Post("/delivery-targets", func(w http.ResponseWriter, r *http.Request) { createDeliveryTarget(db, w, r) })
	r.Get("/delivery-targets/{target_id}", func(w http.ResponseWriter, r *http.Request) { getDeliveryTarget(db, w, r) })
	r.Patch("/delivery-targets/{target_id}", func(w http.ResponseWriter, r *http.Request) { updateDeliveryTarget(db, w, r) })
	r.Delete("/delivery-targets/{target_id}", func(w http.ResponseWriter, r *http.Request) { deleteDeliveryTarget(db, w, r) })
	r.Post("/delivery-targets/{target_id}/test", func(w http.ResponseWriter, r *http.Request) { testDeliveryTarget(db, w, r) })
}

func listDeliveryTargets(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(r.Context(), `SELECT id, name, type, enabled, config, priorities, channel_slugs, created_at, updated_at FROM delivery_targets ORDER BY created_at ASC`)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to list delivery targets")
		return
	}
	defer rows.Close()

	items := []deliveryTarget{}
	for rows.Next() {
		var item deliveryTarget
		if err := rows.Scan(&item.ID, &item.Name, &item.Type, &item.Enabled, &item.Config, &item.Priorities, &item.ChannelSlugs, &item.CreatedAt, &item.UpdatedAt); err != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to list delivery targets")
			return
		}
		if item.Priorities == nil {
			item.Priorities = []string{}
		}
		if item.ChannelSlugs == nil {
			item.ChannelSlugs = []string{}
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to list delivery targets")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}

func createDeliveryTarget(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	var req createDeliveryTargetRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request body: "+err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if len(req.Name) < 1 || len(req.Name) > 100 {
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "Name must be between 1 and 100 characters")
		return
	}
	req.Type = strings.TrimSpace(strings.ToLower(req.Type))
	if req.Type != "bark" && req.Type != "ntfy" && req.Type != "webhook" {
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "Type must be one of 'bark', 'ntfy', 'webhook'")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if len(req.Config) == 0 {
		req.Config = json.RawMessage("{}")
	}
	var testConfig map[string]any
	if err := json.Unmarshal(req.Config, &testConfig); err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "Config must be a valid JSON object")
		return
	}
	priorities := req.Priorities
	if len(priorities) == 0 {
		priorities = []string{"low", "normal", "high", "critical"}
	}
	for _, p := range priorities {
		if !contains([]string{"low", "normal", "high", "critical"}, p) {
			writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "Invalid priority in priorities")
			return
		}
	}
	channelSlugs := req.ChannelSlugs
	if channelSlugs == nil {
		channelSlugs = []string{}
	}

	var item deliveryTarget
	err := db.QueryRow(r.Context(),
		`INSERT INTO delivery_targets (name, type, enabled, config, priorities, channel_slugs) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id, name, type, enabled, config, priorities, channel_slugs, created_at, updated_at`,
		req.Name, req.Type, enabled, req.Config, priorities, channelSlugs).Scan(
		&item.ID, &item.Name, &item.Type, &item.Enabled, &item.Config, &item.Priorities, &item.ChannelSlugs, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to create delivery target")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": item})
}

func getDeliveryTarget(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "target_id")
	if !ok {
		return
	}
	var item deliveryTarget
	err := db.QueryRow(r.Context(),
		`SELECT id, name, type, enabled, config, priorities, channel_slugs, created_at, updated_at FROM delivery_targets WHERE id=$1`, id).Scan(
		&item.ID, &item.Name, &item.Type, &item.Enabled, &item.Config, &item.Priorities, &item.ChannelSlugs, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "not_found", "Delivery target not found")
		} else {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to load delivery target")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}

func updateDeliveryTarget(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "target_id")
	if !ok {
		return
	}
	var req updateDeliveryTargetRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request body: "+err.Error())
		return
	}

	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to update delivery target")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	var item deliveryTarget
	err = tx.QueryRow(r.Context(),
		`SELECT id, name, type, enabled, config, priorities, channel_slugs, created_at, updated_at FROM delivery_targets WHERE id=$1 FOR UPDATE`, id).Scan(
		&item.ID, &item.Name, &item.Type, &item.Enabled, &item.Config, &item.Priorities, &item.ChannelSlugs, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "not_found", "Delivery target not found")
		} else {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to load delivery target")
		}
		return
	}

	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		if len(trimmed) < 1 || len(trimmed) > 100 {
			writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "Name must be between 1 and 100 characters")
			return
		}
		item.Name = trimmed
	}
	if req.Type != nil {
		trimmedType := strings.TrimSpace(strings.ToLower(*req.Type))
		if trimmedType != "bark" && trimmedType != "ntfy" && trimmedType != "webhook" {
			writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "Type must be one of 'bark', 'ntfy', 'webhook'")
			return
		}
		item.Type = trimmedType
	}
	if req.Enabled != nil {
		item.Enabled = *req.Enabled
	}
	if req.Config != nil {
		var testConfig map[string]any
		if err := json.Unmarshal(*req.Config, &testConfig); err != nil {
			writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "Config must be a valid JSON object")
			return
		}
		item.Config = *req.Config
	}
	if req.Priorities != nil {
		for _, p := range *req.Priorities {
			if !contains([]string{"low", "normal", "high", "critical"}, p) {
				writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "Invalid priority in priorities")
				return
			}
		}
		item.Priorities = *req.Priorities
	}
	if req.ChannelSlugs != nil {
		item.ChannelSlugs = *req.ChannelSlugs
	}

	err = tx.QueryRow(r.Context(),
		`UPDATE delivery_targets SET name=$1, type=$2, enabled=$3, config=$4, priorities=$5, channel_slugs=$6, updated_at=now() WHERE id=$7 RETURNING updated_at`,
		item.Name, item.Type, item.Enabled, item.Config, item.Priorities, item.ChannelSlugs, item.ID).Scan(&item.UpdatedAt)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to update delivery target")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to update delivery target")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}

func deleteDeliveryTarget(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "target_id")
	if !ok {
		return
	}
	tag, err := db.Exec(r.Context(), `DELETE FROM delivery_targets WHERE id=$1`, id)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to delete delivery target")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, r, http.StatusNotFound, "not_found", "Delivery target not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func testDeliveryTarget(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "target_id")
	if !ok {
		return
	}
	var item deliveryTarget
	err := db.QueryRow(r.Context(),
		`SELECT id, name, type, enabled, config, priorities, channel_slugs FROM delivery_targets WHERE id=$1`, id).Scan(
		&item.ID, &item.Name, &item.Type, &item.Enabled, &item.Config, &item.Priorities, &item.ChannelSlugs)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "not_found", "Delivery target not found")
		} else {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to load delivery target")
		}
		return
	}

	var reqBody struct {
		Title    string `json:"title"`
		Body     string `json:"body"`
		Priority string `json:"priority"`
	}
	_ = decodeJSON(r, &reqBody)
	title := reqBody.Title
	if title == "" {
		title = "Pulse 测试通知"
	}
	body := reqBody.Body
	if body == "" {
		body = "这是一条来自 Pulse 的通道联通性测试消息。"
	}
	priority := reqBody.Priority
	if priority == "" {
		priority = "normal"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	var sendErr error
	switch item.Type {
	case "bark":
		sendErr = push.SendBark(ctx, item.Config, title, body, priority, "test", "", nil)
	case "ntfy":
		sendErr = push.SendNtfy(ctx, item.Config, title, body, priority, "test", "", nil)
	case "webhook":
		sendErr = push.SendWebhook(ctx, item.Config, title, body, priority, "test", map[string]any{"test": true})
	default:
		sendErr = errors.New("unsupported target type: " + item.Type)
	}

	if sendErr != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "test_failed", sendErr.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"success": true, "message": "Test notification delivered successfully"}})
}
