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
	providerNanoGPT      = "nanogpt"
	providerOpenRouter   = "openrouter"
	defaultProvider      = providerNanoGPT
	chatModel            = "yetalabs/kimi-k3.1-pro-abliterated"
	imageModel           = "bytedance/seedream-v5.0-pro"
	openRouterImageModel = "bytedance-seed/seedream-5-0-pro"
	nanoGPTBaseURL       = "https://api.nano-gpt.com"
	openRouterBaseURL    = "https://openrouter.ai/api"
	extPNG               = ".png"
	extJPG               = ".jpg"
)

func providerOrDefault(provider string) string {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" {
		if v := strings.ToLower(strings.TrimSpace(os.Getenv("PHOTOBOOTH_PROVIDER"))); v != "" {
			return v
		}

		return defaultProvider
	}

	return provider
}

func validProvider(provider string) bool {
	switch provider {
	case providerNanoGPT, providerOpenRouter:
		return true
	default:
		return false
	}
}

// apiBase returns the provider API root (chat calls stay on NanoGPT).
func apiBase(provider string) string {
	if providerOrDefault(provider) == providerOpenRouter {
		if v := strings.TrimSpace(os.Getenv("OPENROUTER_BASE_URL")); v != "" {
			return strings.TrimRight(v, "/")
		}

		return openRouterBaseURL
	}

	if v := strings.TrimSpace(os.Getenv("NANO_GPT_BASE_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}

	return nanoGPTBaseURL
}

func nanoGPTBase() string {
	if v := strings.TrimSpace(os.Getenv("NANO_GPT_BASE_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}

	return nanoGPTBaseURL
}

func imageModelFor(provider string) string {
	if providerOrDefault(provider) == providerOpenRouter {
		return openRouterImageModel
	}

	return imageModel
}

func loadAPIKey(provider string) (string, error) {
	if providerOrDefault(provider) == providerOpenRouter {
		return loadKeyFromNames([]string{"OPENROUTER_API_KEY"}, "OPENROUTER_API_KEY")
	}

	return loadKeyFromNames([]string{"NANO_GPT_API_KEY", "NANOGPT_API_KEY"}, "NANO_GPT_API_KEY")
}

func loadKeyFromNames(names []string, label string) (string, error) {
	for _, keyName := range names {
		if v := strings.TrimSpace(os.Getenv(keyName)); v != "" {
			return v, nil
		}
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("%s not set and cannot locate home dir: %w", label, err)
	}

	return readEnvKey(filepath.Join(home, ".env"), names, label)
}

func readEnvKey(envPath string, names []string, label string) (string, error) {
	//nolint:gosec // reading the user's own ~/.env key file is intentional
	f, err := os.Open(envPath)
	if err != nil {
		return "", fmt.Errorf("%s not set and cannot read %s: %w", label, envPath, err)
	}
	defer func() { _ = f.Close() }()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if key := parseEnvLine(sc.Text(), names); key != "" {
			return key, nil
		}
	}

	if err := sc.Err(); err != nil {
		return "", fmt.Errorf("read %s: %w", envPath, err)
	}

	return "", fmt.Errorf("%s not found in environment or %s", label, envPath)
}

func parseEnvLine(line string, names []string) string {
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
	matched := false

	for _, name := range names {
		if key == name {
			matched = true

			break
		}
	}

	if !matched {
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
