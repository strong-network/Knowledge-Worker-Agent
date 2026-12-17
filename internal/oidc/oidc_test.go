// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package oidc

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/providers"
)

const (
	clientID = "kwa-test"
	redirect = "http://localhost:8400/callback"
)

func jwt(c map[string]any) string {
	enc := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	return enc(map[string]string{"alg": "none"}) + "." + enc(c) + ".sig"
}

// issuer is a fake sign-in service.
type issuer struct {
	srv *httptest.Server
	mu  sync.Mutex
	// nonce goes into the next ID token; aud and iss override the right ones.
	nonce, aud, iss string
	// refuse answers every refresh with invalid_grant.
	refuse   bool
	verifier string
	refresh  int
	// refreshTokens holds the refresh tokens still valid.
	refreshTokens map[string]bool
	revoked       []url.Values
	idLife        time.Duration
}

func newIssuer(t *testing.T) *issuer {
	is := &issuer{refreshTokens: map[string]bool{}, idLife: time.Hour}
	is.srv = httptest.NewServer(http.HandlerFunc(is.serve))
	t.Cleanup(is.srv.Close)
	return is
}

func (is *issuer) serve(w http.ResponseWriter, r *http.Request) {
	is.mu.Lock()
	defer is.mu.Unlock()
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		writeJSON(w, http.StatusOK, map[string]string{
			"issuer":                 is.srv.URL,
			"authorization_endpoint": is.srv.URL + "/authorize",
			"token_endpoint":         is.srv.URL + "/token",
			"revocation_endpoint":    is.srv.URL + "/revoke",
		})
	case "/token":
		_ = r.ParseForm()
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			if r.Form.Get("code") != "the-code" || r.Form.Get("client_id") != clientID || r.Form.Get("redirect_uri") != redirect {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
				return
			}
			is.verifier = r.Form.Get("code_verifier")
		case "refresh_token":
			rt := r.Form.Get("refresh_token")
			if is.refuse || !is.refreshTokens[rt] {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant", "error_description": "Refresh token has been revoked"})
				return
			}
			delete(is.refreshTokens, rt)
			is.refresh++
		}
		rt := fmt.Sprintf("refresh-%d", is.refresh)
		is.refreshTokens[rt] = true
		iss, aud := is.srv.URL, clientID
		if is.iss != "" {
			iss = is.iss
		}
		if is.aud != "" {
			aud = is.aud
		}
		id := map[string]any{"iss": iss, "aud": aud, "exp": time.Now().Add(is.idLife).Unix(),
			"email": "alex@example.com", "tier": "t3", "n": is.refresh}
		if is.nonce != "" && r.Form.Get("grant_type") == "authorization_code" {
			id["nonce"] = is.nonce
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"access_token": jwt(map[string]any{"iss": iss, "aud": aud, "exp": time.Now().Add(time.Hour).Unix()}),
			"id_token":     jwt(id), "refresh_token": rt, "expires_in": 3600, "token_type": "Bearer",
		})
	case "/revoke":
		_ = r.ParseForm()
		is.revoked = append(is.revoked, r.Form)
		delete(is.refreshTokens, r.Form.Get("token"))
		w.WriteHeader(http.StatusOK)
	default:
		http.NotFound(w, r)
	}
}

// gateway is a fake provider that streams its answer in two parts.
type gateway struct {
	srv  *httptest.Server
	mu   sync.Mutex
	seen []http.Header
	// release lets the second part of a reply go.
	release chan struct{}
	status  int
}

func newGateway(t *testing.T) *gateway {
	g := &gateway{release: make(chan struct{}, 8)}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.seen = append(g.seen, r.Header.Clone())
		status := g.status
		g.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: one\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-g.release:
		case <-time.After(5 * time.Second):
		}
		fmt.Fprint(w, "data: two\n\n")
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *gateway) lastHeader(t *testing.T) http.Header {
	t.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.seen) == 0 {
		t.Fatal("the gateway got no request")
	}
	return g.seen[len(g.seen)-1]
}

type fixture struct {
	is      *issuer
	gw      *gateway
	keys    map[string]string
	keysMu  sync.Mutex
	cfgDir  string
	changes chan string
}

// setup declares one oidc provider, "gateway", and applies it.
func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{is: newIssuer(t), gw: newGateway(t), keys: map[string]string{}, changes: make(chan string, 8)}
	t.Setenv("KWA_HOME", t.TempDir())
	f.cfgDir = t.TempDir()
	t.Setenv("OPENCODE_CONFIG_DIR", f.cfgDir)
	f.declare(t, f.is.srv.URL, "id_token")

	prevKey, prevChange := setKey, OnChange
	setKey = func(provider, key string) error {
		f.keysMu.Lock()
		defer f.keysMu.Unlock()
		f.keys[provider] = key
		return nil
	}
	OnChange = func(provider string, signedIn bool) { f.changes <- fmt.Sprintf("%s %v", provider, signedIn) }
	t.Cleanup(func() {
		mu.Lock()
		for _, e := range entries {
			if e.proxy != nil {
				e.proxy.close()
			}
		}
		entries, pendings, locks, nudged = map[string]*entry{}, map[string]*pending{}, map[string]*sync.Mutex{}, map[string]time.Time{}
		mu.Unlock()
		discoveryMu.Lock()
		discoveryCache = map[string]struct {
			m  metadata
			at time.Time
		}{}
		discoveryMu.Unlock()
		setKey, OnChange = prevKey, prevChange
	})
	Apply()
	return f
}

func (f *fixture) declare(t *testing.T, issuerURL, bearer string) {
	t.Helper()
	oc := fmt.Sprintf(`{"providers":{"gateway":{"canonical":"anthropic","settings":{"baseURL":%q},"headers":{"x-route":"team"}}}}`, f.gw.srv.URL+"/v1")
	meta := fmt.Sprintf(`{"providers":[{"id":"gateway","auth":{"type":"oidc","label":"Gateway","issuer":%q,"clientId":%q,
		"redirectUri":%q,"scopes":["openid","offline_access"],"bearer":%q}}]}`, issuerURL, clientID, redirect, bearer)
	for name, content := range map[string]string{"opencode.json": oc, "provider-meta.json": meta} {
		if err := os.WriteFile(filepath.Join(f.cfgDir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// signIn runs a whole sign-in and returns the account.
func (f *fixture) signIn(t *testing.T) string {
	t.Helper()
	p, err := begin(context.Background(), "gateway")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(p.url)
	f.is.mu.Lock()
	f.is.nonce = u.Query().Get("nonce")
	f.is.mu.Unlock()
	account, err := complete(context.Background(), "gateway", redirect+"?code=the-code&state="+u.Query().Get("state"))
	if err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-f.changes:
		if got != "gateway true" {
			t.Fatalf("change = %q", got)
		}
	default:
		t.Fatal("the sign-in answered before it was reported, so the model list could lag it")
	}
	return account
}

func (f *fixture) proxyOrigin(t *testing.T) string {
	t.Helper()
	e := entryFor("gateway")
	if e == nil || e.proxy == nil {
		t.Fatalf("no proxy: %+v", e)
	}
	return e.proxy.origin
}

func (f *fixture) call(t *testing.T, path, key string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, f.proxyOrigin(t)+path, strings.NewReader(`{}`))
	req.Header.Set("X-Api-Key", key)
	req.Header.Set("X-Route", "team")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	go func() { f.gw.release <- struct{}{} }()
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, string(b)
}

func TestConfigOf(t *testing.T) {
	ok := providers.OIDCProvider{ID: "gw", Label: "GW", BaseURL: "https://gw.example.com/v1/", Settings: providers.OIDCSettings{
		Issuer: "https://login.example.com/", ClientID: "c", RedirectURI: "http://localhost:8400/callback"}}
	c, err := configOf(ok)
	if err != nil {
		t.Fatal(err)
	}
	if c.Issuer != "https://login.example.com" || c.Bearer != bearerAccess || strings.Join(c.Scopes, " ") != "openid offline_access" ||
		c.Upstream.String() != "https://gw.example.com" || c.BasePath != "/v1" {
		t.Errorf("config = %+v", c)
	}

	bad := map[string]func(*providers.OIDCProvider){
		"http issuer":         func(p *providers.OIDCProvider) { p.Settings.Issuer = "http://login.example.com" },
		"issuer with a query": func(p *providers.OIDCProvider) { p.Settings.Issuer = "https://login.example.com?x=1" },
		"no client":           func(p *providers.OIDCProvider) { p.Settings.ClientID = "" },
		"client with a space": func(p *providers.OIDCProvider) { p.Settings.ClientID = "a b" },
		"https redirect":      func(p *providers.OIDCProvider) { p.Settings.RedirectURI = "https://localhost:8400/callback" },
		"remote redirect":     func(p *providers.OIDCProvider) { p.Settings.RedirectURI = "http://example.com/callback" },
		"bad scope":           func(p *providers.OIDCProvider) { p.Settings.Scopes = []string{"open id"} },
		"unknown bearer":      func(p *providers.OIDCProvider) { p.Settings.Bearer = "refresh_token" },
		"id token, no openid": func(p *providers.OIDCProvider) {
			p.Settings.Bearer, p.Settings.Scopes = "id_token", []string{"offline_access"}
		},
		"address placeholder":  func(p *providers.OIDCProvider) { p.BaseURL = "{env:KWA_ENDPOINT_GW}/v1" },
		"http address":         func(p *providers.OIDCProvider) { p.BaseURL = "http://gw.example.com/v1" },
		"address with a query": func(p *providers.OIDCProvider) { p.BaseURL = "https://gw.example.com/v1?a=1" },
	}
	for name, change := range bad {
		p := ok
		change(&p)
		if _, err := configOf(p); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A fake on this machine is allowed, for development.
	local := ok
	local.Settings.Issuer, local.BaseURL = "http://127.0.0.1:9", "http://localhost:9/v1"
	if _, err := configOf(local); err != nil {
		t.Errorf("loopback: %v", err)
	}
}

func TestSignInLinkAndPastedAddresses(t *testing.T) {
	f := setup(t)
	p, err := begin(context.Background(), "gateway")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(p.url)
	q := u.Query()
	if u.Path != "/authorize" || q.Get("client_id") != clientID || q.Get("redirect_uri") != redirect ||
		q.Get("scope") != "openid offline_access" || q.Get("response_type") != "code" ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") != challengeOf(p.verifier) ||
		q.Get("state") == "" || q.Get("nonce") == "" {
		t.Errorf("sign-in link = %s", p.url)
	}

	state := q.Get("state")
	for name, pasted := range map[string]string{
		"another host":  "http://example.com:8400/callback?code=the-code&state=" + state,
		"another port":  "http://localhost:8401/callback?code=the-code&state=" + state,
		"another path":  "http://localhost:8400/?code=the-code&state=" + state,
		"another state": redirect + "?code=the-code&state=x",
		"no code":       redirect + "?state=" + state,
		"refused":       redirect + "?error=access_denied&state=" + state,
	} {
		if _, err := complete(context.Background(), "gateway", pasted); err == nil {
			t.Errorf("%s: accepted", name)
		} else if name == "refused" && !strings.Contains(err.Error(), "cancelled") {
			t.Errorf("refused: %v", err)
		}
	}

	f.is.mu.Lock()
	f.is.nonce = q.Get("nonce")
	f.is.mu.Unlock()
	account, err := complete(context.Background(), "gateway", " "+redirect+"?code=the-code&state="+state+" ")
	if err != nil || account != "alex@example.com" {
		t.Fatalf("complete: %q %v", account, err)
	}
	if challengeOf(f.is.verifier) != q.Get("code_challenge") {
		t.Error("the code was redeemed without the sign-in's verifier")
	}
	if _, err := complete(context.Background(), "gateway", redirect+"?code=the-code&state="+state); err == nil {
		t.Error("a finished sign-in took another address")
	}

	st := Status("gateway")
	if !st.SignedIn || st.State == nil || st.State.Account != "alex@example.com" || st.State.Error != "" {
		t.Errorf("status = %+v %+v", st, st.State)
	}
	if b, _ := json.Marshal(st); strings.Contains(string(b), "refresh-") || strings.Contains(string(b), "eyJ") {
		t.Errorf("status carries a token: %s", b)
	}

	dir := filepath.Join(os.Getenv("KWA_HOME"), ".system", "oidc")
	for path, want := range map[string]os.FileMode{dir: 0o700, filepath.Join(dir, "gateway.json"): 0o600, filepath.Join(dir, "gateway.key"): 0o600} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v, want %v", path, err, want)
		}
	}
}

func TestSignInChecksTheIDToken(t *testing.T) {
	for name, tamper := range map[string]func(*issuer){
		"another client": func(is *issuer) { is.aud = "someone-else" },
		"another issuer": func(is *issuer) { is.iss = "https://elsewhere.example.com" },
		"another nonce":  func(is *issuer) { is.nonce = "stale" },
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			p, err := begin(context.Background(), "gateway")
			if err != nil {
				t.Fatal(err)
			}
			u, _ := url.Parse(p.url)
			f.is.mu.Lock()
			f.is.nonce = u.Query().Get("nonce")
			tamper(f.is)
			f.is.mu.Unlock()
			if _, err := complete(context.Background(), "gateway", redirect+"?code=the-code&state="+u.Query().Get("state")); err == nil {
				t.Error("accepted")
			}
			if Status("gateway").SignedIn {
				t.Error("signed in")
			}
		})
	}
}

func TestProxyAddsTheTokenAndStreams(t *testing.T) {
	f := setup(t)
	f.keysMu.Lock()
	key := f.keys["gateway"]
	f.keysMu.Unlock()
	if len(key) < 32 {
		t.Fatalf("opencode was handed key %q", key)
	}

	resp, body := f.call(t, "/v1/messages", key)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "Sign in to Gateway in Accounts & connections.") {
		t.Errorf("before sign-in: %d %s", resp.StatusCode, body)
	}

	f.signIn(t)
	req, _ := http.NewRequest(http.MethodPost, f.proxyOrigin(t)+"/v1/messages?beta=true", strings.NewReader(`{}`))
	req.Header.Set("X-Api-Key", key)
	req.Header.Set("X-Route", "team")
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	// The first part arrives while the gateway still holds the second.
	line, err := bufio.NewReader(resp2.Body).ReadString('\n')
	if err != nil || line != "data: one\n" {
		t.Fatalf("first part = %q %v", line, err)
	}
	f.gw.release <- struct{}{}

	h := f.gw.lastHeader(t)
	got, _ := strings.CutPrefix(h.Get("Authorization"), "Bearer ")
	c, err := parseJWT(got)
	if err != nil || c.str("tier") != "t3" || c.str("nonce") == "" {
		t.Errorf("the gateway got %q, want the ID token", h.Get("Authorization"))
	}
	if h.Get("X-Api-Key") != "" || h.Get("X-Route") != "team" {
		t.Errorf("headers = %v", h)
	}

	if resp, _ := f.call(t, "/v1/messages", "wrong"); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("wrong key: %d", resp.StatusCode)
	}
	if resp, _ := f.call(t, "/admin", key); resp.StatusCode != http.StatusNotFound {
		t.Errorf("a path outside the address: %d", resp.StatusCode)
	}
}

func TestRenewalReplacesTheRefreshToken(t *testing.T) {
	f := setup(t)
	f.signIn(t)
	rec, _ := loadRecord("gateway")
	first := rec.RefreshToken
	rec.ExpiresAt = time.Now().Add(30 * time.Second)
	if err := saveRecord(rec); err != nil {
		t.Fatal(err)
	}

	tok, err := token(context.Background(), "gateway")
	if err != nil {
		t.Fatal(err)
	}
	rec, _ = loadRecord("gateway")
	if rec.RefreshToken == first || rec.Bearer != tok || time.Until(rec.ExpiresAt) < 50*time.Minute || rec.RefreshedAt.IsZero() {
		t.Errorf("after renewal: %+v", rec)
	}
	if c, _ := parseJWT(tok); c["n"] != float64(1) {
		t.Errorf("the renewed token wasn't sent: %v", c)
	}

	// The refresher leaves a sign-in alone until it's within ten minutes of
	// expiring.
	refreshDue(time.Now())
	if again, _ := loadRecord("gateway"); again.RefreshToken != rec.RefreshToken {
		t.Error("renewed an hour early")
	}
	refreshDue(time.Now().Add(55 * time.Minute))
	if again, _ := loadRecord("gateway"); again.RefreshToken == rec.RefreshToken {
		t.Error("not renewed when due")
	}
}

func TestRefusedRenewalNeedsASignIn(t *testing.T) {
	f := setup(t)
	f.signIn(t)
	f.is.mu.Lock()
	f.is.refuse = true
	f.is.mu.Unlock()
	rec, _ := loadRecord("gateway")
	rec.ExpiresAt = time.Now().Add(-time.Second)
	_ = saveRecord(rec)

	f.keysMu.Lock()
	key := f.keys["gateway"]
	f.keysMu.Unlock()
	resp, body := f.call(t, "/v1/messages", key)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "has expired. Sign in again") {
		t.Errorf("%d %s", resp.StatusCode, body)
	}
	if got := <-f.changes; got != "gateway false" {
		t.Errorf("change = %q", got)
	}
	st := Status("gateway")
	if st.SignedIn || st.State == nil || !strings.Contains(st.State.Error, "Sign in again") {
		t.Errorf("status = %+v %+v", st, st.State)
	}
}

func TestGatewayRefusalRenewsTheToken(t *testing.T) {
	f := setup(t)
	f.signIn(t)
	f.gw.mu.Lock()
	f.gw.status = http.StatusUnauthorized
	f.gw.mu.Unlock()
	f.keysMu.Lock()
	key := f.keys["gateway"]
	f.keysMu.Unlock()
	f.call(t, "/v1/messages", key)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		f.is.mu.Lock()
		n := f.is.refresh
		f.is.mu.Unlock()
		if n == 1 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("a 401 from the gateway didn't renew the token")
}

func TestSignOutRevokesAndForgets(t *testing.T) {
	f := setup(t)
	f.signIn(t)
	rec, _ := loadRecord("gateway")
	if err := SignOut("gateway"); err != nil {
		t.Fatal(err)
	}
	f.is.mu.Lock()
	revoked := f.is.revoked
	f.is.mu.Unlock()
	if len(revoked) != 1 || revoked[0].Get("token") != rec.RefreshToken || revoked[0].Get("token_type_hint") != "refresh_token" ||
		revoked[0].Get("client_id") != clientID {
		t.Errorf("revoked = %v", revoked)
	}
	if again, _ := loadRecord("gateway"); again != nil || Status("gateway").SignedIn {
		t.Error("still signed in")
	}
}

func TestASignInIsOnlyForItsIssuerAndAddress(t *testing.T) {
	f := setup(t)
	f.signIn(t)
	other := newIssuer(t)
	f.declare(t, other.srv.URL, "id_token")
	Apply()
	if Status("gateway").SignedIn {
		t.Error("a sign-in with one issuer counted for another")
	}
	if _, err := token(context.Background(), "gateway"); err == nil {
		t.Error("a token went to the provider for another issuer's sign-in")
	}
}

func TestApplyKeepsAProxyAndStopsARemovedOne(t *testing.T) {
	f := setup(t)
	origin := f.proxyOrigin(t)
	if Apply() {
		t.Error("an unchanged configuration reported a moved address")
	}
	if f.proxyOrigin(t) != origin {
		t.Error("the proxy moved without a change")
	}
	if err := os.WriteFile(filepath.Join(f.cfgDir, "provider-meta.json"), []byte(`{"providers":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !Apply() || entryFor("gateway") != nil {
		t.Error("a removed provider kept its proxy")
	}
	if _, err := http.Get(origin + "/v1/messages"); err == nil {
		t.Error("the removed proxy still answers")
	}
}

func TestRewritePointsProvidersAtTheirProxy(t *testing.T) {
	f := setup(t)
	doc := map[string]any{
		"providers": map[string]any{"gateway": map[string]any{"settings": map[string]any{"baseURL": "https://x", "apiKey": "k"}}},
		"provider":  map[string]any{"other": map[string]any{"options": map[string]any{"baseURL": "https://other.example.com"}}},
	}
	Rewrite(doc)
	s := doc["providers"].(map[string]any)["gateway"].(map[string]any)["settings"].(map[string]any)
	if s["baseURL"] != f.proxyOrigin(t)+"/v1" || s["apiKey"] != nil {
		t.Errorf("gateway settings = %v", s)
	}
	o := doc["provider"].(map[string]any)["other"].(map[string]any)["options"].(map[string]any)
	if o["baseURL"] != "https://other.example.com" {
		t.Errorf("another provider changed: %v", o)
	}
}

func TestHandlers(t *testing.T) {
	f := setup(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/providers/gateway/signin", nil)
	req.SetPathValue("id", "gateway")
	HandleSignInStart(rec, req)
	var started struct{ URL, RedirectURI string }
	_ = json.Unmarshal(rec.Body.Bytes(), &started)
	if rec.Code != http.StatusOK || !strings.HasPrefix(started.URL, f.is.srv.URL+"/authorize?") || started.RedirectURI != redirect {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	u, _ := url.Parse(started.URL)
	f.is.mu.Lock()
	f.is.nonce = u.Query().Get("nonce")
	f.is.mu.Unlock()

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/providers/gateway/signin/complete",
		strings.NewReader(`{"address":"`+redirect+`?code=the-code&state=`+u.Query().Get("state")+`"}`))
	req.SetPathValue("id", "gateway")
	HandleSignInComplete(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"account":"alex@example.com"`) {
		t.Errorf("complete: %d %s", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/providers/nobody/signin", nil)
	req.SetPathValue("id", "nobody")
	HandleSignInStart(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("unknown provider: %d", rec.Code)
	}
}
