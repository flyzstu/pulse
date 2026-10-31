package httpapi

import (
	"net/http/httptest"
	"testing"
)

func TestSameOrigin(t *testing.T) {
	r := httptest.NewRequest("POST", "https://pulse.example/api/v1/settings", nil)
	r.Host = "pulse.example"
	r.Header.Set("Origin", "https://pulse.example")
	if !sameOrigin(r, nil) {
		t.Fatal("matching origin rejected")
	}
	r.Header.Set("Origin", "https://attacker.example")
	if sameOrigin(r, nil) {
		t.Fatal("cross origin accepted without an allowlist")
	}
	if !sameOrigin(r, []string{"https://attacker.example"}) {
		t.Fatal("explicitly allowed origin rejected")
	}
}
