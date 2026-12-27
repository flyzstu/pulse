package httpapi

import "testing"

func TestIsSafeLoopbackCallback(t *testing.T) {
	valid := []string{
		"http://127.0.0.1:54321/callback",
		"http://127.0.0.1:1024/callback",
		"http://127.0.0.1:65535/callback",
		"http://[::1]:49152/callback",
	}
	for _, u := range valid {
		if !isSafeLoopbackCallback(u) {
			t.Errorf("expected valid loopback callback: %s", u)
		}
	}

	invalid := []string{
		"",
		"https://127.0.0.1:54321/callback",
		"http://localhost:54321/callback",
		"http://127.0.0.1/callback",
		"http://127.0.0.1:80/callback",
		"http://127.0.0.1:54321/other",
		"http://127.0.0.1:54321/callback?foo=bar",
		"http://127.0.0.1:54321/callback#frag",
		"http://user@127.0.0.1:54321/callback",
		"http://evil.example:54321/callback",
		"http://127.0.0.1:99999/callback",
	}
	for _, u := range invalid {
		if isSafeLoopbackCallback(u) {
			t.Errorf("expected invalid loopback callback: %s", u)
		}
	}
}
