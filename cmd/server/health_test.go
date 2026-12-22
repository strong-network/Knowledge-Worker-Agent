// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func withFastHealthRetry(t *testing.T) {
	t.Helper()
	oldDeadline, oldInterval := healthRetryDeadline, healthRetryInterval
	healthRetryDeadline = 60 * time.Millisecond
	healthRetryInterval = 10 * time.Millisecond
	t.Cleanup(func() {
		healthRetryDeadline = oldDeadline
		healthRetryInterval = oldInterval
	})
}

func TestRunHealthCheck_SuccessWhenReady(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/status" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"status":"ready","opencode_ready":true}`)
	}))
	defer srv.Close()

	code := runHealthCheck([]string{"--url=" + srv.URL + "/api/status", "--timeout=2s"})
	if code != 0 {
		t.Errorf("expected exit code 0, got %d", code)
	}
}

func TestRunHealthCheck_WaitsUntilBackendReady(t *testing.T) {
	withFastHealthRetry(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) < 3 {
			fmt.Fprint(w, `{"status":"starting","opencode_ready":false}`)
			return
		}
		fmt.Fprint(w, `{"status":"ready","opencode_ready":true}`)
	}))
	defer srv.Close()

	code := runHealthCheck([]string{"--url=" + srv.URL + "/api/status", "--timeout=2s"})
	if code != 0 {
		t.Errorf("expected exit code 0 after transition to ready, got %d", code)
	}
	if calls.Load() < 3 {
		t.Errorf("expected retries while starting, got %d calls", calls.Load())
	}
}

func TestRunHealthCheck_FailsWhenNotReady(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"starting", `{"status":"starting","opencode_ready":false}`},
		{"starting with opencode ready", `{"status":"starting","opencode_ready":true}`},
		{"ready without opencode", `{"status":"ready","opencode_ready":false}`},
		{"degraded", `{"status":"degraded","opencode_ready":false}`},
		{"plain text ok", `ok`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withFastHealthRetry(t)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()

			code := runHealthCheck([]string{"--url=" + srv.URL + "/api/status", "--timeout=2s"})
			if code != 1 {
				t.Errorf("body %q: expected exit code 1, got %d", tc.body, code)
			}
		})
	}
}

func TestRunHealthCheck_BlockedReturnsZero(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"status":"blocked","opencode_ready":false}`)
	}))
	defer srv.Close()

	code := runHealthCheck([]string{"--url=" + srv.URL + "/api/status", "--timeout=2s"})
	if code != 0 {
		t.Errorf("expected exit code 0 for blocked workspace, got %d", code)
	}
}

func TestRunHealthCheck_NonOK(t *testing.T) {
	withFastHealthRetry(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	code := runHealthCheck([]string{"--url=" + srv.URL + "/api/status", "--timeout=2s"})
	if code != 1 {
		t.Errorf("expected exit code 1, got %d", code)
	}
}

func TestRunHealthCheck_ConnectionRefused(t *testing.T) {
	withFastHealthRetry(t)
	// Port 1 is reserved/unused; connect should fail fast.
	code := runHealthCheck([]string{"--url=http://127.0.0.1:1/api/status", "--timeout=500ms"})
	if code != 1 {
		t.Errorf("expected exit code 1, got %d", code)
	}
}

func TestRunHealthCheck_HelpReturnsZero(t *testing.T) {
	code := runHealthCheck([]string{"--help"})
	if code != 0 {
		t.Errorf("expected --help to exit 0, got %d", code)
	}
}

func TestRunHealthCheck_UsesHostPortFlags(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/status" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"status":"ready","opencode_ready":true}`)
	}))
	defer srv.Close()

	// Parse host:port out of the test server URL (form http://127.0.0.1:NNNN).
	addr := strings.TrimPrefix(srv.URL, "http://")
	host, port, ok := strings.Cut(addr, ":")
	if !ok {
		t.Fatalf("could not parse %q", srv.URL)
	}

	code := runHealthCheck([]string{"--host=" + host, "--port=" + port, "--timeout=2s"})
	if code != 0 {
		t.Errorf("expected exit code 0, got %d", code)
	}
}
