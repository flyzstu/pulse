package push

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestAllowedPublicIP(t *testing.T) {
	cases := []struct {
		ip      string
		allowed bool
	}{
		{"1.1.1.1", true}, {"8.8.8.8", true}, {"127.0.0.1", false}, {"10.1.2.3", false},
		{"169.254.1.1", false}, {"::1", false}, {"fc00::1", false}, {"2001:4860:4860::8888", true},
		{"192.0.2.1", false}, {"198.18.0.1", false}, {"100.64.0.1", false}, {"2001:db8::1", false},
	}
	for _, tc := range cases {
		if got := allowedPublicIP(net.ParseIP(tc.ip)); got != tc.allowed {
			t.Errorf("allowedPublicIP(%s)=%v want=%v", tc.ip, got, tc.allowed)
		}
	}
}

func TestValidateEndpointRejectsUnsafeSchemesAndAddresses(t *testing.T) {
	for _, endpoint := range []string{"http://example.com/push", "https://127.0.0.1/push", "https://localhost/push", "https://user@example.com/push", "https://example.com:444/push"} {
		if err := ValidateEndpoint(context.Background(), endpoint); err == nil {
			t.Errorf("unsafe endpoint %q accepted", endpoint)
		}
	}
}

func TestResolverRejectsMixedPublicAndPrivateAnswers(t *testing.T) {
	lookup := func(context.Context, string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("1.1.1.1")}, {IP: net.ParseIP("10.0.0.8")}}, nil
	}
	if _, _, err := resolveEndpointWith(context.Background(), "https://push.example.test/endpoint", lookup); err == nil {
		t.Fatal("mixed public/private DNS answers accepted")
	}
}

func TestPinnedDialerIgnoresRequestHostname(t *testing.T) {
	addresses := []net.IPAddr{{IP: net.ParseIP("1.1.1.1")}}
	var dialTarget string
	dial := func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		_ = server.Close()
		return client, nil
	}
	pinned := pinnedDialer(addresses, "443", func(ctx context.Context, network, address string) (net.Conn, error) {
		dialTarget = address
		return dial(ctx, network, address)
	})
	conn, err := pinned(context.Background(), "tcp", "169.254.169.254:443")
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if dialTarget != "1.1.1.1:443" {
		t.Fatalf("dial target=%q; request host was not overridden with resolved address", dialTarget)
	}
}

type redirectRoundTripper struct{ calls int }

func (r *redirectRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	r.calls++
	return &http.Response{StatusCode: http.StatusTemporaryRedirect, Header: http.Header{"Location": []string{"https://attacker.invalid/"}}, Body: io.NopCloser(strings.NewReader("redirect")), Request: nil}, nil
}

func TestPushHTTPClientDoesNotFollowRedirects(t *testing.T) {
	transport := &redirectRoundTripper{}
	response, err := newHTTPClient(transport).Get("https://push.example.test/endpoint")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("status=%d, want redirect response", response.StatusCode)
	}
	if transport.calls != 1 {
		t.Fatalf("transport requests=%d, redirect followed", transport.calls)
	}
}
