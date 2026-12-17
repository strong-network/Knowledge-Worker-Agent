// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package providers

import (
	"path/filepath"
	"strings"
)

// OpenID Connect providers. An artifact with kwa.auth.type "oidc" is signed in
// to by Knowledge Worker Agent itself (internal/oidc). This file is the
// registry's side of it: which providers ask for that, and their state, which
// the sign-in reports through SetOIDC so this package doesn't import it.

// OIDCSettings is the sign-in an artifact declares, as written; the sign-in
// validates it.
type OIDCSettings struct {
	Issuer      string
	ClientID    string
	RedirectURI string
	Scopes      []string
	// Bearer names the token sent to the provider: "access_token" or "id_token".
	Bearer string
}

// OIDCProvider is a declared provider whose artifact asks for an OpenID
// Connect sign-in.
type OIDCProvider struct {
	ID       string
	Label    string
	Settings OIDCSettings
	// BaseURL is the address the provider's block gives, as written.
	BaseURL string
}

// OIDCProviders returns every declared oidc provider, in assignment order. A
// provider with a built-in's id is that built-in, so it isn't one.
func OIDCProviders() []OIDCProvider {
	dir := configDirFn()
	if dir == "" {
		return nil
	}
	blocks, err := readProviderBlocks(filepath.Join(dir, "opencode.json"))
	if err != nil {
		return nil
	}
	var out []OIDCProvider
	for _, m := range readProviderMeta(filepath.Join(dir, "provider-meta.json")) {
		b, declared := blocks[m.ID]
		if !declared || AuthType(strings.TrimSpace(m.Auth.Type)) != AuthOIDC {
			continue
		}
		if _, builtin := builtinByID(m.ID); builtin {
			continue
		}
		label := strings.TrimSpace(m.Auth.Label)
		if label == "" {
			label = m.ID
		}
		out = append(out, OIDCProvider{
			ID:    m.ID,
			Label: label,
			Settings: OIDCSettings{
				Issuer:      strings.TrimSpace(m.Auth.Issuer),
				ClientID:    strings.TrimSpace(m.Auth.ClientID),
				RedirectURI: strings.TrimSpace(m.Auth.RedirectURI),
				Scopes:      m.Auth.Scopes,
				Bearer:      strings.TrimSpace(m.Auth.Bearer),
			},
			BaseURL: strings.TrimSpace(b.baseURL()),
		})
	}
	return out
}

// SignInState is an oidc provider's sign-in, as Accounts and Diagnostics show
// it. Never a token.
type SignInState struct {
	Account string `json:"account,omitempty"`
	// ExpiresAt is when the token in use expires, RFC 3339.
	ExpiresAt string `json:"expiresAt,omitempty"`
	// RefreshedAt is when the token was last renewed, RFC 3339.
	RefreshedAt string `json:"refreshedAt,omitempty"`
	// Error says why the user has to sign in again.
	Error string `json:"error,omitempty"`
}

// OIDCStatus is what the sign-in reports about one provider.
type OIDCStatus struct {
	SignedIn bool
	// Problem says why the provider can't be signed in to at all.
	Problem string
	// State is nil when there is no sign-in.
	State *SignInState
}

var (
	oidcStatusFn  func(providerID string) OIDCStatus
	oidcSignOutFn func(providerID string) error
)

// SetOIDC installs the sign-in's status and sign-out. Called once at startup.
func SetOIDC(status func(providerID string) OIDCStatus, signOut func(providerID string) error) {
	oidcStatusFn, oidcSignOutFn = status, signOut
}

// withOIDCState stamps an oidc provider's sign-in onto its record.
func withOIDCState(p Provider) Provider {
	p.AuthType = AuthOIDC
	var st OIDCStatus
	if oidcStatusFn != nil {
		st = oidcStatusFn(p.ID)
	}
	p.SignIn = st.State
	p.Authenticated = st.SignedIn
	switch {
	case st.SignedIn:
	case st.Problem != "":
		p.Reason, p.AuthNote = ReasonConfigInvalid, st.Problem
	case st.State != nil && st.State.Error != "":
		p.Reason, p.AuthNote = ReasonSignInExpired, st.State.Error
	default:
		p.Reason = ReasonNotSignedIn
	}
	return p
}

// ModelFilter returns which of a provider's models its artifact lets the
// workspace offer, by its opencode 1.x "whitelist" and "blacklist", or nil when
// it limits none. opencode 2.x drops both when it converts the block, so KWA
// applies them itself.
func ModelFilter(providerID string) func(model string) bool {
	b := configuredBlock(providerID)
	if b.raw == nil || b.v2 {
		return nil
	}
	list := func(key string) map[string]bool {
		items, _ := b.raw[key].([]any)
		if len(items) == 0 {
			return nil
		}
		set := map[string]bool{}
		for _, it := range items {
			if s, ok := it.(string); ok {
				set[s] = true
			}
		}
		return set
	}
	allow, deny := list("whitelist"), list("blacklist")
	if allow == nil && deny == nil {
		return nil
	}
	return func(model string) bool {
		id := strings.TrimPrefix(model, providerID+"/")
		if allow != nil && !allow[id] {
			return false
		}
		return !deny[id]
	}
}
