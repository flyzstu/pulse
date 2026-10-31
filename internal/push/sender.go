package push

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
)

func ValidateEndpoint(ctx context.Context, raw string) error {
	_, _, err := resolveEndpoint(ctx, raw)
	return err
}

func Send(ctx context.Context, endpoint, p256dh, auth, payload, subject, publicKey, privateKey string) error {
	return sendWith(ctx, endpoint, p256dh, auth, payload, subject, publicKey, privateKey, net.DefaultResolver.LookupIPAddr, (&net.Dialer{Timeout: 5 * time.Second}).DialContext)
}

func sendWith(ctx context.Context, endpoint, p256dh, auth, payload, subject, publicKey, privateKey string, lookup lookupIPFunc, dial dialContextFunc) error {
	u, addresses, err := resolveEndpointWith(ctx, endpoint, lookup)
	if err != nil {
		return err
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	if port != "443" {
		return errors.New("nonstandard HTTPS ports are not allowed")
	}
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, ServerName: u.Hostname()},
		DialContext:     pinnedDialer(addresses, port, dial),
	}
	client := newHTTPClient(transport)
	defer transport.CloseIdleConnections()
	subscription := &webpush.Subscription{Endpoint: endpoint, Keys: webpush.Keys{P256dh: p256dh, Auth: auth}}
	response, err := webpush.SendNotificationWithContext(ctx, []byte(payload), subscription, &webpush.Options{Subscriber: subject, VAPIDPublicKey: publicKey, VAPIDPrivateKey: privateKey, HTTPClient: client})
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusGone || response.StatusCode == http.StatusNotFound {
		return errors.New("subscription expired")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return errors.New("push service rejected notification")
	}
	return nil
}

type lookupIPFunc func(context.Context, string) ([]net.IPAddr, error)
type dialContextFunc func(context.Context, string, string) (net.Conn, error)

func pinnedDialer(addresses []net.IPAddr, port string, dial dialContextFunc) dialContextFunc {
	return func(ctx context.Context, network, _ string) (net.Conn, error) {
		var lastErr error
		for _, address := range addresses {
			if !allowedPublicIP(address.IP) {
				continue
			}
			conn, err := dial(ctx, network, net.JoinHostPort(address.IP.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, errors.New("no validated public address connected")
	}
}

func newHTTPClient(transport http.RoundTripper) *http.Client {
	return &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func resolveEndpoint(ctx context.Context, raw string) (*url.URL, []net.IPAddr, error) {
	return resolveEndpointWith(ctx, raw, net.DefaultResolver.LookupIPAddr)
}

func resolveEndpointWith(ctx context.Context, raw string, lookup lookupIPFunc) (*url.URL, []net.IPAddr, error) {
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return nil, nil, errors.New("invalid endpoint URL")
	}
	if net.ParseIP(u.Hostname()) != nil {
		return nil, nil, errors.New("IP literal not allowed")
	}
	if u.Port() != "" && u.Port() != "443" {
		return nil, nil, errors.New("nonstandard HTTPS ports are not allowed")
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	addresses, err := lookup(lookupCtx, u.Hostname())
	if err != nil || len(addresses) == 0 {
		return nil, nil, errors.New("endpoint host does not resolve")
	}
	for _, address := range addresses {
		if !allowedPublicIP(address.IP) {
			return nil, nil, errors.New("endpoint resolves to a non-public address")
		}
	}
	return u, addresses, nil
}

func allowedPublicIP(ip net.IP) bool {
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	blocked := []string{
		"100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "2001:db8::/32", "2001::/23",
		"2002::/16", "64:ff9b:1::/48",
	}
	for _, raw := range blocked {
		_, prefix, err := net.ParseCIDR(raw)
		if err == nil && prefix.Contains(ip) {
			return false
		}
	}
	return true
}
