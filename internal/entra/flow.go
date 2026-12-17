// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package entra

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/opencodev2"
)

// credentialLabel names the credential in opencode's store.
const credentialLabel = "Microsoft sign-in by Knowledge Worker Agent"

// Stand-ins for opencode 2.x's API, which tests replace.
var (
	integrationOf = opencodev2.ConnectorIntegration
	setCredential = opencodev2.SetCredential
	signedIn      = opencodev2.ConnectorSignedIn
)

// Pending is a sign-in waiting for the address the browser lands on.
type Pending struct {
	server   string
	app      App
	target   Target
	state    string
	verifier string
	// URL is the Microsoft sign-in page to open.
	URL string
}

// Begin starts a sign-in to the connector called server.
func Begin(server string, app App, target Target) *Pending {
	p := &Pending{server: server, app: app, target: target, state: randomString(), verifier: randomString()}
	p.URL = authorizeURL(app, target.Scopes, p.state, p.verifier)
	return p
}

// AddressError is a pasted address that isn't the one this sign-in waits for;
// the sign-in goes on.
type AddressError struct{ msg string }

func (e AddressError) Error() string { return e.msg }

// Complete redeems the code in the address the user pasted, keeps the sign-in,
// and hands the access token to opencode. Then every other connector that signs
// in with the same app gets a token of its own from the same sign-in: those of
// the app's earlier sign-in, and the turned-on ones Peers lists. One that
// Microsoft refuses keeps the reason, and the others are signed in. The same
// sign-in page can be opened again after a refusal, so the sign-in stays
// usable. When only the handoff fails, the sign-in is kept and returned with
// the error.
func (p *Pending) Complete(ctx context.Context, pasted string) (*SignIn, error) {
	code, err := p.codeIn(pasted)
	if err != nil {
		return nil, err
	}
	key, err := serverKey(p.server)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	t, err := exchange(ctx, p.app, code, p.verifier, p.target.Scopes)
	if err != nil {
		return nil, err
	}
	if t.RefreshToken == "" {
		return nil, errors.New("Microsoft sign-in gave no refresh token: the app registration needs the offline_access permission")
	}
	s := &SignIn{
		ClientID:     p.app.ClientID,
		Tenant:       p.app.Tenant,
		Account:      accountOf(t.AccessToken),
		RefreshToken: t.RefreshToken,
		Connectors: map[string]*Connector{key: {
			ServerURL:   p.target.ServerURL,
			Scopes:      p.target.Scopes,
			AccessToken: t.AccessToken,
			ExpiresAt:   t.expiresAt(now),
		}},
	}
	appMu.Lock()
	storeMu.Lock()
	before, _ := loadLocked(p.app)
	err = saveLocked(s)
	storeMu.Unlock()
	if err != nil {
		appMu.Unlock()
		return nil, err
	}
	log.Printf("[entra] %s: signed in as %s", key, s.Account)
	handErr := hand(ctx, key, s.ClientID, *s.Connectors[key])
	appMu.Unlock()
	tokenChanged(key)

	others := map[string]Target{}
	if before != nil {
		for name, c := range before.Connectors {
			others[name] = Target{ServerURL: c.ServerURL, Scopes: c.Scopes}
		}
	}
	if Peers != nil {
		for _, peer := range Peers(ctx, p.app) {
			if k, err := serverKey(peer.Server); err == nil {
				others[k] = peer.Target
			}
		}
	}
	delete(others, key)
	for name, target := range others {
		if err := join(ctx, p.app, name, target); err != nil {
			log.Printf("[entra] %s: %v", name, err)
		}
	}
	if handErr != nil {
		return s, fmt.Errorf("signed in to Microsoft, but opencode didn't take the token: %w", handErr)
	}
	return s, nil
}

// Peer is a connector that signs in with an app, and what to ask Microsoft for.
type Peer struct {
	Server string
	Target Target
}

// Peers lists the turned-on connectors that sign in with app, for a sign-in to
// cover them all. The connector settings provide it; nil lists none.
var Peers func(ctx context.Context, app App) []Peer

// ErrNotSignedIn is Join's answer when the app has no sign-in to share.
var ErrNotSignedIn = errors.New("not signed in to Microsoft with this app")

// Join gives a connector a token from its app's sign-in, without signing in
// again, such as when it's turned on. It answers ErrNotSignedIn when the app has
// no usable sign-in.
func Join(ctx context.Context, server string, app App, target Target) error {
	key, err := serverKey(server)
	if err != nil {
		return err
	}
	return join(ctx, app, key, target)
}

// Leave takes a connector out of its sign-in, such as when it's turned off, so
// it isn't renewed for nothing. The sign-in stays for the app's other
// connectors, and for this one when it's turned on again. It reports whether
// the connector was in a sign-in, so the caller can remove opencode's copy of
// its token, which signing out of the others won't reach.
func Leave(server string) bool {
	appMu.Lock()
	defer appMu.Unlock()
	storeMu.Lock()
	defer storeMu.Unlock()
	s, _, key := findLocked(server)
	if s == nil {
		return false
	}
	delete(s.Connectors, key)
	if err := saveLocked(s); err != nil {
		log.Printf("[entra] %s: leave the sign-in: %v", key, err)
	}
	return true
}

// appMu lets one change to sign-ins talk to Microsoft at a time, so each keeps
// the newest refresh token. storeMu guards only the files, so reading a
// sign-in's state never waits for Microsoft.
var appMu sync.Mutex

func join(ctx context.Context, app App, key string, target Target) error {
	appMu.Lock()
	storeMu.Lock()
	s, err := loadLocked(app)
	storeMu.Unlock()
	if err != nil || s == nil || s.Failed != "" {
		appMu.Unlock()
		if err != nil {
			return err
		}
		return ErrNotSignedIn
	}
	now := time.Now()
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	err = renew(cctx, s, key, target, now, true)
	cancel()
	storeMu.Lock()
	serr := saveLocked(s)
	storeMu.Unlock()
	if serr != nil || err != nil {
		appMu.Unlock()
		if serr != nil {
			return serr
		}
		return err
	}
	// Under appMu, so a sign-out waits until opencode has the token, and then
	// removes it.
	herr := hand(ctx, key, s.ClientID, *s.Connectors[key])
	appMu.Unlock()
	if herr != nil {
		return fmt.Errorf("opencode didn't take the token: %w", herr)
	}
	log.Printf("[entra] %s: signed in with the sign-in of %s", key, s.Account)
	tokenChanged(key)
	return nil
}

// renew gets the connector key a new access token with s's refresh token, and
// keeps the newest refresh token. A refusal for this connector's API alone is
// kept as the connector's; a refused refresh token, as the whole sign-in's,
// unless the connector is only joining: the sign-in works for the others, so
// the refusal is this API's, such as a policy that covers it alone. When
// Microsoft doesn't answer, such as when it's busy, a connector that has a
// token keeps it, and one that hasn't says so; both are tried again at the
// next tick.
func renew(ctx context.Context, s *SignIn, key string, target Target, now time.Time, joining bool) error {
	c := s.Connectors[key]
	if c == nil {
		c = &Connector{}
		s.Connectors[key] = c
	}
	c.ServerURL, c.Scopes = target.ServerURL, target.Scopes
	t, err := refresh(ctx, s.app(), s.RefreshToken, target.Scopes)
	if err != nil {
		var e *Error
		refused := errors.As(err, &e) && (e.Expired || e.NotGranted())
		switch {
		case refused && e.Expired && !joining:
			s.Failed = e.Error()
		case refused:
			c.Failed, c.FailedAt, c.Unanswered = err.Error(), now, false
		case c.AccessToken == "" || c.Failed != "":
			c.Failed, c.FailedAt, c.Unanswered = err.Error(), now, true
		}
		return err
	}
	if t.RefreshToken != "" {
		s.RefreshToken = t.RefreshToken
	}
	c.AccessToken, c.ExpiresAt = t.AccessToken, t.expiresAt(now)
	c.Failed, c.FailedAt, c.Unanswered = "", time.Time{}, false
	return nil
}

// codeIn checks that pasted is where this sign-in sends the browser back to,
// and returns its code, or Microsoft's refusal.
func (p *Pending) codeIn(pasted string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(pasted))
	if err != nil || u.Scheme != "http" || !strings.EqualFold(u.Hostname(), "localhost") || u.Port() != "" ||
		(u.Path != "" && u.Path != "/") {
		return "", AddressError{"That isn't the address this sign-in sends you back to. It starts with http://localhost/?code=."}
	}
	q := u.Query()
	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(p.state)) != 1 {
		return "", AddressError{"That address belongs to another sign-in. Open the sign-in page again from here, and paste the address you land on."}
	}
	if e := q.Get("error"); e != "" {
		return "", newError(e, q.Get("error_description"), nil, 0)
	}
	code := q.Get("code")
	if code == "" {
		return "", AddressError{"That address is missing the authorization code. Copy the whole address, including everything after the question mark."}
	}
	return code, nil
}

// hand stores a connector's access token as its credential in opencode 2.x,
// which reconnects the connector with it.
func hand(ctx context.Context, server, clientID string, c Connector) error {
	integration, err := integrationOf(ctx, server)
	if err != nil {
		return err
	}
	return setCredential(ctx, integration, credentialLabel, map[string]any{
		"type":     "oauth",
		"methodID": integration,
		"access":   c.AccessToken,
		"refresh":  "",
		"expires":  c.ExpiresAt.UnixMilli(),
		"metadata": map[string]any{
			"serverUrl": c.ServerURL,
			"tokenType": "Bearer",
			"scope":     strings.Join(c.Scopes, " "),
			"client":    map[string]any{"client_id": clientID},
		},
	})
}
