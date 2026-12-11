package push

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// PULSE_ALLOWED_OUTBOUND_HOSTS, when set, explicitly allowlists
// comma-separated hostnames or CIDRs that resolve to private/internal
// addresses. By default (unset or empty) all private/loopback/link-local
// addresses are rejected.
const outboundAllowlistEnv = "PULSE_ALLOWED_OUTBOUND_HOSTS"

// parseAllowlist parses PULSE_ALLOWED_OUTBOUND_HOSTS into local slices so
// concurrent callers never race and tests can override via t.Setenv.
func parseAllowlist() (hosts []string, nets []*net.IPNet) {
	raw := os.Getenv(outboundAllowlistEnv)
	if raw == "" {
		return nil, nil
	}
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if _, cidr, err := net.ParseCIDR(entry); err == nil {
			nets = append(nets, cidr)
		} else {
			hosts = append(hosts, strings.ToLower(entry))
		}
	}
	return hosts, nets
}

func hostInList(hostname string, hosts []string) bool {
	hostname = strings.ToLower(hostname)
	for _, h := range hosts {
		if h == hostname {
			return true
		}
	}
	return false
}

func ipInNets(ip net.IP, nets []*net.IPNet) bool {
	for _, cidr := range nets {
		if cidr.Contains(ip) {
			return true
		}
	}
	return false
}

// ValidateOutboundHost checks whether hostname is safe to dial outbound:
// literal IPs are checked directly, hostnames are resolved (3s timeout) and
// every resulting address must be non-blocked unless allowlisted.
func ValidateOutboundHost(hostname string) error {
	hostname = strings.TrimSpace(hostname)
	if hostname == "" {
		return errors.New("URL host is required")
	}
	hosts, nets := parseAllowlist()
	if ip := net.ParseIP(hostname); ip != nil {
		if isBlockedOutboundIP(ip) && !ipInNets(ip, nets) && !hostInList(hostname, hosts) {
			return errors.New("destination host resolves to a blocked address")
		}
		return nil
	}
	if hostInList(hostname, hosts) {
		return nil
	}
	lookupCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	addresses, err := net.DefaultResolver.LookupIPAddr(lookupCtx, hostname)
	if err != nil || len(addresses) == 0 {
		return errors.New("destination host does not resolve")
	}
	for _, addr := range addresses {
		if isBlockedOutboundIP(addr.IP) && !ipInNets(addr.IP, nets) {
			return errors.New("destination host resolves to a blocked address")
		}
	}
	return nil
}

// resolveOutboundURL parses raw URL, resolves DNS with a timeout, and blocks
// any address that is private/loopback/link-local/CGNAT/reserved/metadata
// unless explicitly allowlisted. Returns the parsed URL and resolved
// addresses suitable for a pinned dialer.
func resolveOutboundURL(ctx context.Context, raw string) (*url.URL, []net.IPAddr, error) {
	u, err := url.ParseRequestURI(raw)
	if err != nil {
		return nil, nil, errors.New("invalid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, nil, errors.New("URL scheme must be http or https")
	}
	hostname := u.Hostname()
	if hostname == "" {
		return nil, nil, errors.New("URL host is required")
	}
	hosts, nets := parseAllowlist()

	// Literal IP: validate directly.
	if ip := net.ParseIP(hostname); ip != nil {
		if isBlockedOutboundIP(ip) && !ipInNets(ip, nets) && !hostInList(hostname, hosts) {
			return nil, nil, errors.New("host resolves to a blocked address")
		}
		return u, []net.IPAddr{{IP: ip}}, nil
	}

	// Hostname allowlisted explicitly: skip block check, resolve for pinned dialer.
	if hostInList(hostname, hosts) {
		lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		addresses, err := net.DefaultResolver.LookupIPAddr(lookupCtx, hostname)
		if err != nil || len(addresses) == 0 {
			return nil, nil, errors.New("host does not resolve")
		}
		return u, addresses, nil
	}

	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	addresses, err := net.DefaultResolver.LookupIPAddr(lookupCtx, hostname)
	if err != nil || len(addresses) == 0 {
		return nil, nil, errors.New("host does not resolve")
	}
	for _, addr := range addresses {
		if isBlockedOutboundIP(addr.IP) && !ipInNets(addr.IP, nets) {
			return nil, nil, fmt.Errorf("host resolves to a blocked address")
		}
	}
	return u, addresses, nil
}

// isBlockedOutboundIP reports whether the IP is loopback, private,
// link-local, CGNAT, reserved, or cloud metadata (169.254.169.254).
func isBlockedOutboundIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	// Cloud metadata endpoints.
	metadata := net.ParseIP("169.254.169.254")
	if metadata.Equal(ip) {
		return true
	}
	// CGNAT 100.64.0.0/10
	_, cgnat, _ := net.ParseCIDR("100.64.0.0/10")
	if cgnat.Contains(ip) {
		return true
	}
	// Reserved/documentation ranges.
	reserved := []string{
		"192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24",
		"2001:db8::/32", "2001::/23", "2002::/16",
	}
	for _, cidrRaw := range reserved {
		_, cidr, _ := net.ParseCIDR(cidrRaw)
		if cidr != nil && cidr.Contains(ip) {
			return true
		}
	}
	return false
}

// outboundHTTPClient returns an HTTP client that does not follow redirects,
// enforces TLS ≥1.2, pins dialed IPs, and has a bounded timeout.
func outboundHTTPClient(addresses []net.IPAddr, port string) *http.Client {
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		DialContext:     pinnedDialer(addresses, port, (&net.Dialer{Timeout: 5 * time.Second}).DialContext),
	}
	return &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}