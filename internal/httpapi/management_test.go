package httpapi

import "testing"

func TestValidClock(t *testing.T) {
	for _, value := range []string{"00:00", "09:30", "23:59"} {
		if !validClock(value) {
			t.Errorf("valid clock %q rejected", value)
		}
	}
	for _, value := range []string{"24:00", "12:60", "9:30", "12:3", "ab:cd"} {
		if validClock(value) {
			t.Errorf("invalid clock %q accepted", value)
		}
	}
}

func TestValidSlug(t *testing.T) {
	for _, slug := range []string{"general", "0", "a_b-c", "work_1"} {
		if !validSlug(slug) {
			t.Errorf("valid slug %q rejected", slug)
		}
	}
	for _, slug := range []string{"", "-bad", "_bad", "UPPER", "has space", "a/b"} {
		if validSlug(slug) {
			t.Errorf("invalid slug %q accepted", slug)
		}
	}
}
