// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package sessions

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/chat"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/config"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
)

type activityResponse struct {
	Now      int64          `json:"now"`
	Sessions []chatActivity `json:"sessions"`
}

func getActivity(t *testing.T, query string) activityResponse {
	t.Helper()
	w := httptest.NewRecorder()
	HandleActivity(w, httptest.NewRequest("GET", "/api/sessions/activity"+query, nil))
	var out activityResponse
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	return out
}

// After the first call, only chats with new activity come back, and every chat
// whose turn is running.
func TestActivityListsChangesAndLiveTurns(t *testing.T) {
	setupTestDB(t)
	for _, id := range []string{"quiet", "busy"} {
		db.CreateSession(id, config.DefaultSessionConfig())
	}
	db.AddTurnMessage("quiet", "assistant", "Done.", "", "t1")
	db.DB.Exec(`UPDATE sessions SET activity_at = datetime('now', '-1 hour')`)
	makeLiveStream(t, "busy")
	t.Cleanup(func() { chat.Streams.Delete("busy") })

	first := getActivity(t, "")
	if len(first.Sessions) != 2 || first.Now == 0 {
		t.Fatalf("first call: %+v", first)
	}
	for _, s := range first.Sessions {
		if s.ActivityAt == 0 || s.Replied != (s.SessionID == "quiet") {
			t.Errorf("%s: activity %d, replied %v", s.SessionID, s.ActivityAt, s.Replied)
		}
	}

	later := getActivity(t, "?since="+jsonNumber(first.Now))
	got := map[string]chatActivity{}
	for _, s := range later.Sessions {
		got[s.SessionID] = s
	}
	if _, ok := got["quiet"]; ok || len(got) != 1 {
		t.Errorf("later call: %+v", later.Sessions)
	}
	if s := got["busy"]; !s.Running || s.Waiting || s.ActivityAt != 0 {
		t.Errorf("busy: %+v", s)
	}
}

// A waiting chat says what it waits for: the agent's first question, on one
// line, or the connector to sign in to.
func TestActivitySaysWhatAChatWaitsFor(t *testing.T) {
	setupTestDB(t)
	asked := chat.OpenTurn("asked")
	asked.Append(map[string]any{"type": "question", "question": "",
		"questions": []chat.AskedQuestion{{Question: "Which doc set\nshould I assess first?"}, {Question: "And then?"}}})
	asked.Append(map[string]any{"type": "done"})
	asked.Finish()
	signin := chat.OpenTurn("signin")
	signin.Append(map[string]any{"type": "mcp_auth_required", "server": "atlassian"})
	t.Cleanup(func() { chat.Streams.Delete("asked"); chat.Streams.Delete("signin") })

	got := map[string]chatActivity{}
	for _, s := range getActivity(t, "").Sessions {
		got[s.SessionID] = s
	}
	if s := got["asked"]; !s.Waiting || s.Question != "Which doc set should I assess first?" || s.SignIn != "" {
		t.Errorf("asked: %+v", s)
	}
	if s := got["signin"]; !s.Waiting || s.SignIn != "atlassian" || s.Question != "" {
		t.Errorf("signin: %+v", s)
	}
}

func jsonNumber(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// Starring a chat from the header takes it out of the user's folder.
func TestStarringLeavesTheFolder(t *testing.T) {
	setupTestDB(t)
	db.CreateSession("c1", config.DefaultSessionConfig())
	db.CreateFolder("f1", "Customers", "teal")
	db.MoveChat("c1", "f1")
	r := httptest.NewRequest("POST", "/api/sessions/c1/favorite", nil)
	r.SetPathValue("session_id", "c1")
	HandleFavoriteSession(httptest.NewRecorder(), r)
	for _, s := range db.ListSessions() {
		if s.SessionID == "c1" && (!s.Favorite || s.FolderID != "") {
			t.Errorf("after starring: favorite %v, folder %q", s.Favorite, s.FolderID)
		}
	}
}
