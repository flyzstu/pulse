package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pulse/pulse-server/internal/push"
	"github.com/pulse/pulse-server/internal/security"
)

type destinationInput struct {
	Name        string          `json:"name,omitempty"`
	Type        string          `json:"type"`
	Enabled     *bool           `json:"enabled,omitempty"`
	Config      json.RawMessage `json:"config,omitempty"`
	MinPriority string          `json:"min_priority,omitempty"`
}

type normalizedDestination struct {
	Name        string
	Type        string
	Enabled     bool
	Config      []byte
	MinPriority string
}

type updateDestinationRequest struct {
	Name        *string         `json:"name,omitempty"`
	Type        *string         `json:"type,omitempty"`
	Enabled     *bool           `json:"enabled,omitempty"`
	Config      json.RawMessage `json:"config,omitempty"`
	MinPriority *string         `json:"min_priority,omitempty"`
}

const encPrefix = "enc:v1:"

// destinationSecretKeys lists config keys whose string values must be
// envelope-encrypted at rest and decrypted before use.
func destinationSecretKeys(typ string) []string {
	switch typ {
	case "bark":
		return []string{"device_key", "bark_key"}
	case "ntfy":
		return []string{"token", "ntfy_token"}
	case "webhook":
		return []string{"url", "webhook_url"}
	}
	return nil
}

// encryptDestinationConfig encrypts sensitive string fields (per type) in
// place with a clear enc:v1: prefix. Non-string values and already-prefixed
// values are left untouched.
func encryptDestinationConfig(dataKey, typ string, cfg map[string]any) error {
	if dataKey == "" {
		return nil
	}
	for _, key := range destinationSecretKeys(typ) {
		if val, ok := cfg[key].(string); ok && val != "" && !strings.HasPrefix(val, encPrefix) {
			enc, err := security.Encrypt(dataKey, val)
			if err != nil {
				return err
			}
			cfg[key] = encPrefix + enc
		}
	}
	if typ == "webhook" {
		if headers, ok := cfg["headers"].(map[string]any); ok {
			for k, v := range headers {
				if s, ok := v.(string); ok && s != "" && !strings.HasPrefix(s, encPrefix) {
					enc, err := security.Encrypt(dataKey, s)
					if err != nil {
						return err
					}
					headers[k] = encPrefix + enc
				}
			}
		}
	}
	return nil
}

// DecryptDestinationConfig returns a copy of cfg with every enc:v1:-prefixed
// string value decrypted. Unprefixed legacy plaintext values pass through
// unchanged so existing rows keep working with zero downtime.
func DecryptDestinationConfig(dataKey string, cfg map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(cfg))
	for k, v := range cfg {
		out[k] = v
	}
	for k, v := range out {
		s, ok := v.(string)
		if !ok || !strings.HasPrefix(s, encPrefix) {
			continue
		}
		dec, err := security.Decrypt(dataKey, strings.TrimPrefix(s, encPrefix))
		if err != nil {
			return nil, fmt.Errorf("decrypt config field %q: %w", k, err)
		}
		out[k] = dec
	}
	if headers, ok := out["headers"].(map[string]any); ok {
		newHeaders := make(map[string]any, len(headers))
		for hk, hv := range headers {
			if s, ok := hv.(string); ok && strings.HasPrefix(s, encPrefix) {
				dec, err := security.Decrypt(dataKey, strings.TrimPrefix(s, encPrefix))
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

// redactAndDecryptConfig returns the redacted view of a stored config for
// API responses: sensitive keys are masked, remaining enc:v1: values are
// decrypted so clients see usable non-secret fields (e.g. webhook URL host).
func redactAndDecryptConfig(dataKey, typ string, raw []byte) map[string]any {
	redacted := redactDestinationConfig(typ, raw)
	if dataKey == "" {
		return redacted
	}
	decrypted, err := DecryptDestinationConfig(dataKey, redacted)
	if err != nil {
		// Redacted values are already "***"; any remaining ciphertext that
		// fails to decrypt is masked rather than leaked.
		for k, v := range redacted {
			if s, ok := v.(string); ok && strings.HasPrefix(s, encPrefix) {
				redacted[k] = "***"
			}
		}
		return redacted
	}
	return decrypted
}

func registerChannelDestinationRoutes(r chi.Router, db *pgxpool.Pool, dataKey string) {
	r.Get("/channels/{channel_id}/destinations", func(w http.ResponseWriter, r *http.Request) { listChannelDestinations(db, dataKey, w, r) })
	r.Post("/channels/{channel_id}/destinations", func(w http.ResponseWriter, r *http.Request) { createChannelDestination(db, dataKey, w, r) })
	r.Patch("/channels/{channel_id}/destinations/{destination_id}", func(w http.ResponseWriter, r *http.Request) { updateChannelDestination(db, dataKey, w, r) })
	r.Delete("/channels/{channel_id}/destinations/{destination_id}", func(w http.ResponseWriter, r *http.Request) { deleteChannelDestination(db, w, r) })
	r.Post("/channels/{channel_id}/destinations/{destination_id}/test", func(w http.ResponseWriter, r *http.Request) { testChannelDestination(db, dataKey, w, r) })
}

func normalizeDestinationInput(input destinationInput) (normalizedDestination, error) {
	name := strings.TrimSpace(input.Name)
	typ := strings.ToLower(strings.TrimSpace(input.Type))
	if typ != "bark" && typ != "ntfy" && typ != "webhook" {
		return normalizedDestination{}, errors.New("destination type must be bark, ntfy, or webhook")
	}
	if name == "" {
		name = typ
	}
	if len(name) > 100 {
		return normalizedDestination{}, errors.New("destination name must not exceed 100 characters")
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	minPriority := strings.ToLower(strings.TrimSpace(input.MinPriority))
	if minPriority == "" {
		minPriority = "low"
	}
	if !contains([]string{"low", "normal", "high", "critical"}, minPriority) {
		return normalizedDestination{}, errors.New("invalid min_priority")
	}
	config := []byte("{}")
	if len(input.Config) > 0 {
		config = []byte(input.Config)
	}
	var probe map[string]any
	if err := json.Unmarshal(config, &probe); err != nil || probe == nil {
		return normalizedDestination{}, errors.New("destination config must be a JSON object")
	}
	if err := validateDestinationConfig(typ, probe); err != nil {
		return normalizedDestination{}, err
	}
	return normalizedDestination{Name: name, Type: typ, Enabled: enabled, Config: config, MinPriority: minPriority}, nil
}

func validateDestinationConfig(typ string, config map[string]any) error {
	nonEmpty := func(keys ...string) bool {
		for _, key := range keys {
			if value, ok := config[key].(string); ok && strings.TrimSpace(value) != "" {
				return true
			}
		}
		return false
	}
	firstString := func(keys ...string) string {
		for _, key := range keys {
			if value, ok := config[key].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
		return ""
	}
	// SSRF: reject destinations pointing at blocked hosts unless explicitly
	// allowlisted via PULSE_ALLOWED_OUTBOUND_HOSTS.
	checkURL := func(raw string) error {
		if raw == "" {
			return nil
		}
		u, err := url.ParseRequestURI(raw)
		if err != nil {
			return errors.New("invalid URL")
		}
		hostname := u.Hostname()
		if hostname == "" {
			return errors.New("URL host is required")
		}
		if err := push.ValidateOutboundHost(hostname); err != nil {
			return err
		}
		return nil
	}
	switch typ {
	case "bark":
		if !nonEmpty("device_key", "bark_key") {
			return errors.New("bark destination requires device_key")
		}
		if err := checkURL(firstString("server", "bark_server")); err != nil {
			return err
		}
	case "ntfy":
		if !nonEmpty("topic", "ntfy_topic") {
			return errors.New("ntfy destination requires topic")
		}
		if err := checkURL(firstString("server", "ntfy_server")); err != nil {
			return err
		}
	case "webhook":
		if !nonEmpty("url", "webhook_url") {
			return errors.New("webhook destination requires url")
		}
		if err := checkURL(firstString("url", "webhook_url")); err != nil {
			return err
		}
	}
	return nil
}

func insertDestination(ctx context.Context, tx pgx.Tx, dataKey string, channelID uuid.UUID, input destinationInput) (uuid.UUID, error) {
	normalized, err := normalizeDestinationInput(input)
	if err != nil {
		return uuid.Nil, err
	}
	var probe map[string]any
	if err := json.Unmarshal(normalized.Config, &probe); err == nil {
		if err := encryptDestinationConfig(dataKey, normalized.Type, probe); err != nil {
			return uuid.Nil, err
		}
		if encrypted, err := json.Marshal(probe); err == nil {
			normalized.Config = encrypted
		}
	}
	var id uuid.UUID
	err = tx.QueryRow(ctx,
		`INSERT INTO channel_destinations(channel_id,name,type,enabled,config,min_priority)
		 VALUES($1,$2,$3,$4,$5,$6) RETURNING id`,
		channelID, normalized.Name, normalized.Type, normalized.Enabled, json.RawMessage(normalized.Config), normalized.MinPriority).Scan(&id)
	return id, err
}

func listChannelDestinationRecords(ctx context.Context, q channelQuerier, dataKey string, channelID uuid.UUID) ([]map[string]any, error) {
	rows, err := q.Query(ctx,
		`SELECT id,name,type,enabled,config,min_priority,created_at,updated_at
		 FROM channel_destinations WHERE channel_id=$1 ORDER BY created_at ASC`, channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var name, typ, minPriority string
		var enabled bool
		var config []byte
		var createdAt, updatedAt time.Time
		if err := rows.Scan(&id, &name, &typ, &enabled, &config, &minPriority, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{
			"id": id, "channel_id": channelID, "name": name, "type": typ,
			"enabled": enabled, "config": redactAndDecryptConfig(dataKey, typ, config),
			"min_priority": minPriority, "created_at": createdAt, "updated_at": updatedAt,
		})
	}
	return items, rows.Err()
}

func redactDestinationConfig(typ string, raw []byte) map[string]any {
	config := map[string]any{}
	_ = json.Unmarshal(raw, &config)
	redact := func(keys ...string) {
		for _, key := range keys {
			if _, ok := config[key]; ok {
				config[key] = "***"
			}
		}
	}
	switch typ {
	case "bark":
		redact("device_key", "bark_key")
	case "ntfy":
		redact("token", "ntfy_token")
	case "webhook":
		redact("url", "webhook_url")
		if headers, ok := config["headers"].(map[string]any); ok {
			for key := range headers {
				headers[key] = "***"
			}
		}
	}
	return config
}

func listChannelDestinations(db *pgxpool.Pool, dataKey string, w http.ResponseWriter, r *http.Request) {
	channelID, ok := pathUUID(w, r, "channel_id")
	if !ok {
		return
	}
	items, err := listChannelDestinationRecords(r.Context(), db, dataKey, channelID)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to list destinations")
		return
	}
	writeJSON(w, 200, map[string]any{"data": items})
}

func createChannelDestination(db *pgxpool.Pool, dataKey string, w http.ResponseWriter, r *http.Request) {
	channelID, ok := pathUUID(w, r, "channel_id")
	if !ok {
		return
	}
	var input destinationInput
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, r, 400, "invalid_request", "Invalid request body: "+err.Error())
		return
	}
	var channelExists bool
	if err := db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM channels WHERE id=$1)`, channelID).Scan(&channelExists); err != nil || !channelExists {
		writeError(w, r, 404, "not_found", "Channel not found")
		return
	}
	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to create destination")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	id, err := insertDestination(r.Context(), tx, dataKey, channelID, input)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, 404, "not_found", "Channel not found")
		} else {
			writeError(w, r, 422, "validation_failed", err.Error())
		}
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to create destination")
		return
	}
	items, _ := listChannelDestinationRecords(r.Context(), db, dataKey, channelID)
	for _, item := range items {
		if item["id"] == id {
			writeJSON(w, 201, map[string]any{"data": item})
			return
		}
	}
	writeJSON(w, 201, map[string]any{"data": map[string]any{"id": id}})
}

func updateChannelDestination(db *pgxpool.Pool, dataKey string, w http.ResponseWriter, r *http.Request) {
	channelID, ok := pathUUID(w, r, "channel_id")
	if !ok {
		return
	}
	destinationID, ok := pathUUID(w, r, "destination_id")
	if !ok {
		return
	}
	var req updateDestinationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, 400, "invalid_request", "Invalid request body: "+err.Error())
		return
	}
	if req.Name == nil && req.Type == nil && req.Enabled == nil && len(req.Config) == 0 && req.MinPriority == nil {
		writeError(w, r, 400, "invalid_request", "At least one field is required")
		return
	}

	tx, err := db.Begin(r.Context())
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update destination")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	var name, typ, minPriority string
	var enabled bool
	var config []byte
	err = tx.QueryRow(r.Context(),
		`SELECT name,type,enabled,config,min_priority FROM channel_destinations WHERE id=$1 AND channel_id=$2 FOR UPDATE`,
		destinationID, channelID).Scan(&name, &typ, &enabled, &config, &minPriority)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, 404, "not_found", "Destination not found")
		return
	}
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to load destination")
		return
	}
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if name == "" || len(name) > 100 {
			writeError(w, r, 422, "validation_failed", "Name must be between 1 and 100 characters")
			return
		}
	}
	if req.Type != nil {
		typ = strings.ToLower(strings.TrimSpace(*req.Type))
		if typ != "bark" && typ != "ntfy" && typ != "webhook" {
			writeError(w, r, 422, "validation_failed", "destination type must be bark, ntfy, or webhook")
			return
		}
	}
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if req.MinPriority != nil {
		minPriority = strings.ToLower(strings.TrimSpace(*req.MinPriority))
		if !contains([]string{"low", "normal", "high", "critical"}, minPriority) {
			writeError(w, r, 422, "validation_failed", "Invalid min_priority")
			return
		}
	}
	merged, err := mergeDestinationConfig(config, req.Config)
	if err != nil {
		writeError(w, r, 422, "validation_failed", err.Error())
		return
	}
	var probe map[string]any
	if err := json.Unmarshal(merged, &probe); err != nil {
		writeError(w, r, 422, "validation_failed", "Destination config must be a JSON object")
		return
	}
	if err := validateDestinationConfig(typ, probe); err != nil {
		writeError(w, r, 422, "validation_failed", err.Error())
		return
	}
	if err := encryptDestinationConfig(dataKey, typ, probe); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to encrypt destination config")
		return
	}
	merged, err = json.Marshal(probe)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update destination")
		return
	}
	_, err = tx.Exec(r.Context(),
		`UPDATE channel_destinations SET name=$3,type=$4,enabled=$5,config=$6,min_priority=$7,updated_at=now() WHERE id=$1 AND channel_id=$2`,
		destinationID, channelID, name, typ, enabled, json.RawMessage(merged), minPriority)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update destination")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to update destination")
		return
	}
	items, _ := listChannelDestinationRecords(r.Context(), db, dataKey, channelID)
	for _, item := range items {
		if item["id"] == destinationID {
			writeJSON(w, 200, map[string]any{"data": item})
			return
		}
	}
	writeJSON(w, 200, map[string]any{"data": map[string]any{"id": destinationID}})
}

// mergeDestinationConfig merges a patch into the stored config. Redacted
// values ("***") and omitted keys keep their stored value; JSON null deletes.
func mergeDestinationConfig(existing []byte, patch json.RawMessage) ([]byte, error) {
	if len(patch) == 0 {
		return existing, nil
	}
	current := map[string]any{}
	if err := json.Unmarshal(existing, &current); err != nil {
		return nil, errors.New("stored destination config is invalid")
	}
	incoming := map[string]any{}
	if err := json.Unmarshal(patch, &incoming); err != nil || incoming == nil {
		return nil, errors.New("destination config must be a JSON object")
	}
	for key, value := range incoming {
		if value == nil {
			delete(current, key)
			continue
		}
		if text, ok := value.(string); ok && text == "***" {
			continue
		}
		if key == "headers" {
			patchHeaders, _ := value.(map[string]any)
			existingHeaders, _ := current["headers"].(map[string]any)
			if existingHeaders == nil {
				existingHeaders = map[string]any{}
			}
			for header, headerValue := range patchHeaders {
				if text, ok := headerValue.(string); ok && text == "***" {
					continue
				}
				existingHeaders[header] = headerValue
			}
			current["headers"] = existingHeaders
			continue
		}
		current[key] = value
	}
	return json.Marshal(current)
}

func deleteChannelDestination(db *pgxpool.Pool, w http.ResponseWriter, r *http.Request) {
	channelID, ok := pathUUID(w, r, "channel_id")
	if !ok {
		return
	}
	destinationID, ok := pathUUID(w, r, "destination_id")
	if !ok {
		return
	}
	tag, err := db.Exec(r.Context(), `DELETE FROM channel_destinations WHERE id=$1 AND channel_id=$2`, destinationID, channelID)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to delete destination")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, r, 404, "not_found", "Destination not found")
		return
	}
	w.WriteHeader(204)
}

func testChannelDestination(db *pgxpool.Pool, dataKey string, w http.ResponseWriter, r *http.Request) {
	channelID, ok := pathUUID(w, r, "channel_id")
	if !ok {
		return
	}
	destinationID, ok := pathUUID(w, r, "destination_id")
	if !ok {
		return
	}
	var typ string
	var config []byte
	err := db.QueryRow(r.Context(),
		`SELECT type,config FROM channel_destinations WHERE id=$1 AND channel_id=$2`, destinationID, channelID).Scan(&typ, &config)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, 404, "not_found", "Destination not found")
		return
	}
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to load destination")
		return
	}
	var body struct {
		Title    string `json:"title"`
		Body     string `json:"body"`
		Priority string `json:"priority"`
	}
	_ = decodeJSON(r, &body)
	if body.Title == "" {
		body.Title = "Pulse 测试通知"
	}
	if body.Body == "" {
		body.Body = "这是一条来自 Pulse 的通道联通性测试消息。"
	}
	if body.Priority == "" {
		body.Priority = "normal"
	}
	var cfgMap map[string]any
	if err := json.Unmarshal(config, &cfgMap); err != nil {
		writeError(w, r, 500, "internal_error", "Unable to load destination")
		return
	}
	decrypted, err := DecryptDestinationConfig(dataKey, cfgMap)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to decrypt destination config")
		return
	}
	config, err = json.Marshal(decrypted)
	if err != nil {
		writeError(w, r, 500, "internal_error", "Unable to load destination")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	switch typ {
	case "bark":
		err = push.SendBark(ctx, config, body.Title, body.Body, body.Priority, "test", "", nil)
	case "ntfy":
		err = push.SendNtfy(ctx, config, body.Title, body.Body, body.Priority, "test", "", nil)
	case "webhook":
		err = push.SendWebhook(ctx, config, uuid.Nil.String(), body.Title, body.Body, body.Priority, "test", map[string]any{"test": true})
	default:
		err = errors.New("unsupported destination type")
	}
	if err != nil {
		// Sanitize: never echo raw upstream response bodies to the client.
		msg := err.Error()
		if strings.Contains(msg, "rejected (HTTP") || strings.Contains(msg, "request failed") {
			writeError(w, r, http.StatusUnprocessableEntity, "test_failed", "Destination test failed")
		} else {
			writeError(w, r, http.StatusUnprocessableEntity, "test_failed", msg)
		}
		return
	}
	writeJSON(w, 200, map[string]any{"data": map[string]any{"success": true, "message": "Test notification delivered successfully"}})
}
