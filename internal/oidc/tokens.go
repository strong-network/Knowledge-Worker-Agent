// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package oidc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func randomString() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func challengeOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// tokens is the token endpoint's answer.
type tokens struct {
	AccessToken  string  `json:"access_token"`
	IDToken      string  `json:"id_token"`
	RefreshToken string  `json:"refresh_token"`
	ExpiresIn    seconds `json:"expires_in"`
}

// seconds accepts a number, or a number in a string.
type seconds int64

func (s *seconds) UnmarshalJSON(b []byte) error {
	n, err := strconv.ParseInt(strings.Trim(string(b), `"`), 10, 64)
	*s = seconds(n)
	return err
}

// Error is a refusal from the sign-in service.
type Error struct {
	Code        string // the OAuth error, such as invalid_grant
	Description string
	Status      int
}

// Expired reports whether only signing in again helps.
func (e *Error) Expired() bool { return e.Code == "invalid_grant" }

func (e *Error) Error() string {
	switch e.Code {
	case "access_denied":
		return "The sign-in was cancelled or refused."
	case "invalid_grant":
		return "The sign-in has expired or was already used. Sign in again."
	case "invalid_scope":
		return "The sign-in service doesn't allow the scopes this provider asks for. Ask your administrator to check kwa.auth.scopes."
	case "invalid_client", "unauthorized_client":
		return "The sign-in service doesn't accept this provider's client. Ask your administrator to check kwa.auth.clientId."
	}
	d := e.Description
	if i := strings.IndexAny(d, "\r\n"); i >= 0 {
		d = d[:i]
	}
	if d == "" {
		d = e.Code
	}
	if d == "" {
		d = fmt.Sprintf("HTTP %d", e.Status)
	}
	return "The sign-in service refused: " + d
}

// post sends a form to the token or revocation endpoint and reads tokens from
// the answer, when want is set.
func post(ctx context.Context, endpoint string, form url.Values, want bool) (tokens, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return tokens{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return tokens{}, fmt.Errorf("could not reach the sign-in service: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return tokens{}, err
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error       string `json:"error"`
			Description string `json:"error_description"`
		}
		_ = json.Unmarshal(body, &e)
		return tokens{}, &Error{Code: e.Error, Description: strings.TrimSpace(e.Description), Status: resp.StatusCode}
	}
	if !want {
		return tokens{}, nil
	}
	var t tokens
	if err := json.Unmarshal(body, &t); err != nil || (t.AccessToken == "" && t.IDToken == "") {
		return tokens{}, fmt.Errorf("the sign-in service answered without a token")
	}
	return t, nil
}

// claims is a JWT's payload. It's read, not verified: the provider verifies
// the token it's sent, and KWA uses the claims only to check that a token is
// meant for this client, and to show the account.
type claims map[string]any

func parseJWT(tok string) (claims, error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("not a JWT")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil, fmt.Errorf("not a JWT: %w", err)
	}
	var c claims
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("not a JWT: %w", err)
	}
	return c, nil
}

func (c claims) str(key string) string {
	s, _ := c[key].(string)
	return s
}

func (c claims) audienceHas(id string) bool {
	switch a := c["aud"].(type) {
	case string:
		return a == id
	case []any:
		for _, v := range a {
			if s, _ := v.(string); s == id {
				return true
			}
		}
	}
	return false
}

func (c claims) expiry() time.Time {
	if n, ok := c["exp"].(float64); ok && n > 0 {
		return time.Unix(int64(n), 0)
	}
	return time.Time{}
}

func (c claims) account() string {
	for _, k := range []string{"email", "preferred_username", "upn", "sub"} {
		if s := c.str(k); s != "" {
			return s
		}
	}
	return ""
}

// checkIDToken checks that an ID token is the issuer's, for this client, and
// not expired; and at sign-in, that it answers this sign-in's nonce.
func checkIDToken(c claims, issuer, clientID, nonce string, now time.Time) error {
	if strings.TrimRight(c.str("iss"), "/") != issuer {
		return fmt.Errorf("the sign-in service's ID token names another issuer")
	}
	if !c.audienceHas(clientID) {
		return fmt.Errorf("the sign-in service's ID token is for another client")
	}
	if exp := c.expiry(); exp.IsZero() || !exp.After(now) {
		return fmt.Errorf("the sign-in service's ID token has already expired")
	}
	if nonce != "" && c.str("nonce") != nonce {
		return fmt.Errorf("the sign-in service's ID token belongs to another sign-in")
	}
	return nil
}

// signedIn is what a token answer gives this provider.
type signedIn struct {
	bearer    string
	expiresAt time.Time
	account   string
}

// bearerOf picks the token the provider is sent, checks the ID token when
// there is one, and works out when the bearer expires.
func bearerOf(cfg Config, t tokens, issuer, nonce string, now time.Time) (signedIn, error) {
	var out signedIn
	var id claims
	if t.IDToken != "" {
		c, err := parseJWT(t.IDToken)
		if err != nil {
			return out, fmt.Errorf("the sign-in service's ID token isn't readable: %w", err)
		}
		if err := checkIDToken(c, issuer, cfg.ClientID, nonce, now); err != nil {
			return out, err
		}
		id = c
		out.account = c.account()
	}
	if cfg.Bearer == bearerID {
		if id == nil {
			return out, fmt.Errorf("the sign-in service gave no ID token, which this provider needs")
		}
		out.bearer, out.expiresAt = t.IDToken, id.expiry()
		return out, nil
	}
	if t.AccessToken == "" {
		return out, fmt.Errorf("the sign-in service gave no access token")
	}
	out.bearer = t.AccessToken
	access, _ := parseJWT(t.AccessToken)
	switch {
	case t.ExpiresIn > 0:
		out.expiresAt = now.Add(time.Duration(t.ExpiresIn) * time.Second)
	case !access.expiry().IsZero():
		out.expiresAt = access.expiry()
	default:
		out.expiresAt = now.Add(time.Hour)
	}
	if out.account == "" {
		out.account = access.account()
	}
	return out, nil
}
