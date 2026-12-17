// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package connectoraccess

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"time"
)

// View is what the Access window shows for a connector.
type View struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	// Preset is "read", "write" or "custom"; Allow is what it allows, for
	// "read" and "custom".
	Preset string   `json:"preset"`
	Allow  []string `json:"allow"`
	// Max is "read" when the administrator allows reading only.
	Max string `json:"max,omitempty"`
	// Changes says what the tools that make changes do, for the confirmation.
	Changes string     `json:"changes,omitempty"`
	Tools   []ToolView `json:"tools"`
	// Listed is when the tools were last listed; ListError why the latest
	// try failed, if it did.
	Listed    string `json:"listed,omitempty"`
	ListError string `json:"list_error,omitempty"`
}

func view(c connector) View {
	st, allow := c.effective(loadSettings())
	tools, at := c.tools()
	v := View{Name: c.Name, Label: c.Label, Preset: st.Preset, Allow: allow, Max: c.meta.Max, Changes: c.meta.Changes, Tools: tools}
	if v.Allow == nil {
		v.Allow = []string{}
	}
	if v.Tools == nil {
		v.Tools = []ToolView{}
	}
	if !at.IsZero() {
		v.Listed = at.UTC().Format(time.RFC3339)
	}
	return v
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// freshFor is how long a tool list is used before the Access window lists again.
const freshFor = 5 * time.Minute

// HandleGet serves GET /api/mcp/servers/{name}/access: the connector's tools,
// each classified, and its setting. The tools are listed again first when the
// last list is older than a few minutes and KWA holds a token for it.
func HandleGet(w http.ResponseWriter, r *http.Request) {
	c, ok := find(r.PathValue("name"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "This connector has no Access setting."})
		return
	}
	listErr := ""
	if _, at := savedTools(c.Name); time.Since(at) > freshFor {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		changed, err := ListTools(ctx, c.Name)
		cancel()
		switch {
		case errors.Is(err, ErrNoToken):
		case err != nil:
			listErr = "The connector's tools couldn't be listed: " + err.Error()
		case changed:
			applyLater()
		}
	}
	v := view(c)
	v.ListError = listErr
	writeJSON(w, http.StatusOK, v)
}

// HandlePut serves PUT /api/mcp/servers/{name}/access with {"preset"} and, for
// "custom", {"allow": [tool, …]}. It applies from the next turn.
func HandlePut(w http.ResponseWriter, r *http.Request) {
	var st Setting
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&st); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": `Send {"preset": "read"}, "write", or "custom" with "allow".`})
		return
	}
	err := Save(r.PathValue("name"), st)
	switch {
	case errors.Is(err, os.ErrNotExist):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "This connector has no Access setting."})
		return
	case errors.Is(err, ErrCapped):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Your administrator allows read-only access to this connector."})
		return
	case errors.Is(err, ErrUnknownTool):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "That tool isn't one of the connector's. Open Access again to see its tools."})
		return
	case errors.Is(err, ErrUnknownSetting):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": `Send {"preset": "read"}, "write", or "custom" with "allow".`})
		return
	case err != nil:
		// Saved, but opencode didn't take it yet; the next start applies it.
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "The setting is saved, but couldn't be applied yet: " + err.Error()})
		return
	}
	c, _ := find(r.PathValue("name"))
	writeJSON(w, http.StatusOK, view(c))
}

// Summary is a connector's setting, for its row in the connector list.
type Summary struct {
	Preset string `json:"preset"`
	Max    string `json:"max,omitempty"`
}

// HandleSummary serves GET /api/mcp/access: the setting of every connector
// that has one, by name.
func HandleSummary(w http.ResponseWriter, r *http.Request) {
	saved := loadSettings()
	out := map[string]Summary{}
	for _, c := range all() {
		st, _ := c.effective(saved)
		out[c.Name] = Summary{Preset: st.Preset, Max: c.meta.Max}
	}
	writeJSON(w, http.StatusOK, map[string]any{"connectors": out})
}
