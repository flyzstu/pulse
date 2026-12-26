package integration

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
)

func errorCode(body map[string]any) string {
	if errBody, ok := body["error"].(map[string]any); ok {
		code, _ := errBody["code"].(string)
		return code
	}
	return ""
}

func listData(body map[string]any) []any {
	data, _ := body["data"].([]any)
	return data
}

func TestChannelValidationAndDuplicateSlug(t *testing.T) {
	rig := newTestRig(t)
	cases := []struct {
		name   string
		body   string
		status int
	}{
		{"duplicate slug", fmt.Sprintf(`{"slug":%q,"name":"dup"}`, rig.slug), http.StatusConflict},
		{"invalid slug", `{"slug":"Bad Slug","name":"x"}`, http.StatusUnprocessableEntity},
		{"empty name", `{"slug":"ok-slug-1","name":""}`, http.StatusUnprocessableEntity},
		{"long description", fmt.Sprintf(`{"slug":"ok-slug-2","name":"x","description":%q}`, strings.Repeat("a", 501)), http.StatusUnprocessableEntity},
		{"invalid push scope", `{"slug":"ok-slug-3","name":"x","push_scope":"none"}`, http.StatusUnprocessableEntity},
		{"invalid destination", `{"slug":"ok-slug-4","name":"x","destinations":[{"type":"bark","config":{}}]}`, http.StatusUnprocessableEntity},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, body, raw := rig.dashboard(http.MethodPost, "/api/v1/channels", tc.body)
			if status != tc.status {
				t.Fatalf("status=%d want %d body=%s", status, tc.status, raw)
			}
			if tc.status != http.StatusCreated && errorCode(body) == "" {
				t.Fatalf("missing error code: %v", body)
			}
		})
	}

	slug := fmt.Sprintf("valid-%d", time.Now().UnixNano())
	status, body, raw := rig.dashboard(http.MethodPost, "/api/v1/channels", fmt.Sprintf(`{"slug":%q,"name":"Valid"}`, slug))
	if status != http.StatusCreated {
		t.Fatalf("create status=%d %s", status, raw)
	}
	channelID := body["data"].(map[string]any)["channel"].(map[string]any)["id"].(string)
	if status, _, raw := rig.dashboard(http.MethodDelete, "/api/v1/channels/"+channelID, ""); status != http.StatusNoContent {
		t.Fatalf("cleanup status=%d %s", status, raw)
	}
}

func TestChannelPushScopeValidation(t *testing.T) {
	rig := newTestRig(t)
	device, _ := rig.addDevice("low")

	badSlug := fmt.Sprintf("scope-bad-%d", time.Now().UnixNano())
	status, body, _ := rig.dashboard(http.MethodPost, "/api/v1/channels",
		fmt.Sprintf(`{"slug":%q,"name":"bad","push_scope":"selected","push_device_ids":[%q]}`, badSlug, uuid.NewString()))
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("unknown device status=%d body=%v", status, body)
	}

	slug := fmt.Sprintf("scope-%d", time.Now().UnixNano())
	status, body, raw := rig.dashboard(http.MethodPost, "/api/v1/channels",
		fmt.Sprintf(`{"slug":%q,"name":"scoped","push_scope":"selected","push_device_ids":[%q]}`, slug, device))
	if status != http.StatusCreated {
		t.Fatalf("create status=%d %s", status, raw)
	}
	channelID := body["data"].(map[string]any)["channel"].(map[string]any)["id"].(string)
	defer func() { _, _, _ = rig.dashboard(http.MethodDelete, "/api/v1/channels/"+channelID, "") }()

	getIDs := func() []any {
		status, body, raw := rig.dashboard(http.MethodGet, "/api/v1/channels/"+channelID, "")
		if status != http.StatusOK {
			t.Fatalf("get status=%d %s", status, raw)
		}
		channel := body["data"].(map[string]any)["channel"].(map[string]any)
		ids, _ := channel["push_device_ids"].([]any)
		return ids
	}
	if ids := getIDs(); len(ids) != 1 || ids[0] != device.String() {
		t.Fatalf("push_device_ids=%v want [%s]", ids, device)
	}

	if status, _, raw := rig.dashboard(http.MethodPatch, "/api/v1/channels/"+channelID, `{"push_scope":"all"}`); status != http.StatusOK {
		t.Fatalf("switch to all status=%d %s", status, raw)
	}
	if ids := getIDs(); len(ids) != 0 {
		t.Fatalf("push_device_ids after all=%v want empty", ids)
	}

	status, _, _ = rig.dashboard(http.MethodPatch, "/api/v1/channels/"+channelID,
		fmt.Sprintf(`{"push_scope":"selected","push_device_ids":[%q]}`, uuid.NewString()))
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("invalid selected patch status=%d", status)
	}
	if ids := getIDs(); len(ids) != 0 {
		t.Fatalf("rollback failed, push_device_ids=%v", ids)
	}
}

func TestDestinationValidationAndRedaction(t *testing.T) {
	rig := newTestRig(t)
	base := fmt.Sprintf("/api/v1/channels/%s/destinations", rig.channelID)
	cases := []struct {
		name   string
		body   string
		status int
	}{
		{"bark missing key", `{"type":"bark","config":{}}`, http.StatusUnprocessableEntity},
		{"ntfy missing topic", `{"type":"ntfy","config":{"server":"https://ntfy.sh"}}`, http.StatusUnprocessableEntity},
		{"webhook missing url", `{"type":"webhook","config":{}}`, http.StatusUnprocessableEntity},
		{"invalid type", `{"type":"sms","config":{}}`, http.StatusUnprocessableEntity},
		{"invalid priority", `{"type":"bark","config":{"device_key":"k"},"min_priority":"urgent"}`, http.StatusUnprocessableEntity},
		{"config not object", `{"type":"bark","config":"nope"}`, http.StatusUnprocessableEntity},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, body, raw := rig.dashboard(http.MethodPost, base, tc.body)
			if status != tc.status {
				t.Fatalf("status=%d want %d body=%s", status, tc.status, raw)
			}
			if errorCode(body) == "" {
				t.Fatalf("missing error code: %v", body)
			}
		})
	}

	status, body, raw := rig.dashboard(http.MethodPost, base,
		`{"name":"bark","type":"bark","config":{"device_key":"secret-key","server":"https://bark.example","sound":"minuet"}}`)
	if status != http.StatusCreated {
		t.Fatalf("create bark status=%d %s", status, raw)
	}
	created := body["data"].(map[string]any)
	config := created["config"].(map[string]any)
	if config["device_key"] != "***" || config["server"] != "https://bark.example" {
		t.Fatalf("redacted bark config=%v", config)
	}
	var rawKey string
	if err := rig.pool.QueryRow(context.Background(),
		`SELECT config->>'device_key' FROM channel_destinations WHERE id=$1`, created["id"]).Scan(&rawKey); err != nil {
		t.Fatal(err)
	}
	if rawKey != "secret-key" {
		t.Fatalf("stored device_key=%q", rawKey)
	}

	status, body, raw = rig.dashboard(http.MethodPost, base,
		`{"name":"hook","type":"webhook","config":{"url":"https://hooks.example/secret","headers":{"Authorization":"Bearer abc"}}}`)
	if status != http.StatusCreated {
		t.Fatalf("create webhook status=%d %s", status, raw)
	}
	hookConfig := body["data"].(map[string]any)["config"].(map[string]any)
	headers := hookConfig["headers"].(map[string]any)
	if hookConfig["url"] != "***" || headers["Authorization"] != "***" {
		t.Fatalf("redacted webhook config=%v", hookConfig)
	}

	if status, _, _ := rig.dashboard(http.MethodDelete, base+"/"+uuid.NewString(), ""); status != http.StatusNotFound {
		t.Fatalf("delete unknown status=%d", status)
	}
}

func TestDestinationMergeSemantics(t *testing.T) {
	rig := newTestRig(t)
	base := fmt.Sprintf("/api/v1/channels/%s/destinations", rig.channelID)
	status, body, raw := rig.dashboard(http.MethodPost, base,
		`{"name":"bark","type":"bark","config":{"device_key":"secret-key","server":"https://a","sound":"minuet"}}`)
	if status != http.StatusCreated {
		t.Fatalf("create status=%d %s", status, raw)
	}
	destinationID := body["data"].(map[string]any)["id"].(string)
	path := base + "/" + destinationID

	if status, _, raw := rig.dashboard(http.MethodPatch, path, `{"name":"renamed"}`); status != http.StatusOK {
		t.Fatalf("rename status=%d %s", status, raw)
	}
	var key, server, sound string
	if err := rig.pool.QueryRow(context.Background(),
		`SELECT config->>'device_key',config->>'server',config->>'sound' FROM channel_destinations WHERE id=$1`, destinationID).
		Scan(&key, &server, &sound); err != nil {
		t.Fatal(err)
	}
	if key != "secret-key" || server != "https://a" || sound != "minuet" {
		t.Fatalf("rename changed config key=%q server=%q sound=%q", key, server, sound)
	}

	if status, _, raw := rig.dashboard(http.MethodPatch, path,
		`{"config":{"device_key":"***","server":"https://b"}}`); status != http.StatusOK {
		t.Fatalf("redacted patch status=%d %s", status, raw)
	}
	if err := rig.pool.QueryRow(context.Background(),
		`SELECT config->>'device_key',config->>'server' FROM channel_destinations WHERE id=$1`, destinationID).
		Scan(&key, &server); err != nil {
		t.Fatal(err)
	}
	if key != "secret-key" || server != "https://b" {
		t.Fatalf("merge semantics key=%q server=%q", key, server)
	}

	if status, _, raw := rig.dashboard(http.MethodPatch, path, `{"config":{"sound":null}}`); status != http.StatusOK {
		t.Fatalf("null patch status=%d %s", status, raw)
	}
	var hasSound bool
	if err := rig.pool.QueryRow(context.Background(),
		`SELECT config ? 'sound' FROM channel_destinations WHERE id=$1`, destinationID).Scan(&hasSound); err != nil {
		t.Fatal(err)
	}
	if hasSound {
		t.Fatal("null did not delete config key")
	}

	if status, _, raw := rig.dashboard(http.MethodPatch, path, `{"config":{"device_key":"new-secret"}}`); status != http.StatusOK {
		t.Fatalf("secret update status=%d %s", status, raw)
	}
	if err := rig.pool.QueryRow(context.Background(),
		`SELECT config->>'device_key' FROM channel_destinations WHERE id=$1`, destinationID).Scan(&key); err != nil {
		t.Fatal(err)
	}
	if key != "new-secret" {
		t.Fatalf("secret update stored %q", key)
	}
}

func TestDestinationDisabledAndCriticalThreshold(t *testing.T) {
	rig := newTestRig(t)
	destinationID := rig.addDestination("bark", `{"device_key":"k"}`, "low")
	if _, err := rig.pool.Exec(context.Background(),
		`UPDATE channel_destinations SET enabled=false WHERE id=$1`, destinationID); err != nil {
		t.Fatal(err)
	}
	disabled := rig.postMessage(rig.apiKey, "dest-disabled", `{"title":"disabled"}`)
	if _, dests := rig.attemptCounts(rig.messageID(disabled)); dests != 0 {
		t.Fatalf("disabled destination created %d attempts", dests)
	}

	if _, err := rig.pool.Exec(context.Background(),
		`UPDATE channel_destinations SET enabled=true,min_priority='critical' WHERE id=$1`, destinationID); err != nil {
		t.Fatal(err)
	}
	high := rig.postMessage(rig.apiKey, "dest-high", `{"title":"high","priority":"high"}`)
	if _, dests := rig.attemptCounts(rig.messageID(high)); dests != 0 {
		t.Fatalf("high below critical created %d attempts", dests)
	}
	critical := rig.postMessage(rig.apiKey, "dest-critical", `{"title":"critical","priority":"critical"}`)
	if _, dests := rig.attemptCounts(rig.messageID(critical)); dests != 1 {
		t.Fatalf("critical created %d attempts", dests)
	}
}

func TestPushSubscriptionStates(t *testing.T) {
	rig := newTestRig(t)
	disabledDevice, _ := rig.addDevice("low")
	disabledSub := rig.addSubscription(disabledDevice)
	if _, err := rig.pool.Exec(context.Background(),
		`UPDATE push_subscriptions SET disabled_at=now() WHERE id=$1`, disabledSub); err != nil {
		t.Fatal(err)
	}
	expiredDevice, _ := rig.addDevice("low")
	expiredSub := rig.addSubscription(expiredDevice)
	if _, err := rig.pool.Exec(context.Background(),
		`UPDATE push_subscriptions SET expiration_time=1 WHERE id=$1`, expiredSub); err != nil {
		t.Fatal(err)
	}
	validDevice, _ := rig.addDevice("low")
	rig.addSubscription(validDevice)

	result := rig.postMessage(rig.apiKey, "subscription-states", `{"title":"states"}`)
	if subs, _ := rig.attemptCounts(rig.messageID(result)); subs != 1 {
		t.Fatalf("push attempts=%d want only the valid subscription", subs)
	}
}

func TestDeviceRevokedSuppressed(t *testing.T) {
	rig := newTestRig(t)
	revoked, _ := rig.addDevice("low")
	rig.addSubscription(revoked)
	if _, err := rig.pool.Exec(context.Background(),
		`UPDATE devices SET enabled=false,revoked_at=now() WHERE id=$1`, revoked); err != nil {
		t.Fatal(err)
	}
	active, _ := rig.addDevice("low")
	rig.addSubscription(active)

	result := rig.postMessage(rig.apiKey, "device-revoked", `{"title":"revoked"}`)
	if subs, _ := rig.attemptCounts(rig.messageID(result)); subs != 1 {
		t.Fatalf("push attempts=%d want only the active device", subs)
	}
}

func TestMessageValidationAndUnknownFields(t *testing.T) {
	rig := newTestRig(t)
	longTitle := strings.Repeat("t", 201)
	longBody := strings.Repeat("b", 20001)
	cases := []struct {
		name   string
		key    string
		body   string
		status int
		code   string
	}{
		{"missing key", "", `{"title":"ok"}`, http.StatusBadRequest, "invalid_idempotency_key"},
		{"short key", "short", `{"title":"ok"}`, http.StatusBadRequest, "invalid_idempotency_key"},
		{"long key", strings.Repeat("k", 129), `{"title":"ok"}`, http.StatusBadRequest, "invalid_idempotency_key"},
		{"empty title", "validation-1", `{"title":" "}`, http.StatusUnprocessableEntity, "validation_failed"},
		{"long title", "validation-2", fmt.Sprintf(`{"title":%q}`, longTitle), http.StatusUnprocessableEntity, "validation_failed"},
		{"long body", "validation-3", fmt.Sprintf(`{"title":"ok","body":%q}`, longBody), http.StatusUnprocessableEntity, "validation_failed"},
		{"invalid priority", "validation-4", `{"title":"ok","priority":"urgent"}`, http.StatusUnprocessableEntity, "validation_failed"},
		{"long dedup", "validation-5", fmt.Sprintf(`{"title":"ok","dedup_key":%q}`, strings.Repeat("d", 257)), http.StatusUnprocessableEntity, "validation_failed"},
		{"devices removed", "validation-6", `{"title":"ok","devices":["x"]}`, http.StatusBadRequest, "invalid_request"},
		{"unknown field", "validation-7", `{"title":"ok","foo":"bar"}`, http.StatusBadRequest, "invalid_request"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := rig.postRaw(rig.apiKey, tc.key, tc.body)
			if result.status != tc.status || errorCode(result.body) != tc.code {
				t.Fatalf("status=%d code=%s body=%v", result.status, errorCode(result.body), result.body)
			}
		})
	}
}

func TestMessageListFiltersAndCursor(t *testing.T) {
	rig := newTestRig(t)
	rig.postMessage(rig.apiKey, "list-key-1", `{"title":"needle one","priority":"high"}`)
	second := rig.postMessage(rig.apiKey, "list-key-2", `{"title":"two","priority":"low"}`)
	rig.postMessage(rig.apiKey, "list-key-3", `{"title":"three","priority":"normal"}`)
	secondID := rig.messageID(second).String()
	if status, _, raw := rig.dashboard(http.MethodPatch, "/api/v1/messages/"+secondID, `{"starred":true}`); status != http.StatusOK {
		t.Fatalf("star status=%d %s", status, raw)
	}

	base := "/api/v1/messages?channel=" + url.QueryEscape(rig.slug)
	total := 3
	cases := []struct {
		query  string
		want   int
		status int
	}{
		{"&priority=high", 1, http.StatusOK},
		{"&starred=true", 1, http.StatusOK},
		{"&q=needle", 1, http.StatusOK},
		{"&status=unread", total, http.StatusOK},
		{"&priority=urgent", 0, http.StatusBadRequest},
		{"&source_id=" + uuid.NewString(), 0, http.StatusBadRequest},
	}
	for _, tc := range cases {
		status, body, raw := rig.dashboard(http.MethodGet, base+tc.query, "")
		if status != tc.status {
			t.Fatalf("query %s status=%d want %d %s", tc.query, status, tc.status, raw)
		}
		if tc.status == http.StatusOK && len(listData(body)) != tc.want {
			t.Fatalf("query %s returned %d items want %d", tc.query, len(listData(body)), tc.want)
		}
	}

	// Walk the cursor across three pages.
	seen := map[string]bool{}
	cursor := ""
	for page := 0; page < 3; page++ {
		path := base + "&limit=1"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		status, body, raw := rig.dashboard(http.MethodGet, path, "")
		if status != http.StatusOK {
			t.Fatalf("page %d status=%d %s", page, status, raw)
		}
		items := listData(body)
		if len(items) != 1 {
			t.Fatalf("page %d items=%d", page, len(items))
		}
		seen[items[0].(map[string]any)["id"].(string)] = true
		meta := body["meta"].(map[string]any)
		if page < 2 {
			if meta["has_more"] != true || meta["next_cursor"] == nil {
				t.Fatalf("page %d meta=%v", page, meta)
			}
			cursor = meta["next_cursor"].(string)
		} else if meta["has_more"] != false {
			t.Fatalf("last page meta=%v", meta)
		}
	}
	if len(seen) != total {
		t.Fatalf("pagination saw %d unique messages want %d", len(seen), total)
	}

	// A cursor is bound to its filter fingerprint.
	_, body, _ := rig.dashboard(http.MethodGet, base+"&limit=1&priority=high", "")
	highCursor := body["meta"].(map[string]any)["next_cursor"]
	if highCursor != nil {
		status, _, _ := rig.dashboard(http.MethodGet, base+"&limit=1&priority=low&cursor="+url.QueryEscape(highCursor.(string)), "")
		if status != http.StatusBadRequest {
			t.Fatalf("cross-filter cursor status=%d want 400", status)
		}
	}
}

func TestMessageStatusTimestamps(t *testing.T) {
	rig := newTestRig(t)
	created := rig.postMessage(rig.apiKey, "status-1", `{"title":"status"}`)
	messageID := rig.messageID(created).String()
	path := "/api/v1/messages/" + messageID

	readAt := func() (*time.Time, *time.Time) {
		var read, archived *time.Time
		if err := rig.pool.QueryRow(context.Background(), `SELECT read_at,archived_at FROM messages WHERE id=$1`, messageID).Scan(&read, &archived); err != nil {
			t.Fatal(err)
		}
		return read, archived
	}

	if status, _, raw := rig.dashboard(http.MethodPatch, path, `{"status":"read"}`); status != http.StatusOK {
		t.Fatalf("read status=%d %s", status, raw)
	}
	if read, archived := readAt(); read == nil || archived != nil {
		t.Fatalf("after read read_at=%v archived_at=%v", read, archived)
	}
	if status, _, raw := rig.dashboard(http.MethodPatch, path, `{"status":"unread"}`); status != http.StatusOK {
		t.Fatalf("unread status=%d %s", status, raw)
	}
	if read, archived := readAt(); read != nil || archived != nil {
		t.Fatalf("after unread read_at=%v archived_at=%v", read, archived)
	}
	if status, _, raw := rig.dashboard(http.MethodPatch, path, `{"status":"archived"}`); status != http.StatusOK {
		t.Fatalf("archived status=%d %s", status, raw)
	}
	if read, archived := readAt(); read != nil || archived == nil {
		t.Fatalf("after archived read_at=%v archived_at=%v", read, archived)
	}
	if status, _, raw := rig.dashboard(http.MethodPatch, path, `{"status":"unread"}`); status != http.StatusOK {
		t.Fatalf("restore status=%d %s", status, raw)
	}
	if read, archived := readAt(); read != nil || archived != nil {
		t.Fatalf("after restore read_at=%v archived_at=%v", read, archived)
	}

	if status, _, _ := rig.dashboard(http.MethodPatch, path, `{"status":"deleted"}`); status != http.StatusUnprocessableEntity {
		t.Fatalf("invalid status=%d", status)
	}
	if status, _, _ := rig.dashboard(http.MethodPatch, path, `{}`); status != http.StatusBadRequest {
		t.Fatalf("empty patch=%d", status)
	}
	if status, _, _ := rig.dashboard(http.MethodPatch, path, `{"unknown":true}`); status != http.StatusBadRequest {
		t.Fatalf("unknown patch field=%d", status)
	}
}

func TestWorkerSkipsDeletedMessageAndDisabledDestination(t *testing.T) {
	rig := newTestRig(t)
	destinationID := rig.addDestination("bark", `{"device_key":"k"}`, "low")
	deleted := rig.postMessage(rig.apiKey, "worker-deleted", `{"title":"deleted"}`)
	deletedID := rig.messageID(deleted)
	if status, _, raw := rig.dashboard(http.MethodDelete, "/api/v1/messages/"+deletedID.String(), ""); status != http.StatusNoContent {
		t.Fatalf("delete status=%d %s", status, raw)
	}

	disabled := rig.postMessage(rig.apiKey, "worker-dest-off", `{"title":"dest off"}`)
	disabledID := rig.messageID(disabled)
	if _, err := rig.pool.Exec(context.Background(),
		`UPDATE channel_destinations SET enabled=false WHERE id=$1`, destinationID); err != nil {
		t.Fatal(err)
	}
	if err := newWorkerFor(rig).ProcessDeliveriesOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{deletedID, disabledID} {
		var status string
		if err := rig.pool.QueryRow(context.Background(),
			`SELECT status FROM delivery_attempts WHERE message_id=$1`, id).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status != "pending" {
			t.Fatalf("message %s attempt status=%s want pending", id, status)
		}
	}
}

func TestWorkerExpiredSubscriptionDisablesIt(t *testing.T) {
	rig := newTestRig(t)
	device, _ := rig.addDevice("low")
	subscriptionID := rig.addSubscription(device)
	created := rig.postMessage(rig.apiKey, "worker-expired", `{"title":"expired"}`)
	messageID := rig.messageID(created)

	w := newWorkerFor(rig)
	w.SetPushSender(func(ctx context.Context, endpoint, p256dh, auth, payload, subject, publicKey, privateKey string) error {
		return errors.New("subscription expired")
	})
	if err := w.ProcessDeliveriesOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := rig.pool.QueryRow(context.Background(),
		`SELECT status FROM delivery_attempts WHERE message_id=$1`, messageID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "expired" {
		t.Fatalf("attempt status=%s want expired", status)
	}
	var disabledAt *time.Time
	if err := rig.pool.QueryRow(context.Background(),
		`SELECT disabled_at FROM push_subscriptions WHERE id=$1`, subscriptionID).Scan(&disabledAt); err != nil {
		t.Fatal(err)
	}
	if disabledAt == nil {
		t.Fatal("expired subscription was not disabled")
	}
}

func TestWorkerRetryBoundary(t *testing.T) {
	rig := newTestRig(t)
	badServer := newStatusServer(t, http.StatusInternalServerError)
	rig.addDestination("webhook", fmt.Sprintf(`{"url":%q}`, badServer), "low")
	created := rig.postMessage(rig.apiKey, "retry-boundary", `{"title":"retry"}`)
	messageID := rig.messageID(created)

	if _, err := rig.pool.Exec(context.Background(),
		`UPDATE delivery_attempts SET attempt_number=8 WHERE message_id=$1`, messageID); err != nil {
		t.Fatal(err)
	}
	if err := newWorkerFor(rig).ProcessDeliveriesOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var status string
	var attempts int
	if err := rig.pool.QueryRow(context.Background(),
		`SELECT status,attempt_number FROM delivery_attempts WHERE message_id=$1`, messageID).Scan(&status, &attempts); err != nil {
		t.Fatal(err)
	}
	if status != "pending" || attempts != 9 {
		t.Fatalf("after retry status=%s attempts=%d want pending/9", status, attempts)
	}

	if _, err := rig.pool.Exec(context.Background(),
		`UPDATE delivery_attempts SET next_attempt_at=now(),claimed_until=NULL WHERE message_id=$1`, messageID); err != nil {
		t.Fatal(err)
	}
	if err := newWorkerFor(rig).ProcessDeliveriesOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var completedAt *time.Time
	if err := rig.pool.QueryRow(context.Background(),
		`SELECT status,attempt_number,completed_at FROM delivery_attempts WHERE message_id=$1`, messageID).Scan(&status, &attempts, &completedAt); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || attempts != 10 || completedAt == nil {
		t.Fatalf("after max status=%s attempts=%d completed=%v", status, attempts, completedAt)
	}
	var eventCount int
	if err := rig.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM outbox_events WHERE type='delivery.updated' AND data->>'status'='failed' AND aggregate_id IN (SELECT id FROM delivery_attempts WHERE message_id=$1)`,
		messageID).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if eventCount == 0 {
		t.Fatal("missing delivery.updated failed event")
	}
}

func TestChannelProtectionAndDelete(t *testing.T) {
	rig := newTestRig(t)
	var generalID uuid.UUID
	if err := rig.pool.QueryRow(context.Background(), `SELECT id FROM channels WHERE slug='general'`).Scan(&generalID); err != nil {
		t.Fatal(err)
	}
	// Make the rig channel the default so `general` is only guarded by its slug.
	if _, err := rig.pool.Exec(context.Background(),
		`UPDATE user_settings SET default_channel_id=$1 WHERE singleton=true`, rig.channelID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = rig.pool.Exec(context.Background(),
			`UPDATE user_settings SET default_channel_id=(SELECT id FROM channels WHERE slug='general') WHERE singleton=true`)
	})
	if status, _, _ := rig.dashboard(http.MethodDelete, "/api/v1/channels/"+generalID.String(), ""); status != http.StatusNotFound {
		t.Fatalf("delete general status=%d want 404", status)
	}
	if status, _, _ := rig.dashboard(http.MethodDelete, "/api/v1/channels/"+rig.channelID.String(), ""); status != http.StatusConflict {
		t.Fatalf("delete default channel status=%d want 409", status)
	}
	if _, err := rig.pool.Exec(context.Background(),
		`UPDATE user_settings SET default_channel_id=(SELECT id FROM channels WHERE slug='general') WHERE singleton=true`); err != nil {
		t.Fatal(err)
	}
	if status, _, raw := rig.dashboard(http.MethodDelete, "/api/v1/channels/"+rig.channelID.String(), ""); status != http.StatusNoContent {
		t.Fatalf("delete channel status=%d %s", status, raw)
	}
}

func TestTokenLastUsedAndListShape(t *testing.T) {
	rig := newTestRig(t)
	if result := rig.postMessage(rig.apiKey, "last-used", `{"title":"used"}`); result.status != http.StatusCreated {
		t.Fatalf("ingest status=%d", result.status)
	}
	var lastUsed *time.Time
	if err := rig.pool.QueryRow(context.Background(), `SELECT last_used_at FROM channel_tokens WHERE id=$1`, rig.tokenID).Scan(&lastUsed); err != nil {
		t.Fatal(err)
	}
	if lastUsed == nil {
		t.Fatal("last_used_at was not updated")
	}

	status, body, raw := rig.dashboard(http.MethodPost, fmt.Sprintf("/api/v1/channels/%s/tokens", rig.channelID), `{"label":"to-revoke"}`)
	if status != http.StatusCreated {
		t.Fatalf("create token status=%d %s", status, raw)
	}
	created := body["data"].(map[string]any)
	tokenID := created["id"].(string)
	if status, _, raw := rig.dashboard(http.MethodDelete, fmt.Sprintf("/api/v1/channels/%s/tokens/%s", rig.channelID, tokenID), ""); status != http.StatusNoContent {
		t.Fatalf("revoke status=%d %s", status, raw)
	}
	if status, _, _ := rig.dashboard(http.MethodDelete, fmt.Sprintf("/api/v1/channels/%s/tokens/%s", rig.channelID, tokenID), ""); status != http.StatusNotFound {
		t.Fatalf("double revoke status=%d want 404", status)
	}
	status, body, raw = rig.dashboard(http.MethodGet, fmt.Sprintf("/api/v1/channels/%s/tokens", rig.channelID), "")
	if status != http.StatusOK {
		t.Fatalf("list tokens status=%d %s", status, raw)
	}
	found := false
	for _, item := range listData(body) {
		token := item.(map[string]any)
		if token["id"] != tokenID {
			continue
		}
		found = true
		if token["revoked_at"] == nil {
			t.Fatal("revoked token not marked")
		}
		if _, exists := token["key"]; exists {
			t.Fatal("token list leaked plaintext key")
		}
	}
	if !found {
		t.Fatal("revoked token missing from list")
	}
}

func TestSchemaV2Shape(t *testing.T) {
	rig := newTestRig(t)
	ctx := context.Background()
	for _, table := range []string{"channel_tokens", "channel_destinations", "channel_push_devices"} {
		var exists bool
		if err := rig.pool.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema='public' AND table_name=$1)`, table).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if !exists {
			t.Fatalf("missing table %s", table)
		}
	}
	for _, table := range []string{"sources", "api_keys", "device_channel_subscriptions", "delivery_targets"} {
		var exists bool
		if err := rig.pool.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema='public' AND table_name=$1)`, table).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if exists {
			t.Fatalf("legacy table %s still exists", table)
		}
	}
	for _, column := range []struct{ table, name string }{
		{"messages", "token_id"},
		{"messages", "source_label"},
		{"devices", "min_priority"},
		{"channels", "push_scope"},
		{"channel_tokens", "key_hash"},
	} {
		var exists bool
		if err := rig.pool.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name=$1 AND column_name=$2)`,
			column.table, column.name).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if !exists {
			t.Fatalf("missing column %s.%s", column.table, column.name)
		}
	}
}

func TestWebSocketDeliversTokenIngest(t *testing.T) {
	rig := newTestRig(t)
	ticket := "it-ws-" + uuid.NewString()
	hash := sha256.Sum256([]byte(ticket))
	if _, err := rig.pool.Exec(context.Background(),
		`INSERT INTO ws_tickets(token_hash,expires_at) VALUES($1,now()+interval '1 minute')`, hash[:]); err != nil {
		t.Fatal(err)
	}
	wsURL := "ws" + strings.TrimPrefix(rig.server.URL, "http") + "/api/v1/ws?ticket=" + ticket
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "done")
	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatalf("read connected: %v", err)
	}
	subscribe := fmt.Sprintf(`{"type":"client.subscribe","request_id":"sub-1","data":{"channels":[%q]}}`, rig.slug)
	if err := conn.Write(ctx, websocket.MessageText, []byte(subscribe)); err != nil {
		t.Fatal(err)
	}
	for {
		_, raw, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("read subscribed: %v", err)
		}
		var frame struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(raw, &frame)
		if frame.Type == "server.subscribed" {
			break
		}
	}

	created := rig.postMessage(rig.apiKey, "ws-ingest", `{"title":"via ws"}`)
	messageID := rig.messageID(created).String()
	for {
		_, raw, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("read live event: %v", err)
		}
		var frame struct {
			Type      string `json:"type"`
			Aggregate struct {
				ID string `json:"id"`
			} `json:"aggregate"`
			Data struct {
				Message struct {
					ID      string `json:"id"`
					Channel string `json:"channel"`
					Source  struct {
						Name string `json:"name"`
					} `json:"source"`
				} `json:"message"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &frame); err != nil {
			t.Fatal(err)
		}
		if frame.Type != "message.created" || frame.Aggregate.ID != messageID {
			continue
		}
		if frame.Data.Message.Channel != rig.slug {
			t.Fatalf("ws channel=%s want %s", frame.Data.Message.Channel, rig.slug)
		}
		if frame.Data.Message.Source.Name != "integration" {
			t.Fatalf("ws source.name=%s want integration", frame.Data.Message.Source.Name)
		}
		return
	}
}

func newStatusServer(t *testing.T, status int) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// A previously subscribed device that was later disabled must not block saving
// a channel's selected-device list (delivery routing skips disabled devices).
func TestChannelPushScopeToleratesDisabledDevice(t *testing.T) {
	rig := newTestRig(t)
	device, _ := rig.addDevice("low")
	if _, err := rig.pool.Exec(context.Background(), `UPDATE devices SET enabled=false WHERE id=$1`, device); err != nil {
		t.Fatal(err)
	}
	slug := fmt.Sprintf("scope-disabled-%d", time.Now().UnixNano())
	status, body, raw := rig.dashboard(http.MethodPost, "/api/v1/channels",
		fmt.Sprintf(`{"slug":%q,"name":"disabled","push_scope":"selected","push_device_ids":[%q]}`, slug, device))
	if status != http.StatusCreated {
		t.Fatalf("create status=%d %s", status, raw)
	}
	channelID := body["data"].(map[string]any)["channel"].(map[string]any)["id"].(string)
	defer func() { _, _, _ = rig.dashboard(http.MethodDelete, "/api/v1/channels/"+channelID, "") }()
	ids, _ := body["data"].(map[string]any)["channel"].(map[string]any)["push_device_ids"].([]any)
	if len(ids) != 1 || ids[0] != device.String() {
		t.Fatalf("push_device_ids=%v want [%s]", ids, device)
	}
}
