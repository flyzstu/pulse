package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type WebhookConfig struct {
	URL        string            `json:"url"`
	WebhookURL string            `json:"webhook_url"`
	Method     string            `json:"method"`
	Headers    map[string]string `json:"headers"`
}

func SendWebhook(ctx context.Context, configJSON []byte, messageID, title, body, priority, channel string, messagePayload map[string]any) error {
	var cfg WebhookConfig
	if err := json.Unmarshal(configJSON, &cfg); err != nil {
		return fmt.Errorf("invalid webhook config: %w", err)
	}
	if cfg.URL == "" && cfg.WebhookURL != "" {
		cfg.URL = cfg.WebhookURL
	}
	cfg.URL = strings.TrimSpace(cfg.URL)
	if cfg.URL == "" {
		return errors.New("webhook url is required")
	}

	u, addresses, err := resolveOutboundURL(ctx, cfg.URL)
	if err != nil {
		return err
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}

	method := strings.ToUpper(strings.TrimSpace(cfg.Method))
	if method == "" {
		method = http.MethodPost
	}

	payload := map[string]any{
		"event":     "message.created",
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"message": map[string]any{
			"id":       messageID,
			"title":    title,
			"body":     body,
			"priority": priority,
			"channel":  channel,
			"payload":  messagePayload,
		},
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, method, cfg.URL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range cfg.Headers {
		req.Header.Set(k, v)
	}

	client := outboundHTTPClient(addresses, port)
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("webhook request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook rejected (HTTP %d)", resp.StatusCode)
	}

	return nil
}
