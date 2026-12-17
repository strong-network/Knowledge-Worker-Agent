// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// Package connectoraccess is the Access setting of connectors whose tools
// Knowledge Worker Agent can list: whether the agent may use only the tools
// that read, every tool, or the user's own choice. opencode enforces it from
// the configuration KWA writes for it: permission rules keep refused tools out
// of what the model sees, and tool.use policies refuse them whatever an
// agent's own permissions say. The setting stops the agent making changes by
// mistake, or because something it read told it to; the agent runs as the
// user, so it isn't a sandbox.
package connectoraccess

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/entra"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/layout"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/mcp"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/opencodev2"
)

// The settings.
const (
	Read   = "read"
	Write  = "write"
	Custom = "custom"
)

// Setting is a user's Access setting for one connector. Allow lists the tools
// a custom setting allows.
type Setting struct {
	Preset string   `json:"preset"`
	Allow  []string `json:"allow,omitempty"`
}

// Stand-ins that tests replace.
var (
	connectors = mcp.Connectors
	signedIn   = entra.Connectors
	reload     = func(ctx context.Context) error { return opencodev2.Reload(ctx) }
)

var (
	settingsMu sync.Mutex
	nameRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
)

func settingsPath() string { return filepath.Join(layout.System(), "connector-access.json") }

func loadSettings() map[string]Setting {
	out := map[string]Setting{}
	b, err := os.ReadFile(settingsPath())
	if err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func saveSettings(all map[string]Setting) error {
	if err := os.MkdirAll(filepath.Dir(settingsPath()), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(all, "", "  ")
	tmp := settingsPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, settingsPath())
}

// connector is a configured connector that has an Access setting.
type connector struct {
	mcp.Connector
	meta mcp.AccessMeta
}

// find returns the connector called name, when it has an Access setting.
func find(name string) (connector, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	for _, c := range all() {
		if strings.ToLower(c.Name) == key {
			return c, true
		}
	}
	return connector{}, false
}

// all returns the connectors that have an Access setting: the artifact
// classifies their tools, KWA signs in to them and can list them, or the user
// has set one. The last keeps a setting in force while a connector is out of
// its sign-in, such as while it's turned off: turning it on again reaches
// opencode before it rejoins the sign-in.
func all() []connector {
	held := map[string]bool{}
	for _, n := range signedIn() {
		held[n] = true
	}
	saved := loadSettings()
	var out []connector
	for _, c := range connectors() {
		key := strings.ToLower(c.Name)
		_, set := saved[key]
		switch {
		case c.Access != nil:
			out = append(out, connector{c, *c.Access})
		case held[key] || set:
			out = append(out, connector{Connector: c})
		}
	}
	return out
}

// ToolView is one tool in the Access window: whether it only reads, and what
// says so: the connector's artifact ("config"), the server ("server"), or
// nothing, in which case it counts as making changes ("unknown").
type ToolView struct {
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Reads       bool   `json:"reads"`
	Source      string `json:"source"`
}

// tools returns the connector's tools, as last listed and as its artifact
// names them, each classified, sorted by name.
func (c connector) tools() ([]ToolView, time.Time) {
	listed, at := savedTools(c.Name)
	reads, writes := map[string]bool{}, map[string]bool{}
	for _, n := range c.meta.Reads {
		reads[n] = true
	}
	for _, n := range c.meta.Writes {
		writes[n] = true
	}
	byName := map[string]ToolView{}
	for _, t := range listed {
		v := ToolView{Name: t.Name, Title: t.Title, Description: t.Description, Source: "unknown"}
		if ro, ok := t.Annotations["readOnlyHint"].(bool); ok {
			v.Reads, v.Source = ro, "server"
		} else if len(t.Annotations) > 0 {
			v.Source = "server"
		}
		byName[t.Name] = v
	}
	for n := range reads {
		v := byName[n]
		v.Name, v.Reads, v.Source = n, true, "config"
		byName[n] = v
	}
	for n := range writes {
		if reads[n] {
			continue
		}
		v := byName[n]
		v.Name, v.Reads, v.Source = n, false, "config"
		byName[n] = v
	}
	out := make([]ToolView, 0, len(byName))
	for _, v := range byName {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, at
}

// capped reports whether the administrator allows reading only.
func (c connector) capped() bool { return c.meta.Max == Read }

// effective returns the setting in force, and the tools it allows: none for
// Write, which allows every tool, new ones included. A connector the user
// hasn't set starts as its artifact says, or Read-only when the artifact
// classifies its tools without saying, and with no restriction when it has no
// artifact. A cap leaves only the tools that read.
func (c connector) effective(saved map[string]Setting) (Setting, []string) {
	st, ok := saved[strings.ToLower(c.Name)]
	if !ok {
		st = Setting{Preset: Write}
		if c.Access != nil && c.meta.Default != Write {
			st = Setting{Preset: Read}
		}
	}
	tools, _ := c.tools()
	reads := map[string]bool{}
	for _, t := range tools {
		if t.Reads {
			reads[t.Name] = true
		}
	}
	if c.capped() && st.Preset == Write {
		st = Setting{Preset: Read}
	}
	switch st.Preset {
	case Write:
		return st, nil
	case Custom:
		var allow []string
		for _, n := range st.Allow {
			if !c.capped() || reads[n] {
				allow = append(allow, n)
			}
		}
		sort.Strings(allow)
		return Setting{Preset: Custom, Allow: allow}, allow
	default:
		allow := make([]string, 0, len(reads))
		for n := range reads {
			allow = append(allow, n)
		}
		sort.Strings(allow)
		return Setting{Preset: Read}, allow
	}
}

// opencodeName is a name as opencode spells it in a tool's name: anything but
// a letter, a digit, "_" or "-" becomes "_".
func opencodeName(s string) string {
	return toolNameRe.ReplaceAllString(s, "_")
}

var toolNameRe = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// Rules returns what the configuration for opencode needs for every
// connector with a restriction: permission rules that deny the connector's
// tools and then allow the allowed ones (the last matching rule wins), and the
// same as tool.use policies, which an agent's own permissions can't lift.
// Keys sort with "<server>_*" before "<server>_<tool>", so the deny comes
// first in the written document too.
func Rules() (permission map[string]string, policies []map[string]any) {
	saved := loadSettings()
	permission = map[string]string{}
	for _, c := range all() {
		st, allow := c.effective(saved)
		if st.Preset == Write {
			continue
		}
		server := opencodeName(c.Name)
		permission[server+"_*"] = "deny"
		policies = append(policies, map[string]any{"action": "tool.use", "resource": server + "_*:*", "effect": "deny"})
		for _, t := range allow {
			name := server + "_" + opencodeName(t)
			permission[name] = "allow"
			policies = append(policies, map[string]any{"action": "tool.use", "resource": name + ":*", "effect": "allow"})
		}
	}
	return permission, policies
}

// Hint says where a refused call of a connector's tool can be allowed, or ""
// when the connector's Access setting doesn't refuse it, or the connector has
// no such tool, such as one the model made up.
func Hint(server, tool string) string {
	c, ok := find(server)
	if !ok {
		return ""
	}
	st, allow := c.effective(loadSettings())
	if st.Preset == Write {
		return ""
	}
	for _, t := range allow {
		if opencodeName(t) == opencodeName(tool) {
			return ""
		}
	}
	tools, _ := c.tools()
	known := false
	for _, t := range tools {
		if opencodeName(t.Name) == opencodeName(tool) {
			known = true
			break
		}
	}
	if !known {
		return ""
	}
	if c.capped() {
		return "Your administrator allows " + c.Label + " to read only."
	}
	return "Turned off in Connectors > " + c.Label + " > Access."
}

// ErrCapped is a setting above what the administrator allows.
var ErrCapped = errors.New("your administrator allows read-only access to this connector")

// ErrUnknownTool is a custom setting naming a tool the connector doesn't have.
var ErrUnknownTool = errors.New("unknown tool")

// ErrUnknownSetting is a setting other than read, write and custom.
var ErrUnknownSetting = errors.New("unknown setting")

// Save stores a user's setting for the connector, and applies it.
func Save(name string, st Setting) error {
	c, ok := find(name)
	if !ok {
		return os.ErrNotExist
	}
	tools, _ := c.tools()
	known, reads := map[string]bool{}, map[string]bool{}
	for _, t := range tools {
		known[t.Name] = true
		if t.Reads {
			reads[t.Name] = true
		}
	}
	switch st.Preset {
	case Read:
		st.Allow = nil
	case Write:
		st.Allow = nil
		if c.capped() {
			return ErrCapped
		}
	case Custom:
		seen := map[string]bool{}
		var allow []string
		for _, n := range st.Allow {
			if !known[n] {
				return ErrUnknownTool
			}
			if c.capped() && !reads[n] {
				return ErrCapped
			}
			if !seen[n] {
				seen[n] = true
				allow = append(allow, n)
			}
		}
		sort.Strings(allow)
		st.Allow = allow
	default:
		return ErrUnknownSetting
	}
	settingsMu.Lock()
	saved := loadSettings()
	saved[strings.ToLower(c.Name)] = st
	err := saveSettings(saved)
	settingsMu.Unlock()
	if err != nil {
		return err
	}
	log.Printf("[access] %s: %s", c.Name, describe(st))
	return apply()
}

func describe(st Setting) string {
	if st.Preset == Custom {
		return "custom, " + strings.Join(st.Allow, ", ")
	}
	return st.Preset
}

// apply writes the configuration for opencode again and reloads it, so the
// next turn uses the settings.
func apply() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return reload(ctx)
}

var (
	laterMu sync.Mutex
	later   *time.Timer
)

// applyLater applies the settings once a burst of changes, such as every
// connector of a sign-in listing its tools, has settled.
func applyLater() {
	laterMu.Lock()
	defer laterMu.Unlock()
	if later != nil {
		later.Stop()
	}
	later = time.AfterFunc(3*time.Second, func() {
		if err := apply(); err != nil {
			log.Printf("[access] apply the Access settings: %v", err)
		}
	})
}

var (
	writtenMu sync.Mutex
	written   string
)

// rulesForOpencode is Rules, remembering what opencode's configuration got.
func rulesForOpencode() (map[string]string, []map[string]any) {
	permission, policies := Rules()
	writtenMu.Lock()
	written = fingerprint(permission, policies)
	writtenMu.Unlock()
	return permission, policies
}

// stale reports whether the rules have changed since opencode's configuration
// was last written, such as when a connector rejoins a sign-in.
func stale() bool {
	permission, policies := Rules()
	writtenMu.Lock()
	defer writtenMu.Unlock()
	return fingerprint(permission, policies) != written
}

func fingerprint(permission map[string]string, policies []map[string]any) string {
	b, _ := json.Marshal([]any{permission, policies})
	return string(b)
}

// Setup has opencode's configuration carry the Access settings, and has each
// new token of a connector KWA signs in to list its tools.
func Setup() {
	opencodev2.ConnectorRules = rulesForOpencode
	entra.OnToken = listAfterToken
}
