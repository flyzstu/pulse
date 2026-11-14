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

func TestNotificationBodyStripsMarkdown(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"plain text", "deploy finished", "deploy finished"},
		{"heading", "# Deploy done", "Deploy done"},
		{"closed heading", "## Release ##", "Release"},
		{"emphasis", "**bold** and *italic* and ~~struck~~", "bold and italic and struck"},
		{"underscore emphasis", "_italic_ text", "italic text"},
		{"intraword underscore", "snake_case_name stays", "snake_case_name stays"},
		{"inline code", "run `pulse --help` now", "run pulse --help now"},
		{"code fence", "```go\nfmt.Println(\"hi\")\n```", "fmt.Println(\"hi\")"},
		{"link", "[status page](https://example.com) ok", "status page ok"},
		{"image", "![chart](https://example.com/a.png) attached", "chart attached"},
		{"reference link", "[docs][1]\n\n[1]: https://example.com", "docs"},
		{"autolink", "see <https://example.com/a>", "see https://example.com/a"},
		{"unordered list", "- one\n- two", "one two"},
		{"ordered list", "1. one\n2. two", "one two"},
		{"task list", "- [x] shipped", "shipped"},
		{"blockquote", "> quoted text", "quoted text"},
		{"table", "| a | b |\n|---|---|\n| 1 | 2 |", "a b 1 2"},
		{"html tag", "<b>ok</b>", "ok"},
		{"collapses whitespace", "line one\n\nline   two", "line one line two"},
		{"keeps arithmetic asterisks", "2 * 3 = 6", "2 * 3 = 6"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := notificationBody(tt.input); got != tt.want {
				t.Fatalf("notificationBody(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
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
