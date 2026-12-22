// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/env"
)

// Package-level retry defaults so tests can shorten them without slowing the suite.
var (
	healthRetryDeadline = 10 * time.Second
	healthRetryInterval = 1 * time.Second
)

type healthStatusResponse struct {
	Status        string `json:"status"`
	OpencodeReady bool   `json:"opencode_ready"`
}

// checkHealthStatus validates the /api/status JSON payload using the same
// readiness rule as the frontend's checkBackendReady: status must be "ready"
// and opencode_ready must be true. A "blocked" workspace (unmoved files) also
// returns nil so the container isn't restarted in a loop while its page
// explains what to do.
func checkHealthStatus(body []byte) error {
	var s healthStatusResponse
	if err := json.Unmarshal(body, &s); err != nil {
		return fmt.Errorf("invalid status response: %w", err)
	}
	if s.Status == "blocked" {
		return nil
	}
	if s.Status == "ready" && s.OpencodeReady {
		return nil
	}
	return fmt.Errorf("backend not ready (status=%q, opencode_ready=%t)", s.Status, s.OpencodeReady)
}

// runHealthCheck performs a GET /api/status against the configured host:port
// and exits with code 0 only once the backend and opencode are ready, 1
// otherwise. Intended for use as a SecurSpaces custom access item health probe
// or Docker HEALTHCHECK so the UI doesn't open on the "Backend is restarting"
// screen while startup is still running.
//
// CLI:
//
//	knowledge-worker-agent health [--host=H] [--port=P] [--timeout=Ns] [--url=URL]
//
// Defaults come from KWA_HOST / KWA_PORT env vars (same defaults as the
// server). When --url is provided it overrides host/port.
func runHealthCheck(args []string) int {
	host := envOr("KWA_HOST", "127.0.0.1")
	if host == "0.0.0.0" || host == "localhost" || host == "" {
		host = "127.0.0.1"
	}
	port := 8765
	if p, err := strconv.Atoi(env.Get("KWA_PORT")); err == nil && p > 0 {
		port = p
	}
	timeout := 3 * time.Second
	url := ""

	for _, a := range args {
		switch {
		case strings.HasPrefix(a, "--host="):
			host = strings.TrimPrefix(a, "--host=")
		case strings.HasPrefix(a, "--port="):
			if p, err := strconv.Atoi(strings.TrimPrefix(a, "--port=")); err == nil && p > 0 {
				port = p
			}
		case strings.HasPrefix(a, "--timeout="):
			if d, err := time.ParseDuration(strings.TrimPrefix(a, "--timeout=")); err == nil {
				timeout = d
			}
		case strings.HasPrefix(a, "--url="):
			url = strings.TrimPrefix(a, "--url=")
		case a == "-h" || a == "--help":
			fmt.Println("Usage: knowledge-worker-agent health [--host=H] [--port=P] [--timeout=3s] [--url=URL]")
			fmt.Println("Hits GET /api/status and exits 0 only when the backend is ready, 1 otherwise.")
			return 0
		}
	}

	if url == "" {
		url = fmt.Sprintf("http://%s:%d/api/status", host, port)
	}

	// Retry for at least 10 seconds before reporting failure.
	retryDeadline := healthRetryDeadline
	retryInterval := healthRetryInterval
	start := time.Now()
	client := &http.Client{Timeout: timeout}
	token := strings.TrimSpace(env.Get("KWA_API_TOKEN"))

	var lastErr error
	for {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
		if err != nil {
			cancel()
			fmt.Fprintf(os.Stderr, "health: bad URL %q: %v\n", url, err)
			return 1
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			lastErr = err
			if time.Since(start) >= retryDeadline {
				fmt.Fprintf(os.Stderr, "health: %v (retried for %s)\n", lastErr, time.Since(start).Round(time.Second))
				return 1
			}
			time.Sleep(retryInterval)
			continue
		}

		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		cancel()
		bodyTrim := strings.TrimSpace(string(body))

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if err := checkHealthStatus(body); err == nil {
				fmt.Printf("ok %s -> %d %s\n", url, resp.StatusCode, bodyTrim)
				return 0
			} else {
				lastErr = fmt.Errorf("%s -> %d: %v", url, resp.StatusCode, err)
			}
		} else {
			lastErr = fmt.Errorf("%s -> %d %s", url, resp.StatusCode, bodyTrim)
		}

		if time.Since(start) >= retryDeadline {
			fmt.Fprintf(os.Stderr, "health: %v (retried for %s)\n", lastErr, time.Since(start).Round(time.Second))
			return 1
		}
		time.Sleep(retryInterval)
	}
}

func envOr(key, fallback string) string {
	if v := env.Get(key); v != "" {
		return v
	}
	return fallback
}
