// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package chatfolders

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/config"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
)

func setupTestDB(t *testing.T) {
	t.Helper()
	path := t.TempDir() + "/folders.db"
	t.Cleanup(func() { db.Close(); os.Remove(path) })
	if err := db.Init(path); err != nil {
		t.Fatal(err)
	}
}

func mux() *http.ServeMux {
	m := http.NewServeMux()
	m.HandleFunc("POST /api/folders", HandleCreate)
	m.HandleFunc("PATCH /api/folders/{id}", HandleUpdate)
	m.HandleFunc("PUT /api/sessions/{session_id}/folder", HandleMove)
	return m
}

func do(method, path, body string) (int, string) {
	rr := httptest.NewRecorder()
	mux().ServeHTTP(rr, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rr.Code, rr.Body.String()
}

func TestFolderNamesAreChecked(t *testing.T) {
	setupTestDB(t)
	if code, body := do("POST", "/api/folders", `{"name":"  Customers  ","color":"teal"}`); code != 201 || !strings.Contains(body, `"name":"Customers"`) {
		t.Fatalf("create = %d %s", code, body)
	}
	for _, c := range []struct {
		body string
		code int
		says string
	}{
		{`{"name":"   ","color":"teal"}`, 400, "Enter a folder name."},
		{`{"name":"` + strings.Repeat("a", 41) + `","color":"teal"}`, 400, "40 characters"},
		{`{"name":"customers","color":"grey"}`, 409, "already exists"},
		{`{"name":"recent","color":"grey"}`, 400, "Recent is already a group"},
		{`{"name":"Starred","color":"grey"}`, 400, "Starred is already a group"},
		{`{"name":"a\u0007b","color":"grey"}`, 400, "Use letters"},
		{`{"name":"Leads","color":"orange"}`, 400, "folder colors"},
	} {
		if code, body := do("POST", "/api/folders", c.body); code != c.code || !strings.Contains(body, c.says) {
			t.Errorf("POST %s = %d %s; want %d saying %q", c.body, code, body, c.code, c.says)
		}
	}
	// Forty characters is the limit, not forty bytes.
	if code, body := do("POST", "/api/folders", `{"name":"`+strings.Repeat("é", 40)+`","color":"grey"}`); code != 201 {
		t.Errorf("40 accented characters = %d %s", code, body)
	}
	if code, _ := do("PATCH", "/api/folders/nope", `{"color":"slate"}`); code != 404 {
		t.Errorf("recolor a missing folder = %d", code)
	}
	if code, _ := do("PATCH", "/api/folders/nope", `{}`); code != 400 {
		t.Errorf("an empty update = %d", code)
	}
}

func TestMovingATemporaryChatIsRefused(t *testing.T) {
	setupTestDB(t)
	db.CreateSession("c1", config.DefaultSessionConfig())
	db.SetTemporary("c1", true)
	if code, body := do("PUT", "/api/sessions/c1/folder", `{"folder":"starred"}`); code != 409 || !strings.Contains(body, "Keep the chat first") {
		t.Errorf("move a temporary chat = %d %s", code, body)
	}
	if code, _ := do("PUT", "/api/sessions/c1/folder", `{}`); code != 400 {
		t.Errorf("move without a folder = %d", code)
	}
	if code, _ := do("PUT", "/api/sessions/gone/folder", `{"folder":""}`); code != 404 {
		t.Errorf("move a missing chat = %d", code)
	}
}
