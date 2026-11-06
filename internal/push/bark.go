package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type BarkConfig struct {
	Server     string `json:"server"`
	BarkServer string `json:"bark_server"`
	DeviceKey  string `json:"device_key"`
	BarkKey    string `json:"bark_key"`
	Call       bool   `json:"call"`
	Volume     *int   `json:"volume"`
	Sound      string `json:"sound"`
	Group      string `json:"group"`
	Badge      *int   `json:"badge"`
}

func SendBark(ctx context.Context, configJSON []byte, title, body, priority, channel, clickURL string, messagePayload map[string]any) error {
	var cfg BarkConfig
	if err := json.Unmarshal(configJSON, &cfg); err != nil {
		return fmt.Errorf("invalid bark config: %w", err)
	}
	if cfg.BarkKey != "" {
		cfg.DeviceKey = cfg.BarkKey
	}
	if cfg.BarkServer != "" {
		cfg.Server = cfg.BarkServer
	}
	cfg.DeviceKey = strings.TrimSpace(cfg.DeviceKey)
	if cfg.DeviceKey == "" {
		return errors.New("bark device_key is required")
	}
	server := strings.TrimRight(strings.TrimSpace(cfg.Server), "/")
	if server == "" {
		server = "https://api.day.app"
	}

	level := "active"
	switch priority {
	case "critical":
		level = "critical"
	case "high":
		level = "timeSensitive"
	case "low":
		level = "passive"
	}

	group := cfg.Group
	if group == "" {
		group = channel
	}

	bodyText := body
	runes := []rune(bodyText)
	if len(runes) > 500 {
		bodyText = string(runes[:500]) + "…"
	}
	payload := map[string]any{
		"device_key": cfg.DeviceKey,
		"title":      title,
		"body":       bodyText,
		"level":      level,
		"group":      group,
	}
	if clickURL != "" {
		payload["url"] = clickURL
	}
	if cfg.Call {
		payload["call"] = "1"
	}
	if cfg.Volume != nil {
		payload["volume"] = *cfg.Volume
	}
	if cfg.Sound != "" {
		payload["sound"] = cfg.Sound
	}
	if cfg.Badge != nil {
		payload["badge"] = *cfg.Badge
	}

	// 透传来自 message.payload["bark"] 的高级特性 (sound, call, volume, badge, icon, group, copy, automaticallyCopy, isArchive, level, url 等)
	if messagePayload != nil {
		if barkExtra, ok := messagePayload["bark"].(map[string]any); ok {
			for k, v := range barkExtra {
				payload[k] = v
			}
		}
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	targetURL := server + "/push"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("bark request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("bark rejected (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	var parsed struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(respBody, &parsed); err == nil && parsed.Code != 0 && parsed.Code != 200 {
		return fmt.Errorf("bark error (%d): %s", parsed.Code, parsed.Message)
	}

	return nil
}
