// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package db

import (
	"strings"
	"testing"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/config"
)

func newChat(t *testing.T, id string) {
	t.Helper()
	if err := CreateSession(id, config.DefaultSessionConfig()); err != nil {
		t.Fatal(err)
	}
}

func listed(t *testing.T, id string) SessionListItem {
	t.Helper()
	for _, s := range ListSessions() {
		if s.SessionID == id {
			return s
		}
	}
	t.Fatalf("%s isn't listed", id)
	return SessionListItem{}
}

// A chat is in one place: Starred, a folder of the user's own or Recent.
// Moving it isn't activity, and it keeps config fields it doesn't know.
func TestMoveChatIsExclusiveAndLeavesUpdatedAt(t *testing.T) {
	setupTestDB(t)
	newChat(t, "c1")
	DB.Exec(`UPDATE sessions SET updated_at = '2026-01-02 03:04:05',
		config = json_set(config, '$.pinned', json('true'), '$.future', 12345678901) WHERE id = 'c1'`)
	f, err := CreateFolder("f1", "Customers", "teal")
	if err != nil {
		t.Fatal(err)
	}

	for _, step := range []struct {
		target, folder string
		favorite       bool
	}{{f.ID, "f1", false}, {FolderStarred, "", true}, {"", "", false}} {
		if err := MoveChat("c1", step.target); err != nil {
			t.Fatalf("move to %q: %v", step.target, err)
		}
		s := listed(t, "c1")
		if s.FolderID != step.folder || s.Favorite != step.favorite || s.Pinned {
			t.Errorf("after moving to %q: folder %q, favorite %v, pinned %v", step.target, s.FolderID, s.Favorite, s.Pinned)
		}
		if !strings.HasPrefix(s.UpdatedAt, "2026-01-02") {
			t.Errorf("moving to %q changed updated_at to %s", step.target, s.UpdatedAt)
		}
	}
	var raw string
	DB.QueryRow(`SELECT config FROM sessions WHERE id = 'c1'`).Scan(&raw)
	if !strings.Contains(raw, `"future":12345678901`) {
		t.Errorf("an unknown config field changed: %s", raw)
	}
	if err := MoveChat("c1", "nope"); err != ErrFolderNotFound {
		t.Errorf("move to a missing folder: %v", err)
	}
	if err := MoveChat("gone", ""); err != ErrChatNotFound {
		t.Errorf("move a missing chat: %v", err)
	}
}

func TestTemporaryChatsLeaveTheirFolder(t *testing.T) {
	setupTestDB(t)
	newChat(t, "c1")
	CreateFolder("f1", "Customers", "teal")
	MoveChat("c1", "f1")
	if err := SetTemporary("c1", true); err != nil {
		t.Fatal(err)
	}
	if s := listed(t, "c1"); s.FolderID != "" {
		t.Errorf("a temporary chat is still in folder %q", s.FolderID)
	}
	if err := MoveChat("c1", "f1"); err != ErrChatTemporary {
		t.Errorf("moving a temporary chat: %v", err)
	}
}

// Deleting a folder deletes no chat: its chats move to Recent.
func TestDeleteFolderMovesItsChatsToRecent(t *testing.T) {
	setupTestDB(t)
	for _, id := range []string{"c1", "c2", "c3"} {
		newChat(t, id)
	}
	CreateFolder("f1", "Customers", "teal")
	CreateFolder("f2", "Internal", "slate")
	MoveChat("c1", "f1")
	MoveChat("c2", "f1")
	MoveChat("c3", "f2")
	if f, _ := GetFolder("f1"); f.Chats != 2 {
		t.Errorf("f1 holds %d chats, want 2", f.Chats)
	}

	moved, err := DeleteFolder("f1")
	if err != nil || moved != 2 {
		t.Fatalf("DeleteFolder = %d, %v; want 2 moved", moved, err)
	}
	if n := len(ListSessions()); n != 3 {
		t.Errorf("%d chats left, want 3", n)
	}
	for id, want := range map[string]string{"c1": "", "c2": "", "c3": "f2"} {
		if got := listed(t, id).FolderID; got != want {
			t.Errorf("%s is in %q, want %q", id, got, want)
		}
	}
	if _, err := DeleteFolder("f1"); err != ErrFolderNotFound {
		t.Errorf("deleting it again: %v", err)
	}
}

func TestFolderNamesAreUniqueIgnoringCase(t *testing.T) {
	setupTestDB(t)
	CreateFolder("f1", "Customers", "teal")
	CreateFolder("f2", "Internal", "slate")
	if _, err := CreateFolder("f3", "customers", "grey"); err != ErrFolderNameTaken {
		t.Errorf("create a duplicate: %v", err)
	}
	if _, err := UpdateFolder("f2", "CUSTOMERS", ""); err != ErrFolderNameTaken {
		t.Errorf("rename to a duplicate: %v", err)
	}
	if f, err := UpdateFolder("f1", "customers", "purple"); err != nil || f.Name != "customers" || f.Color != "purple" {
		t.Errorf("recase and recolor its own name: %+v, %v", f, err)
	}
	if _, err := UpdateFolder("nope", "X", ""); err != ErrFolderNotFound {
		t.Errorf("update a missing folder: %v", err)
	}
}

// Chats from before activity_at get their last message as their last activity.
func TestFillActivityUsesTheLastMessage(t *testing.T) {
	setupTestDB(t)
	DB.Exec(`INSERT INTO sessions (id, config, created_at) VALUES
		('talked', '{}', '2026-01-01 00:00:00'), ('quiet', '{}', '2026-02-01 00:00:00')`)
	DB.Exec(`INSERT INTO messages (session_id, role, content, created_at) VALUES
		('talked', 'user', 'a', '2026-03-01 10:00:00'), ('talked', 'assistant', 'b', '2026-03-01 10:00:09')`)
	if err := fillActivity(); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"talked": "2026-03-01T10:00:09Z", "quiet": "2026-02-01T00:00:00Z"} {
		if got := listed(t, id).ActivityAt; got != want {
			t.Errorf("%s: activity_at %s, want %s", id, got, want)
		}
	}
	if got := ChatActivitySince(1772359200); len(got) != 1 || got[0].SessionID != "talked" {
		t.Errorf("activity since 2026-03-01 10:00: %+v", got)
	}
}

// Making a chat temporary restarts its 24 hours but isn't activity: its place
// in the list and its "new result" time stay where its last message put them.
func TestMakingTemporaryIsNotActivity(t *testing.T) {
	setupTestDB(t)
	newChat(t, "c1")
	DB.Exec(`UPDATE sessions SET activity_at = '2026-01-02 03:04:05' WHERE id = 'c1'`)
	if err := SetTemporary("c1", true); err != nil {
		t.Fatal(err)
	}
	s := listed(t, "c1")
	if s.ActivityAt != "2026-01-02T03:04:05Z" {
		t.Errorf("activity moved to %s", s.ActivityAt)
	}
	if s.ExpiresIn < 86000 {
		t.Errorf("%d s left, want about a day", s.ExpiresIn)
	}
	if due := TemporaryChatsDue(time.Now()); len(due) != 0 {
		t.Errorf("due right after being made temporary: %v", due)
	}
	if got := ChatActivitySince(time.Now().Add(-time.Hour).Unix()); len(got) != 0 {
		t.Errorf("reported as new activity: %+v", got)
	}
	SetTemporary("c1", false)
	if s := listed(t, "c1"); s.ActivityAt != "2026-01-02T03:04:05Z" {
		t.Errorf("keeping it moved its activity to %s", s.ActivityAt)
	}
}
