// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequireAPIToken_DisabledWhenUnset(t *testing.T) {
	mux := http.NewServeMux()
	registerAPIAuthRoutes(mux, "")
	mux.HandleFunc("POST /api/chat", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := requireAPIToken("", mux)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "http://127.0.0.1:8765/api/chat", strings.NewReader("{}")))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/chat with auth off = %d, want 200", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "http://127.0.0.1:8765/api/auth/session", nil))
	var sess map[string]bool
	if err := json.Unmarshal(rec.Body.Bytes(), &sess); err != nil {
		t.Fatal(err)
	}
	if sess["required"] || !sess["authenticated"] {
		t.Errorf("session with auth off = %v", sess)
	}
}

func TestRequireAPIToken_EnforcesBearerAndCookie(t *testing.T) {
	const secret = "test-secret-token-value"
	mux := http.NewServeMux()
	registerAPIAuthRoutes(mux, secret)
	mux.HandleFunc("POST /api/chat", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := requireAPIToken(secret, mux)

	// Unauthenticated POST /api/chat is rejected with 401.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "http://127.0.0.1:8765/api/chat", strings.NewReader("{}")))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated POST /api/chat = %d, want 401", rec.Code)
	}

	// Wrong Bearer token is rejected.
	req := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/chat", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer wrong-token")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong Bearer token = %d, want 401", rec.Code)
	}

	// Correct Bearer token is accepted.
	req = httptest.NewRequest("POST", "http://127.0.0.1:8765/api/chat", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+secret)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("valid Bearer token = %d, want 200", rec.Code)
	}

	// Status and root HTML remain reachable so the UI can load and show sign-in.
	for _, path := range []string{"/", "/api/status"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "http://127.0.0.1:8765"+path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", path, rec.Code)
		}
	}

	// GET /api/auth/session reports required=true, authenticated=false.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "http://127.0.0.1:8765/api/auth/session", nil))
	var sess map[string]bool
	if err := json.Unmarshal(rec.Body.Bytes(), &sess); err != nil {
		t.Fatal(err)
	}
	if !sess["required"] || sess["authenticated"] {
		t.Errorf("unauthenticated session = %v", sess)
	}

	// POST /api/auth/session with wrong token fails with 401.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "http://127.0.0.1:8765/api/auth/session", strings.NewReader(`{"token":"nope"}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("login with wrong token = %d, want 401", rec.Code)
	}

	// POST /api/auth/session with valid token sets HttpOnly SameSite=Strict cookie.
	loginReq := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/auth/session", strings.NewReader(`{"token":"`+secret+`"}`))
	loginReq.Header.Set("X-Forwarded-Proto", "https")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, loginReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("login with valid token = %d, want 200", rec.Code)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != apiTokenCookie {
		t.Fatalf("expected %s cookie, got %+v", apiTokenCookie, cookies)
	}
	c := cookies[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie flags: HttpOnly=%v Secure=%v SameSite=%v", c.HttpOnly, c.Secure, c.SameSite)
	}
	if c.Value == secret {
		t.Error("cookie must store a derived value, not the raw API token")
	}

	// That cookie authenticates POST /api/chat and GET /api/auth/session.
	req = httptest.NewRequest("POST", "http://127.0.0.1:8765/api/chat", strings.NewReader("{}"))
	req.AddCookie(c)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("cookie-authenticated POST /api/chat = %d, want 200", rec.Code)
	}

	// DELETE /api/auth/session clears the cookie.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("DELETE", "http://127.0.0.1:8765/api/auth/session", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("logout = %d, want 200", rec.Code)
	}
	if got := rec.Result().Cookies(); len(got) != 1 || got[0].MaxAge >= 0 {
		t.Errorf("logout should clear cookie, got %+v", got)
	}
}

func TestRefuseUntrustedHost_BlocksDNSRebinding(t *testing.T) {
	allowed := []string{"localhost", "127.0.0.1", "::1", "apps.example.com", "*.apps.example.com"}
	h := refuseUntrustedHost(allowed, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	for _, tc := range []struct {
		host string
		want int
	}{
		{"localhost:8765", http.StatusNoContent},
		{"127.0.0.1:8765", http.StatusNoContent},
		{"[::1]:8765", http.StatusNoContent},
		{"chat-123.apps.example.com", http.StatusNoContent},
		{"apps.example.com:443", http.StatusNoContent},
		{"evil.example:8765", http.StatusForbidden},
		{"notapps.example.com", http.StatusForbidden},
		{"", http.StatusForbidden},
	} {
		req := httptest.NewRequest("GET", "http://127.0.0.1:8765/api/chat", nil)
		req.Host = tc.host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("Host %q = %d, want %d", tc.host, rec.Code, tc.want)
		}
	}
}
