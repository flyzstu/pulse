package worker

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

func TestPushPayloadContainsMessageIDAndChannel(t *testing.T) {
	messageID := uuid.New()
	body := "notification body"
	payload, err := marshalPushPayload(pushMessage{ID: messageID, Title: "title", Body: &body, Priority: "critical", Channel: "alerts"})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if got := decoded["message_id"]; got != messageID.String() {
		t.Fatalf("message_id=%v want UUID string %s", got, messageID)
	}
	if got := decoded["channel"]; got != "alerts" {
		t.Fatalf("channel=%v", got)
	}
	if decoded["title"] != "title" || decoded["body"] != "notification body" || decoded["priority"] != "critical" {
		t.Fatalf("missing push payload fields: %s", payload)
	}
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	schemaDocument := map[string]any{"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "required": []any{"message_id", "title", "body", "priority", "channel"}, "properties": map[string]any{"message_id": map[string]any{"type": "string", "format": "uuid"}, "title": map[string]any{"type": "string"}, "body": map[string]any{"type": []any{"string", "null"}}, "priority": map[string]any{"type": "string", "enum": []any{"low", "normal", "high", "critical"}}, "channel": map[string]any{"type": "string"}}, "additionalProperties": true}
	if err := compiler.AddResource("https://pulse.test/push-payload.schema.json", schemaDocument); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("https://pulse.test/push-payload.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(decoded); err != nil {
		t.Fatalf("push payload schema validation: %v; payload=%s", err, payload)
	}
}

func TestRetryDelayCapsAndGrows(t *testing.T) {
	first := retryDelay(0)
	later := retryDelay(3)
	capDelay := retryDelay(20)
	if first < 2*time.Second || first > 7*time.Second {
		t.Fatalf("first retry delay out of range: %s", first)
	}
	if later < 16*time.Second || later > 21*time.Second {
		t.Fatalf("later retry delay out of range: %s", later)
	}
	if capDelay < time.Hour || capDelay > time.Hour+5*time.Second {
		t.Fatalf("retry cap out of range: %s", capDelay)
	}
}

func TestMarshalPushPayloadTruncatesBody(t *testing.T) {
	messageID := uuid.New()
	body := strings.Repeat("x", 600)
	payload, err := marshalPushPayload(pushMessage{ID: messageID, Title: "title", Body: &body, Priority: "normal", Channel: "alerts"})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	truncated := decoded["body"].(string)
	if runes := []rune(truncated); len(runes) != 501 {
		t.Fatalf("truncated body runes=%d want 501", len(runes))
	}
	if !strings.HasSuffix(truncated, "…") {
		t.Fatalf("truncated body missing marker: %q", truncated)
	}

	payload, err = marshalPushPayload(pushMessage{ID: messageID, Title: "title", Priority: "normal", Channel: "alerts"})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["body"] != "" {
		t.Fatalf("nil body marshaled as %v", decoded["body"])
	}
}
