package httpapi

import (
	"strings"
	"testing"
)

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

func TestValidateCreateMessageBoundaries(t *testing.T) {
	bodyMax := strings.Repeat("b", 20000)
	bodyOver := strings.Repeat("b", 20001)
	dedupMax := strings.Repeat("d", 256)
	dedupOver := strings.Repeat("d", 257)
	valid := []createMessageRequest{
		{Title: strings.Repeat("t", 200)},
		{Title: "t", Body: &bodyMax},
		{Title: "t", Channel: strings.Repeat("c", 64)},
		{Title: "t", Priority: "critical"},
		{Title: "t", DedupKey: &dedupMax},
	}
	for i, req := range valid {
		if err := validateCreateMessage(&req); err != nil {
			t.Fatalf("valid case %d rejected: %v", i, err)
		}
	}
	titleOver := strings.Repeat("t", 201)
	channelOver := strings.Repeat("c", 65)
	invalid := []createMessageRequest{
		{Title: titleOver},
		{Title: "t", Body: &bodyOver},
		{Title: "t", Channel: channelOver},
		{Title: "t", Priority: "urgent"},
		{Title: "t", DedupKey: &dedupOver},
	}
	for i, req := range invalid {
		if err := validateCreateMessage(&req); err == nil {
			t.Fatalf("invalid case %d accepted", i)
		}
	}
}

func TestNormalizeTagsAndFilter(t *testing.T) {
	got, err := normalizeTags([]string{" #SMS ", "otp", "sms", "", "  #SIM1 ", "银行"})
	if err != nil {
		t.Fatalf("normalizeTags failed: %v", err)
	}
	want := []string{"sms", "otp", "sim1", "银行"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got[%d]=%q, want %q", i, got[i], want[i])
		}
	}

	if _, err := normalizeTags([]string{"bad tag"}); err == nil {
		t.Fatal("tag with space accepted")
	}
	if _, err := normalizeTags([]string{strings.Repeat("a", 33)}); err == nil {
		t.Fatal("overlong tag accepted")
	}
	tooMany := []string{"t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8", "t9", "t10", "t11"}
	if _, err := normalizeTags(tooMany); err == nil {
		t.Fatal("more than 10 tags accepted")
	}

	parsed, err := parseTagFilter("#SMS, otp , sms")
	if err != nil {
		t.Fatalf("parseTagFilter failed: %v", err)
	}
	if len(parsed) != 2 || parsed[0] != "sms" || parsed[1] != "otp" {
		t.Fatalf("parseTagFilter got %v", parsed)
	}

	merged := mergeTagsCapped([]string{"sms", "otp"}, []string{"OTP", "bank"}, 10)
	if len(merged) != 3 || merged[0] != "sms" || merged[1] != "otp" || merged[2] != "bank" {
		t.Fatalf("mergeTagsCapped got %v", merged)
	}
}
