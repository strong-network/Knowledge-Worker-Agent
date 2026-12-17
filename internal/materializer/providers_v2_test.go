// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package materializer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// materializeProviders writes each fragment as a provider artifact, in order,
// and materializes them.
func materializeProviders(t *testing.T, fragments ...string) (string, []string) {
	t.Helper()
	repo := t.TempDir()
	res := &Resolved{ByKind: map[string][]ResolvedArtifact{}}
	for i, f := range fragments {
		rel := filepath.Join("artifacts", "provider", string(rune('a'+i))+".json")
		if err := os.MkdirAll(filepath.Join(repo, filepath.Dir(rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, rel), []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
		res.ByKind[KindProvider] = append(res.ByKind[KindProvider], ResolvedArtifact{ID: "provider." + string(rune('a'+i)), Path: rel})
	}
	cfg := filepath.Join(t.TempDir(), "platform-opencode")
	warnings, err := Materialize(cfg, repo, res, "")
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	return cfg, warnings
}

const gatewayArtifact = `{
  "$schema": "https://opencode.ai/config.json",
  "providers": {
    "gateway": {
      "canonical": "anthropic",
      "settings": { "baseURL": "https://gateway.example.com/v1", "cache": { "ttl": "1h" } },
      "headers": { "x-route": "team" },
      "models": { "claude-haiku-5-5": { "compatibility": { "supportsThinkingBlockBinding": false } } }
    }
  },
  "kwa": {
    "auth": {
      "type": "oidc",
      "issuer": "https://login.example.com",
      "clientId": "kwa-client",
      "redirectUri": "http://localhost:8400/callback",
      "scopes": ["openid", " offline_access ", "", 3],
      "bearer": "id_token",
      "label": "Gateway"
    }
  }
}`

func TestMaterializeCarriesProvidersBlockAndOIDCAuth(t *testing.T) {
	cfg, warnings := materializeProviders(t, gatewayArtifact)
	if len(warnings) != 0 {
		t.Errorf("warnings = %v", warnings)
	}
	oc := readJSON(t, filepath.Join(cfg, "opencode.json"))
	if oc["kwa"] != nil {
		t.Errorf("kwa block leaked into opencode.json")
	}
	gw, _ := oc["providers"].(map[string]any)["gateway"].(map[string]any)
	settings, _ := gw["settings"].(map[string]any)
	if settings["baseURL"] != "https://gateway.example.com/v1" || gw["canonical"] != "anthropic" {
		t.Errorf("providers block = %v", oc["providers"])
	}

	doc := readSidecar(t, cfg)
	if len(doc.Providers) != 1 || doc.Providers[0].ID != "gateway" {
		t.Fatalf("sidecar = %+v", doc.Providers)
	}
	a := doc.Providers[0].Auth
	if a.Type != "oidc" || a.Issuer != "https://login.example.com" || a.ClientID != "kwa-client" ||
		a.RedirectURI != "http://localhost:8400/callback" || a.Bearer != "id_token" {
		t.Errorf("auth = %+v", a)
	}
	if strings.Join(a.Scopes, " ") != "openid offline_access" {
		t.Errorf("scopes = %q", a.Scopes)
	}
}

func TestMaterializeRefusesAProviderInBothSchemas(t *testing.T) {
	both := `{
  "provider": { "gateway": { "options": { "baseURL": "https://gateway.example.com/v1" } } },
  "providers": { "gateway": { "models": { "m": { "disabled": true } } } }
}`
	cfg, warnings := materializeProviders(t, both)
	if len(warnings) != 1 || !strings.Contains(warnings[0], "provider.a ignored") || !strings.Contains(warnings[0], "gateway") {
		t.Fatalf("warnings = %v", warnings)
	}
	oc := readJSON(t, filepath.Join(cfg, "opencode.json"))
	if oc["provider"] != nil || oc["providers"] != nil {
		t.Errorf("refused artifact merged: %v", oc)
	}
	if doc := readSidecar(t, cfg); len(doc.Providers) != 0 {
		t.Errorf("refused artifact in the sidecar: %+v", doc.Providers)
	}
}

func TestMaterializeRefusesTheSecondSchemaAcrossArtifacts(t *testing.T) {
	v1 := `{"provider": {"gateway": {"options": {"baseURL": "https://gateway.example.com/v1"}}}, "kwa": {"auth": {"type": "user-key"}}}`
	v2 := `{"providers": {"gateway": {"models": {"m": {"disabled": true}}}}}`
	other := `{"providers": {"other": {"canonical": "anthropic"}}}`
	cfg, warnings := materializeProviders(t, v1, v2, other)
	if len(warnings) != 1 || !strings.Contains(warnings[0], "provider.b ignored") {
		t.Fatalf("warnings = %v", warnings)
	}
	oc := readJSON(t, filepath.Join(cfg, "opencode.json"))
	if _, ok := oc["providers"].(map[string]any)["gateway"]; ok {
		t.Errorf("the second schema's block was merged: %v", oc["providers"])
	}
	ids := []string{}
	for _, p := range readSidecar(t, cfg).Providers {
		ids = append(ids, p.ID)
	}
	if strings.Join(ids, ",") != "gateway,other" {
		t.Errorf("sidecar ids = %v, want the first artifact's and the unrelated one", ids)
	}
}
