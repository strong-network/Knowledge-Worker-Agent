// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package entra

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeEntra is Microsoft's token endpoint for one tenant, issuing access tokens
// "at-1", "at-2"... and refresh tokens "rt-1", "rt-2"...
type fakeEntra struct {
	*httptest.Server
	mu     sync.Mutex
	forms  []url.Values
	issued int
	refuse string // an error_description to answer the next request with
	// refuseAPI answers every request for an API, by its scope, with an
	// error_description.
	refuseAPI map[string]string
	lifetime  string // expires_in, as Entra sends it
	noRefresh bool
	busy      bool // answer the next request with 503, as a busy Entra does
}

func newFakeEntra(t *testing.T) *fakeEntra {
	f := &fakeEntra{lifetime: "3600"}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/tenant-1/oauth2/v2.0/token" {
			http.NotFound(w, r)
			return
		}
		_ = r.ParseForm()
		f.mu.Lock()
		defer f.mu.Unlock()
		f.forms = append(f.forms, r.PostForm)
		w.Header().Set("Content-Type", "application/json")
		if f.busy {
			f.busy = false
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `{"error":"temporarily_unavailable","error_description":"AADSTS90033: A transient error has occurred."}`)
			return
		}
		refusal := f.refuse
		f.refuse = ""
		for api, why := range f.refuseAPI {
			if strings.Contains(r.PostForm.Get("scope"), api) {
				refusal = why
			}
		}
		if refusal != "" {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant", "error_description": refusal})
			return
		}
		f.issued++
		if f.noRefresh {
			fmt.Fprint(w, `{"access_token":"a","expires_in":3600}`)
			return
		}
		claims, _ := json.Marshal(map[string]string{"preferred_username": "alex@example.com"})
		at := fmt.Sprintf("h.%s.at-%d", base64.RawURLEncoding.EncodeToString(claims), f.issued)
		fmt.Fprintf(w, `{"token_type":"Bearer","access_token":%q,"refresh_token":"rt-%d","expires_in":%q}`, at, f.issued, f.lifetime)
	}))
	t.Cleanup(f.Close)
	t.Setenv("KWA_ENTRA_AUTHORITY", f.URL)
	return f
}

func (f *fakeEntra) lastForm() url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.forms) == 0 {
		return nil
	}
	return f.forms[len(f.forms)-1]
}

func (f *fakeEntra) requests() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.forms)
}

// handoffs records what would have gone to opencode.
type handoffs struct {
	mu    sync.Mutex
	calls []map[string]any
	to    []string // the connector each call was for
	held  bool
}

func stubOpencode(t *testing.T) *handoffs {
	h := &handoffs{}
	oldI, oldS, oldH := integrationOf, setCredential, signedIn
	integrationOf = func(_ context.Context, name string) (string, error) { return "mcp_" + name, nil }
	setCredential = func(_ context.Context, integration, label string, value map[string]any) error {
		h.mu.Lock()
		defer h.mu.Unlock()
		if !strings.HasPrefix(integration, "mcp_") || label != credentialLabel {
			t.Errorf("credential for %q labelled %q", integration, label)
		}
		h.calls = append(h.calls, value)
		h.to = append(h.to, strings.TrimPrefix(integration, "mcp_"))
		return nil
	}
	signedIn = func(context.Context, string) (bool, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.held, nil
	}
	t.Cleanup(func() { integrationOf, setCredential, signedIn = oldI, oldS, oldH })
	return h
}

func (h *handoffs) last(t *testing.T) map[string]any {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.calls) == 0 {
		t.Fatal("nothing was handed to opencode")
	}
	return h.calls[len(h.calls)-1]
}

func (h *handoffs) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.calls)
}

// lastFor returns the last credential handed for the connector, or nil.
func (h *handoffs) lastFor(server string) map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := len(h.calls) - 1; i >= 0; i-- {
		if h.to[i] == server {
			return h.calls[i]
		}
	}
	return nil
}

func setup(t *testing.T) (*fakeEntra, *handoffs, App) {
	t.Setenv("KWA_HOME", t.TempDir())
	t.Setenv("KWA_ENTRA_CLIENT_ID", "client-1")
	t.Setenv("KWA_ENTRA_TENANT_ID", "tenant-1")
	app, ok := Configured()
	if !ok {
		t.Fatal("not configured")
	}
	old := Peers
	Peers = nil
	t.Cleanup(func() { Peers = old })
	return newFakeEntra(t), stubOpencode(t), app
}

// landing is the address Entra sends the browser back to.
func landing(p *Pending, params string) string {
	return RedirectURI + "/?" + params + "&state=" + url.QueryEscape(p.state)
}

func TestConfigured(t *testing.T) {
	for _, c := range []struct {
		client, tenant string
		ok             bool
	}{
		{"0f3c-11", "contoso.onmicrosoft.com", true},
		{"0f3c-11", "a1b2c3d4-0000-0000-0000-000000000000", true},
		{"", "contoso.onmicrosoft.com", false},
		{"0f3c-11", "", false},
		{"0f3c-11", "contoso/../x", false},
		{"id with space", "contoso", false},
	} {
		t.Setenv("KWA_ENTRA_CLIENT_ID", c.client)
		t.Setenv("KWA_ENTRA_TENANT_ID", c.tenant)
		if _, ok := Configured(); ok != c.ok {
			t.Errorf("%q, %q: configured %v, want %v", c.client, c.tenant, ok, c.ok)
		}
	}
}

// metadataServer serves a connector's protected-resource metadata at path.
func metadataServer(t *testing.T, path string, md func(base string) map[string]any) *httptest.Server {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(md(srv.URL))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestDetect(t *testing.T) {
	f := newFakeEntra(t)
	entraServer := f.URL + "/organizations/v2.0"
	ctx := context.Background()

	pathAware := metadataServer(t, "/.well-known/oauth-protected-resource/mcp", func(base string) map[string]any {
		return map[string]any{"resource": base + "/mcp", "authorization_servers": []string{entraServer}, "scopes_supported": []string{"api-1/Ask"}}
	})
	got, isEntra, err := Detect(ctx, pathAware.URL+"/mcp")
	if err != nil || !isEntra || got.ServerURL != pathAware.URL+"/mcp" || strings.Join(got.Scopes, " ") != "api-1/Ask offline_access" {
		t.Errorf("path-aware: %+v, %v, %v", got, isEntra, err)
	}

	rootOnly := metadataServer(t, "/.well-known/oauth-protected-resource", func(base string) map[string]any {
		return map[string]any{"resource": base, "authorization_servers": []string{entraServer}, "scopes_supported": []string{"api-1/Ask", "offline_access"}}
	})
	if got, isEntra, err := Detect(ctx, rootOnly.URL+"/v1/mcp"); err != nil || !isEntra || len(got.Scopes) != 2 {
		t.Errorf("root metadata: %+v, %v, %v", got, isEntra, err)
	}

	other := metadataServer(t, "/.well-known/oauth-protected-resource/mcp", func(base string) map[string]any {
		return map[string]any{"resource": base + "/mcp", "authorization_servers": []string{base}, "scopes_supported": []string{"read"}}
	})
	if _, isEntra, err := Detect(ctx, other.URL+"/mcp"); isEntra || err != nil {
		t.Errorf("another sign-in server: %v, %v", isEntra, err)
	}

	elsewhere := metadataServer(t, "/.well-known/oauth-protected-resource/mcp", func(string) map[string]any {
		return map[string]any{"resource": "https://example.com/mcp", "authorization_servers": []string{entraServer}, "scopes_supported": []string{"api-1/Ask"}}
	})
	if _, isEntra, err := Detect(ctx, elsewhere.URL+"/mcp"); isEntra || err == nil {
		t.Errorf("metadata for another resource: %v, %v", isEntra, err)
	}

	noScopes := metadataServer(t, "/.well-known/oauth-protected-resource/mcp", func(base string) map[string]any {
		return map[string]any{"resource": base + "/mcp", "authorization_servers": []string{entraServer}}
	})
	if _, isEntra, err := Detect(ctx, noScopes.URL+"/mcp"); !isEntra || err == nil {
		t.Errorf("no scopes: %v, %v", isEntra, err)
	}

	if _, _, err := Detect(ctx, "http://example.com/mcp"); err == nil {
		t.Error("plain http to another host was accepted")
	}
}

func TestSignIn(t *testing.T) {
	f, h, app := setup(t)
	target := Target{ServerURL: "https://workiq.example.com/mcp", Scopes: []string{"api-1/Ask", "offline_access"}}
	p := Begin("WorkIQ", app, target)

	link, err := url.Parse(p.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := link.Query()
	if link.Path != "/tenant-1/oauth2/v2.0/authorize" || q.Get("client_id") != "client-1" || q.Get("redirect_uri") != RedirectURI ||
		q.Get("scope") != "api-1/Ask offline_access" || q.Get("code_challenge_method") != "S256" || q.Get("state") == "" ||
		q.Get("code_challenge") != challengeOf(p.verifier) || q.Has("resource") {
		t.Fatalf("sign-in link %s", p.URL)
	}

	ctx := context.Background()
	for _, bad := range []string{
		"http://127.0.0.1:19876/oauth/callback?code=c&state=" + p.state,
		"http://localhost/elsewhere?code=c&state=" + p.state,
		"http://localhost/?code=c&state=someone-else",
		landing(p, "x=1"),
	} {
		if _, err := p.Complete(ctx, bad); !errors.As(err, new(AddressError)) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	_, err = p.Complete(ctx, landing(p, "error=consent_required&error_description="+url.QueryEscape("AADSTS65001: The user or administrator has not consented.")))
	if err == nil || !strings.Contains(err.Error(), "administrator has to approve") || !strings.Contains(err.Error(), "AADSTS65001") {
		t.Errorf("a refusal: %v", err)
	}
	if f.requests() != 0 {
		t.Fatalf("%d token requests before a code", f.requests())
	}

	rec, err := p.Complete(ctx, landing(p, "code=code-1"))
	if err != nil {
		t.Fatal(err)
	}
	form := f.lastForm()
	if form.Get("grant_type") != "authorization_code" || form.Get("code") != "code-1" || form.Get("code_verifier") != p.verifier ||
		form.Get("redirect_uri") != RedirectURI || form.Get("client_id") != "client-1" || form.Has("client_secret") {
		t.Errorf("code exchange %v", form)
	}
	c := rec.Connectors["workiq"]
	if c == nil || rec.Account != "alex@example.com" || rec.RefreshToken != "rt-1" || time.Until(c.ExpiresAt) < 59*time.Minute {
		t.Fatalf("sign-in %+v", rec)
	}
	path, _ := signInPath(app)
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 || !strings.HasSuffix(path, "/entra/apps/client-1_tenant-1.json") {
		t.Errorf("sign-in file %s: %v, %v", path, st, err)
	}
	if st, ok := Status("WORKIQ"); !ok || st.Account != "alex@example.com" || st.Shared != 1 {
		t.Errorf("Status after a sign-in: %+v, %v", st, ok)
	}
	v := h.last(t)
	meta, _ := v["metadata"].(map[string]any)
	if v["type"] != "oauth" || v["access"] != c.AccessToken || v["refresh"] != "" || v["expires"] != c.ExpiresAt.UnixMilli() ||
		meta["serverUrl"] != target.ServerURL {
		t.Errorf("handed to opencode %v", v)
	}

	if names, err := SignOut("workiq"); err != nil || len(names) != 1 || names[0] != "workiq" || Has("workiq") {
		t.Errorf("after SignOut: %v, %v, %v", names, err, Has("workiq"))
	}
}

func TestSignInNeedsARefreshToken(t *testing.T) {
	f, _, app := setup(t)
	f.mu.Lock()
	f.noRefresh = true
	f.mu.Unlock()
	p := Begin("workiq", app, Target{ServerURL: "https://x.example.com/mcp", Scopes: []string{"a", "offline_access"}})
	if _, err := p.Complete(context.Background(), landing(p, "code=c")); err == nil || !strings.Contains(err.Error(), "offline_access") {
		t.Errorf("no refresh token: %v", err)
	}
	if Has("workiq") {
		t.Error("kept a sign-in that can't be refreshed")
	}
}

func signIn(t *testing.T, app App) *SignIn {
	t.Helper()
	p := Begin("workiq", app, Target{ServerURL: "https://workiq.example.com/mcp", Scopes: []string{"api-1/Ask", "offline_access"}})
	rec, err := p.Complete(context.Background(), landing(p, "code=c"))
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func load(t *testing.T, app App) *SignIn {
	t.Helper()
	storeMu.Lock()
	defer storeMu.Unlock()
	s, err := loadLocked(app)
	if err != nil || s == nil {
		t.Fatalf("load: %v, %v", s, err)
	}
	return s
}

func TestRefreshDue(t *testing.T) {
	f, h, app := setup(t)
	rec := signIn(t, app)
	expires := rec.Connectors["workiq"].ExpiresAt
	ctx := context.Background()
	idle := func() bool { return false }
	working := func() bool { return true }

	refreshDue(ctx, expires.Add(-30*time.Minute), idle)
	if f.requests() != 1 {
		t.Fatalf("refreshed %d times with half an hour left", f.requests()-1)
	}
	refreshDue(ctx, expires.Add(-5*time.Minute), working)
	if f.requests() != 1 {
		t.Fatal("refreshed during a turn with five minutes left")
	}
	now := expires.Add(-90 * time.Second)
	refreshDue(ctx, now, working)
	if f.requests() != 2 {
		t.Fatal("didn't refresh during a turn with 90 seconds left")
	}
	if form := f.lastForm(); form.Get("grant_type") != "refresh_token" || form.Get("refresh_token") != "rt-1" || form.Get("scope") != "api-1/Ask offline_access" {
		t.Errorf("refresh request %v", form)
	}
	got := load(t, app)
	c := got.Connectors["workiq"]
	if got.RefreshToken != "rt-2" || c.AccessToken == rec.Connectors["workiq"].AccessToken || !c.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Errorf("after the refresh %+v", got)
	}
	if v := h.last(t); v["access"] != c.AccessToken {
		t.Errorf("opencode got %v", v["access"])
	}

	f.mu.Lock()
	f.refuse = "AADSTS700082: The refresh token has expired due to inactivity."
	f.mu.Unlock()
	handed := h.count()
	refreshDue(ctx, c.ExpiresAt.Add(-time.Minute), idle)
	got = load(t, app)
	if !strings.Contains(got.Failed, "has expired. Sign in again") || h.count() != handed {
		t.Errorf("after a refused refresh: %q, %d handoffs", got.Failed, h.count()-handed)
	}
	if st, _ := Status("workiq"); st.Failed != got.Failed {
		t.Errorf("Status says %q", st.Failed)
	}
	requests := f.requests()
	refreshDue(ctx, c.ExpiresAt.Add(time.Hour), idle)
	if f.requests() != requests {
		t.Error("retried a refresh token Microsoft refused")
	}
}

// One sign-in gives every connector of the app a token of its own. One whose
// API isn't granted fails alone, and is tried again later; the newest refresh
// token is kept throughout.
func TestOneSignInCoversTheAppsConnectors(t *testing.T) {
	f, h, app := setup(t)
	f.mu.Lock()
	f.refuseAPI = map[string]string{"api-3/": "AADSTS65001: The user or administrator has not consented to use the application."}
	f.mu.Unlock()
	Peers = func(_ context.Context, a App) []Peer {
		if a != app {
			t.Errorf("peers asked for %+v", a)
		}
		return []Peer{
			{Server: "Mail", Target: Target{ServerURL: "https://mail.example.com/mcp", Scopes: []string{"api-2/.default", "offline_access"}}},
			{Server: "workiq", Target: Target{ServerURL: "https://elsewhere.example.com", Scopes: []string{"no/.default", "offline_access"}}},
			{Server: "teams", Target: Target{ServerURL: "https://teams.example.com/mcp", Scopes: []string{"api-3/.default", "offline_access"}}},
		}
	}
	rec := signIn(t, app)
	got := load(t, app)
	if len(got.Connectors) != 3 || got.Connectors["workiq"].ServerURL != "https://workiq.example.com/mcp" {
		t.Fatalf("connectors %+v", got.Connectors)
	}
	mail := got.Connectors["mail"]
	if mail.AccessToken == "" || mail.Failed != "" || mail.ServerURL != "https://mail.example.com/mcp" {
		t.Errorf("mail %+v", mail)
	}
	if v := h.lastFor("mail"); v == nil || v["access"] != mail.AccessToken {
		t.Errorf("mail's credential %v", v)
	}
	teams := got.Connectors["teams"]
	if !strings.Contains(teams.Failed, "administrator has to approve") || teams.AccessToken != "" || h.lastFor("teams") != nil {
		t.Errorf("teams %+v", teams)
	}
	if got.Failed != "" || got.RefreshToken == rec.RefreshToken {
		t.Errorf("sign-in failed %q, refresh token %s", got.Failed, got.RefreshToken)
	}
	if st, _ := Status("teams"); st.Failed != teams.Failed || st.Shared != 3 || st.Account != "alex@example.com" {
		t.Errorf("teams Status %+v", st)
	}

	// Approved meanwhile: tried again after retryFailed, not before.
	f.mu.Lock()
	f.refuseAPI = nil
	f.mu.Unlock()
	requests := f.requests()
	refreshDue(context.Background(), teams.FailedAt.Add(retryFailed-time.Minute), nil)
	if f.requests() != requests {
		t.Fatal("retried a refused API too soon")
	}
	refreshDue(context.Background(), teams.FailedAt.Add(retryFailed), nil)
	if c := load(t, app).Connectors["teams"]; c.Failed != "" || c.AccessToken == "" || h.lastFor("teams") == nil {
		t.Errorf("teams after the retry %+v", c)
	}

	names, err := SignOut("mail")
	if err != nil || strings.Join(names, ",") != "mail,teams,workiq" || Has("workiq") || Has("teams") {
		t.Errorf("SignOut %v, %v", names, err)
	}
}

func TestJoinAndLeave(t *testing.T) {
	_, h, app := setup(t)
	target := Target{ServerURL: "https://word.example.com/mcp", Scopes: []string{"api-9/.default", "offline_access"}}
	if err := Join(context.Background(), "word", app, target); !errors.Is(err, ErrNotSignedIn) {
		t.Errorf("Join without a sign-in: %v", err)
	}
	signIn(t, app)
	if err := Join(context.Background(), "Word", app, target); err != nil {
		t.Fatal(err)
	}
	if st, ok := Status("word"); !ok || st.Shared != 2 || h.lastFor("word") == nil {
		t.Errorf("after Join %+v, %v", st, ok)
	}
	if !Leave("word") || Leave("word") {
		t.Error("Leave should report the first time only")
	}
	if Has("word") || !Has("workiq") {
		t.Errorf("after Leave: word %v, workiq %v", Has("word"), Has("workiq"))
	}
	other := App{ClientID: "client-2", Tenant: "tenant-1"}
	if err := Join(context.Background(), "word", other, target); !errors.Is(err, ErrNotSignedIn) {
		t.Errorf("Join with another app: %v", err)
	}
}

// A busy Microsoft doesn't fail a connector for long: one with a token keeps
// it, and one without says so; both are tried again at the next tick.
func TestBusyMicrosoftIsTriedAgainAtTheNextTick(t *testing.T) {
	f, h, app := setup(t)
	signIn(t, app)
	before := load(t, app).Connectors["workiq"]
	due := before.ExpiresAt.Add(-5 * time.Minute)
	f.mu.Lock()
	f.busy = true
	f.mu.Unlock()
	refreshDue(context.Background(), due, nil)
	if c := load(t, app).Connectors["workiq"]; c.Failed != "" || c.AccessToken != before.AccessToken {
		t.Errorf("after a 503: %+v", c)
	}
	refreshDue(context.Background(), due, nil)
	if c := load(t, app).Connectors["workiq"]; c.Failed != "" || c.AccessToken == before.AccessToken {
		t.Errorf("not renewed at the next tick: %+v", c)
	}

	f.mu.Lock()
	f.busy = true
	f.mu.Unlock()
	target := Target{ServerURL: "https://word.example.com/mcp", Scopes: []string{"api-9/.default", "offline_access"}}
	if err := Join(context.Background(), "word", app, target); err == nil {
		t.Fatal("Join while Microsoft is busy should fail")
	}
	if st, _ := Status("word"); st.Failed == "" {
		t.Error("a connector with no token should say why")
	}
	refreshDue(context.Background(), time.Now().Add(tick), nil)
	if c := load(t, app).Connectors["word"]; c.Failed != "" || c.AccessToken == "" || h.lastFor("word") == nil {
		t.Errorf("word at the next tick: %+v", c)
	}
}

// Signing out waits for a renewal in progress to hand over its token, so the
// caller's removal of opencode's copy is the last word, and the sign-in
// doesn't come back.
func TestSignOutWaitsForARenewal(t *testing.T) {
	_, _, app := setup(t)
	signIn(t, app)
	due := load(t, app).Connectors["workiq"].ExpiresAt.Add(-5 * time.Minute)
	entered, release := make(chan struct{}), make(chan struct{})
	old := setCredential
	setCredential = func(ctx context.Context, integration, label string, value map[string]any) error {
		close(entered)
		<-release
		return nil
	}
	t.Cleanup(func() { setCredential = old })
	renewed := make(chan struct{})
	go func() { refreshDue(context.Background(), due, nil); close(renewed) }()
	<-entered
	out := make(chan []string, 1)
	go func() { names, _ := SignOut("workiq"); out <- names }()
	select {
	case <-out:
		t.Fatal("SignOut didn't wait for the renewal")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	<-renewed
	if names := <-out; len(names) != 1 || Has("workiq") {
		t.Errorf("SignOut %v; signed in afterwards: %v", names, Has("workiq"))
	}
}

// A refusal while a connector joins is that connector's: the sign-in works for
// the others, such as when a policy covers one API alone.
func TestRefusalWhileJoiningIsTheConnectors(t *testing.T) {
	f, _, app := setup(t)
	signIn(t, app)
	f.mu.Lock()
	f.refuseAPI = map[string]string{"api-9/": "AADSTS53003: Access has been blocked by Conditional Access policies."}
	f.mu.Unlock()
	target := Target{ServerURL: "https://word.example.com/mcp", Scopes: []string{"api-9/.default", "offline_access"}}
	if err := Join(context.Background(), "word", app, target); err == nil {
		t.Fatal("Join should fail")
	}
	got := load(t, app)
	if got.Failed != "" || got.Connectors["word"].Failed == "" || got.Connectors["workiq"].Failed != "" {
		t.Errorf("sign-in %q, word %q, workiq %q", got.Failed, got.Connectors["word"].Failed, got.Connectors["workiq"].Failed)
	}
	if _, _, ok := Token("workiq"); !ok {
		t.Error("workiq lost its token")
	}
}

// A sign-in kept per connector by an earlier release becomes its app's, so
// nobody signs in again. A refusal for an API that wasn't granted is tried again.
func TestOldSignInsMove(t *testing.T) {
	f, h, app := setup(t)
	dir := filepath.Join(os.Getenv("KWA_HOME"), ".system", "entra")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	soon := time.Now().Add(5 * time.Minute).UTC().Truncate(time.Second)
	later := soon.Add(30 * time.Minute)
	write := func(name string, r oldRecord) {
		b, _ := json.Marshal(r)
		if err := os.WriteFile(filepath.Join(dir, name+".json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("copilot", oldRecord{Server: "copilot", ServerURL: "https://c.example.com/mcp", ClientID: "client-1", Tenant: "tenant-1",
		Scopes: []string{"api-1/.default", "offline_access"}, Account: "alex@example.com", AccessToken: "at-c", RefreshToken: "rt-old",
		ExpiresAt: soon, Failed: "An administrator has to approve this app for your organization first. (AADSTS65001)"})
	write("mail", oldRecord{Server: "mail", ServerURL: "https://m.example.com/mcp", ClientID: "client-1", Tenant: "tenant-1",
		Scopes: []string{"api-2/.default", "offline_access"}, Account: "alex@example.com", AccessToken: "at-m", RefreshToken: "rt-newer",
		ExpiresAt: later})

	st, ok := Status("copilot")
	if !ok || st.Shared != 2 || !strings.Contains(st.Failed, "AADSTS65001") {
		t.Fatalf("copilot after the move %+v, %v", st, ok)
	}
	s := load(t, app)
	if s.RefreshToken != "rt-newer" || s.Failed != "" || s.Connectors["mail"].AccessToken != "at-m" {
		t.Errorf("moved sign-in %+v", s)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 || left[0].Name() != "apps" {
		t.Errorf("left in the old place: %v", left)
	}
	// The refused API is tried at once, with the kept refresh token.
	refreshDue(context.Background(), time.Now(), nil)
	if form := f.lastForm(); form.Get("refresh_token") != "rt-newer" || h.lastFor("copilot") == nil {
		t.Errorf("retry %v", form)
	}
	if st, _ := Status("copilot"); st.Failed != "" {
		t.Errorf("copilot still failed: %q", st.Failed)
	}
}

func TestRestoreGivesOpencodeBackALostToken(t *testing.T) {
	_, h, app := setup(t)
	signIn(t, app)
	handed := h.count()
	h.held = true
	restore(context.Background())
	if h.count() != handed {
		t.Error("handed a token opencode holds")
	}
	h.held = false
	restore(context.Background())
	if h.count() != handed+1 {
		t.Error("didn't hand a lost token back")
	}
}

func TestOddNamesNameNoFile(t *testing.T) {
	t.Setenv("KWA_HOME", t.TempDir())
	for _, bad := range []string{"", "../x", "a/b", "a..b", ".hidden", "with space"} {
		if _, err := serverKey(bad); err == nil {
			t.Errorf("%q named a file", bad)
		}
	}
	if k, err := serverKey("Work-IQ_2"); err != nil || k != "work-iq_2" {
		t.Errorf("Work-IQ_2: %s, %v", k, err)
	}
	for _, bad := range []App{{"", "t"}, {"c", ""}, {"c/d", "t"}, {"c", "a..b"}, {"c", "../t"}} {
		if _, err := signInPath(bad); err == nil {
			t.Errorf("%+v named a file", bad)
		}
	}
}

func TestErrorMessages(t *testing.T) {
	for _, c := range []struct {
		err  *Error
		want string
	}{
		{newError("invalid_grant", "AADSTS70043: The refresh token has expired.", nil, 400), "Your Microsoft sign-in has expired"},
		{newError("invalid_client", "", []int{7000218}, 401), "public clients"},
		{newError("access_denied", "The user cancelled.", nil, 0), "cancelled"},
		{newError("server_error", "AADSTS99999: Something new.\r\nTrace ID: 1", nil, 500), "Microsoft sign-in refused: AADSTS99999: Something new."},
	} {
		if got := c.err.Error(); !strings.Contains(got, c.want) || strings.Contains(got, "Trace ID") {
			t.Errorf("%+v: %q", c.err, got)
		}
	}
	if !newError("invalid_grant", "", nil, 400).Expired || newError("invalid_request", "", nil, 400).Expired {
		t.Error("Expired")
	}
}

func TestExpiresInAsANumber(t *testing.T) {
	var tk tokens
	if err := json.Unmarshal([]byte(`{"access_token":"a","expires_in":3599}`), &tk); err != nil || tk.ExpiresIn != 3599 {
		t.Errorf("%+v, %v", tk, err)
	}
}

// A connector entry can name the permission instead of the published one.
func TestWithScopes(t *testing.T) {
	target := Target{ServerURL: "https://mcp.example.com/mcp", Scopes: []string{"https://mcp.example.com/mcp/.default", "offline_access"}}
	got := target.WithScopes([]string{"res-1/.default", " ", "OFFLINE_ACCESS", "res-1/.default"})
	if strings.Join(got.Scopes, " ") != "res-1/.default offline_access" || got.ServerURL != target.ServerURL {
		t.Errorf("got %+v", got)
	}
	if strings.Join(target.Scopes, " ") != "https://mcp.example.com/mcp/.default offline_access" {
		t.Errorf("the original changed: %v", target.Scopes)
	}
}
