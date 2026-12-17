// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package analytics

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/config"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/env/envtest"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/telemetry"
)

// onPlatform is a release build in a platform workspace, with every setting
// at its default.
func onPlatform(t *testing.T) {
	t.Helper()
	envtest.Clear(t, EnvSwitch, EnvAppID, EnvHost, "KWA_PROJECT_ID", config.EnvCentralConfig)
	t.Setenv("KWA_HOME", t.TempDir())
	t.Setenv("STRONG_NETWORK_WORKSPACE_ID", "123456789012345")
	t.Setenv("STRONG_NETWORK_DOMAIN", "Platform.Example.com")
	owner := config.OwnerEmail
	config.OwnerEmail = "alex.example@example.com"
	t.Cleanup(func() { config.OwnerEmail = owner })
	old := version
	SetVersion("2.3.0-abc1234")
	t.Cleanup(func() { version = old })
}

func TestOnByDefaultOnThePlatform(t *testing.T) {
	onPlatform(t)
	t.Setenv("KWA_PROJECT_ID", "general")
	c := Current()
	if !c.Enabled || c.AppID != DefaultAppID || c.Host != DefaultHost {
		t.Fatalf("Current() = %+v, want on with the default app and host", c)
	}
	if c.Visitor.ID != telemetry.WorkspaceHash("123456789012345") {
		t.Errorf("visitor %q isn't the workspace hash usage reporting uses", c.Visitor.ID)
	}
	if c.Visitor.PersonID != PersonHash("alex.example@example.com") || c.Visitor.PersonID == "" {
		t.Errorf("person_id = %q", c.Visitor.PersonID)
	}
	if c.Visitor.KWAVersion != "2.3.0-abc1234" || c.Visitor.ConfigProject != "general" {
		t.Errorf("visitor = %+v", c.Visitor)
	}
	if *c.Account != (Account{ID: "platform.example.com", Platform: Platform}) {
		t.Errorf("account = %+v, want the domain, lower-cased", *c.Account)
	}
}

func TestOff(t *testing.T) {
	for _, v := range []string{"off", "OFF", " false ", "0", "no"} {
		t.Run(v, func(t *testing.T) {
			onPlatform(t)
			t.Setenv(EnvSwitch, v)
			if c := Current(); c.Enabled || c.Reason != ReasonSwitchedOff || c.Visitor != nil {
				t.Fatalf("Current() = %+v", c)
			}
		})
	}
	t.Run("on", func(t *testing.T) {
		onPlatform(t)
		t.Setenv(EnvSwitch, "on")
		if !Current().Enabled {
			t.Fatal("KWA_PENDO=on turned it off")
		}
	})
	t.Run("development build", func(t *testing.T) {
		onPlatform(t)
		SetVersion("dev")
		if c := Current(); c.Enabled || c.Reason != ReasonDevBuild {
			t.Fatalf("Current() = %+v", c)
		}
	})
}

func TestSettings(t *testing.T) {
	onPlatform(t)
	t.Setenv(EnvAppID, "00000000-1111-2222-3333-444444444444")
	t.Setenv(EnvHost, "https://pendo.example.com/")
	c := Current()
	if c.AppID != "00000000-1111-2222-3333-444444444444" || c.Host != "https://pendo.example.com" {
		t.Errorf("Current() = %+v", c)
	}

	for _, host := range []string{"http://pendo.example.com", "ftp://pendo.example.com", "https://", "https://u:p@pendo.example.com", "https://pendo.example.com/?x=1"} {
		t.Setenv(EnvHost, host)
		if c := Current(); c.Enabled || c.Reason != ReasonBadHost {
			t.Errorf("host %q: Current() = %+v", host, c)
		}
	}
	t.Setenv(EnvHost, "http://127.0.0.1:9999")
	if c := Current(); !c.Enabled || c.Host != "http://127.0.0.1:9999" {
		t.Errorf("a local stand-in: Current() = %+v", c)
	}

	t.Setenv(EnvAppID, `x"><script>`)
	if c := Current(); c.Enabled || c.Reason != ReasonBadAppID {
		t.Errorf("Current() = %+v", c)
	}
}

func TestPersonHash(t *testing.T) {
	if PersonHash(" Alex.Example@Example.com ") != PersonHash("alex.example@example.com") {
		t.Error("case or spaces change the hash")
	}
	if PersonHash("  ") != "" {
		t.Error("no address gives a hash")
	}
}

func TestOffThePlatform(t *testing.T) {
	onPlatform(t)
	t.Setenv("STRONG_NETWORK_WORKSPACE_ID", "")
	c := Current()
	if !c.Enabled || c.Visitor.PersonID != "" || *c.Account != (Account{ID: SelfHosted, Platform: SelfHosted}) {
		t.Fatalf("Current() = %+v", c)
	}
	if !idRe.MatchString(c.Visitor.ID) {
		t.Fatalf("installation ID %q", c.Visitor.ID)
	}
	if again := Current(); again.Visitor.ID != c.Visitor.ID {
		t.Errorf("the installation ID changed: %q, then %q", c.Visitor.ID, again.Visitor.ID)
	}
	fi, err := os.Stat(filepath.Join(os.Getenv("KWA_HOME"), ".system", "analytics-id"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("installation ID file: %v, %v", fi, err)
	}
}

// The browser gets hashes, never the owner's address or name.
func TestResponseHoldsNoNameOrAddress(t *testing.T) {
	onPlatform(t)
	owner := config.OwnerFullName
	config.OwnerFullName = "Alex Example"
	t.Cleanup(func() { config.OwnerFullName = owner })

	rec := httptest.NewRecorder()
	Handle(rec, httptest.NewRequest("GET", "/api/analytics", nil))
	body, _ := io.ReadAll(rec.Body)
	for _, s := range []string{"alex.example@example.com", "Alex Example", "123456789012345"} {
		if strings.Contains(string(body), s) {
			t.Errorf("the response holds %q: %s", s, body)
		}
	}
	var c Config
	if err := json.Unmarshal(body, &c); err != nil || !c.Enabled {
		t.Fatalf("response %s: %v", body, err)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("the response can be cached")
	}
}
