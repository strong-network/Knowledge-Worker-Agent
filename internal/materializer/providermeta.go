// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package materializer

import (
	"encoding/json"
	"sort"
	"strings"
)

// ProviderMetaFile is the sidecar the materializer writes next to opencode.json
// carrying Knowledge Worker Agent's own half of each assigned provider artifact.
//
// A provider artifact holds two blocks: a native "provider" block (or
// "providers", in opencode 2.x's own schema), written verbatim into
// opencode.json, and a "kwa" block that is meaningful only to
// Knowledge Worker Agent (who supplies the key, which models back the Default/Thinking
// presets). The latter is not part of opencode's schema, so it is stripped out
// here rather than merged — the same split already used for
// mcp-default-on.json.
const ProviderMetaFile = "provider-meta.json"

// ProviderMeta is Knowledge Worker Agent's own metadata for one config-declared provider.
type ProviderMeta struct {
	// ID is the provider id, taken from the key of the artifact's "provider"
	// (opencode 1.x schema) or "providers" (2.x schema) block. It is the same
	// id used in opencode.json and in the credential store, so the two cannot
	// drift.
	ID string `json:"id"`
	// Auth describes who supplies the key: type ("user-key" | "managed" |
	// "oidc"), an optional secretRef for managed providers, the sign-in of an
	// oidc provider, and UI label/help text.
	Auth ProviderAuthMeta `json:"auth"`
	// Presets nominates the models backing the Default and Thinking presets.
	Presets map[string]string `json:"presets,omitempty"`
	// Endpoints lists the regional addresses the provider can be reached at.
	// Carried as written: the provider registry validates them, picks one, and
	// exports it for the artifact's {env:} placeholder.
	Endpoints []ProviderEndpoint `json:"endpoints,omitempty"`
	// Description says in one sentence what the provider gives the user.
	Description string `json:"description,omitempty"`
	// Telemetry is kwa.telemetry, carried as written; the provider registry
	// validates it.
	Telemetry json.RawMessage `json:"telemetry,omitempty"`
}

// ProviderEndpoint is one entry of a provider artifact's kwa.endpoints list.
type ProviderEndpoint struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
	URL   string `json:"url"`
}

// ProviderAuthMeta is the kwa.auth block of a provider artifact.
type ProviderAuthMeta struct {
	// Type is "user-key" (the user enters their own key) or "managed" (the
	// platform provisions it). Empty means unspecified; readers default to
	// "user-key" since that is the only type a user can act on.
	Type string `json:"type,omitempty"`
	// SecretRef is the file path or env var a managed key is provisioned to.
	// It duplicates what is inside options.apiKey so readiness can be checked
	// without parsing opencode's {file:}/{env:} placeholder syntax. Its
	// contents are never read — only its presence.
	SecretRef string `json:"secretRef,omitempty"`
	// Label and Help are UI strings for the Accounts row.
	Label string `json:"label,omitempty"`
	Help  string `json:"help,omitempty"`
	// HelpURL is the vendor's page for getting a key, linked from the row. The
	// registry keeps only an https:// URL.
	HelpURL string `json:"helpUrl,omitempty"`
	// The sign-in of an "oidc" provider, carried as written; the registry
	// validates it. Bearer names the token sent to the provider: "access_token"
	// (the default) or "id_token".
	Issuer      string   `json:"issuer,omitempty"`
	ClientID    string   `json:"clientId,omitempty"`
	RedirectURI string   `json:"redirectUri,omitempty"`
	Scopes      []string `json:"scopes,omitempty"`
	Bearer      string   `json:"bearer,omitempty"`
}

// providerMetaFile is the on-disk shape of the sidecar. It is an ordered array
// rather than a map keyed by id because preset conflicts between several
// assigned providers break on assignment order, and Go maps do not preserve it.
type providerMetaFile struct {
	Providers []ProviderMeta `json:"providers"`
}

// takeProviderMeta removes the "kwa" block from a provider fragment (mutating
// it, so the caller merges a schema-pure fragment into opencode.json) and
// returns one ProviderMeta per provider id the fragment declares.
//
// The kwa block is per-artifact while the provider block is a map, so an
// artifact declaring several providers applies the same kwa block to each. That
// is a degenerate case — the documented shape is one provider per artifact —
// but it must be deterministic, so ids are emitted in sorted order.
func takeProviderMeta(frag map[string]any) []ProviderMeta {
	raw := takeMetaBlock(frag)

	ids := providerIDs(frag)
	if len(ids) == 0 {
		return nil
	}

	auth, presets := parseMetaBlock(raw)
	endpoints := parseEndpoints(raw)
	description := metaDescription(raw)
	telemetry := metaTelemetry(raw)
	out := make([]ProviderMeta, 0, len(ids))
	for _, id := range ids {
		out = append(out, ProviderMeta{ID: id, Auth: auth, Presets: presets, Endpoints: endpoints, Description: description, Telemetry: telemetry})
	}
	return out
}

// metaTelemetry returns kwa.telemetry as JSON, or nil when it isn't an object.
func metaTelemetry(raw any) json.RawMessage {
	block, _ := raw.(map[string]any)
	t, ok := block["telemetry"].(map[string]any)
	if !ok {
		return nil
	}
	b, err := json.Marshal(t)
	if err != nil {
		return nil
	}
	return b
}

// maxDescription is the longest description kept, in characters. The text
// belongs in one line of a modal; a longer one is cut at a word.
const maxDescription = 300

// metaDescription returns the block's description, trimmed and capped. Like the
// other fields, anything that isn't a string counts as no description.
func metaDescription(raw any) string {
	block, _ := raw.(map[string]any)
	s, _ := block["description"].(string)
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= maxDescription {
		return s
	}
	cut := string(r[:maxDescription])
	if i := strings.LastIndex(cut, " "); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:") + "…"
}

// takeMetaBlock removes an artifact's block for Knowledge Worker Agent and
// returns it: "kwa", or else "sds", its name before the rename, which existing
// configuration repositories use. Both are stripped unconditionally: neither is
// part of opencode's schema, and they must never reach opencode.json.
func takeMetaBlock(frag map[string]any) any {
	kwa, hasKWA := frag["kwa"]
	sds := frag["sds"]
	delete(frag, "kwa")
	delete(frag, "sds")
	if hasKWA {
		return kwa
	}
	return sds
}

// providerIDs returns the sorted ids a fragment declares, in its "provider"
// (1.x schema) and "providers" (2.x schema) blocks.
func providerIDs(frag map[string]any) []string {
	seen := map[string]bool{}
	for _, key := range []string{"provider", "providers"} {
		block, _ := frag[key].(map[string]any)
		for id := range block {
			seen[id] = true
		}
	}
	if len(seen) == 0 {
		return nil
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// schemaConflicts returns the ids declared in one schema by frag and in the
// other by frag itself or by merged, sorted. opencode 2.x lets a "providers"
// block replace the one it converts from "provider", so a provider declared
// both ways would silently lose settings such as its address.
func schemaConflicts(merged, frag map[string]any) []string {
	block := func(doc map[string]any, key string) map[string]any {
		b, _ := doc[key].(map[string]any)
		return b
	}
	v1, v2 := block(frag, "provider"), block(frag, "providers")
	mv1, mv2 := block(merged, "provider"), block(merged, "providers")
	seen := map[string]bool{}
	for id := range v1 {
		if _, ok := v2[id]; ok {
			seen[id] = true
		}
		if _, ok := mv2[id]; ok {
			seen[id] = true
		}
	}
	for id := range v2 {
		if _, ok := mv1[id]; ok {
			seen[id] = true
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// parseMetaBlock extracts the auth and presets sub-blocks, tolerating anything
// malformed by returning zero values. A provider whose artifact carries a
// broken kwa block still works — it just falls back to the default auth type
// and the built-in preset heuristic, which is strictly better than failing the
// whole materialization for a metadata typo.
func parseMetaBlock(raw any) (ProviderAuthMeta, map[string]string) {
	block, _ := raw.(map[string]any)
	if block == nil {
		return ProviderAuthMeta{}, nil
	}

	var auth ProviderAuthMeta
	if a, ok := block["auth"].(map[string]any); ok {
		auth.Type, _ = a["type"].(string)
		auth.SecretRef, _ = a["secretRef"].(string)
		auth.Label, _ = a["label"].(string)
		auth.Help, _ = a["help"].(string)
		auth.HelpURL, _ = a["helpUrl"].(string)
		auth.Issuer, _ = a["issuer"].(string)
		auth.ClientID, _ = a["clientId"].(string)
		auth.RedirectURI, _ = a["redirectUri"].(string)
		auth.Bearer, _ = a["bearer"].(string)
		if list, ok := a["scopes"].([]any); ok {
			for _, s := range list {
				if s, ok := s.(string); ok && strings.TrimSpace(s) != "" {
					auth.Scopes = append(auth.Scopes, strings.TrimSpace(s))
				}
			}
		}
	}

	var presets map[string]string
	if p, ok := block["presets"].(map[string]any); ok {
		for k, v := range p {
			if s, ok := v.(string); ok && s != "" {
				if presets == nil {
					presets = map[string]string{}
				}
				presets[k] = s
			}
		}
	}
	return auth, presets
}

// parseEndpoints extracts kwa.endpoints, skipping entries without an id or a
// url. Like parseMetaBlock it never fails: a broken list means no endpoints.
func parseEndpoints(raw any) []ProviderEndpoint {
	block, _ := raw.(map[string]any)
	list, _ := block["endpoints"].([]any)
	var out []ProviderEndpoint
	for _, item := range list {
		m, _ := item.(map[string]any)
		var e ProviderEndpoint
		e.ID, _ = m["id"].(string)
		e.Label, _ = m["label"].(string)
		e.URL, _ = m["url"].(string)
		if e.ID != "" && e.URL != "" {
			out = append(out, e)
		}
	}
	return out
}
