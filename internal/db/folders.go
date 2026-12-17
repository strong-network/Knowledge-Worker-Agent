// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// Folders in the chat list: Starred is the favorite flag in a chat's config,
// a folder of the user's own is sessions.folder_id, and a chat with neither is
// in Recent. A chat is in one of them; MoveChat keeps it that way.

// FolderStarred is the move target for Starred.
const FolderStarred = "starred"

var (
	ErrFolderNotFound  = errors.New("folder not found")
	ErrFolderNameTaken = errors.New("folder name taken")
	ErrChatNotFound    = errors.New("chat not found")
	ErrChatTemporary   = errors.New("chat is temporary")
)

// ChatFolder is a folder the user made, with how many chats are in it.
type ChatFolder struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	CreatedAt string `json:"created_at"`
	Chats     int    `json:"chats"`
}

const chatFoldersSchema = `
	CREATE TABLE IF NOT EXISTS chat_folders (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		color TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_sessions_folder ON sessions(folder_id);
`

// fillActivity gives the chats from before activity_at existed their last
// message as their last activity, so the chat list can sort by it. Temporary
// chats got theirs from startTemporaryClocks, which runs first.
func fillActivity() error {
	_, err := DB.Exec(`UPDATE sessions SET activity_at = COALESCE(
		(SELECT MAX(m.created_at) FROM messages m WHERE m.session_id = sessions.id), created_at)
		WHERE activity_at IS NULL`)
	return err
}

func ListFolders() []ChatFolder {
	rows, err := DB.Query(`
		SELECT f.id, f.name, f.color, f.created_at,
			(SELECT COUNT(*) FROM sessions s WHERE s.folder_id = f.id)
		FROM chat_folders f ORDER BY f.created_at, f.rowid`)
	if err != nil {
		return []ChatFolder{}
	}
	defer rows.Close()
	out := []ChatFolder{}
	for rows.Next() {
		var f ChatFolder
		if rows.Scan(&f.ID, &f.Name, &f.Color, &f.CreatedAt, &f.Chats) == nil {
			out = append(out, f)
		}
	}
	return out
}

func GetFolder(id string) (ChatFolder, error) {
	var f ChatFolder
	err := DB.QueryRow(`
		SELECT f.id, f.name, f.color, f.created_at,
			(SELECT COUNT(*) FROM sessions s WHERE s.folder_id = f.id)
		FROM chat_folders f WHERE f.id = ?`, id).Scan(&f.ID, &f.Name, &f.Color, &f.CreatedAt, &f.Chats)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrFolderNotFound
	}
	return f, err
}

// nameTaken reports whether another folder already has the name, ignoring case.
func nameTaken(tx *sql.Tx, name, except string) (bool, error) {
	rows, err := tx.Query(`SELECT id, name FROM chat_folders`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, n string
		if err := rows.Scan(&id, &n); err != nil {
			return false, err
		}
		if id != except && strings.EqualFold(n, name) {
			return true, nil
		}
	}
	return false, rows.Err()
}

// CreateFolder adds a folder. The caller checks the name and color.
func CreateFolder(id, name, color string) (ChatFolder, error) {
	tx, err := DB.Begin()
	if err != nil {
		return ChatFolder{}, err
	}
	defer tx.Rollback()
	if taken, err := nameTaken(tx, name, ""); err != nil {
		return ChatFolder{}, err
	} else if taken {
		return ChatFolder{}, ErrFolderNameTaken
	}
	if _, err := tx.Exec(`INSERT INTO chat_folders (id, name, color) VALUES (?, ?, ?)`, id, name, color); err != nil {
		return ChatFolder{}, err
	}
	if err := tx.Commit(); err != nil {
		return ChatFolder{}, err
	}
	return GetFolder(id)
}

// UpdateFolder renames or recolors a folder; an empty value keeps what it is.
func UpdateFolder(id, name, color string) (ChatFolder, error) {
	tx, err := DB.Begin()
	if err != nil {
		return ChatFolder{}, err
	}
	defer tx.Rollback()
	var exists int
	tx.QueryRow(`SELECT COUNT(*) FROM chat_folders WHERE id = ?`, id).Scan(&exists)
	if exists == 0 {
		return ChatFolder{}, ErrFolderNotFound
	}
	if name != "" {
		if taken, err := nameTaken(tx, name, id); err != nil {
			return ChatFolder{}, err
		} else if taken {
			return ChatFolder{}, ErrFolderNameTaken
		}
		if _, err := tx.Exec(`UPDATE chat_folders SET name = ? WHERE id = ?`, name, id); err != nil {
			return ChatFolder{}, err
		}
	}
	if color != "" {
		if _, err := tx.Exec(`UPDATE chat_folders SET color = ? WHERE id = ?`, color, id); err != nil {
			return ChatFolder{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return ChatFolder{}, err
	}
	return GetFolder(id)
}

// DeleteFolder deletes a folder and moves its chats to Recent. It returns how
// many chats moved.
func DeleteFolder(id string) (int, error) {
	tx, err := DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM chat_folders WHERE id = ?`, id)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, ErrFolderNotFound
	}
	res, err = tx.Exec(`UPDATE sessions SET folder_id = NULL WHERE folder_id = ?`, id)
	if err != nil {
		return 0, err
	}
	moved, _ := res.RowsAffected()
	return int(moved), tx.Commit()
}

// MoveChat puts a chat in Starred (FolderStarred), a folder of the user's own
// (its ID) or Recent (""). Moving doesn't count as activity and leaves
// updated_at alone. A temporary chat can't be moved until it's kept.
func MoveChat(sessionID, target string) error {
	tx, err := DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw string
	if err := tx.QueryRow(`SELECT config FROM sessions WHERE id = ?`, sessionID).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrChatNotFound
		}
		return err
	}
	// The config is rewritten as stored, not through SessionConfig, so fields
	// this release doesn't know about are kept.
	cfg := map[string]any{}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&cfg); err != nil {
		return err
	}
	if t, _ := cfg["temporary"].(bool); t {
		return ErrChatTemporary
	}
	var folder any
	switch target {
	case FolderStarred, "":
	default:
		var n int
		tx.QueryRow(`SELECT COUNT(*) FROM chat_folders WHERE id = ?`, target).Scan(&n)
		if n == 0 {
			return ErrFolderNotFound
		}
		folder = target
	}
	cfg["favorite"] = target == FolderStarred
	cfg["pinned"] = false
	out, _ := json.Marshal(cfg)
	if _, err := tx.Exec(`UPDATE sessions SET config = ?, folder_id = ? WHERE id = ?`, string(out), folder, sessionID); err != nil {
		return err
	}
	return tx.Commit()
}

// ClearChatFolder takes a chat out of its folder, as starring it from the
// header or making it temporary does.
func ClearChatFolder(sessionID string) {
	DB.Exec(`UPDATE sessions SET folder_id = NULL WHERE id = ?`, sessionID)
}

// ChatActivity is a chat's last activity, in unix seconds, and whether the
// assistant has replied in it.
type ChatActivity struct {
	SessionID string
	At        int64
	Replied   bool
}

// ChatActivitySince lists the chats whose last activity is at or after since
// (unix seconds); 0 lists them all.
func ChatActivitySince(since int64) []ChatActivity {
	rows, err := DB.Query(`SELECT s.id, `+lastActivity+`,
		EXISTS (SELECT 1 FROM messages m WHERE m.session_id = s.id AND m.role = 'assistant')
		FROM sessions s WHERE `+lastActivity+` >= ?`, since)
	if err != nil {
		return []ChatActivity{}
	}
	defer rows.Close()
	out := []ChatActivity{}
	for rows.Next() {
		var a ChatActivity
		if rows.Scan(&a.SessionID, &a.At, &a.Replied) == nil {
			out = append(out, a)
		}
	}
	return out
}
