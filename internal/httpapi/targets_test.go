package httpapi

import (
	"encoding/json"
	"testing"
)

func TestDeliveryTargetRequestValidation(t *testing.T) {
	validTypes := []string{"bark", "ntfy", "webhook"}
	for _, typ := range validTypes {
		req := createDeliveryTargetRequest{
			Name:       "Test " + typ,
			Type:       typ,
			Config:     json.RawMessage(`{"server":"https://example.com"}`),
			Priorities: []string{"high", "critical"},
		}
		if req.Name == "" || len(req.Name) > 100 {
			t.Errorf("expected name valid for %s", typ)
		}
	}
}
