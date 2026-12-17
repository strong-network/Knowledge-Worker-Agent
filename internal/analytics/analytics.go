// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// Package analytics decides whether the browser loads Pendo for usage
// analytics, and with which identities. It sends nothing itself: the main page
// asks GET /api/analytics and loads Pendo's script only when it's on.
//
// No names or email addresses leave the workspace. The visitor is a hash of
// the workspace ID, the person a hash of the owner's email address, and the
// account the platform's domain, which is the same for every workspace of one
// organization.
package analytics

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/config"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/env"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/layout"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/telemetry"
)

const (
	// DefaultAppID is Knowledge Worker Agent's own Pendo app.
	DefaultAppID = "c7cf6303-af49-4e52-aa58-e41382bcd838"
	// DefaultHost serves Pendo's script.
	DefaultHost = "https://cdn.pendo.io"

	// SelfHosted is the account of a workspace that isn't on the platform.
	SelfHosted = "self-hosted"
	// Platform is the account kind of a workspace on the platform.
	Platform = "securspaces"
)

// Settings.
const (
	EnvSwitch = "KWA_PENDO"
	EnvAppID  = "KWA_PENDO_APP_ID"
	EnvHost   = "KWA_PENDO_HOST"
)

// Reasons it's off.
const (
	ReasonSwitchedOff = "turned off with KWA_PENDO"
	ReasonDevBuild    = "a development build"
	ReasonBadAppID    = "KWA_PENDO_APP_ID isn't a Pendo app ID"
	ReasonBadHost     = "KWA_PENDO_HOST must be an https address"
	ReasonNoID        = "no installation ID could be kept"
)

// Config is what the main page needs to load Pendo, or why it doesn't.
type Config struct {
	Enabled bool     `json:"enabled"`
	Reason  string   `json:"reason,omitempty"`
	AppID   string   `json:"appId,omitempty"`
	Host    string   `json:"host,omitempty"`
	Visitor *Visitor `json:"visitor,omitempty"`
	Account *Account `json:"account,omitempty"`
}

// Visitor is one Knowledge Worker Agent: one workspace.
type Visitor struct {
	ID string `json:"id"`
	// PersonID groups one person's workspaces. Empty off the platform.
	PersonID      string `json:"person_id,omitempty"`
	KWAVersion    string `json:"kwa_version"`
	CentralConfig bool   `json:"central_config"`
	ConfigProject string `json:"config_project"`
}

// Account is the organization: the platform's domain.
type Account struct {
	ID       string `json:"id"`
	Platform string `json:"platform"`
}

var (
	version = "dev"
	appIDRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
	idRe    = regexp.MustCompile(`^[0-9a-f]{32}$`)
	idMu    sync.Mutex
)

// SetVersion records the server's version. A plain `go build` reports "dev",
// which keeps analytics off.
func SetVersion(v string) { version = strings.TrimSpace(v) }

// Current reads the settings and the platform's environment again, so a
// change applies from the next page load.
func Current() Config {
	if off(env.Get(EnvSwitch)) {
		return Config{Reason: ReasonSwitchedOff}
	}
	if version == "" || version == "dev" {
		return Config{Reason: ReasonDevBuild}
	}
	appID := DefaultAppID
	if v := strings.TrimSpace(env.Get(EnvAppID)); v != "" {
		appID = v
	}
	if !appIDRe.MatchString(appID) {
		return Config{Reason: ReasonBadAppID}
	}
	host, ok := hostSetting()
	if !ok {
		return Config{Reason: ReasonBadHost}
	}

	v := &Visitor{
		KWAVersion:    version,
		CentralConfig: config.CentralConfigEnabled(),
		ConfigProject: strings.TrimSpace(env.Get("KWA_PROJECT_ID")),
	}
	a := &Account{ID: SelfHosted, Platform: SelfHosted}
	if ws := strings.TrimSpace(os.Getenv("STRONG_NETWORK_WORKSPACE_ID")); ws != "" {
		v.ID = telemetry.WorkspaceHash(ws)
		v.PersonID = PersonHash(config.OwnerEmail)
		a.Platform = Platform
		if d := strings.ToLower(strings.TrimSpace(os.Getenv("STRONG_NETWORK_DOMAIN"))); d != "" {
			a.ID = d
		}
	} else {
		id, err := installationID()
		if err != nil {
			return Config{Reason: ReasonNoID}
		}
		v.ID = id
	}
	return Config{Enabled: true, AppID: appID, Host: host, Visitor: v, Account: a}
}

// PersonHash is the SHA-256 of the trimmed, lower-cased email address, in hex;
// empty for no address. Anyone who knows the address can compute it too.
func PersonHash(email string) string {
	e := strings.ToLower(strings.TrimSpace(email))
	if e == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(e))
	return hex.EncodeToString(sum[:])
}

// Handle serves GET /api/analytics, on the owner's listener only.
func Handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(Current())
}

func off(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "0", "false", "no", "off":
		return true
	}
	return false
}

// hostSetting is KWA_PENDO_HOST, or the default: https, or http to this
// machine for a local stand-in.
func hostSetting() (string, bool) {
	raw := strings.TrimSpace(env.Get(EnvHost))
	if raw == "" {
		return DefaultHost, true
	}
	u, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !loopback(u.Hostname()) {
			return "", false
		}
	default:
		return "", false
	}
	return u.String(), true
}

func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// installationID names a Knowledge Worker Agent that isn't on the platform:
// random, made once and kept in the system folder.
func installationID() (string, error) {
	idMu.Lock()
	defer idMu.Unlock()
	path := filepath.Join(layout.System(), "analytics-id")
	if b, err := os.ReadFile(path); err == nil {
		if id := strings.TrimSpace(string(b)); idRe.MatchString(id) {
			return id, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(b[:])
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".analytics-id-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := fmt.Fprintln(tmp, id); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	return id, nil
}
