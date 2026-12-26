package push

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/golang-jwt/jwt/v5"
)

func ValidateEndpoint(ctx context.Context, raw string) error {
	_, _, err := resolveEndpoint(ctx, raw)
	return err
}

// ErrSubscriptionExpired indicates the push service returned 404/410 for a
// subscription that should be disabled rather than retried.
var ErrSubscriptionExpired = errors.New("subscription expired")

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
	// webpush-go's own VAPID JWT is rejected by Apple (403 BadJwtToken) while
	// accepted by Mozilla; sign the Authorization header ourselves per RFC
	// 8292 (mirrors the web-push-libs/web-push reference implementation) and
	// override whatever the library generates via the transport.
	authHeader, err := vapidAuthorizationHeader(endpoint, subject, publicKey, privateKey, time.Now())
	if err != nil {
		return fmt.Errorf("build vapid authorization: %w", err)
	}
	transport := &vapidTransport{
		auth: authHeader,
		base: &http.Transport{
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, ServerName: u.Hostname()},
			DialContext:     pinnedDialer(addresses, port, dial),
		},
	}
	client := newHTTPClient(transport)
	defer transport.base.CloseIdleConnections()
	subscription := &webpush.Subscription{Endpoint: endpoint, Keys: webpush.Keys{P256dh: p256dh, Auth: auth}}
	response, err := webpush.SendNotificationWithContext(ctx, []byte(payload), subscription, &webpush.Options{
		Subscriber:      subject,
		VAPIDPublicKey:  publicKey,
		VAPIDPrivateKey: privateKey,
		TTL:             86400,
		Urgency:         webpush.UrgencyNormal,
		HTTPClient:      client,
	})
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusGone || response.StatusCode == http.StatusNotFound {
		return ErrSubscriptionExpired
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 512))
		detail := strings.TrimSpace(string(body))
		if detail == "" {
			var headers []string
			for _, h := range []string{"X-WNS-Error-Description", "X-WNS-Status", "X-WNS-NotificationStatus"} {
				if v := strings.TrimSpace(response.Header.Get(h)); v != "" {
					headers = append(headers, h+"="+v)
				}
			}
			detail = strings.Join(headers, ", ")
		}
		return fmt.Errorf("push service rejected notification (HTTP %d): %s", response.StatusCode, detail)
	}
	return nil
}

// vapidAuthorizationHeader builds the RFC 8292 Authorization value
// ("vapid t=<JWT>, k=<public key>") with the same JWT shape as the
// web-push-libs/web-push reference: ES256, aud = endpoint origin,
// exp = now+12h, sub = mailto/contact URI.
func vapidAuthorizationHeader(endpoint, subject, publicKey, privateKey string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(subject, "mailto:") && !strings.HasPrefix(subject, "https:") {
		subject = "mailto:" + subject
	}
	raw, err := base64.RawURLEncoding.DecodeString(privateKey)
	if err != nil {
		return "", fmt.Errorf("decode vapid private key: %w", err)
	}
	curve := elliptic.P256()
	priv := &ecdsa.PrivateKey{PublicKey: ecdsa.PublicKey{Curve: curve}, D: new(big.Int).SetBytes(raw)}
	priv.X, priv.Y = curve.ScalarMult(curve.Params().Gx, curve.Params().Gy, raw)
	token := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
		"aud": u.Scheme + "://" + u.Host,
		"exp": now.Add(12 * time.Hour).Unix(),
		"sub": subject,
	})
	signed, err := token.SignedString(priv)
	if err != nil {
		return "", err
	}
	return "vapid t=" + signed + ", k=" + publicKey, nil
}

// vapidTransport overrides the Authorization header webpush-go generates
// (403 BadJwtToken on Apple's push service) with a spec-conforming one.
type vapidTransport struct {
	base *http.Transport
	auth string
}

func (t *vapidTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", t.auth)
	return t.base.RoundTrip(clone)
}

type lookupIPFunc func(context.Context, string) ([]net.IPAddr, error)
type dialContextFunc func(context.Context, string, string) (net.Conn, error)

func pinnedDialer(addresses []net.IPAddr, port string, dial dialContextFunc) dialContextFunc {
	return func(ctx context.Context, network, _ string) (net.Conn, error) {
		hosts, nets := parseAllowlist()
		var lastErr error
		for _, address := range addresses {
			if isBlockedOutboundIP(address.IP) && !ipInNets(address.IP, nets) && !hostInList(address.IP.String(), hosts) {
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
