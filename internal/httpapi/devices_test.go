package httpapi

import (
	"strings"
	"testing"
)

func TestGenerateFriendlyDeviceName(t *testing.T) {
	platforms := []string{"ios_pwa", "android_pwa", "desktop_pwa", "web", "unknown"}
	for _, p := range platforms {
		name, identifier := generateFriendlyDeviceName(p)
		if strings.TrimSpace(name) == "" {
			t.Errorf("expected non-empty name for platform %s", p)
		}
		if !identifierRegex.MatchString(identifier) {
			t.Errorf("generated identifier %q does not match regex", identifier)
		}
	}
}

func TestDeviceIdentifierValidation(t *testing.T) {
	valid := []string{"my-iphone", "work_mac", "device-1", "desktop-swift-falcon"}
	for _, v := range valid {
		if !identifierRegex.MatchString(v) {
			t.Errorf("expected valid identifier: %s", v)
		}
	}

	invalid := []string{"-invalid", "_bad", "has space", "HAS_UPPER", "invalid!", ""}
	for _, inv := range invalid {
		if identifierRegex.MatchString(inv) {
			t.Errorf("expected invalid identifier: %s", inv)
		}
	}
}
