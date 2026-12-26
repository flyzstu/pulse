package httpapi

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/goccy/go-yaml"
	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

func TestOpenAPIContractParses(t *testing.T) {
	data, err := os.ReadFile("../../docs/contracts/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatalf("parse OpenAPI YAML: %v", err)
	}
	if document["openapi"] != "3.1.0" {
		t.Fatalf("OpenAPI version = %v", document["openapi"])
	}
	paths, ok := document["paths"].(map[string]any)
	if !ok {
		t.Fatal("OpenAPI paths missing")
	}
	for _, path := range []string{"/healthz", "/readyz", "/api/v1/session", "/api/v1/messages", "/api/v1/channels", "/api/v1/channels/{channel_id}/tokens", "/api/v1/channels/{channel_id}/destinations", "/api/v1/devices", "/api/v1/devices/{device_id}/fcm", "/api/v1/push/subscriptions", "/api/v1/events", "/api/v1/ws-ticket", "/api/v1/ws", "/api/v1/settings"} {
		if _, exists := paths[path]; !exists {
			t.Errorf("contract path %s missing", path)
		}
	}
}

func TestWebSocketFramesMatchJSONSchema(t *testing.T) {
	schemaBytes, err := os.ReadFile("../../docs/contracts/websocket-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schemaDocument any
	if err := json.Unmarshal(schemaBytes, &schemaDocument); err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("https://pulse.example.com/schemas/websocket-v1.schema.json", schemaDocument); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("https://pulse.example.com/schemas/websocket-v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	frames := []string{
		`{"type":"client.ping","request_id":"ping-1","data":{}}`,
		`{"type":"client.subscribe","request_id":"sub-1","data":{"channels":["general"]}}`,
		`{"type":"client.resume","request_id":"resume-1","data":{"after_sequence":0}}`,
		`{"type":"server.connected","data":{"connection_id":"conn-1","heartbeat_interval_seconds":30,"server_time":"2026-10-31T00:00:00Z","latest_sequence":0}}`,
		`{"type":"server.resumed","request_id":"resume-1","data":{"after_sequence":0,"through_sequence":1,"latest_sequence":1,"has_more":false}}`,
		`{"type":"server.resync_required","data":{"reason":"cursor_expired","requested_after_sequence":0,"oldest_available_sequence":5,"latest_sequence":9}}`,
		`{"type":"server.error","data":{"code":"internal_error","message":"failed","retryable":true,"request_id":null}}`,
	}
	for _, frame := range frames {
		var value any
		if err := json.Unmarshal([]byte(frame), &value); err != nil {
			t.Fatal(err)
		}
		if err := schema.Validate(value); err != nil {
			t.Errorf("frame %s does not match schema: %v", frame, err)
		}
	}
}
