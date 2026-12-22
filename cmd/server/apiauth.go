// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/env"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/layout"
)

const apiTokenCookie = "kwa_api_token"

func apiToken() string {
	return strings.TrimSpace(env.Get("KWA_API_TOKEN"))
}

// apiTokenFile holds the active KWA_API_TOKEN (0600) under .system/ so the
// local recall MCP bridge can authenticate to the server without exposing
// KWA_API_TOKEN in the spawned agent's environment.
func apiTokenFile() string {
	return filepath.Join(layout.System(), "api-token")
}

func syncAPITokenFile(token string) {
	path := apiTokenFile()
	if token == "" {
		_ = os.Remove(path)
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(token), 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

func readAPITokenFile() string {
	b, err := os.ReadFile(apiTokenFile())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// sessionCookieValue derives the cookie value from the configured API token so
// the raw token is not stored verbatim in the browser cookie, and rotating
// KWA_API_TOKEN invalidates existing sessions automatically.
func sessionCookieValue(token string) string {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte("kwa-api-session-v1"))
	return hex.EncodeToString(mac.Sum(nil))
}

func validAPIToken(r *http.Request, token string) bool {
	if token == "" {
		return true
	}
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		got := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		if subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1 {
			return true
		}
	}
	if c, err := r.Cookie(apiTokenCookie); err == nil && c.Value != "" {
		want := sessionCookieValue(token)
		if subtle.ConstantTimeCompare([]byte(c.Value), []byte(want)) == 1 {
			return true
		}
	}
	return false
}

// requireAPIToken enforces KWA_API_TOKEN on every /api/* route when a token is
// configured. Static assets, /healthz, /api/status, and /api/auth/session stay
// reachable so the browser can load the sign-in screen and health probes work.
func requireAPIToken(token string, next http.Handler) http.Handler {
	if token == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if !strings.HasPrefix(p, "/api/") || p == "/api/status" || p == "/api/auth/session" {
			next.ServeHTTP(w, r)
			return
		}
		if !validAPIToken(r, token) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("WWW-Authenticate", `Bearer realm="Knowledge Worker Agent"`)
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Authentication required"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isHTTPSRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func registerAPIAuthRoutes(mux *http.ServeMux, token string) {
	mux.HandleFunc("GET /api/auth/session", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]bool{
			"required":      token != "",
			"authenticated": token == "" || validAPIToken(r, token),
		})
	})

	mux.HandleFunc("POST /api/auth/session", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if token == "" {
			_ = json.NewEncoder(w).Encode(map[string]bool{"required": false, "authenticated": true})
			return
		}
		var req struct {
			Token string `json:"token"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Invalid request body"})
			return
		}
		got := strings.TrimSpace(req.Token)
		if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Invalid API token"})
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     apiTokenCookie,
			Value:    sessionCookieValue(token),
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
			Secure:   isHTTPSRequest(r),
		})
		_ = json.NewEncoder(w).Encode(map[string]bool{"required": true, "authenticated": true})
	})

	mux.HandleFunc("DELETE /api/auth/session", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{
			Name:     apiTokenCookie,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
			Secure:   isHTTPSRequest(r),
		})
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]bool{
			"required":      token != "",
			"authenticated": token == "",
		})
	})
}
