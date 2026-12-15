// Package main implements the photobooth CLI for generating Neroka photos.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	chatModel  = "yetalabs/kimi-k3.1-pro-abliterated"
	imageModel = "bytedance/seedream-v5.0-pro"
	extPNG     = ".png"
	extJPG     = ".jpg"
)

func apiBase() string {
	if v := strings.TrimSpace(os.Getenv("NANO_GPT_BASE_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}

	return "https://api.nano-gpt.com"
}

func loadAPIKey() (string, error) {
	for _, keyName := range []string{"NANO_GPT_API_KEY", "NANOGPT_API_KEY"} {
		if v := strings.TrimSpace(os.Getenv(keyName)); v != "" {
			return v, nil
		}
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("NANO_GPT_API_KEY not set and cannot locate home dir: %w", err)
	}

	return readEnvKey(filepath.Join(home, ".env"))
}

func readEnvKey(envPath string) (string, error) {
	//nolint:gosec // reading the user's own ~/.env key file is intentional
	f, err := os.Open(envPath)
	if err != nil {
		return "", fmt.Errorf("NANO_GPT_API_KEY not set and cannot read %s: %w", envPath, err)
	}
	defer func() { _ = f.Close() }()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if key := parseEnvLine(sc.Text()); key != "" {
			return key, nil
		}
	}

	if err := sc.Err(); err != nil {
		return "", fmt.Errorf("read %s: %w", envPath, err)
	}

	return "", fmt.Errorf("NANO_GPT_API_KEY not found in environment or %s", envPath)
}

func parseEnvLine(line string) string {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return ""
	}

	line = strings.TrimPrefix(line, "export ")

	key, value, ok := strings.Cut(line, "=")
	if !ok {
		return ""
	}

	key = strings.TrimSpace(key)
	if key != "NANO_GPT_API_KEY" && key != "NANOGPT_API_KEY" {
		return ""
	}

	return unquote(strings.TrimSpace(value))
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
		return v[1 : len(v)-1]
	}

	return v
}

const (
	httpTimeout     = 600 * time.Second
	errBodyLimit    = 2000
	decodeBodyLimit = 1000
)

var httpClient = &http.Client{Timeout: httpTimeout}

func postJSON(url, apiKey string, payload, out any, timeout time.Duration, authBearer bool) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode request: %w", err)
	}

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	setAuth(req, apiKey, authBearer)

	raw, err := doRequest(req, timeout)
	if err != nil {
		return err
	}

	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode response: %w (body: %s)", err, truncate(string(raw), decodeBodyLimit))
	}

	return nil
}

func setAuth(req *http.Request, apiKey string, authBearer bool) {
	if authBearer {
		req.Header.Set("Authorization", "Bearer "+apiKey)

		return
	}

	req.Header.Set("X-Api-Key", apiKey)
}

func doRequest(req *http.Request, timeout time.Duration) ([]byte, error) {
	client := httpClient
	if timeout > 0 {
		clone := *httpClient
		clone.Timeout = timeout
		client = &clone
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request %s: %w", req.URL, err)
	}

	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, req.URL, truncate(string(raw), errBodyLimit))
	}

	return raw, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}

	return s[:n] + "…"
}
