package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

type NtfyConfig struct {
	Server     string `json:"server"`
	NtfyServer string `json:"ntfy_server"`
	Topic      string `json:"topic"`
	NtfyTopic  string `json:"ntfy_topic"`
	Token      string `json:"token"`
	NtfyToken  string `json:"ntfy_token"`
}

func SendNtfy(ctx context.Context, configJSON []byte, title, body, priority, channel, clickURL string, messagePayload map[string]any) error {
	var cfg NtfyConfig
	if err := json.Unmarshal(configJSON, &cfg); err != nil {
		return fmt.Errorf("invalid ntfy config: %w", err)
	}
	if cfg.NtfyTopic != "" {
		cfg.Topic = cfg.NtfyTopic
	}
	if cfg.NtfyServer != "" {
		cfg.Server = cfg.NtfyServer
	}
	if cfg.NtfyToken != "" {
		cfg.Token = cfg.NtfyToken
	}
	cfg.Topic = strings.TrimSpace(cfg.Topic)
	if cfg.Topic == "" {
		return errors.New("ntfy topic is required")
	}
	server := strings.TrimRight(strings.TrimSpace(cfg.Server), "/")
	if server == "" {
		server = "https://ntfy.sh"
	}

	priorityInt := 3
	tags := []string{"bell", "pulse", channel}
	switch priority {
	case "critical":
		priorityInt = 5
		tags = []string{"rotating_light", "pulse", channel}
	case "high":
		priorityInt = 4
		tags = []string{"warning", "pulse", channel}
	case "low":
		priorityInt = 2
		tags = []string{"sound_low", "pulse", channel}
	}

	payload := map[string]any{
		"topic":    cfg.Topic,
		"title":    title,
		"message":  body,
		"priority": priorityInt,
		"tags":     tags,
	}
	if clickURL != "" {
		payload["click"] = clickURL
	}

	// 仅透传白名单内的 ntfy 高级字段，避免覆盖 topic/title/message 等核心字段
	ntfyAllowedExtra := map[string]bool{
		"actions": true, "tags": true, "attach": true, "icon": true,
		"click": true, "email": true, "delay": true, "filename": true, "markdown": true,
	}
	if messagePayload != nil {
		if ntfyExtra, ok := messagePayload["ntfy"].(map[string]any); ok {
			for k, v := range ntfyExtra {
				if ntfyAllowedExtra[k] {
					payload[k] = v
				}
			}
		}
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	u, addresses, err := resolveOutboundURL(ctx, server)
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

	targetURL := server
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(cfg.Token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.Token))
	}

	client := outboundHTTPClient(addresses, port)
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("ntfy request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("ntfy rejected (HTTP %d)", resp.StatusCode)
	}

	return nil
}
