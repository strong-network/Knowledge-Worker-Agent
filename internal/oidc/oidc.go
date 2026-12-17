// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// Package oidc signs in to model providers whose artifact asks for OpenID
// Connect (kwa.auth.type "oidc"), which opencode can't do, and runs a proxy on
// this machine for each, which adds the sign-in's token to every request
// opencode sends the provider. opencode holds only a local key for the proxy:
// the tokens stay here, so a configuration that sent opencode's requests
// elsewhere would carry nothing of value.
//
// The sign-in is the authorization code flow with PKCE, for a public client.
// As for connectors, the browser lands on the client's redirect address, a page
// that doesn't load, and the user pastes that address back.
package oidc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/providers"
)

const (
	bearerAccess = "access_token"
	bearerID     = "id_token"
)

// Config is an oidc provider's sign-in and address, validated.
type Config struct {
	Provider    string
	Label       string
	Issuer      string
	ClientID    string
	RedirectURI *url.URL
	Scopes      []string
	Bearer      string
	// Upstream is the provider's origin, the proxy's only destination, and
	// BasePath the path of its address, which every request must be under.
	Upstream *url.URL
	BasePath string
}

var (
	clientIDRe = regexp.MustCompile(`^[\x21-\x7E]{1,256}$`)
	// A scope token, as RFC 6749 section 3.3 defines it.
	scopeRe = regexp.MustCompile(`^[\x21\x23-\x5B\x5D-\x7E]+$`)
)

// configOf validates what an artifact declares. The error says what to fix.
func configOf(p providers.OIDCProvider) (Config, error) {
	s := p.Settings
	c := Config{Provider: p.ID, Label: p.Label, ClientID: s.ClientID, Scopes: s.Scopes, Bearer: s.Bearer}

	iss, err := url.Parse(s.Issuer)
	if err != nil || !allowedURL(iss) || iss.User != nil || iss.RawQuery != "" || iss.Fragment != "" {
		return c, fmt.Errorf("kwa.auth.issuer must be an https:// address without a query")
	}
	c.Issuer = strings.TrimRight(s.Issuer, "/")

	if !clientIDRe.MatchString(s.ClientID) {
		return c, fmt.Errorf("kwa.auth.clientId is missing or isn't a client ID")
	}

	r, err := url.Parse(s.RedirectURI)
	if err != nil || r.Scheme != "http" || !isLoopback(r.Hostname()) || r.User != nil || r.RawQuery != "" || r.Fragment != "" {
		return c, fmt.Errorf("kwa.auth.redirectUri must be an http:// address on this machine, such as http://localhost:8400/callback")
	}
	c.RedirectURI = r

	if len(c.Scopes) == 0 {
		c.Scopes = []string{"openid", "offline_access"}
	}
	for _, sc := range c.Scopes {
		if !scopeRe.MatchString(sc) {
			return c, fmt.Errorf("kwa.auth.scopes: %q isn't a scope", sc)
		}
	}

	switch c.Bearer {
	case "":
		c.Bearer = bearerAccess
	case bearerAccess:
	case bearerID:
		if !slices.Contains(c.Scopes, "openid") {
			return c, fmt.Errorf("kwa.auth.bearer \"id_token\" needs the openid scope")
		}
	default:
		return c, fmt.Errorf("kwa.auth.bearer must be \"access_token\" or \"id_token\"")
	}

	if strings.Contains(p.BaseURL, "{") {
		return c, fmt.Errorf("the provider's baseURL must be written out: a sign-in is sent only to an address known when it's made")
	}
	u, err := url.Parse(p.BaseURL)
	if err != nil || !allowedURL(u) || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return c, fmt.Errorf("the provider's baseURL must be an https:// address")
	}
	c.Upstream = &url.URL{Scheme: u.Scheme, Host: u.Host}
	c.BasePath = strings.TrimRight(u.Path, "/")
	return c, nil
}

// allowedURL accepts https, and http only to this machine, for development
// against a fake.
func allowedURL(u *url.URL) bool {
	switch u.Scheme {
	case "https":
		return u.Host != ""
	case "http":
		return isLoopback(u.Hostname())
	}
	return false
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// httpClient talks to the sign-in service. A redirect is an answer, not a
// place to go: discovery and tokens come from the addresses configured.
var httpClient = &http.Client{
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// metadata is the part of the issuer's OpenID configuration used here.
type metadata struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	RevocationEndpoint    string `json:"revocation_endpoint"`
}

const discoveryTTL = time.Hour

var (
	discoveryMu    sync.Mutex
	discoveryCache = map[string]struct {
		m  metadata
		at time.Time
	}{}
)

// discover reads the issuer's OpenID configuration, which must name the
// issuer configured and give its endpoints in the issuer's scheme.
func discover(ctx context.Context, issuer string) (metadata, error) {
	discoveryMu.Lock()
	c, ok := discoveryCache[issuer]
	discoveryMu.Unlock()
	if ok && time.Since(c.at) < discoveryTTL {
		return c.m, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, issuer+"/.well-known/openid-configuration", nil)
	if err != nil {
		return metadata{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return metadata{}, fmt.Errorf("could not reach the sign-in service: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return metadata{}, fmt.Errorf("the sign-in service's configuration answered HTTP %d", resp.StatusCode)
	}
	var m metadata
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m); err != nil {
		return metadata{}, fmt.Errorf("the sign-in service's configuration isn't readable: %w", err)
	}
	if strings.TrimRight(m.Issuer, "/") != issuer {
		return metadata{}, fmt.Errorf("the sign-in service calls itself %q, not %q", m.Issuer, issuer)
	}
	iss, _ := url.Parse(issuer)
	for name, ep := range map[string]string{"authorization": m.AuthorizationEndpoint, "token": m.TokenEndpoint, "revocation": m.RevocationEndpoint} {
		if ep == "" && name == "revocation" {
			continue
		}
		u, err := url.Parse(ep)
		if err != nil || !allowedURL(u) || (iss.Scheme == "https" && u.Scheme != "https") {
			return metadata{}, fmt.Errorf("the sign-in service's %s endpoint isn't an https:// address", name)
		}
	}

	discoveryMu.Lock()
	discoveryCache[issuer] = struct {
		m  metadata
		at time.Time
	}{m, time.Now()}
	discoveryMu.Unlock()
	return m, nil
}
