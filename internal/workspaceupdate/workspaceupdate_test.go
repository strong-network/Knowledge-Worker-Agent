// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package workspaceupdate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/env/envtest"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/workspaceapps"
)

// The state file lives under KWA_HOME: never the user's own.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "workspace-update-home-")
	if err != nil {
		panic(err)
	}
	os.Setenv("KWA_HOME", home)
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

var t0 = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

// setup starts a fresh workspace running version, first run at t0, whose owner
// has the notifications in list.
func setup(t *testing.T, version string, list []workspaceapps.Notification) *int {
	t.Helper()
	t.Setenv("KWA_HOME", t.TempDir())
	envtest.Clear(t, "KWA_UPDATE_NOTICE")
	t.Setenv("STRONG_NETWORK_WORKSPACE_ID", "7001")
	t.Setenv("STRONG_NETWORK_DOMAIN", "console.example.com")
	calls := 0
	prevUnseen, prevNow := unseen, now
	unseen = func(_ context.Context, token string) ([]workspaceapps.Notification, error) {
		calls++
		if token != "tok" {
			t.Errorf("sidecar called with token %q, want the request's", token)
		}
		return list, nil
	}
	now = func() time.Time { return t0 }
	t.Cleanup(func() { unseen, now = prevUnseen, prevNow })
	Start(version)
	return &calls
}

func get(t *testing.T, token string) Status {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/workspace/update", nil)
	if token != "" {
		req.Header.Set("cloud_editor_user_token", token)
	}
	w := httptest.NewRecorder()
	HandleStatus(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	var s Status
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func dismiss(t *testing.T, id string) int {
	t.Helper()
	w := httptest.NewRecorder()
	HandleDismiss(w, httptest.NewRequest("POST", "/api/workspace/update/dismiss", strings.NewReader(`{"id":"`+id+`"}`)))
	return w.Code
}

func image(id uint64, at time.Time, tag string) workspaceapps.Notification {
	return workspaceapps.Notification{ID: id, Type: newImage, Time: at, WorkspaceID: 7001, ProjectID: 555, Resource: tag}
}

func TestShowsTheNewestImageVersionForThisWorkspace(t *testing.T) {
	setup(t, "2.4.1-aaa", []workspaceapps.Notification{
		image(1, t0.Add(1*time.Hour), "2.4.2-bbb"),
		image(2, t0.Add(3*time.Hour), "2.4.3-ccc"),
		{ID: 3, Type: newImage, Time: t0.Add(5 * time.Hour), WorkspaceID: 8002, ProjectID: 555, Resource: "other-ws"},
		{ID: 4, Type: "WORKSPACE_SHARED_WITH_YOU", Time: t0.Add(6 * time.Hour), WorkspaceID: 7001},
	})
	s := get(t, "tok")
	if !s.Available || s.ID != "2" || s.Tag != "2.4.3-ccc" || s.ConsoleURL != "https://console.example.com/project/555" {
		t.Fatalf("got %+v, want notification 2 with the project's console page", s)
	}
}

// The platform keeps a notification after the update; the update brings a new
// version, whose first run is after it.
func TestAnUpdateHidesTheNotificationsBeforeIt(t *testing.T) {
	list := []workspaceapps.Notification{image(1, t0.Add(time.Hour), "2.4.2-bbb")}
	setup(t, "2.4.1-aaa", list)
	if !get(t, "tok").Available {
		t.Fatal("the new version should show before the update")
	}

	// The workspace restarts on the same version: still waiting.
	now = func() time.Time { return t0.Add(2 * time.Hour) }
	Start("2.4.1-aaa")
	if !get(t, "tok").Available {
		t.Fatal("a restart without an update should still show it")
	}

	// The update: a new version first runs after the notification. It may be
	// a later one than the notification names, when more came out meanwhile.
	Start("2.4.3-ccc")
	if s := get(t, "tok"); s.Available {
		t.Fatalf("got %+v after the update", s)
	}
}

// A workspace that already runs the version the notification names, for
// example one made from the image just before the platform finished checking
// it, has nothing to update.
func TestTheRunningVersionIsNotOffered(t *testing.T) {
	setup(t, "2.4.2-bbb", []workspaceapps.Notification{image(1, t0.Add(time.Hour), "2.4.2-bbb")})
	if s := get(t, "tok"); s.Available {
		t.Fatalf("got %+v", s)
	}
}

func TestADismissedNotificationStaysHidden(t *testing.T) {
	setup(t, "2.4.1-aaa", []workspaceapps.Notification{image(9, t0.Add(time.Hour), "2.4.2-bbb")})
	if code := dismiss(t, "9"); code != http.StatusOK {
		t.Fatalf("dismiss: %d", code)
	}
	Start("2.4.1-aaa") // and after a restart
	if s := get(t, "tok"); s.Available {
		t.Fatalf("got %+v after dismissing it", s)
	}
	for _, bad := range []string{"", "0", "x", "-1"} {
		if code := dismiss(t, bad); code != http.StatusBadRequest {
			t.Errorf("dismiss %q: %d, want 400", bad, code)
		}
	}
}

func TestNothingIsAskedWithoutTheOwnersTokenOrOutsideAWorkspace(t *testing.T) {
	calls := setup(t, "2.4.1-aaa", []workspaceapps.Notification{image(1, t0.Add(time.Hour), "2.4.2-bbb")})
	if s := get(t, ""); s.Available || s.Reason != "no-token" {
		t.Errorf("without a token: %+v", s)
	}
	t.Setenv("KWA_UPDATE_NOTICE", "off")
	if s := get(t, "tok"); s.Available || s.Reason != "off" {
		t.Errorf("turned off: %+v", s)
	}
	envtest.Clear(t, "KWA_UPDATE_NOTICE")
	t.Setenv("STRONG_NETWORK_WORKSPACE_ID", "")
	if s := get(t, "tok"); s.Available || s.Reason != "not-in-workspace" {
		t.Errorf("outside a workspace: %+v", s)
	}
	if *calls != 0 {
		t.Errorf("the sidecar was called %d times", *calls)
	}
}

func TestASidecarFailureShowsNothing(t *testing.T) {
	setup(t, "2.4.1-aaa", nil)
	unseen = func(context.Context, string) ([]workspaceapps.Notification, error) {
		return nil, &workspaceapps.Error{Status: 401, Code: 16, Message: "Token is blocked"}
	}
	if s := get(t, "tok"); s.Available || s.Reason != "unavailable" {
		t.Fatalf("got %+v", s)
	}
}

// The link is built from the platform's domain setting: anything but a host
// name gives no link rather than one somewhere else.
func TestConsoleURL(t *testing.T) {
	for _, c := range []struct {
		domain  string
		project uint64
		want    string
	}{
		{"sds.example.com", 300000000000005, "https://sds.example.com/project/300000000000005"},
		{" Console.Example.com ", 0, "https://console.example.com/"},
		{"sds.example.com:8443", 12, "https://sds.example.com:8443/project/12"},
		{"", 12, ""},
		{"localhost", 12, ""},
		{"evil.example/x", 12, ""},
		{"https://evil.example", 12, ""},
		{"a@evil.example", 12, ""},
	} {
		if got := consoleURL(c.domain, c.project); got != c.want {
			t.Errorf("consoleURL(%q, %d) = %q, want %q", c.domain, c.project, got, c.want)
		}
	}
}
