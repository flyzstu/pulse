package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Replies are conversation entries under an ingested message. They never fan
// out to destinations or Web Push and never appear in the inbox list. Two
// author kinds exist: channel tokens reply as their label ("agent"), the
// dashboard session replies as the signed-in user ("user").
type replyResource struct {
	ID          uuid.UUID `json:"id"`
	MessageID   uuid.UUID `json:"message_id"`
	AuthorKind  string    `json:"author_kind"`
	AuthorLabel string    `json:"author_label"`
	Body        string    `json:"body"`
	CreatedAt   time.Time `json:"created_at"`
}

type createReplyRequest struct {
	Body string `json:"body"`
}

type replyAuthor struct {
	kind      string
	label     string
	tokenID   *uuid.UUID
	channelID *uuid.UUID
}

// replyIdentity authenticates a reply request. A valid channel Bearer token
// wins ("agent"); otherwise a valid dashboard session is accepted ("user").
// Session-authenticated writes must pass the same double-submit CSRF check as
// dashboardAuth, because replies endpoints are mounted outside that wrapper.
func replyIdentity(db *pgxpool.Pool, allowedOrigins []string, w http.ResponseWriter, r *http.Request) (replyAuthor, bool) {
	authorization := strings.Fields(r.Header.Get("Authorization"))
	if len(authorization) == 2 && strings.EqualFold(authorization[0], "Bearer") {
		hash := sha256.Sum256([]byte(authorization[1]))
		var author replyAuthor
		var tokenID uuid.UUID
		var channelID uuid.UUID
		err := db.QueryRow(r.Context(),
			`SELECT id, channel_id, label FROM channel_tokens WHERE key_hash=$1 AND revoked_at IS NULL`,
			hash[:]).Scan(&tokenID, &channelID, &author.label)
		if err != nil {
			writeError(w, r, http.StatusUnauthorized, "unauthorized", "Invalid channel token")
			return replyAuthor{}, false
		}
		_, _ = db.Exec(r.Context(), `UPDATE channel_tokens SET last_used_at=now() WHERE id=$1`, tokenID)
		author.kind = "agent"
		author.tokenID = &tokenID
		author.channelID = &channelID
		return author, true
	}
	token := cookieValue(r, "pulse_session")
	if token != "" {
		hash := sha256.Sum256([]byte(token))
		var valid bool
		err := db.QueryRow(r.Context(),
			`SELECT EXISTS (SELECT 1 FROM sessions WHERE token_hash=$1 AND revoked_at IS NULL AND expires_at>now())`,
			hash[:]).Scan(&valid)
		if err == nil && valid {
			if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
				csrfCookie := cookieValue(r, "pulse_csrf")
				csrfHeader := r.Header.Get("X-CSRF-Token")
				if csrfCookie == "" || csrfHeader == "" || subtle.ConstantTimeCompare([]byte(csrfCookie), []byte(csrfHeader)) != 1 || !sameOrigin(r, allowedOrigins) {
					writeError(w, r, http.StatusBadRequest, "csrf_failed", "CSRF validation failed")
					return replyAuthor{}, false
				}
			}
			return replyAuthor{kind: "user", label: "you"}, true
		}
	}
	writeError(w, r, http.StatusUnauthorized, "unauthorized", "Channel token or session required")
	return replyAuthor{}, false
}

func validateCreateReply(req *createReplyRequest) error {
	body := strings.TrimSpace(req.Body)
	if body == "" || len(body) > 20000 {
		return errors.New("body must be 1 to 20000 characters")
	}
	return nil
}

// createReply appends a reply under an existing message. An agent reply
// resurfaces the thread by flipping a read parent back to unread; the
// message.replied outbox event drives the usual WS cache invalidation.
func createReply(db *pgxpool.Pool, allowedOrigins []string, w http.ResponseWriter, r *http.Request) {
	parentID, ok := pathUUID(w, r, "message_id")
	if !ok {
		return
	}
	author, ok := replyIdentity(db, allowedOrigins, w, r)
	if !ok {
		return
	}
	var req createReplyRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request body")
		return
	}
	if err := validateCreateReply(&req); err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", err.Error())
		return
	}
	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to create reply")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	var parentChannelID uuid.UUID
	err = tx.QueryRow(r.Context(),
		`SELECT channel_id FROM messages WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`,
		parentID).Scan(&parentChannelID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusNotFound, "not_found", "Message not found")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to create reply")
		return
	}
	if author.kind == "agent" && (author.channelID == nil || parentChannelID != *author.channelID) {
		writeError(w, r, http.StatusNotFound, "not_found", "Message not found")
		return
	}
	reply, err := insertReply(r, tx, parentID, author, req.Body)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to create reply")
		return
	}
	if author.kind == "agent" {
		// Resurface the thread: unread again, read timestamp cleared. Archived
		// parents keep their archived status.
		if _, err := tx.Exec(r.Context(),
			`UPDATE messages SET status='unread', read_at=NULL, updated_at=now() WHERE id=$1 AND status='read'`,
			parentID); err != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to create reply")
			return
		}
	}
	if err := insertOutbox(r, tx, "message.replied", "message", parentID, map[string]any{"reply": reply}); err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to record reply event")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to create reply")
		return
	}
	w.Header().Set("Location", "/api/v1/messages/"+parentID.String()+"/replies/"+reply.ID.String())
	writeJSON(w, http.StatusCreated, map[string]any{"data": reply})
}

func listReplies(db *pgxpool.Pool, allowedOrigins []string, w http.ResponseWriter, r *http.Request) {
	parentID, ok := pathUUID(w, r, "message_id")
	if !ok {
		return
	}
	author, ok := replyIdentity(db, allowedOrigins, w, r)
	if !ok {
		return
	}
	values := r.URL.Query()
	limit, err := parseLimit(values.Get("limit"), 50, 200)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 200")
		return
	}
	for key := range values {
		if !contains([]string{"limit", "cursor"}, key) {
			writeError(w, r, http.StatusBadRequest, "invalid_query", "Unknown replies list parameter")
			return
		}
	}
	var after time.Time
	var afterID uuid.UUID
	cursor := values.Get("cursor")
	if cursor != "" {
		if len(cursor) > 2048 {
			writeError(w, r, http.StatusBadRequest, "invalid_cursor", "Cursor is too long")
			return
		}
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_cursor", "Invalid cursor")
			return
		}
		var payload struct {
			CreatedAt time.Time `json:"created_at"`
			ID        uuid.UUID `json:"id"`
		}
		if json.Unmarshal(decoded, &payload) != nil || payload.ID == uuid.Nil || payload.CreatedAt.IsZero() {
			writeError(w, r, http.StatusBadRequest, "invalid_cursor", "Invalid cursor")
			return
		}
		after, afterID = payload.CreatedAt, payload.ID
	}
	// Parent existence is checked with a cheap probe so unknown ids 404
	// instead of returning an empty page; agents only see their own
	// channel's messages.
	var parentChannelID uuid.UUID
	if err := db.QueryRow(r.Context(),
		`SELECT channel_id FROM messages WHERE id=$1 AND deleted_at IS NULL`,
		parentID).Scan(&parentChannelID); errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusNotFound, "not_found", "Message not found")
		return
	} else if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to list replies")
		return
	}
	if author.kind == "agent" && (author.channelID == nil || parentChannelID != *author.channelID) {
		writeError(w, r, http.StatusNotFound, "not_found", "Message not found")
		return
	}
	query := `SELECT id,message_id,author_kind,author_label,body,created_at FROM message_replies WHERE message_id=$1`
	args := []any{parentID}
	if !after.IsZero() {
		args = append(args, after, afterID)
		query += fmt.Sprintf(" AND (created_at,id) > ($%d,$%d)", len(args)-1, len(args))
	}
	args = append(args, limit+1)
	query += fmt.Sprintf(" ORDER BY created_at ASC,id ASC LIMIT $%d", len(args))
	rows, err := db.Query(r.Context(), query, args...)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to list replies")
		return
	}
	defer rows.Close()
	items := make([]replyResource, 0, limit+1)
	for rows.Next() {
		var item replyResource
		if err := rows.Scan(&item.ID, &item.MessageID, &item.AuthorKind, &item.AuthorLabel, &item.Body, &item.CreatedAt); err != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to list replies")
			return
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to list replies")
		return
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	var next any
	if hasMore && len(items) > 0 {
		last := items[len(items)-1]
		data, _ := json.Marshal(map[string]any{"created_at": last.CreatedAt, "id": last.ID})
		next = base64.RawURLEncoding.EncodeToString(data)
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items, "meta": map[string]any{"has_more": hasMore, "next_cursor": next}})
}

func insertReply(r *http.Request, tx pgx.Tx, parentID uuid.UUID, author replyAuthor, body string) (replyResource, error) {
	var reply replyResource
	err := tx.QueryRow(r.Context(),
		`INSERT INTO message_replies(message_id,author_kind,author_label,body) VALUES ($1,$2,$3,$4)
		 RETURNING id,message_id,author_kind,author_label,body,created_at`,
		parentID, author.kind, author.label, body).Scan(
		&reply.ID, &reply.MessageID, &reply.AuthorKind, &reply.AuthorLabel, &reply.Body, &reply.CreatedAt)
	return reply, err
}
