package httpapi

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestNormalizeDestinationInput(t *testing.T) {
	cases := []struct {
		name       string
		input      destinationInput
		wantErr    bool
		wantType   string
		wantName   string
		wantPrio   string
		wantConfig string
	}{
		{"bark ok", destinationInput{Type: "bark", Config: json.RawMessage(`{"device_key":"k"}`)}, false, "bark", "bark", "low", `{"device_key":"k"}`},
		{"bark alias key", destinationInput{Type: "BARK", Name: "Phone", Config: json.RawMessage(`{"bark_key":"k"}`), MinPriority: "high"}, false, "bark", "Phone", "high", `{"bark_key":"k"}`},
		{"bark missing key", destinationInput{Type: "bark", Config: json.RawMessage(`{}`)}, true, "", "", "", ""},
		{"ntfy ok", destinationInput{Type: "ntfy", Config: json.RawMessage(`{"topic":"t"}`)}, false, "ntfy", "ntfy", "low", `{"topic":"t"}`},
		{"ntfy missing topic", destinationInput{Type: "ntfy", Config: json.RawMessage(`{"server":"https://ntfy.sh"}`)}, true, "", "", "", ""},
		{"webhook ok", destinationInput{Type: "webhook", Config: json.RawMessage(`{"url":"https://example.com"}`)}, false, "webhook", "webhook", "low", `{"url":"https://example.com"}`},
		{"webhook missing url", destinationInput{Type: "webhook", Config: json.RawMessage(`{}`)}, true, "", "", "", ""},
		{"invalid type", destinationInput{Type: "sms", Config: json.RawMessage(`{}`)}, true, "", "", "", ""},
		{"invalid priority", destinationInput{Type: "bark", Config: json.RawMessage(`{"device_key":"k"}`), MinPriority: "urgent"}, true, "", "", "", ""},
		{"config is array", destinationInput{Type: "bark", Config: json.RawMessage(`[]`)}, true, "", "", "", ""},
		{"config is null", destinationInput{Type: "bark", Config: json.RawMessage(`null`)}, true, "", "", "", ""},
		{"name too long", destinationInput{Type: "bark", Name: string(make([]byte, 101)), Config: json.RawMessage(`{"device_key":"k"}`)}, true, "", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeDestinationInput(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Type != tc.wantType || got.Name != tc.wantName || got.MinPriority != tc.wantPrio {
				t.Fatalf("got type=%s name=%s priority=%s", got.Type, got.Name, got.MinPriority)
			}
			var gotConfig, wantConfig map[string]any
			_ = json.Unmarshal(got.Config, &gotConfig)
			_ = json.Unmarshal([]byte(tc.wantConfig), &wantConfig)
			if !reflect.DeepEqual(gotConfig, wantConfig) {
				t.Fatalf("config=%v want %v", gotConfig, wantConfig)
			}
		})
	}
}

func TestMergeDestinationConfig(t *testing.T) {
	existing := []byte(`{"device_key":"secret","server":"https://a","sound":"minuet","headers":{"Authorization":"Bearer x"}}`)

	merged, err := mergeDestinationConfig(existing, json.RawMessage(`{"device_key":"***","server":"https://b"}`))
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if err := json.Unmarshal(merged, &config); err != nil {
		t.Fatal(err)
	}
	if config["device_key"] != "secret" || config["server"] != "https://b" || config["sound"] != "minuet" {
		t.Fatalf("merge result=%v", config)
	}
	headers := config["headers"].(map[string]any)
	if headers["Authorization"] != "Bearer x" {
		t.Fatalf("redacted header overwritten: %v", headers)
	}

	merged, err = mergeDestinationConfig(existing, json.RawMessage(`{"sound":null,"headers":{"X-New":"v"}}`))
	if err != nil {
		t.Fatal(err)
	}
	config = nil
	if err := json.Unmarshal(merged, &config); err != nil {
		t.Fatal(err)
	}
	if _, exists := config["sound"]; exists {
		t.Fatal("null did not delete key")
	}
	headers = config["headers"].(map[string]any)
	if headers["Authorization"] != "Bearer x" || headers["X-New"] != "v" {
		t.Fatalf("header merge=%v", headers)
	}

	unchanged, err := mergeDestinationConfig(existing, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(unchanged) != string(existing) {
		t.Fatalf("empty patch changed config: %s", unchanged)
	}

	if _, err := mergeDestinationConfig(existing, json.RawMessage(`[]`)); err == nil {
		t.Fatal("array patch accepted")
	}
}

func TestRedactDestinationConfig(t *testing.T) {
	cases := []struct {
		typ      string
		raw      string
		redacted map[string]string
		kept     map[string]string
	}{
		{"bark", `{"device_key":"k","bark_key":"bk","server":"https://bark"}`, map[string]string{"device_key": "***", "bark_key": "***"}, map[string]string{"server": "https://bark"}},
		{"ntfy", `{"topic":"t","token":"tk","server":"https://ntfy.sh"}`, map[string]string{"token": "***"}, map[string]string{"topic": "t", "server": "https://ntfy.sh"}},
		{"webhook", `{"url":"https://hook","headers":{"Authorization":"Bearer x","X-Trace":"1"}}`, map[string]string{"url": "***"}, map[string]string{}},
	}
	for _, tc := range cases {
		t.Run(tc.typ, func(t *testing.T) {
			config := redactDestinationConfig(tc.typ, []byte(tc.raw))
			for key, want := range tc.redacted {
				if config[key] != want {
					t.Fatalf("%s=%v want %s", key, config[key], want)
				}
			}
			for key, want := range tc.kept {
				if config[key] != want {
					t.Fatalf("%s=%v want %s", key, config[key], want)
				}
			}
			if tc.typ == "webhook" {
				headers := config["headers"].(map[string]any)
				for key, value := range headers {
					if value != "***" {
						t.Fatalf("header %s=%v not redacted", key, value)
					}
				}
			}
		})
	}
}
