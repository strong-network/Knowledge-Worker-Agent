// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package oidc

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// signInTimeout is how long a sign-in waits for its address; the sign-in
// service refuses a slower one anyway.
const signInTimeout = 10 * time.Minute

// pending is a sign-in waiting for the address the browser lands on.
type pending struct {
	cfg      Config
	meta     metadata
	state    string
	verifier string
	nonce    string
	url      string
	started  time.Time
}

// begin starts a sign-in to a provider, replacing any it was waiting for.
func begin(ctx context.Context, provider string) (*pending, error) {
	e := entryFor(provider)
	if e == nil {
		return nil, fmt.Errorf("%s doesn't sign in with OpenID Connect", provider)
	}
	if e.problem != "" {
		return nil, errors.New(e.problem)
	}
	meta, err := discover(ctx, e.cfg.Issuer)
	if err != nil {
		return nil, err
	}
	p := &pending{cfg: e.cfg, meta: meta, state: randomString(), verifier: randomString(), started: time.Now()}
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {e.cfg.ClientID},
		"redirect_uri":          {e.cfg.RedirectURI.String()},
		"scope":                 {strings.Join(e.cfg.Scopes, " ")},
		"state":                 {p.state},
		"code_challenge":        {challengeOf(p.verifier)},
		"code_challenge_method": {"S256"},
	}
	if slices.Contains(e.cfg.Scopes, "openid") {
		p.nonce = randomString()
		q.Set("nonce", p.nonce)
	}
	sep := "?"
	if strings.Contains(meta.AuthorizationEndpoint, "?") {
		sep = "&"
	}
	p.url = meta.AuthorizationEndpoint + sep + q.Encode()

	mu.Lock()
	pendings[provider] = p
	mu.Unlock()
	return p, nil
}

// addressError is a pasted address that isn't the one the sign-in waits for;
// the sign-in goes on.
type addressError struct{ msg string }

func (e addressError) Error() string { return e.msg }

// codeIn checks that pasted is where the sign-in sends the browser back to,
// and returns its code, or the sign-in service's refusal.
func (p *pending) codeIn(pasted string) (string, error) {
	want := p.cfg.RedirectURI
	u, err := url.Parse(strings.TrimSpace(pasted))
	if err != nil || u.Scheme != want.Scheme || !strings.EqualFold(u.Hostname(), want.Hostname()) ||
		u.Port() != want.Port() || pathOf(u) != pathOf(want) {
		return "", addressError{"That isn't the address this sign-in sends you back to. It starts with " + want.String() + "?code=."}
	}
	q := u.Query()
	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(p.state)) != 1 {
		return "", addressError{"That address belongs to another sign-in. Open the sign-in page again from here, and paste the address you land on."}
	}
	if e := q.Get("error"); e != "" {
		return "", &Error{Code: e, Description: q.Get("error_description")}
	}
	code := q.Get("code")
	if code == "" {
		return "", addressError{"That address is missing the code. Copy the whole address, including everything after the question mark."}
	}
	return code, nil
}

func pathOf(u *url.URL) string {
	if u.Path == "" {
		return "/"
	}
	return u.Path
}

// complete finishes a provider's sign-in with the address the user pasted.
// It returns the account signed in as.
func complete(ctx context.Context, provider, pasted string) (string, error) {
	mu.Lock()
	p := pendings[provider]
	if p != nil && time.Since(p.started) > signInTimeout {
		delete(pendings, provider)
		p = nil
	}
	mu.Unlock()
	if p == nil {
		return "", errors.New("This sign-in has ended. Start it again.")
	}
	code, err := p.codeIn(pasted)
	if err != nil {
		return "", err
	}
	t, err := post(ctx, p.meta.TokenEndpoint, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {p.cfg.RedirectURI.String()},
		"client_id":     {p.cfg.ClientID},
		"code_verifier": {p.verifier},
	}, true)
	if err != nil {
		return "", err
	}
	now := time.Now()
	s, err := bearerOf(p.cfg, t, p.meta.Issuer, p.nonce, now)
	if err != nil {
		return "", err
	}
	if t.RefreshToken == "" {
		log.Printf("[oidc] %s: the sign-in service gave no refresh token; the sign-in lasts until %s", provider, s.expiresAt.Format(time.RFC3339))
	}
	rec := &Record{
		Provider:     provider,
		Issuer:       p.cfg.Issuer,
		ClientID:     p.cfg.ClientID,
		Upstream:     p.cfg.Upstream.String(),
		Account:      s.account,
		RefreshToken: t.RefreshToken,
		Bearer:       s.bearer,
		ExpiresAt:    s.expiresAt,
		SignedInAt:   now,
	}
	l := lockFor(provider)
	l.Lock()
	err = saveRecord(rec)
	l.Unlock()
	if err != nil {
		return "", err
	}
	mu.Lock()
	if pendings[provider] == p {
		delete(pendings, provider)
	}
	mu.Unlock()
	log.Printf("[oidc] %s: signed in as %s, valid until %s", provider, rec.Account, rec.ExpiresAt.Format(time.RFC3339))
	// Before answering, so the provider's models are listed when the browser asks.
	if OnChange != nil {
		OnChange(provider, true)
	}
	return rec.Account, nil
}

func cancel(provider string) {
	mu.Lock()
	delete(pendings, provider)
	mu.Unlock()
}

// HandleSignInStart serves POST /api/providers/{id}/signin: the sign-in page
// to open, and the address the browser will land on.
func HandleSignInStart(w http.ResponseWriter, r *http.Request) {
	ctx, stop := context.WithTimeout(r.Context(), 20*time.Second)
	defer stop()
	p, err := begin(ctx, r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"url": p.url, "redirectUri": p.cfg.RedirectURI.String()})
}

// HandleSignInComplete serves POST /api/providers/{id}/signin/complete with
// {"address": "<where the browser landed>"}.
func HandleSignInComplete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Address string `json:"address"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
		return
	}
	ctx, stop := context.WithTimeout(r.Context(), time.Minute)
	defer stop()
	account, err := complete(ctx, r.PathValue("id"), body.Address)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "account": account})
}

// HandleSignInCancel serves POST /api/providers/{id}/signin/cancel.
func HandleSignInCancel(w http.ResponseWriter, r *http.Request) {
	cancel(r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
