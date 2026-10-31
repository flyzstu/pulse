package httpapi

import "testing"

func TestAllowedMessageTransitions(t *testing.T) {
	cases := []struct {
		from, to string
		allowed  bool
	}{
		{"unread", "read", true}, {"unread", "archived", true}, {"read", "unread", true},
		{"read", "archived", true}, {"archived", "unread", true}, {"archived", "read", true},
		{"unread", "unread", false}, {"read", "archived", true}, {"archived", "archived", false},
		{"deleted", "read", false},
	}
	for _, tc := range cases {
		if got := allowedTransition(tc.from, tc.to); got != tc.allowed {
			t.Errorf("allowedTransition(%q, %q) = %v, want %v", tc.from, tc.to, got, tc.allowed)
		}
	}
}

func TestValidateCreateMessage(t *testing.T) {
	valid := createMessageRequest{Title: "title"}
	if err := validateCreateMessage(&valid); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	invalid := createMessageRequest{Title: " "}
	if err := validateCreateMessage(&invalid); err == nil {
		t.Fatal("empty title accepted")
	}
	invalid = createMessageRequest{Title: "title", Priority: "urgent"}
	if err := validateCreateMessage(&invalid); err == nil {
		t.Fatal("unknown priority accepted")
	}
}
