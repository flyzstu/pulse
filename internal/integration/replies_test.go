package integration

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestMessageRepliesAgentFlow(t *testing.T) {
	rig := newTestRig(t)
	created := rig.postMessage(rig.apiKey, fmt.Sprintf("it-%d", time.Now().UnixNano()), `{"title":"Backup done","body":"42 seconds","priority":"normal"}`)
	if created.status != http.StatusCreated {
		t.Fatalf("create status=%d", created.status)
	}
	parent := rig.messageID(created)
	parentID := parent.String()

	// Agent replies require a channel token or session; anonymous is 401.
	var status int
	var body map[string]any
	var raw []byte
	status, body, raw = func() (int, map[string]any, []byte) {
		req, _ := http.NewRequest(http.MethodPost, rig.server.URL+"/api/v1/messages/"+parentID+"/replies", strings.NewReader(`{"body":"agent sees this"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			rig.t.Fatalf("anon reply probe: %v", err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var decoded map[string]any
		_ = json.Unmarshal(raw, &decoded)
		return resp.StatusCode, decoded, raw
	}()
	if status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated reply status=%d want 401 raw=%s", status, raw)
	}

	status, body, raw = rig.replyWithToken(rig.apiKey, parentID, `{"body":"retry with idempotent body"}`)
	if status != http.StatusCreated {
		t.Fatalf("agent reply status=%d want 201 raw=%s", status, raw)
	}
	reply := body["data"].(map[string]any)
	if reply["author_kind"] != "agent" || reply["author_label"] != "integration" {
		t.Fatalf("agent author=%v", reply)
	}

	// Validation: empty body and unknown field are rejected.
	if status, body, _ := rig.replyWithToken(rig.apiKey, parentID, `{"body":"  "}`); status != http.StatusUnprocessableEntity || errorCode(body) != "validation_failed" {
		t.Fatalf("blank body status=%d body=%v", status, body)
	}
	if status, body, _ := rig.replyWithToken(rig.apiKey, parentID, `{"body":"x","title":"nope"}`); status != http.StatusBadRequest || errorCode(body) != "invalid_request" {
		t.Fatalf("unknown field status=%d body=%v", status, body)
	}
	// Unknown parent -> 404.
	unknown := "00000000-0000-0000-0000-000000000001"
	if status, body, _ := rig.replyWithToken(rig.apiKey, unknown, `{"body":"x"}`); status != http.StatusNotFound || errorCode(body) != "not_found" {
		t.Fatalf("unknown parent status=%d body=%v", status, body)
	}

	// Agent reply flipped the read parent back to unread.
	rig.dashboard(http.MethodPatch, "/api/v1/messages/"+parent.String(), `{"status":"read"}`)
	if _, body, _ := rig.replyWithToken(rig.apiKey, parentID, `{"body":"wake up"}`); true {
		_ = body
	}
	status, body, raw = rig.dashboard(http.MethodGet, "/api/v1/messages/"+parentID, "")
	if status != http.StatusOK {
		t.Fatalf("get parent status=%d raw=%s", status, raw)
	}
	parentData := body["data"].(map[string]any)
	if parentData["status"] != "unread" {
		t.Fatalf("parent status after agent reply = %v, want unread", parentData["status"])
	}
	if parentData["reply_count"].(float64) != 2 {
		t.Fatalf("reply_count=%v want 2", parentData["reply_count"])
	}

	// message.replied event exists in the outbox replay (from the retention
	// watermark: earlier sequences may already be expired by other tests).
	var afterSequence int64
	if err := rig.pool.QueryRow(context.Background(), `SELECT expired_through_sequence FROM event_retention WHERE singleton=true`).Scan(&afterSequence); err != nil {
		t.Fatalf("read watermark: %v", err)
	}
	status, body, _ = rig.dashboard(http.MethodGet, fmt.Sprintf("/api/v1/events?after_sequence=%d&limit=200", afterSequence), "")
	if status != http.StatusOK {
		t.Fatalf("events status=%d", status)
	}
	var repliedSeen bool
	for _, item := range listData(body) {
		ev := item.(map[string]any)
		aggregate, _ := ev["aggregate"].(map[string]any)
		if ev["type"] == "message.replied" && aggregate["id"] == parentID {
			repliedSeen = true
		}
	}
	if !repliedSeen {
		t.Fatal("no message.replied event in replay")
	}

	// User reply via session cookie (dashboard helper carries CSRF).
	status, body, raw = rig.dashboard(http.MethodPost, "/api/v1/messages/"+parentID+"/replies", `{"body":"from the dashboard"}`)
	if status != http.StatusCreated {
		t.Fatalf("user reply status=%d raw=%s", status, raw)
	}
	if reply = body["data"].(map[string]any); reply["author_kind"] != "user" {
		t.Fatalf("user reply author=%v", reply)
	}

	// Listing: ascending order, pagination, user replies visible to token.
	status, body, raw = rig.replyListWithToken(rig.apiKey, parentID, "")
	if status != http.StatusOK {
		t.Fatalf("list status=%d raw=%s", status, raw)
	}
	replies := listData(body)
	if len(replies) != 3 {
		t.Fatalf("list len=%d want 3", len(replies))
	}
	first := replies[0].(map[string]any)
	if first["author_kind"] != "agent" || first["body"] != "retry with idempotent body" {
		t.Fatalf("first reply=%v", first)
	}
	meta := body["meta"].(map[string]any)
	if meta["has_more"] != false {
		t.Fatalf("has_more=%v", meta)
	}

	// Cursor page of 2.
	status, body, _ = rig.replyListWithToken(rig.apiKey, parentID, "limit=2")
	if status != http.StatusOK {
		t.Fatalf("page1 status=%d", status)
	}
	if len(listData(body)) != 2 || body["meta"].(map[string]any)["has_more"] != true {
		t.Fatalf("page1 shape=%v", body["meta"])
	}
	cursor := body["meta"].(map[string]any)["next_cursor"].(string)
	status, body, _ = rig.replyListWithToken(rig.apiKey, parentID, "limit=2&cursor="+cursor)
	if status != http.StatusOK || len(listData(body)) != 1 {
		t.Fatalf("page2 status=%d len=%d", status, len(listData(body)))
	}

	// Replies never fan out to deliveries.
	subs, dests := rig.attemptCounts(parent)
	if subs != 0 || dests != 0 {
		t.Fatalf("reply fanned out: subs=%d dests=%d", subs, dests)
	}

	// Deleting the parent cascades replies (FK ON DELETE CASCADE) and 404s the thread.
	if status, _, _ := rig.dashboard(http.MethodDelete, "/api/v1/messages/"+parentID, ""); status != http.StatusNoContent {
		t.Fatalf("delete parent status=%d", status)
	}
	if status, body, _ := rig.replyListWithToken(rig.apiKey, parentID, ""); status != http.StatusNotFound || errorCode(body) != "not_found" {
		t.Fatalf("list after delete status=%d body=%v", status, body)
	}
}

func TestMessageRepliesSessionOnly(t *testing.T) {
	rig := newTestRig(t)
	created := rig.postMessage(rig.apiKey, fmt.Sprintf("it-%d", time.Now().UnixNano()), `{"title":"ask"}`)
	parent := rig.messageID(created)
	parentID := parent.String()

	// Session reply works; token Bearer-less request carries only cookies.
	status, body, raw := rig.dashboard(http.MethodPost, "/api/v1/messages/"+parentID+"/replies", `{"body":"user note"}`)
	if status != http.StatusCreated {
		t.Fatalf("session reply status=%d raw=%s", status, raw)
	}
	if body["data"].(map[string]any)["author_kind"] != "user" {
		t.Fatalf("author=%v", body["data"])
	}

	// CSRF: strip the X-CSRF-Token header -> 400.
	status, body, _ = func() (int, map[string]any, []byte) {
		req, _ := http.NewRequest(http.MethodPost, rig.server.URL+"/api/v1/messages/"+parentID+"/replies", strings.NewReader(`{"body":"no csrf"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Cookie", "pulse_session="+rig.sessionToken+"; pulse_csrf="+rig.csrf)
		req.Header.Set("Origin", "http://localhost:5173")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			rig.t.Fatalf("csrf probe: %v", err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var decoded map[string]any
		_ = json.Unmarshal(raw, &decoded)
		return resp.StatusCode, decoded, raw
	}()
	if status != http.StatusBadRequest || errorCode(body) != "csrf_failed" {
		t.Fatalf("csrf status=%d body=%v", status, body)
	}

	// Invalid token -> 401 even though session exists (bad Bearer wins nothing).
	status, _, raw = rig.replyWithToken("wrong_token_"+rig.slug, parentID, `{"body":"x"}`)
	if status != http.StatusUnauthorized {
		t.Fatalf("bad token status=%d raw=%s", status, raw)
	}

	// body > 20000 rejected.
	long := `{"body":"` + strings.Repeat("a", 20001) + `"}`
	status, body, _ = rig.dashboard(http.MethodPost, "/api/v1/messages/"+parentID+"/replies", long)
	if status != http.StatusUnprocessableEntity || errorCode(body) != "validation_failed" {
		t.Fatalf("long body status=%d body=%v", status, body)
	}

	// replies count appears in list payload.
	status, body, _ = rig.dashboard(http.MethodGet, "/api/v1/messages?channel="+rig.slug, "")
	if status != http.StatusOK {
		t.Fatalf("list status=%d", status)
	}
	msgs := listData(body)
	if len(msgs) != 1 || msgs[0].(map[string]any)["reply_count"].(float64) != 1 {
		t.Fatalf("list reply_count=%v", msgs)
	}

}

// A channel token must only reply to / list replies of its own channel's
// messages; foreign message ids look like 404s to prevent cross-channel
// probing.
func TestMessageRepliesCrossChannel(t *testing.T) {
	rig := newTestRig(t)
	created := rig.postMessage(rig.apiKey, fmt.Sprintf("it-%d", time.Now().UnixNano()), `{"title":"own"}`)
	parentID := rig.messageID(created).String()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	otherSlug := "other-" + suffix
	otherAPIKey := "other_" + suffix
	hash := sha256.Sum256([]byte(otherAPIKey))
	ctx := context.Background()
	var otherChannelID, otherTokenID uuid.UUID
	if err := rig.pool.QueryRow(ctx,
		`INSERT INTO channels(slug,name,push_enabled,push_scope) VALUES($1,$2,true,'all') RETURNING id`,
		otherSlug, "Other "+suffix).Scan(&otherChannelID); err != nil {
		t.Fatalf("create other channel: %v", err)
	}
	if err := rig.pool.QueryRow(ctx,
		`INSERT INTO channel_tokens(channel_id,label,key_hash,key_prefix) VALUES($1,$2,$3,$4) RETURNING id`,
		otherChannelID, "other", hash[:], otherAPIKey[:12]).Scan(&otherTokenID); err != nil {
		t.Fatalf("create other token: %v", err)
	}
	t.Cleanup(func() {
		_, _ = rig.pool.Exec(context.Background(), `DELETE FROM channel_tokens WHERE id=$1`, otherTokenID)
		_, _ = rig.pool.Exec(context.Background(), `DELETE FROM channels WHERE id=$1`, otherChannelID)
	})

	// Cross-channel create and list are indistinguishable from a missing message.
	if status, body, _ := rig.replyWithToken(otherAPIKey, parentID, `{"body":"cross"}`); status != http.StatusNotFound || errorCode(body) != "not_found" {
		t.Fatalf("cross-channel create status=%d body=%v", status, body)
	}
	if status, body, _ := rig.replyListWithToken(otherAPIKey, parentID, ""); status != http.StatusNotFound || errorCode(body) != "not_found" {
		t.Fatalf("cross-channel list status=%d body=%v", status, body)
	}

	// The owning channel still works for both endpoints.
	if status, _, raw := rig.replyWithToken(rig.apiKey, parentID, `{"body":"same channel"}`); status != http.StatusCreated {
		t.Fatalf("own-channel create status=%d raw=%s", status, raw)
	}
	if status, _, raw := rig.replyListWithToken(rig.apiKey, parentID, ""); status != http.StatusOK {
		t.Fatalf("own-channel list status=%d raw=%s", status, raw)
	}
}

