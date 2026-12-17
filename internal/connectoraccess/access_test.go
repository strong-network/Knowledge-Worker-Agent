// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package connectoraccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/entra"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/mcp"
)

// fakeServer is a connector listing tools in two pages, the second as an
// event stream, for requests that carry the token and its session.
func fakeServer(t *testing.T, tools []map[string]any) (*httptest.Server, *[]string) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodDelete {
			seen = append(seen, "DELETE")
			return
		}
		var msg map[string]any
		_ = json.NewDecoder(r.Body).Decode(&msg)
		method, _ := msg["method"].(string)
		seen = append(seen, method)
		if method != "initialize" && r.Header.Get("Mcp-Session-Id") != "s1" {
			t.Errorf("%s without the session", method)
		}
		w.Header().Set("Mcp-Session-Id", "s1")
		id, hasID := msg["id"]
		if !hasID {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any = map[string]any{"protocolVersion": protocolVersion}
		if method == "tools/list" {
			params, _ := msg["params"].(map[string]any)
			if params["cursor"] == "p2" {
				w.Header().Set("Content-Type", "text/event-stream")
				b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"tools": tools[1:]}})
				fmt.Fprintf(w, "event: message\ndata: %s\n\n", b)
				return
			}
			result = map[string]any{"tools": tools[:1], "nextCursor": "p2"}
		}
		if method == "tools/call" {
			params, _ := msg["params"].(map[string]any)
			args, _ := json.Marshal(params["arguments"])
			result = map[string]any{"content": []map[string]any{{"type": "text", "text": fmt.Sprintf("%v %s", params["name"], args)}},
				"isError": params["name"] == "Broken"}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}))
	t.Cleanup(srv.Close)
	return srv, &seen
}

type env struct {
	conns    []mcp.Connector
	held     []string
	reloads  int
	tokenURL string
}

func setup(t *testing.T) *env {
	t.Helper()
	t.Setenv("KWA_HOME", t.TempDir())
	e := &env{}
	oc, os_, or, ot := connectors, signedIn, reload, tokenFor
	connectors = func() []mcp.Connector { return e.conns }
	signedIn = func() []string { return e.held }
	reload = func(context.Context) error { e.reloads++; return nil }
	tokenFor = func(string) (string, string, bool) { return e.tokenURL, "tok", e.tokenURL != "" }
	t.Cleanup(func() { connectors, signedIn, reload, tokenFor = oc, os_, or, ot })
	return e
}

var mailTools = []map[string]any{
	{"name": "GetMessage", "description": "Get a message."},
	{"name": "SendMail", "description": "Send mail."},
	{"name": "ListFolders", "annotations": map[string]any{"readOnlyHint": true}},
	{"name": "MoveMessage", "annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true}},
	{"name": "NewThing"},
}

func mailConnector() mcp.Connector {
	return mcp.Connector{Name: "m365-mail", Label: "Outlook Mail", Enabled: true, Access: &mcp.AccessMeta{
		Changes: "send and move email", Reads: []string{"GetMessage", "SearchMessages"}, Writes: []string{"SendMail"},
	}}
}

func TestListToolsAndClassify(t *testing.T) {
	e := setup(t)
	srv, seen := fakeServer(t, mailTools)
	e.conns = []mcp.Connector{mailConnector()}
	e.held = []string{"m365-mail"}
	e.tokenURL = srv.URL

	changed, err := ListTools(context.Background(), "m365-mail")
	if err != nil || !changed {
		t.Fatalf("ListTools: %v, %v", changed, err)
	}
	if got := strings.Join(*seen, ","); got != "initialize,notifications/initialized,tools/list,tools/list,DELETE" {
		t.Errorf("requests %s", got)
	}
	if changed, _ := ListTools(context.Background(), "m365-mail"); changed {
		t.Error("the same tools counted as a change")
	}
	c, _ := find("M365-Mail")
	tools, at := c.tools()
	if at.IsZero() {
		t.Error("no listing time")
	}
	got := map[string]string{}
	for _, tv := range tools {
		got[tv.Name] = fmt.Sprintf("%v/%s", tv.Reads, tv.Source)
	}
	want := map[string]string{
		"GetMessage":     "true/config",
		"SearchMessages": "true/config", // named by the artifact, not listed yet
		"SendMail":       "false/config",
		"ListFolders":    "true/server",
		"MoveMessage":    "false/server",
		"NewThing":       "false/unknown",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("classified\n got %v\nwant %v", got, want)
	}
}

func TestListToolsWithoutAToken(t *testing.T) {
	setup(t)
	if _, err := ListTools(context.Background(), "m365-mail"); !errors.Is(err, ErrNoToken) {
		t.Errorf("without a token: %v", err)
	}
}

// What each connector allows, and the rules that say so to opencode.
func TestSettingsAndRules(t *testing.T) {
	e := setup(t)
	srv, _ := fakeServer(t, mailTools)
	e.tokenURL = srv.URL
	capped := mcp.Connector{Name: "files", Label: "Files", Access: &mcp.AccessMeta{Default: "write", Max: "read", Reads: []string{"read"}, Writes: []string{"delete"}}}
	open := mcp.Connector{Name: "notes", Label: "Notes", Access: &mcp.AccessMeta{Default: "write", Reads: []string{"read"}}}
	plain := mcp.Connector{Name: "plain", Label: "Plain"}
	signedNoMeta := mcp.Connector{Name: "own app", Label: "Own app"}
	e.conns = []mcp.Connector{mailConnector(), capped, open, plain, signedNoMeta}
	e.held = []string{"m365-mail", "own app"}
	if _, err := ListTools(context.Background(), "m365-mail"); err != nil {
		t.Fatal(err)
	}

	perm, policies := Rules()
	wantPerm := map[string]string{
		"m365-mail_*": "deny", "m365-mail_GetMessage": "allow", "m365-mail_ListFolders": "allow", "m365-mail_SearchMessages": "allow",
		"files_*": "deny", "files_read": "allow",
	}
	if fmt.Sprint(perm) != fmt.Sprint(wantPerm) {
		t.Errorf("permission\n got %v\nwant %v", perm, wantPerm)
	}
	if len(policies) != 6 || policies[0]["resource"] != "m365-mail_*:*" || policies[0]["effect"] != "deny" ||
		policies[1]["resource"] != "m365-mail_GetMessage:*" || policies[1]["effect"] != "allow" {
		t.Errorf("policies %v", policies)
	}
	if _, ok := find("plain"); ok {
		t.Error("a connector KWA can't list has a setting")
	}

	// Read and write lifts the rules; custom allows what it names.
	if err := Save("m365-mail", Setting{Preset: Write}); err != nil || e.reloads != 1 {
		t.Fatalf("save write: %v, %d reloads", err, e.reloads)
	}
	if perm, _ := Rules(); perm["m365-mail_*"] != "" {
		t.Errorf("rules after Read and write: %v", perm)
	}
	if err := Save("m365-mail", Setting{Preset: Custom, Allow: []string{"SendMail", "GetMessage", "SendMail"}}); err != nil {
		t.Fatal(err)
	}
	perm, _ = Rules()
	if perm["m365-mail_SendMail"] != "allow" || perm["m365-mail_GetMessage"] != "allow" || perm["m365-mail_ListFolders"] != "" {
		t.Errorf("custom rules %v", perm)
	}
	if Hint("m365-mail", "MoveMessage") != "Turned off in Connectors > Outlook Mail > Access." || Hint("m365-mail", "SendMail") != "" {
		t.Errorf("hints %q, %q", Hint("m365-mail", "MoveMessage"), Hint("m365-mail", "SendMail"))
	}

	// The administrator's cap.
	if err := Save("files", Setting{Preset: Write}); !errors.Is(err, ErrCapped) {
		t.Errorf("write above the cap: %v", err)
	}
	if err := Save("files", Setting{Preset: Custom, Allow: []string{"delete"}}); !errors.Is(err, ErrCapped) {
		t.Errorf("custom above the cap: %v", err)
	}
	if Hint("files", "delete") != "Your administrator allows Files to read only." {
		t.Errorf("capped hint %q", Hint("files", "delete"))
	}
	if err := Save("m365-mail", Setting{Preset: Custom, Allow: []string{"Nope"}}); !errors.Is(err, ErrUnknownTool) {
		t.Errorf("an unknown tool: %v", err)
	}
	if err := Save("m365-mail", Setting{Preset: "all"}); !errors.Is(err, ErrUnknownSetting) {
		t.Errorf("an unknown setting: %v", err)
	}
	if err := Save("plain", Setting{Preset: Read}); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a connector without a setting: %v", err)
	}

	// A connector KWA signs in to without an artifact starts unrestricted, and
	// its name is spelled as opencode spells tool names.
	if err := Save("own app", Setting{Preset: Read}); err != nil {
		t.Fatal(err)
	}
	if perm, _ := Rules(); perm["own_app_*"] != "deny" {
		t.Errorf("rules for a name with a space: %v", perm)
	}
	// Out of its sign-in, such as while it's turned off, the setting holds:
	// turning it on again reaches opencode before it rejoins the sign-in.
	e.held = []string{"m365-mail"}
	if perm, _ := Rules(); perm["own_app_*"] != "deny" {
		t.Errorf("a setting out of the sign-in: %v", perm)
	}
	// A tool the connector doesn't have, such as one the model made up, isn't
	// one the setting turned off.
	if h := Hint("m365-mail", "MadeUp"); h != "" {
		t.Errorf("hint for a made-up tool %q", h)
	}
}

// A new token applies the rules again when opencode's are out of date, though
// the connector's tools are the same.
func TestNewTokenAppliesOutOfDateRules(t *testing.T) {
	e := setup(t)
	srv, _ := fakeServer(t, mailTools)
	e.tokenURL = srv.URL
	e.conns = []mcp.Connector{mailConnector()}
	e.held = []string{"m365-mail"}
	if _, err := ListTools(context.Background(), "m365-mail"); err != nil {
		t.Fatal(err)
	}
	pending := func() bool {
		laterMu.Lock()
		defer laterMu.Unlock()
		p := later != nil && later.Stop()
		later = nil
		return p
	}
	pending()
	rulesForOpencode()
	listAfterToken("m365-mail")
	if pending() {
		t.Error("applied rules that were up to date")
	}
	if err := saveSettings(map[string]Setting{"m365-mail": {Preset: Write}}); err != nil {
		t.Fatal(err)
	}
	listAfterToken("m365-mail")
	if !pending() {
		t.Error("out-of-date rules weren't applied")
	}
}

func TestHandlers(t *testing.T) {
	e := setup(t)
	srv, _ := fakeServer(t, mailTools)
	e.tokenURL = srv.URL
	e.conns = []mcp.Connector{mailConnector()}
	e.held = []string{"m365-mail"}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/mcp/servers/{name}/access", HandleGet)
	mux.HandleFunc("PUT /api/mcp/servers/{name}/access", HandlePut)
	do := func(method, path, body string) (int, View) {
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, httptest.NewRequest(method, path, strings.NewReader(body)))
		var v View
		_ = json.Unmarshal(rr.Body.Bytes(), &v)
		return rr.Code, v
	}
	code, v := do("GET", "/api/mcp/servers/m365-mail/access", "")
	if code != 200 || v.Preset != Read || len(v.Tools) != 6 || v.Listed == "" || v.Changes != "send and move email" || v.Label != "Outlook Mail" {
		t.Fatalf("GET %d %+v", code, v)
	}
	if code, v = do("PUT", "/api/mcp/servers/m365-mail/access", `{"preset":"custom","allow":["GetMessage"]}`); code != 200 || v.Preset != Custom || fmt.Sprint(v.Allow) != "[GetMessage]" {
		t.Errorf("PUT %d %+v", code, v)
	}
	if code, _ := do("PUT", "/api/mcp/servers/m365-mail/access", `{"preset":"custom","allow":["Nope"]}`); code != 400 {
		t.Errorf("PUT an unknown tool: %d", code)
	}
	if code, _ := do("GET", "/api/mcp/servers/other/access", ""); code != 404 {
		t.Errorf("GET a connector without a setting: %d", code)
	}
	rr := httptest.NewRecorder()
	HandleSummary(rr, httptest.NewRequest("GET", "/api/mcp/access", nil))
	if !strings.Contains(rr.Body.String(), `"m365-mail":{"preset":"custom"}`) {
		t.Errorf("summary %s", rr.Body.String())
	}
}

// KWA's own call to a connector's tool: its token and a session of its own,
// with the tool's text and whether it failed.
func TestCallTool(t *testing.T) {
	e := setup(t)
	srv, seen := fakeServer(t, mailTools)
	ctx := context.Background()
	if _, _, err := CallTool(ctx, "m365-calendar", "CreateEvent", nil); err != ErrNoToken {
		t.Errorf("without a token: %v", err)
	}
	e.tokenURL = srv.URL
	text, failed, err := CallTool(ctx, "m365-calendar", "CreateEvent", map[string]any{"subject": "Reminder: x"})
	if err != nil || failed || text != `CreateEvent {"subject":"Reminder: x"}` {
		t.Errorf("call: %q, %v, %v", text, failed, err)
	}
	if got := strings.Join(*seen, ","); got != "initialize,notifications/initialized,tools/call,DELETE" {
		t.Errorf("requests %s", got)
	}
	if _, failed, err := CallTool(ctx, "m365-calendar", "Broken", nil); err != nil || !failed {
		t.Errorf("a failing tool: %v, %v", failed, err)
	}
}

func TestCapped(t *testing.T) {
	e := setup(t)
	capped := mailConnector()
	capped.Name, capped.Access = "m365-calendar", &mcp.AccessMeta{Max: Read}
	e.conns = []mcp.Connector{mailConnector(), capped}
	if Capped("m365-mail") || !Capped("M365-Calendar") || Capped("unknown") {
		t.Error("capped: only the connector its configuration caps at reading")
	}
}

func TestMicrosoftServer(t *testing.T) {
	for u, want := range map[string]bool{
		"https://agent365.svc.cloud.microsoft/agents/servers/mcp_CalendarTools":              true,
		"https://agent365.svc.cloud.microsoft/agents/tenants/abc/servers/mcp_CalendarTools/": true,
		"http://agent365.svc.cloud.microsoft/agents/servers/mcp_CalendarTools":               false,
		"https://agent365.svc.cloud.microsoft/agents/servers/mcp_MailTools":                  false,
		"https://example.com/agents/servers/mcp_CalendarTools":                               false,
		"https://agent365.svc.cloud.microsoft.example.com/agents/servers/mcp_CalendarTools":  false,
	} {
		if isMicrosoftServer(u, "mcp_CalendarTools") != want {
			t.Errorf("%s: want %v", u, want)
		}
	}
}

// KWA calls a Microsoft server itself only through a connector that's on, at
// Microsoft's address, and signed in without a failure.
func TestMicrosoft(t *testing.T) {
	e := setup(t)
	urls := map[string]string{
		"people-off":    "https://agent365.svc.cloud.microsoft/agents/servers/mcp_MeServer",
		"people-failed": "https://agent365.svc.cloud.microsoft/agents/servers/mcp_MeServer",
		"lookalike":     "https://example.com/agents/servers/mcp_MeServer",
		"m365-user":     "https://agent365.svc.cloud.microsoft/agents/servers/mcp_MeServer",
	}
	ou, os_ := remoteURL, signInState
	remoteURL = func(name string) (string, bool) { u, ok := urls[name]; return u, ok }
	signInState = func(name string) (entra.State, bool) {
		if name == "people-failed" {
			return entra.State{Failed: "refused"}, true
		}
		return entra.State{}, name != "lookalike-unsigned"
	}
	t.Cleanup(func() { remoteURL, signInState = ou, os_ })
	e.conns = []mcp.Connector{{Name: "people-off"}, {Name: "people-failed", Enabled: true}, {Name: "lookalike", Enabled: true}}
	if name, ok := Microsoft("mcp_MeServer"); ok {
		t.Errorf("found %s", name)
	}
	e.conns = append(e.conns, mcp.Connector{Name: "m365-user", Enabled: true})
	if name, ok := Microsoft("mcp_MeServer"); !ok || name != "m365-user" {
		t.Errorf("found %q, %v", name, ok)
	}
}
