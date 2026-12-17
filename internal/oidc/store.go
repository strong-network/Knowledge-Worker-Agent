// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package oidc

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/layout"
)

// Record is one provider's sign-in, which only Knowledge Worker Agent keeps.
type Record struct {
	Provider string `json:"provider"`
	// The sign-in service, client and destination the tokens are for. A
	// configuration that changes any of them needs a new sign-in: a token goes
	// only where it was meant to when the user signed in.
	Issuer   string `json:"issuer"`
	ClientID string `json:"clientId"`
	Upstream string `json:"upstream"`

	Account      string    `json:"account,omitempty"`
	RefreshToken string    `json:"refreshToken,omitempty"`
	Bearer       string    `json:"bearer"`
	ExpiresAt    time.Time `json:"expiresAt"`
	SignedInAt   time.Time `json:"signedInAt"`
	RefreshedAt  time.Time `json:"refreshedAt,omitempty"`
	// Failed says why the sign-in can't be renewed: the user signs in again.
	Failed string `json:"failed,omitempty"`
}

// matches reports whether the record is for cfg's sign-in and destination.
func (r *Record) matches(cfg Config) bool {
	return r.Issuer == cfg.Issuer && r.ClientID == cfg.ClientID && r.Upstream == cfg.Upstream.String()
}

var providerRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

func storeDir() string { return filepath.Join(layout.System(), "oidc") }

func storePath(provider, ext string) (string, error) {
	name := strings.ToLower(provider)
	if !providerRe.MatchString(name) || strings.Contains(name, "..") {
		return "", fmt.Errorf("provider id %q can't name a file", provider)
	}
	return filepath.Join(storeDir(), name+ext), nil
}

func loadRecord(provider string) (*Record, error) {
	p, err := storePath(provider, ".json")
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r Record
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("read %s: %w", p, err)
	}
	return &r, nil
}

func saveRecord(r *Record) error {
	p, err := storePath(r.Provider, ".json")
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return writePrivate(p, b)
}

func removeRecord(provider string) error {
	p, err := storePath(provider, ".json")
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// proxyKey returns the key opencode sends a provider's proxy, made the first
// time. It's kept, so opencode's stored copy stays right across restarts even
// if handing it over again fails.
func proxyKey(provider string) (string, error) {
	p, err := storePath(provider, ".key")
	if err != nil {
		return "", err
	}
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) >= 32 {
		return strings.TrimSpace(string(b)), nil
	}
	key := randomString()
	return key, writePrivate(p, []byte(key))
}

// writePrivate writes b to p, readable by the user alone, replacing the file
// in one step.
func writePrivate(p string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".record-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}
