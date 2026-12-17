// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/layout"
)

// An artifact can declare a Microsoft connector and the app it signs in with.
func TestArtifactDeclaresAMicrosoftConnector(t *testing.T) {
	withGlobalConfig(t, "")
	withPlatformConfig(t, `{"mcp":{"workiq":{"type":"remote","url":"https://workiq.example.com/mcp"},"acme":{"type":"remote","url":"https://mcp.acme.example.com/mcp"}}}`,
		`{"servers":[{"name":"workiq","auth":{"type":"entra","clientId":"client-9","tenant":"contoso.example.com"}},
		{"name":"acme","auth":{"type":"oauth","clientId":"ignored","tenant":"ignored"}}]}`)

	if sv := findServer(t, "workiq"); sv.Auth != AuthEntra {
		t.Errorf("auth = %q, want entra", sv.Auth)
	}
	if id, tenant := EntraApp("WorkIQ"); id != "client-9" || tenant != "contoso.example.com" {
		t.Errorf("EntraApp = %q, %q", id, tenant)
	}
	if id, tenant := EntraApp("acme"); id != "" || tenant != "" {
		t.Errorf("an oauth artifact named an app: %q, %q", id, tenant)
	}
	if id, _ := EntraApp("missing"); id != "" {
		t.Errorf("an unknown connector named an app: %q", id)
	}
}

// The list says who a Microsoft sign-in is for, and why it stopped working.
func TestListShowsTheMicrosoftSignIn(t *testing.T) {
	withGlobalConfig(t, `{"mcp":{"workiq":{"type":"remote","url":"https://workiq.example.com/mcp","enabled":true},"other":{"type":"remote","url":"https://other.example.com/mcp","enabled":true}}}`)
	t.Setenv("KWA_HOME", t.TempDir())
	dir := filepath.Join(layout.System(), "entra", "apps")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	signIn := `{"clientId":"client-1","tenant":"tenant-1","account":"alex@example.com","refreshToken":"rt",
		"failed":"Your Microsoft sign-in has expired. Sign in again.","connectors":{"workiq":{},"mail":{}}}`
	if err := os.WriteFile(filepath.Join(dir, "client-1_tenant-1.json"), []byte(signIn), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	HandleList(rec, httptest.NewRequest(http.MethodGet, "/api/mcp/servers", nil))
	var body struct {
		Servers []serverView `json:"servers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, sv := range body.Servers {
		switch sv.Name {
		case "workiq":
			if sv.Microsoft == nil || sv.Microsoft.Account != "alex@example.com" || sv.Microsoft.Failed == "" || sv.Microsoft.Shared != 2 {
				t.Errorf("workiq: %+v", sv.Microsoft)
			}
		case "other":
			if sv.Microsoft != nil {
				t.Errorf("other has a Microsoft sign-in: %+v", sv.Microsoft)
			}
		}
	}
}

// A connector's oauth.scope comes from its central entry, or else the user's.
func TestOAuthScopeFromTheEntry(t *testing.T) {
	withGlobalConfig(t, `{"mcp":{"mine":{"type":"remote","url":"https://mine.example.com/mcp","oauth":{"scope":" res-1/.default "}},
		"plain":{"type":"remote","url":"https://plain.example.com/mcp"},"copilot":{"enabled":true}}}`)
	withPlatformConfig(t, `{"mcp":{"copilot":{"type":"remote","url":"https://copilot.example.com/mcp","oauth":{"scope":"res-2/.default"}}}}`,
		`{"servers":[{"name":"copilot","auth":{"type":"entra"}}]}`)

	for name, want := range map[string]string{"Mine": "res-1/.default", "copilot": "res-2/.default", "plain": "", "missing": ""} {
		if got := OAuthScope(name); got != want {
			t.Errorf("OAuthScope(%q) = %q, want %q", name, got, want)
		}
	}
}

// Connectors that sign in with the same Microsoft app are one group in the
// list, with the app's sign-in even when a connector isn't in it yet.
func TestListGroupsMicrosoftConnectorsByApp(t *testing.T) {
	withGlobalConfig(t, "")
	withPlatformConfig(t, `{"mcp":{"mail":{"type":"remote","url":"https://mail.example.com/mcp"},
		"teams":{"type":"remote","url":"https://teams.example.com/mcp"},
		"other":{"type":"remote","url":"https://other.example.com/mcp"},
		"docs":{"type":"remote","url":"https://docs.example.com/mcp"}}}`,
		`{"servers":[{"name":"mail","auth":{"type":"entra","clientId":"Client-1","tenant":"tenant-1"}},
		{"name":"teams","auth":{"type":"entra","clientId":"client-1","tenant":"tenant-1"}},
		{"name":"other","auth":{"type":"entra","clientId":"client-2","tenant":"tenant-1"}},
		{"name":"docs","auth":{"type":"oauth"}}]}`)
	t.Setenv("KWA_HOME", t.TempDir())
	dir := filepath.Join(layout.System(), "entra", "apps")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Mail left the sign-in when it was turned off; it rejoins when turned on.
	signIn := `{"clientId":"client-1","tenant":"tenant-1","account":"alex@example.com","refreshToken":"rt","connectors":{"teams":{}}}`
	if err := os.WriteFile(filepath.Join(dir, "client-1_tenant-1.json"), []byte(signIn), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	HandleList(rec, httptest.NewRequest(http.MethodGet, "/api/mcp/servers", nil))
	var body struct {
		Servers []serverView `json:"servers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	got := map[string]*ConnectorGroup{}
	for _, sv := range body.Servers {
		got[sv.Name] = sv.Group
	}
	mail, teams, other := got["mail"], got["teams"], got["other"]
	if mail == nil || teams == nil || other == nil || got["docs"] != nil {
		t.Fatalf("groups %+v", got)
	}
	if mail.ID != teams.ID || mail.ID == other.ID || mail.Label != "Microsoft 365" {
		t.Errorf("mail %+v, teams %+v, other %+v", mail, teams, other)
	}
	if mail.Account != "alex@example.com" || other.Account != "" {
		t.Errorf("accounts: mail %q, other %q", mail.Account, other.Account)
	}
}

// Several connectors are turned on with one change to opencode, and each is
// told it was, so a Microsoft one can join its sign-in.
func TestSetEnabledMany(t *testing.T) {
	path := withGlobalConfig(t, `{"mcp":{"a":{"type":"remote","url":"https://a.example.com/mcp"},"b":{"type":"remote","url":"https://b.example.com/mcp"}}}`)
	changes := 0
	oldC, oldE := onConfigChange, onEnabled
	var mu sync.Mutex
	told := map[string]bool{}
	onConfigChange = func() { changes++ }
	onEnabled = func(name string, enabled bool) { mu.Lock(); told[name] = enabled; mu.Unlock() }
	t.Cleanup(func() { onConfigChange, onEnabled = oldC, oldE })

	rec := httptest.NewRecorder()
	HandleSetEnabledMany(rec, httptest.NewRequest(http.MethodPut, "/api/mcp/enabled", strings.NewReader(`{"names":["a","B","nope"],"enabled":true}`)))
	if rec.Code != http.StatusOK || changes != 1 {
		t.Fatalf("status %d, %d changes: %s", rec.Code, changes, rec.Body)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"enabled": true`) || strings.Count(string(raw), `"enabled": true`) != 2 {
		t.Errorf("config %s", raw)
	}
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	if len(told) != 2 || !told["a"] || !told["B"] {
		t.Errorf("told %v", told)
	}
	mu.Unlock()

	rec = httptest.NewRecorder()
	HandleSetEnabledMany(rec, httptest.NewRequest(http.MethodPut, "/api/mcp/enabled", strings.NewReader(`{"names":["nope"],"enabled":true}`)))
	if rec.Code != http.StatusNotFound || changes != 1 {
		t.Errorf("unknown only: %d, %d changes", rec.Code, changes)
	}
	rec = httptest.NewRecorder()
	HandleSetEnabledMany(rec, httptest.NewRequest(http.MethodPut, "/api/mcp/enabled", strings.NewReader(`{"names":[],"enabled":true}`)))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("no names: %d", rec.Code)
	}
}
