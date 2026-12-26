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

func TestExtractAndMarshalClickURL(t *testing.T) {
	exact2048 := "https://app.t3.codes/" + strings.Repeat("a", maxClickURLLength-len("https://app.t3.codes/"))
	over2049 := exact2048 + "b"

	cases := []struct {
		name    string
		payload map[string]any
		want    string
	}{
		{"nil payload", nil, ""},
		{"missing field", map[string]any{"other": "x"}, ""},
		{"blank whitespace", map[string]any{"click_url": "   \t  "}, ""},
		{"https universal link", map[string]any{"click_url": "https://app.t3.codes/threads/env1/t1"}, "https://app.t3.codes/threads/env1/t1"},
		{"http link", map[string]any{"click_url": "http://localhost:3000/inbox"}, "http://localhost:3000/inbox"},
		{"t3code scheme", map[string]any{"click_url": "t3code://threads/env1/t1"}, "t3code://threads/env1/t1"},
		{"t3code-dev scheme", map[string]any{"click_url": "t3code-dev://threads/env1/t1"}, "t3code-dev://threads/env1/t1"},
		{"t3code-preview scheme", map[string]any{"click_url": "t3code-preview://threads/env1/t1"}, "t3code-preview://threads/env1/t1"},
		{"reject empty t3code host", map[string]any{"click_url": "t3code://"}, ""},
		{"exact 2048 bytes", map[string]any{"click_url": exact2048}, exact2048},
		{"reject 2049 bytes", map[string]any{"click_url": over2049}, ""},
		{"reject control chars", map[string]any{"click_url": "https://app.t3.codes/a\nb"}, ""},
		{"reject javascript", map[string]any{"click_url": "javascript:alert(1)"}, ""},
		{"reject data", map[string]any{"click_url": "data:text/html,<script>alert(1)</script>"}, ""},
		{"reject unknown scheme", map[string]any{"click_url": "file:///etc/passwd"}, ""},
		{"reject missing host", map[string]any{"click_url": "https:///threads/e/t"}, ""},
		{"reject non-string", map[string]any{"click_url": 123}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := extractClickURL(tc.payload)
			if got != tc.want {
				t.Fatalf("extractClickURL(%v) = %q, want %q", tc.payload, got, tc.want)
			}
		})
	}

	messageID := uuid.New()
	raw, err := marshalPushPayload(pushMessage{
		ID:       messageID,
		Title:    "T3 完成",
		Priority: "normal",
		Channel:  "t3tasks",
		ClickURL: "https://app.t3.codes/threads/env1/t1",
	})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["click_url"] != "https://app.t3.codes/threads/env1/t1" {
		t.Fatalf("click_url = %v", decoded["click_url"])
	}

	// Invalid/empty click_url must be omitted from JSON.
	rawNoURL, err := marshalPushPayload(pushMessage{
		ID:       messageID,
		Title:    "No URL",
		Priority: "normal",
		Channel:  "general",
		ClickURL: extractClickURL(map[string]any{"click_url": "javascript:alert(1)"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	decoded = nil
	if err := json.Unmarshal(rawNoURL, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, exists := decoded["click_url"]; exists {
		t.Fatalf("expected click_url to be omitted, got %v", decoded["click_url"])
	}
}

func TestMarshalPushPayloadRespectsByteBudget(t *testing.T) {
	messageID := uuid.New()
	cjkBody := strings.Repeat("中", 600) // 500 runes -> 1500+ UTF-8 bytes
	longURL := "https://app.t3.codes/threads/" + strings.Repeat("a", 2000)

	t.Run("trims body before dropping click_url", func(t *testing.T) {
		raw, err := marshalPushPayload(pushMessage{
			ID:       messageID,
			Title:    strings.Repeat("标", 150),
			Body:     &cjkBody,
			Priority: "high",
			Channel:  "t3tasks",
			ClickURL: longURL,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) > maxPushPayloadBytes {
			t.Fatalf("payload bytes=%d exceeds budget %d", len(raw), maxPushPayloadBytes)
		}
		var decoded map[string]any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded["click_url"] != longURL {
			t.Fatalf("expected click_url to be preserved when body trimming suffices")
		}
		if !strings.HasSuffix(decoded["body"].(string), "…") {
			t.Fatalf("expected trimmed body to end with ellipsis, got %q", decoded["body"])
		}
	})

	t.Run("drops click_url when title plus url alone exceeds budget", func(t *testing.T) {
		hugeTitle := strings.Repeat("标", 700) // ~2100 UTF-8 bytes
		raw, err := marshalPushPayload(pushMessage{
			ID:       messageID,
			Title:    hugeTitle,
			Body:     &cjkBody,
			Priority: "high",
			Channel:  "t3tasks",
			ClickURL: longURL,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) > maxPushPayloadBytes {
			t.Fatalf("payload bytes=%d exceeds budget %d", len(raw), maxPushPayloadBytes)
		}
		var decoded map[string]any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		if _, exists := decoded["click_url"]; exists {
			t.Fatalf("expected click_url to be dropped to fit budget, got %v", decoded["click_url"])
		}
	})
}
