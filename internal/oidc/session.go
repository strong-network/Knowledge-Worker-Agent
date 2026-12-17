// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package oidc

import (
	"context"
	"errors"
	"log"
	"net/url"
	"sync"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/opencodeauth"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/providers"
)

const (
	// refreshBefore is how long before the bearer expires the refresher
	// renews it; renewWithin how close to expiry a request renews it first.
	refreshBefore = 10 * time.Minute
	renewWithin   = time.Minute
	tick          = time.Minute
	// nudgeEvery limits the renewals a provider's 401 asks for.
	nudgeEvery = time.Minute
)

// entry is one oidc provider as Apply last found it.
type entry struct {
	cfg Config
	// problem says why the provider can't be signed in to or used.
	problem string
	proxy   *proxy
}

var (
	mu       sync.Mutex
	entries  = map[string]*entry{}
	pendings = map[string]*pending{}
	locks    = map[string]*sync.Mutex{}
	nudged   = map[string]time.Time{}

	// setKey hands opencode the key it sends a proxy. A var for tests.
	setKey = opencodeauth.SetAPIKey
)

// OnChange runs after a provider is signed in to, before the sign-in request
// is answered, or in the background after its sign-in fails.
var OnChange func(provider string, signedIn bool)

func changed(provider string, signedIn bool) {
	if OnChange != nil {
		go OnChange(provider, signedIn)
	}
}

func entryFor(provider string) *entry {
	mu.Lock()
	defer mu.Unlock()
	return entries[provider]
}

// lockFor serializes one provider's record: its renewals, sign-in and
// sign-out. The sign-in service refuses a refresh token once it's been used.
func lockFor(provider string) *sync.Mutex {
	mu.Lock()
	defer mu.Unlock()
	l := locks[provider]
	if l == nil {
		l = &sync.Mutex{}
		locks[provider] = l
	}
	return l
}

// Apply reads which providers ask for an OpenID Connect sign-in, starts a
// proxy for each new one, stops those no longer declared, and hands opencode
// the key for each new proxy. Run at startup and after the central
// configuration is refreshed, before opencode lists models. It reports
// whether any provider's address changed, which opencode reads only from a
// configuration it rereads.
func Apply() bool {
	list := providers.OIDCProviders()
	mu.Lock()
	next := map[string]*entry{}
	var started []*entry
	moved := false
	for _, p := range list {
		cfg, err := configOf(p)
		e := &entry{cfg: cfg}
		old := entries[p.ID]
		switch {
		case err != nil:
			e.problem = err.Error()
			log.Printf("[oidc] %s: can't be signed in to: %v", p.ID, err)
		case old != nil && old.proxy != nil && old.proxy.upstream.String() == cfg.Upstream.String() && old.proxy.basePath == cfg.BasePath:
			e.proxy, old.proxy = old.proxy, nil
		default:
			key, err := proxyKey(p.ID)
			if err == nil {
				e.proxy, err = startProxy(p.ID, cfg, key)
			}
			if err != nil {
				e.problem = "Knowledge Worker Agent couldn't start its proxy for this provider: " + err.Error()
				log.Printf("[oidc] %s: %s", p.ID, e.problem)
				break
			}
			started = append(started, e)
			moved = true
		}
		next[p.ID] = e
	}
	for _, old := range entries {
		if old.proxy != nil {
			old.proxy.close()
			moved = true
		}
	}
	entries = next
	mu.Unlock()

	for _, e := range started {
		if err := setKey(e.cfg.Provider, e.proxy.key); err != nil {
			log.Printf("[oidc] %s: couldn't give opencode the proxy's key: %v", e.cfg.Provider, err)
			mu.Lock()
			e.problem = "Knowledge Worker Agent couldn't give opencode its key for this provider. Restart the workspace."
			mu.Unlock()
			continue
		}
		log.Printf("[oidc] %s: requests go through %s to %s", e.cfg.Provider, e.proxy.origin, e.cfg.Upstream)
	}
	return moved
}

// Rewrite points every oidc provider in the configuration opencode reads at
// its proxy, keeping the path of its address. Any key the block gives goes, so
// opencode sends the one it was handed for the proxy.
func Rewrite(doc map[string]any) {
	mu.Lock()
	defer mu.Unlock()
	for id, e := range entries {
		if e.proxy == nil {
			continue
		}
		addr := e.proxy.origin + e.cfg.BasePath
		for _, schema := range []struct{ block, settings string }{{"providers", "settings"}, {"provider", "options"}} {
			blocks, _ := doc[schema.block].(map[string]any)
			b, ok := blocks[id].(map[string]any)
			if !ok {
				continue
			}
			s, _ := b[schema.settings].(map[string]any)
			if s == nil {
				s = map[string]any{}
				b[schema.settings] = s
			}
			s["baseURL"] = addr
			delete(s, "apiKey")
		}
	}
}

// Status reports a provider's sign-in to the registry.
func Status(provider string) providers.OIDCStatus {
	e := entryFor(provider)
	if e == nil {
		return providers.OIDCStatus{}
	}
	if e.problem != "" {
		return providers.OIDCStatus{Problem: e.problem}
	}
	rec, err := loadRecord(provider)
	if err != nil || rec == nil || !rec.matches(e.cfg) {
		return providers.OIDCStatus{}
	}
	st := &providers.SignInState{Account: rec.Account, ExpiresAt: rec.ExpiresAt.UTC().Format(time.RFC3339)}
	if !rec.RefreshedAt.IsZero() {
		st.RefreshedAt = rec.RefreshedAt.UTC().Format(time.RFC3339)
	}
	switch {
	case rec.Failed != "":
		st.Error = rec.Failed
	case rec.RefreshToken == "" && time.Now().After(rec.ExpiresAt):
		st.Error = "Your sign-in has expired. Sign in again."
	}
	return providers.OIDCStatus{SignedIn: st.Error == "", State: st}
}

// signInError is why a request can't carry a token. Its text is shown in the
// chat, so it says what to do.
type signInError struct{ msg string }

func (e signInError) Error() string { return e.msg }

func signInNeeded(cfg Config, expired bool) error {
	if expired {
		return signInError{"Your sign-in to " + cfg.Label + " has expired. Sign in again in Accounts & connections."}
	}
	return signInError{"Sign in to " + cfg.Label + " in Accounts & connections."}
}

// token returns the token to send a provider, renewed first when it's about
// to expire.
func token(ctx context.Context, provider string) (string, error) {
	e := entryFor(provider)
	if e == nil || e.problem != "" {
		return "", signInError{"This provider can't be used: open Accounts & connections."}
	}
	l := lockFor(provider)
	l.Lock()
	defer l.Unlock()
	rec, err := loadRecord(provider)
	if err != nil {
		return "", err
	}
	if rec == nil || !rec.matches(e.cfg) {
		return "", signInNeeded(e.cfg, false)
	}
	if rec.Failed != "" {
		return "", signInNeeded(e.cfg, true)
	}
	if time.Until(rec.ExpiresAt) < renewWithin {
		if err := refreshLocked(ctx, e.cfg, rec); err != nil && (rec.Failed != "" || !time.Now().Before(rec.ExpiresAt)) {
			log.Printf("[oidc] %s: renew: %v", provider, err)
			return "", signInNeeded(e.cfg, true)
		}
	}
	return rec.Bearer, nil
}

// refreshLocked renews rec's bearer with its refresh token and saves it, the
// new refresh token first among everything. A refusal that only signing in
// again fixes marks the record failed.
func refreshLocked(ctx context.Context, cfg Config, rec *Record) error {
	if rec.RefreshToken == "" {
		return errors.New("the sign-in has no refresh token")
	}
	meta, err := discover(ctx, cfg.Issuer)
	if err != nil {
		return err
	}
	t, err := post(ctx, meta.TokenEndpoint, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {rec.RefreshToken},
		"client_id":     {cfg.ClientID},
	}, true)
	if err != nil {
		var oe *Error
		if errors.As(err, &oe) && oe.Expired() {
			return failLocked(rec, oe.Error(), err)
		}
		return err
	}
	if t.RefreshToken != "" {
		rec.RefreshToken = t.RefreshToken
	}
	now := time.Now()
	s, err := bearerOf(cfg, t, meta.Issuer, "", now)
	if err != nil {
		return failLocked(rec, err.Error()+". Sign in again.", err)
	}
	rec.Bearer, rec.ExpiresAt, rec.RefreshedAt = s.bearer, s.expiresAt, now
	if s.account != "" {
		rec.Account = s.account
	}
	if err := saveRecord(rec); err != nil {
		return err
	}
	log.Printf("[oidc] %s: renewed, valid until %s", rec.Provider, rec.ExpiresAt.Format(time.RFC3339))
	return nil
}

func failLocked(rec *Record, why string, cause error) error {
	rec.Failed = why
	if err := saveRecord(rec); err != nil {
		return err
	}
	log.Printf("[oidc] %s: the sign-in can't be renewed: %v", rec.Provider, cause)
	changed(rec.Provider, false)
	return cause
}

var startOnce sync.Once

// StartRefresher keeps every sign-in renewed while the server runs.
func StartRefresher() {
	startOnce.Do(func() {
		go func() {
			for {
				refreshDue(time.Now())
				time.Sleep(tick)
			}
		}()
	})
}

// refreshDue renews each sign-in whose bearer expires within refreshBefore.
func refreshDue(now time.Time) {
	mu.Lock()
	var due []*entry
	for _, e := range entries {
		if e.problem == "" {
			due = append(due, e)
		}
	}
	mu.Unlock()
	for _, e := range due {
		renew(e.cfg, func(rec *Record) bool { return rec.ExpiresAt.Sub(now) < refreshBefore })
	}
}

// renew refreshes a provider's sign-in when it has one that can be renewed
// and due says so.
func renew(cfg Config, due func(*Record) bool) {
	l := lockFor(cfg.Provider)
	l.Lock()
	defer l.Unlock()
	rec, err := loadRecord(cfg.Provider)
	if err != nil || rec == nil || !rec.matches(cfg) || rec.Failed != "" || rec.RefreshToken == "" || !due(rec) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := refreshLocked(ctx, cfg, rec); err != nil {
		log.Printf("[oidc] %s: renew: %v", cfg.Provider, err)
	}
}

// nudge renews a provider's sign-in now, after the provider refused its token,
// at most once every nudgeEvery.
func nudge(provider string) {
	mu.Lock()
	e := entries[provider]
	last := nudged[provider]
	if e == nil || e.problem != "" || time.Since(last) < nudgeEvery {
		mu.Unlock()
		return
	}
	nudged[provider] = time.Now()
	mu.Unlock()
	go renew(e.cfg, func(*Record) bool { return true })
}

// SignOut revokes a provider's refresh token, when the sign-in service offers
// that, and forgets the sign-in, so the proxy stops sending its token at once.
// A token already issued stays valid where it's checked until it expires.
func SignOut(provider string) error {
	l := lockFor(provider)
	l.Lock()
	defer l.Unlock()
	rec, err := loadRecord(provider)
	if err == nil && rec != nil && rec.RefreshToken != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		if meta, err := discover(ctx, rec.Issuer); err != nil {
			log.Printf("[oidc] %s: sign-out: %v", provider, err)
		} else if meta.RevocationEndpoint != "" {
			_, err := post(ctx, meta.RevocationEndpoint, url.Values{
				"token":           {rec.RefreshToken},
				"token_type_hint": {"refresh_token"},
				"client_id":       {rec.ClientID},
			}, false)
			if err != nil {
				log.Printf("[oidc] %s: sign-out: revoke: %v", provider, err)
			}
		}
		cancel()
	}
	if err := removeRecord(provider); err != nil {
		return err
	}
	log.Printf("[oidc] %s: signed out", provider)
	return nil
}
