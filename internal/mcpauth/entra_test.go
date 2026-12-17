// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package mcpauth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/entra"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/layout"
)

// No test reaches a connector's metadata over the network, or opencode's
// server, unless it says so.
func TestMain(m *testing.M) {
	detectEntra = func(context.Context, string) (entra.Target, bool, error) { return entra.Target{}, false, nil }
	noServer := errors.New("no opencode server in tests")
	connectorStatuses = func(context.Context) (map[string]bool, error) { return nil, noServer }
	connectorSignedIn = func(context.Context, string) (bool, error) { return false, noServer }
	signOutConnector = func(context.Context, string) error { return noServer }
	// Reading a Microsoft sign-in kept by an earlier release moves it: never
	// the user's own.
	home, err := os.MkdirTemp("", "mcpauth-kwa-home-")
	if err != nil {
		panic(err)
	}
	os.Setenv("KWA_HOME", home)
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

// entraConnector makes "workiq" a connector that signs in with Microsoft.
func entraConnector(t *testing.T) {
	t.Helper()
	isolateMCPConfig(t, true, "workiq")
	t.Setenv("KWA_HOME", t.TempDir())
	t.Setenv("KWA_ENTRA_CLIENT_ID", "client-1")
	t.Setenv("KWA_ENTRA_TENANT_ID", "tenant-1")
	t.Setenv("KWA_ENTRA_AUTHORITY", "http://127.0.0.1:9")
	oldDetect := detectEntra
	detectEntra = func(_ context.Context, u string) (entra.Target, bool, error) {
		return entra.Target{ServerURL: u, Scopes: []string{"api-1/Ask", "offline_access"}}, true, nil
	}
	t.Cleanup(func() { detectEntra = oldDetect })
	// opencode's own sign-in must not run: it would fail on Entra.
	marker := filepath.Join(t.TempDir(), "opencode-ran")
	old := OpencodeBin
	OpencodeBin = writeFakeOpencode(t, "#!/bin/sh\ntouch "+marker+"\nexit 1\n")
	t.Cleanup(func() {
		OpencodeBin = old
		if _, err := os.Stat(marker); err == nil {
			t.Error("opencode's sign-in ran for a Microsoft connector")
		}
	})
	auth.mu.Lock()
	auth.resetLocked("")
	auth.mu.Unlock()
}

func TestEntraConnectorSignsInWithKWA(t *testing.T) {
	entraConnector(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/mcp/servers/workiq/auth/start", nil)
	req.SetPathValue("name", "workiq")
	HandleAuthStart(rec, req)
	var info AuthInfo
	json.Unmarshal(rec.Body.Bytes(), &info)
	if rec.Code != http.StatusOK || !info.Running || info.Method != "entra" ||
		!strings.HasPrefix(info.VerifyURL, "http://127.0.0.1:9/tenant-1/oauth2/v2.0/authorize?") {
		t.Fatalf("start: %d %+v", rec.Code, info)
	}

	// An address that isn't the sign-in's leaves it waiting.
	rec = httptest.NewRecorder()
	HandleAuthCallback(rec, httptest.NewRequest(http.MethodPost, "/api/mcp/servers/workiq/auth/callback",
		strings.NewReader(`{"url":"http://127.0.0.1:19876/oauth/callback?code=c"}`)))
	var res struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	json.Unmarshal(rec.Body.Bytes(), &res)
	if rec.Code != http.StatusBadRequest || res.OK || !strings.Contains(res.Error, "http://localhost/?code=") {
		t.Errorf("a wrong address: %d %+v", rec.Code, res)
	}
	if info := snapshot(); !info.Running || info.Done {
		t.Errorf("after a wrong address: %+v", info)
	}

	rec = httptest.NewRecorder()
	HandleAuthCancel(rec, httptest.NewRequest(http.MethodPost, "/api/mcp/servers/workiq/auth/cancel", nil))
	if info := snapshot(); !info.Done || info.Success || info.Error != "cancelled by user" {
		t.Errorf("after cancel: %+v", info)
	}
}

func TestEntraConnectorNeedsAnApp(t *testing.T) {
	entraConnector(t)
	t.Setenv("KWA_ENTRA_CLIENT_ID", "")
	var unsupported ErrOAuthUnsupported
	if err := startAuth("workiq"); !errors.As(err, &unsupported) || !strings.Contains(err.Error(), "KWA_ENTRA_CLIENT_ID") {
		t.Errorf("without an app: %v", err)
	}
}

// Signing out of one connector of a shared Microsoft sign-in signs out of all.
func TestLogoutForgetsTheMicrosoftSignIn(t *testing.T) {
	entraConnector(t)
	var signedOut []string
	old := signOutConnector
	signOutConnector = func(_ context.Context, s string) error { signedOut = append(signedOut, s); return nil }
	t.Cleanup(func() { signOutConnector = old })
	dir := filepath.Join(layout.System(), "entra", "apps")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	signIn := `{"clientId":"client-1","tenant":"tenant-1","refreshToken":"rt","connectors":{"workiq":{},"mail":{}}}`
	if err := os.WriteFile(filepath.Join(dir, "client-1_tenant-1.json"), []byte(signIn), 0o600); err != nil {
		t.Fatal(err)
	}
	if !entra.Has("workiq") {
		t.Fatal("no sign-in to forget")
	}
	if err := Logout("workiq"); err != nil {
		t.Fatal(err)
	}
	if entra.Has("workiq") || entra.Has("mail") {
		t.Error("the Microsoft sign-in outlived the sign-out")
	}
	if strings.Join(signedOut, ",") != "mail,workiq" {
		t.Errorf("signed out of %v in opencode", signedOut)
	}
}

// An artifact's app wins over the settings, part by part.
func TestEntraAppFromTheArtifact(t *testing.T) {
	entraConnector(t)
	platform := t.TempDir()
	if err := os.WriteFile(filepath.Join(platform, "opencode.json"),
		[]byte(`{"mcp":{"workiq":{"type":"remote","url":"https://workiq.example.com/mcp"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(platform, "mcp-meta.json"),
		[]byte(`{"servers":[{"name":"workiq","auth":{"type":"entra","clientId":"client-9"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENCODE_CONFIG_DIR", platform)
	if app, ok := entraApp("workiq"); !ok || app.ClientID != "client-9" || app.Tenant != "tenant-1" {
		t.Errorf("app = %+v, %v", app, ok)
	}
	t.Setenv("KWA_ENTRA_TENANT_ID", "")
	if _, ok := entraApp("workiq"); ok {
		t.Error("an app without a tenant")
	}
}

// The sign-in asks for the permission the connector entry names, when it names one.
func TestEntraConnectorAsksForTheEntrysScope(t *testing.T) {
	for _, tc := range []struct{ set, want string }{
		{"", "api-1/Ask offline_access"},
		{"res-9/.default", "res-9/.default offline_access"},
	} {
		entraConnector(t)
		old := oauthScope
		oauthScope = func(string) string { return tc.set }
		if err := startAuth("workiq"); err != nil {
			t.Fatal(err)
		}
		oauthScope = old
		u, err := url.Parse(snapshot().VerifyURL)
		if err != nil {
			t.Fatal(err)
		}
		if got := u.Query().Get("scope"); got != tc.want {
			t.Errorf("with oauth.scope %q: scope = %q, want %q", tc.set, got, tc.want)
		}
		auth.mu.Lock()
		auth.resetLocked("")
		auth.mu.Unlock()
	}
}

// A sign-in covers the turned-on connectors whose artifact names the same app,
// each asking for its own API.
func TestMicrosoftPeers(t *testing.T) {
	entraConnector(t)
	oldC, oldA, oldU, oldS := entraConnectors, declaredApp, remoteURL, oauthScope
	t.Cleanup(func() { entraConnectors, declaredApp, remoteURL, oauthScope = oldC, oldA, oldU, oldS })
	entraConnectors = func() []string { return []string{"mail", "teams", "other-app", "broken"} }
	declaredApp = func(name string) (string, string) {
		if name == "other-app" {
			return "client-2", "tenant-1"
		}
		return "client-1", ""
	}
	remoteURL = func(name string) (string, bool) { return "https://" + name + ".example.com/mcp", name != "broken" }
	oauthScope = func(name string) string { return name + "-api/.default" }

	peers := MicrosoftPeers(context.Background(), entra.App{ClientID: "CLIENT-1", Tenant: "tenant-1"})
	got := map[string]string{}
	for _, p := range peers {
		got[p.Server] = p.Target.ServerURL + " " + strings.Join(p.Target.Scopes, " ")
	}
	want := map[string]string{
		"mail":  "https://mail.example.com/mcp mail-api/.default offline_access",
		"teams": "https://teams.example.com/mcp teams-api/.default offline_access",
	}
	if len(got) != len(want) || got["mail"] != want["mail"] || got["teams"] != want["teams"] {
		t.Errorf("peers %v", got)
	}
}

// Turning a connector off takes it out of its sign-in, and its token out of
// opencode; turning one on without a sign-in to share does nothing.
func TestConnectorToggled(t *testing.T) {
	entraConnector(t)
	var signedOut []string
	old := signOutConnector
	signOutConnector = func(_ context.Context, s string) error { signedOut = append(signedOut, s); return nil }
	t.Cleanup(func() { signOutConnector = old })
	dir := filepath.Join(layout.System(), "entra", "apps")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	signIn := `{"clientId":"client-1","tenant":"tenant-1","refreshToken":"rt","connectors":{"workiq":{},"mail":{}}}`
	if err := os.WriteFile(filepath.Join(dir, "client-1_tenant-1.json"), []byte(signIn), 0o600); err != nil {
		t.Fatal(err)
	}
	ConnectorToggled("mail", false)
	if entra.Has("mail") || !entra.Has("workiq") {
		t.Errorf("after turning mail off: mail %v, workiq %v", entra.Has("mail"), entra.Has("workiq"))
	}
	ConnectorToggled("other", false)
	if strings.Join(signedOut, ",") != "mail" {
		t.Errorf("opencode's tokens removed for %v, want mail only", signedOut)
	}
	os.Remove(filepath.Join(dir, "client-1_tenant-1.json"))
	ConnectorToggled("workiq", true)
	if entra.Has("workiq") {
		t.Error("turning on made up a sign-in")
	}
}

// writeSignIn keeps a Microsoft sign-in for the connector, as KWA would.
func writeSignIn(t *testing.T, failed string, connector string) {
	t.Helper()
	dir := filepath.Join(layout.System(), "entra", "apps")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	signIn := `{"clientId":"client-1","tenant":"tenant-1","refreshToken":"rt","failed":` + jsonString(failed) +
		`,"connectors":{"m365-copilot":` + connector + `}}`
	if err := os.WriteFile(filepath.Join(dir, "client-1_tenant-1.json"), []byte(signIn), 0o600); err != nil {
		t.Fatal(err)
	}
}

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

// A call Microsoft refused is explained by the state of the sign-in: what made
// it stop working, a token being renewed, or, with a good token, the
// organization's sign-in policy. Without a sign-in KWA keeps, nothing.
func TestRefusedCall(t *testing.T) {
	t.Setenv("KWA_HOME", t.TempDir())
	if got := RefusedCall("m365-copilot"); got != "" {
		t.Errorf("without a sign-in: %q", got)
	}
	later := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	earlier := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	good := `{"serverUrl":"https://mcp.example.com","accessToken":"at","expiresAt":"` + later + `"}`

	writeSignIn(t, "", good)
	if got := RefusedCall("m365-copilot"); !strings.Contains(got, "Conditional Access") || !strings.Contains(got, "although you're signed in") {
		t.Errorf("with a good token: %q", got)
	}
	if got := RefusedCall("atlassian"); got != "" {
		t.Errorf("another connector: %q", got)
	}
	writeSignIn(t, "", `{"serverUrl":"https://mcp.example.com","accessToken":"at","expiresAt":"`+earlier+`"}`)
	if got := RefusedCall("m365-copilot"); !strings.Contains(got, "being renewed") {
		t.Errorf("with an expired token: %q", got)
	}
	writeSignIn(t, "Your Microsoft sign-in has expired. Sign in again. (AADSTS70043)", good)
	if got := RefusedCall("m365-copilot"); got != "Your Microsoft sign-in has expired. Sign in again. (AADSTS70043)" {
		t.Errorf("a sign-in that stopped working: %q", got)
	}
	writeSignIn(t, "", `{"serverUrl":"https://mcp.example.com","accessToken":"at","expiresAt":"`+later+
		`","failed":"An administrator has to approve this app for your organization first. (AADSTS65001)"}`)
	if got := RefusedCall("m365-copilot"); !strings.Contains(got, "AADSTS65001") {
		t.Errorf("a connector Microsoft refused: %q", got)
	}
}

// The model hears about the misleading error only while a connector signs in
// with Microsoft through KWA: one turned on, or one KWA keeps a sign-in for.
func TestModelInstructions(t *testing.T) {
	t.Setenv("KWA_HOME", t.TempDir())
	old := entraConnectors
	t.Cleanup(func() { entraConnectors = old })
	entraConnectors = func() []string { return nil }
	if got := ModelInstructions(); got != "" {
		t.Errorf("without Microsoft connectors: %q", got)
	}
	entraConnectors = func() []string { return []string{"m365-copilot"} }
	if got := ModelInstructions(); !strings.Contains(got, "Issuer mismatch") || !strings.Contains(got, "Conditional Access") {
		t.Errorf("with one turned on: %q", got)
	}
	entraConnectors = func() []string { return nil }
	writeSignIn(t, "", `{"serverUrl":"https://mcp.example.com"}`)
	if got := ModelInstructions(); got == "" {
		t.Error("with a sign-in, nothing")
	}
}
