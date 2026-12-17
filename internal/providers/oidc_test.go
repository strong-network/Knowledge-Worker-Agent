// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package providers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/config"
)

const oidcPlatform = `{"providers":{"gateway":{"canonical":"anthropic","settings":{"baseURL":"https://gateway.example.com/v1"},
	"headers":{"x-route":"team"}}},"provider":{"mistral":{"options":{"baseURL":"https://api.example.com/v1"},"whitelist":["small","large"],"blacklist":["large"]}}}`

const oidcMeta = `{"providers":[
	{"id":"gateway","auth":{"type":"oidc","label":"Gateway","issuer":"https://login.example.com","clientId":"kwa",
		"redirectUri":"http://localhost:8400/callback","scopes":["openid","offline_access"],"bearer":"id_token"}},
	{"id":"mistral","auth":{"type":"user-key"}},
	{"id":"future","auth":{"type":"passkey"}}
]}`

// withOIDC scripts the sign-in's status and sign-out.
func withOIDC(t *testing.T, status map[string]OIDCStatus) *[]string {
	t.Helper()
	var signedOut []string
	prevStatus, prevSignOut := oidcStatusFn, oidcSignOutFn
	SetOIDC(func(id string) OIDCStatus { return status[id] }, func(id string) error {
		signedOut = append(signedOut, id)
		return nil
	})
	t.Cleanup(func() { oidcStatusFn, oidcSignOutFn = prevStatus, prevSignOut })
	return &signedOut
}

func byID(t *testing.T, reg Registry, id string) Provider {
	t.Helper()
	for _, p := range reg.Providers {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no provider %q in %+v", id, reg.Providers)
	return Provider{}
}

func TestOIDCProviderStates(t *testing.T) {
	t.Setenv(config.EnvCentralConfig, "1")
	withBuiltins(t)
	withCredentials(t)
	centralDir(t, oidcPlatform, oidcMeta)

	cases := map[string]struct {
		status        OIDCStatus
		authenticated bool
		reason, note  string
		canSignOut    bool
	}{
		"never signed in": {OIDCStatus{}, false, ReasonNotSignedIn, "", false},
		"signed in": {OIDCStatus{SignedIn: true, State: &SignInState{Account: "alex@example.com"}},
			true, "", "", true},
		"expired": {OIDCStatus{State: &SignInState{Account: "alex@example.com", Error: "Your sign-in has expired."}},
			false, ReasonSignInExpired, "Your sign-in has expired.", true},
		"invalid block": {OIDCStatus{Problem: "the issuer must be https"}, false, ReasonConfigInvalid, "the issuer must be https", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			withOIDC(t, map[string]OIDCStatus{"gateway": c.status})
			p := byID(t, Resolve(), "gateway")
			if p.AuthType != AuthOIDC || p.Authenticated != c.authenticated || p.Reason != c.reason || p.AuthNote != c.note {
				t.Errorf("got type=%s authenticated=%v reason=%q note=%q", p.AuthType, p.Authenticated, p.Reason, p.AuthNote)
			}
			if p.CanSignOut != c.canSignOut {
				t.Errorf("canSignOut = %v, want %v", p.CanSignOut, c.canSignOut)
			}
			if p.Label != "Gateway" {
				t.Errorf("label = %q", p.Label)
			}
		})
	}
}

func TestUnknownAuthTypeNeedsANewerVersion(t *testing.T) {
	t.Setenv(config.EnvCentralConfig, "1")
	withBuiltins(t)
	withCredentials(t, "future")
	centralDir(t, `{"provider":{"future":{}}}`, oidcMeta)

	p := byID(t, Resolve(), "future")
	if p.AuthType != AuthUnsupported || p.Authenticated || p.Reason != ReasonUnsupportedAuth || !strings.Contains(p.AuthNote, "newer version") {
		t.Errorf("got %+v", p)
	}
	if msg := guardUserKey(p); msg == "" {
		t.Error("an unsupported provider accepted a key")
	}
}

func TestOIDCProviderRefusesKeysAndSignsOutThroughTheSignIn(t *testing.T) {
	t.Setenv(config.EnvCentralConfig, "1")
	withBuiltins(t)
	withCredentials(t)
	centralDir(t, oidcPlatform, oidcMeta)
	signedOut := withOIDC(t, map[string]OIDCStatus{"gateway": {SignedIn: true, State: &SignInState{}}})

	p := byID(t, Resolve(), "gateway")
	if msg := guardUserKey(p); msg == "" {
		t.Error("an oidc provider accepted a pasted key, which would replace its token")
	}
	req := httptest.NewRequest(http.MethodPost, "/api/providers/gateway/signout", nil)
	req.SetPathValue("id", "gateway")
	rec := httptest.NewRecorder()
	HandleSignOut(rec, req)
	if rec.Code != http.StatusOK || len(*signedOut) != 1 || (*signedOut)[0] != "gateway" {
		t.Errorf("sign-out: %d %s, signed out %v", rec.Code, rec.Body, *signedOut)
	}
}

func TestOIDCProvidersListsOnlyDeclaredOIDCProviders(t *testing.T) {
	withBuiltins(t, "copilot")
	centralDir(t, oidcPlatform, strings.Replace(oidcMeta, `{"id":"mistral","auth":{"type":"user-key"}},`,
		`{"id":"mistral","auth":{"type":"user-key"}},{"id":"copilot","auth":{"type":"oidc"}},{"id":"gone","auth":{"type":"oidc"}},`, 1))

	got := OIDCProviders()
	if len(got) != 1 {
		t.Fatalf("got %+v, want only gateway: not a built-in, not undeclared, not another type", got)
	}
	g := got[0]
	if g.ID != "gateway" || g.Label != "Gateway" || g.BaseURL != "https://gateway.example.com/v1" {
		t.Errorf("got %+v", g)
	}
	s := g.Settings
	if s.Issuer != "https://login.example.com" || s.ClientID != "kwa" || s.RedirectURI != "http://localhost:8400/callback" ||
		s.Bearer != "id_token" || strings.Join(s.Scopes, " ") != "openid offline_access" {
		t.Errorf("settings = %+v", s)
	}
}

func TestRequestConfigReadsBothSchemas(t *testing.T) {
	centralDir(t, oidcPlatform, "")
	base, headers := RequestConfig("gateway")
	if base != "https://gateway.example.com/v1" || headers["x-route"] != "team" {
		t.Errorf("2.x block: %q %v", base, headers)
	}
	if base, _ := RequestConfig("mistral"); base != "https://api.example.com/v1" {
		t.Errorf("1.x block: %q", base)
	}
}

func TestModelFilterAppliesTheWhitelistAndBlacklist(t *testing.T) {
	centralDir(t, oidcPlatform, "")
	keep := ModelFilter("mistral")
	if keep == nil {
		t.Fatal("no filter for a provider with a whitelist")
	}
	for model, want := range map[string]bool{"mistral/small": true, "mistral/large": false, "mistral/tiny": false} {
		if keep(model) != want {
			t.Errorf("%s: kept = %v, want %v", model, !want, want)
		}
	}
	if ModelFilter("gateway") != nil || ModelFilter("missing") != nil {
		t.Error("a filter for a provider that limits nothing")
	}
}
