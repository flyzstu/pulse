package httpapi

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type issueTokenInput struct {
	Label       string   `json:"label,omitempty"`
	DefaultTags []string `json:"default_tags,omitempty"`
}

type updateTokenInput struct {
	Label            *string   `json:"label,omitempty"`
	DefaultTags      *[]string `json:"default_tags,omitempty"`
	BackfillUntagged bool      `json:"backfill_untagged,omitempty"`
}

type channelTokenRecord struct {
	ID          uuid.UUID  `json:"id"`
	ChannelID   uuid.UUID  `json:"channel_id"`
	Label       string     `json:"label"`
	DefaultTags []string   `json:"default_tags"`
	KeyPrefix   string     `json:"key_prefix"`
	CreatedAt   time.Time  `json:"created_at"`
	LastUsedAt  *time.Time `json:"last_used_at"`
	RevokedAt   *time.Time `json:"revoked_at"`
}

type createdChannelToken struct {
	ID          uuid.UUID `json:"id"`
	ChannelID   uuid.UUID `json:"channel_id"`
	Label       string    `json:"label"`
	DefaultTags []string  `json:"default_tags"`
	Key         string    `json:"key"`
	KeyPrefix   string    `json:"key_prefix"`
	CreatedAt   time.Time `json:"created_at"`
}

func registerChannelTokenRoutes(r chi.Router, db *pgxpool.Pool) {
	r.Get("/channels/{channel_id}/tokens", func(w http.ResponseWriter, r *http.Request) { listChannelTokens(db, w, r) })
	r.Post("/channels/{channel_id}/tokens", func(w http.ResponseWriter, r *http.Request) { createChannelToken(db, w, r) })
	r.Patch("/channels/{channel_id}/tokens/{token_id}", func(w http.ResponseWriter, r *http.Request) { updateChannelToken(db, w, r) })
	r.Delete("/channels/{channel_id}/tokens/{token_id}", func(w http.ResponseWriter, r *http.Request) { revokeChannelToken(db, w, r) })
	r.Post("/channels/{channel_id}/tokens/{token_id}/rotate", func(w http.ResponseWriter, r *http.Request) { rotateChannelToken(db, w, r) })
}

func issueChannelToken(ctx context.Context, tx pgx.Tx, channelID uuid.UUID, label string, defaultTags ...string) (*createdChannelToken, error) {
	token, err := newSecret("pch_")
	if err != nil {
		return nil, err
	}
	normalizedTags, err := normalizeTags(defaultTags)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256([]byte(token))
	prefix := token[:min(len(token), 12)]
	var created createdChannelToken
	err = tx.QueryRow(ctx,
		`INSERT INTO channel_tokens(channel_id,label,default_tags,key_hash,key_prefix) VALUES($1,$2,$3,$4,$5) RETURNING id,channel_id,label,default_tags,key_prefix,created_at`,
		channelID, label, normalizedTags, hash[:], prefix).Scan(&created.ID, &created.ChannelID, &created.Label, &created.DefaultTags, &created.KeyPrefix, &created.CreatedAt)
	if err != nil {
		return nil, err
	}
	if created.DefaultTags == nil {
		created.DefaultTags = []string{}
	}
	created.Key = token
	return &created, nil
}

func listChannelTokens(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	channelID, ok := pathUUID(w, r, "channel_id")
	if !ok {
		return
	}
	rows, err := db.Query(r.Context(),
		`SELECT id,channel_id,label,default_tags,key_prefix,created_at,last_used_at,revoked_at
		 FROM channel_tokens WHERE channel_id=$1 ORDER BY created_at DESC`, channelID)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to list channel tokens")
		return
	}
	defer rows.Close()
	items := []channelTokenRecord{}
	for rows.Next() {
		var x channelTokenRecord
		if err := rows.Scan(&x.ID, &x.ChannelID, &x.Label, &x.DefaultTags, &x.KeyPrefix, &x.CreatedAt, &x.LastUsedAt, &x.RevokedAt); err != nil {
			writeError(w, r, 500, "internal_error", "Unable to list channel tokens")
			return
		}
		if x.DefaultTags == nil {
			x.DefaultTags = []string{}
		}
		items = append(items, x)
	}
	writeJSON(w, 200, map[string]any{"data": items})
}

func createChannelToken(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	channelID, ok := pathUUID(w, r, "channel_id")
	if !ok {
		return
	}
	var req issueTokenInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, 400, "invalid_request", "Invalid request body: "+err.Error())
		return
	}
	defaultTags, err := normalizeTags(req.DefaultTags)
	if err != nil {
		writeError(w, r, 422, "validation_failed", err.Error())
		return
	}
	label := strings.TrimSpace(req.Label)
	var channelName string
	err = db.QueryRow(r.Context(), `SELECT name FROM channels WHERE id=$1`, channelID).Scan(&channelName)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, 404, "not_found", "Channel not found")
		return
	}
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to load channel")
		return
	}
	if label == "" {
		label = channelName + " sender"
	}
	if len(label) > 100 {
		writeError(w, r, 422, "validation_failed", "Label must not exceed 100 characters")
		return
	}
	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to create channel token")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	created, err := issueChannelToken(r.Context(), tx, channelID, label, defaultTags...)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to create channel token")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to create channel token")
		return
	}
	writeJSON(w, 201, map[string]any{"data": created})
}

func updateChannelToken(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	channelID, ok := pathUUID(w, r, "channel_id")
	if !ok {
		return
	}
	tokenID, ok := pathUUID(w, r, "token_id")
	if !ok {
		return
	}
	var req updateTokenInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, 400, "invalid_request", "Invalid request body: "+err.Error())
		return
	}
	if req.Label == nil && req.DefaultTags == nil {
		writeError(w, r, 400, "invalid_request", "At least one field is required")
		return
	}
	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update channel token")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	var x channelTokenRecord
	err = tx.QueryRow(r.Context(),
		`SELECT id,channel_id,label,default_tags,key_prefix,created_at,last_used_at,revoked_at
		 FROM channel_tokens WHERE id=$1 AND channel_id=$2 FOR UPDATE`,
		tokenID, channelID).Scan(&x.ID, &x.ChannelID, &x.Label, &x.DefaultTags, &x.KeyPrefix, &x.CreatedAt, &x.LastUsedAt, &x.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, 404, "not_found", "Channel token not found")
		return
	}
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to load channel token")
		return
	}
	if req.Label != nil {
		label := strings.TrimSpace(*req.Label)
		if label == "" || len(label) > 100 {
			writeError(w, r, 422, "validation_failed", "Label must be 1 to 100 characters")
			return
		}
		x.Label = label
	}
	if req.DefaultTags != nil {
		normalized, err := normalizeTags(*req.DefaultTags)
		if err != nil {
			writeError(w, r, 422, "validation_failed", err.Error())
			return
		}
		x.DefaultTags = normalized
	}
	if _, err := tx.Exec(r.Context(),
		`UPDATE channel_tokens SET label=$1, default_tags=$2 WHERE id=$3`,
		x.Label, x.DefaultTags, x.ID); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update channel token")
		return
	}
	var backfilled int64
	if req.BackfillUntagged && len(x.DefaultTags) > 0 {
		tag, err := tx.Exec(r.Context(),
			`UPDATE messages
			 SET tags = ARRAY(SELECT DISTINCT t FROM unnest(tags || $2::text[]) AS t ORDER BY t),
			     updated_at = now()
			 WHERE token_id = $1 AND deleted_at IS NULL AND cardinality(tags) = 0`,
			x.ID, x.DefaultTags)
		if err != nil {
			writeError(w, r, 500, "internal_error", "Unable to backfill message tags")
			return
		}
		backfilled = tag.RowsAffected()
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to commit channel token update")
		return
	}
	if x.DefaultTags == nil {
		x.DefaultTags = []string{}
	}
	writeJSON(w, 200, map[string]any{"data": x, "meta": map[string]any{"backfilled_messages": backfilled}})
}

func revokeChannelToken(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	channelID, ok := pathUUID(w, r, "channel_id")
	if !ok {
		return
	}
	tokenID, ok := pathUUID(w, r, "token_id")
	if !ok {
		return
	}
	tag, err := db.Exec(r.Context(),
		`UPDATE channel_tokens SET revoked_at=now() WHERE id=$1 AND channel_id=$2 AND revoked_at IS NULL`, tokenID, channelID)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to revoke channel token")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, r, 404, "not_found", "Channel token not found")
		return
	}
	w.WriteHeader(204)
}

func rotateChannelToken(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	channelID, ok := pathUUID(w, r, "channel_id")
	if !ok {
		return
	}
	tokenID, ok := pathUUID(w, r, "token_id")
	if !ok {
		return
	}
	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to rotate channel token")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	var label string
	var defaultTags []string
	err = tx.QueryRow(r.Context(),
		`SELECT label, default_tags FROM channel_tokens WHERE id=$1 AND channel_id=$2 AND revoked_at IS NULL FOR UPDATE`,
		tokenID, channelID).Scan(&label, &defaultTags)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, 404, "not_found", "Channel token not found")
		return
	}
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to load channel token")
		return
	}
	created, err := issueChannelToken(r.Context(), tx, channelID, label, defaultTags...)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to rotate channel token")
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE channel_tokens SET revoked_at=now() WHERE id=$1`, tokenID); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to rotate channel token")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to rotate channel token")
		return
	}
	writeJSON(w, 200, map[string]any{"data": created})
}
