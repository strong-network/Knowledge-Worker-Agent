// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package db

import (
	"strings"
	"time"
)

// MemoryEntry is a note about the user (internal/memory).
//
//   - Kind: preference | fact | decision | activity.
//   - Origin: user | asked | agent.
//   - State: active | proposed | superseded | expired | deleted.
//   - Triggers: words that make it relevant to a message, comma-separated.
type MemoryEntry struct {
	ID           int64  `json:"id"`
	Kind         string `json:"kind"`
	Text         string `json:"text"`
	Triggers     string `json:"triggers"`
	Importance   int    `json:"importance"`
	Origin       string `json:"origin"`
	SessionID    string `json:"session_id,omitempty"`
	ChatTitle    string `json:"chat_title,omitempty"`
	TurnID       string `json:"turn_id,omitempty"`
	ProjectID    string `json:"project_id,omitempty"`
	State        string `json:"state"`
	ExpiresAt    string `json:"expires_at,omitempty"`
	SupersededBy int64  `json:"superseded_by,omitempty"`
	// Replaces is, for a proposal, the note it would take the place of.
	Replaces int64 `json:"replaces,omitempty"`
	// Scope is where a preference or fact comes into chats: "about" (with
	// the profile, in every chat; "" before scopes) or "topic" (when a
	// message matches its triggers). Decisions and activities are by topic.
	Scope string `json:"scope,omitempty"`
	// Internal marks what shouldn't leave the company, such as a roadmap
	// or a commitment to a customer.
	Internal  bool   `json:"internal,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

const memoryColumns = `id, kind, text, triggers, importance, origin, session_id, chat_title, turn_id, project_id, state, expires_at, superseded_by, replaces, scope, internal, created_at, updated_at`

func scanMemory(row rowScanner) (*MemoryEntry, error) {
	var e MemoryEntry
	if err := row.Scan(&e.ID, &e.Kind, &e.Text, &e.Triggers, &e.Importance, &e.Origin, &e.SessionID, &e.ChatTitle,
		&e.TurnID, &e.ProjectID, &e.State, &e.ExpiresAt, &e.SupersededBy, &e.Replaces, &e.Scope, &e.Internal, &e.CreatedAt, &e.UpdatedAt); err != nil {
		return nil, err
	}
	return &e, nil
}

// CreateMemory inserts an entry and returns its ID.
func CreateMemory(e MemoryEntry) (int64, error) {
	// CreatedAt, when set, dates the note, such as one learned from an older
	// chat; otherwise it's now.
	created := ""
	if t, err := time.Parse(time.RFC3339, e.CreatedAt); err == nil {
		created = t.UTC().Format("2006-01-02 15:04:05")
	}
	res, err := DB.Exec(`INSERT INTO memory_entries (kind, text, triggers, importance, origin, session_id, chat_title, turn_id, project_id, state, expires_at, replaces, scope, internal, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, COALESCE(NULLIF(?, ''), CURRENT_TIMESTAMP))`,
		e.Kind, e.Text, e.Triggers, e.Importance, e.Origin, e.SessionID, e.ChatTitle, e.TurnID, e.ProjectID, e.State, e.ExpiresAt, e.Replaces, e.Scope, e.Internal, created)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// GetMemory returns one entry, or nil.
func GetMemory(id int64) *MemoryEntry {
	e, err := scanMemory(DB.QueryRow(`SELECT `+memoryColumns+` FROM memory_entries WHERE id = ?`, id))
	if err != nil {
		return nil
	}
	return e
}

// UpdateMemory writes an entry's changeable fields.
func UpdateMemory(e MemoryEntry) error {
	_, err := DB.Exec(`UPDATE memory_entries SET kind = ?, text = ?, triggers = ?, importance = ?, origin = ?, state = ?,
		expires_at = ?, superseded_by = ?, scope = ?, internal = ?, updated_at = ? WHERE id = ?`,
		e.Kind, e.Text, e.Triggers, e.Importance, e.Origin, e.State, e.ExpiresAt, e.SupersededBy, e.Scope, e.Internal,
		time.Now().UTC().Format(time.RFC3339), e.ID)
	return err
}

// ListMemory returns the entries in the given states, or all, newest first.
// Never returns nil.
func ListMemory(states ...string) []MemoryEntry {
	q := `SELECT ` + memoryColumns + ` FROM memory_entries`
	args := []any{}
	if len(states) > 0 {
		q += ` WHERE state IN (?` + strings.Repeat(",?", len(states)-1) + `)`
		for _, s := range states {
			args = append(args, s)
		}
	}
	rows, err := DB.Query(q+` ORDER BY id DESC`, args...)
	if err != nil {
		return []MemoryEntry{}
	}
	defer rows.Close()
	out := []MemoryEntry{}
	for rows.Next() {
		if e, err := scanMemory(rows); err == nil {
			out = append(out, *e)
		}
	}
	return out
}

// ListChatMemory returns the entries a chat added, in any state.
func ListChatMemory(sessionID string) []MemoryEntry {
	rows, err := DB.Query(`SELECT `+memoryColumns+` FROM memory_entries WHERE session_id = ? ORDER BY id`, sessionID)
	if err != nil {
		return []MemoryEntry{}
	}
	defer rows.Close()
	out := []MemoryEntry{}
	for rows.Next() {
		if e, err := scanMemory(rows); err == nil {
			out = append(out, *e)
		}
	}
	return out
}

// DeleteAllMemory removes every entry.
func DeleteAllMemory() error {
	_, err := DB.Exec(`DELETE FROM memory_entries`)
	return err
}

// PurgeMemory removes deleted and superseded entries changed before the
// cutoff, and expires the active ones whose time has come.
func PurgeMemory(before, now time.Time) {
	DB.Exec(`DELETE FROM memory_entries WHERE state IN ('deleted', 'superseded', 'expired') AND julianday(updated_at) < julianday(?)`,
		before.UTC().Format("2006-01-02 15:04:05"))
	DB.Exec(`UPDATE memory_entries SET state = 'expired', updated_at = ? WHERE state = 'active' AND expires_at != '' AND expires_at < ?`,
		now.UTC().Format(time.RFC3339), now.UTC().Format(time.RFC3339))
}

// SessionTitleAndProject returns a chat's name and project, or "".
func SessionTitleAndProject(sessionID string) (title, projectID string) {
	if cfg, err := GetSessionConfig(sessionID); err == nil {
		title = cfg.Label
	}
	DB.QueryRow(`SELECT COALESCE(project_id, '') FROM sessions WHERE id = ?`, sessionID).Scan(&projectID)
	return title, projectID
}

// ChatContextRecord is what KWA has put into a chat's context besides the
// user's messages.
type ChatContextRecord struct {
	SessionID string
	// BlockSentAt is when the first-turn block was last sent, in unix seconds.
	BlockSentAt int64
	// Compaction is the opencode session's newest compaction then.
	Compaction string
	// ProfileHash and ProfileTurn are the profile last sent and the turn.
	ProfileHash string
	ProfileTurn int
	// Turns counts the owner's turns.
	Turns int
	// Sent lists the notes sent since the last compaction, comma-separated.
	Sent string
	// Used lists every note and reminder the chat ever got, comma-separated.
	Used string
}

// GetChatContext returns a chat's record; a chat without one has zeros.
func GetChatContext(sessionID string) ChatContextRecord {
	r := ChatContextRecord{SessionID: sessionID}
	DB.QueryRow(`SELECT block_sent_at, compaction, profile_hash, profile_turn, turns, sent, used FROM chat_context WHERE session_id = ?`, sessionID).
		Scan(&r.BlockSentAt, &r.Compaction, &r.ProfileHash, &r.ProfileTurn, &r.Turns, &r.Sent, &r.Used)
	return r
}

// SaveChatContext writes a chat's record.
func SaveChatContext(r ChatContextRecord) error {
	_, err := DB.Exec(`INSERT INTO chat_context (session_id, block_sent_at, compaction, profile_hash, profile_turn, turns, sent, used)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(session_id) DO UPDATE SET block_sent_at = excluded.block_sent_at, compaction = excluded.compaction,
			profile_hash = excluded.profile_hash, profile_turn = excluded.profile_turn, turns = excluded.turns,
			sent = excluded.sent, used = excluded.used`,
		r.SessionID, r.BlockSentAt, r.Compaction, r.ProfileHash, r.ProfileTurn, r.Turns, r.Sent, r.Used)
	return err
}

// RecordTurnTools keeps the names of the tools a turn used.
func RecordTurnTools(sessionID, turnID string, tools []string) error {
	_, err := DB.Exec(`INSERT INTO turn_tools (turn_id, session_id, tools) VALUES (?, ?, ?)
		ON CONFLICT(turn_id) DO UPDATE SET tools = excluded.tools`, turnID, sessionID, strings.Join(tools, ","))
	return err
}

// TurnTools returns the tools each of a chat's turns used, by turn.
func TurnTools(sessionID string) map[string][]string {
	out := map[string][]string{}
	rows, err := DB.Query(`SELECT turn_id, tools FROM turn_tools WHERE session_id = ?`, sessionID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var turn, tools string
		if rows.Scan(&turn, &tools) == nil {
			out[turn] = nil
			if tools != "" {
				out[turn] = strings.Split(tools, ",")
			}
		}
	}
	return out
}

// MessagesAfter returns a chat's messages after the given ID, oldest first.
func MessagesAfter(sessionID string, afterID int64) []ChatMessage {
	out := []ChatMessage{}
	for _, m := range GetMessages(sessionID) {
		if m.ID > afterID {
			out = append(out, m)
		}
	}
	return out
}

// MemoryReadTo returns the last message memory has read in a chat.
func MemoryReadTo(sessionID string) int64 {
	var id int64
	DB.QueryRow(`SELECT read_to FROM chat_context WHERE session_id = ?`, sessionID).Scan(&id)
	return id
}

// SetMemoryReadTo records the last message memory has read in a chat.
func SetMemoryReadTo(sessionID string, id int64) error {
	_, err := DB.Exec(`INSERT INTO chat_context (session_id, read_to) VALUES (?, ?)
		ON CONFLICT(session_id) DO UPDATE SET read_to = excluded.read_to`, sessionID, id)
	return err
}

// memoryBaselineKey records that memory started reading chats after what
// they had then: their history from before isn't read.
const memoryBaselineKey = "memory_read_baseline"

// SetMemoryBaseline marks every chat read up to its last message, once.
func SetMemoryBaseline() error {
	if _, done := metaGet(memoryBaselineKey); done {
		return nil
	}
	if err := MarkMemoryRead(); err != nil {
		return err
	}
	return metaSet(memoryBaselineKey, "1")
}

// MarkMemoryRead records every message so far as read, so memory never
// reads them: those from before it existed, or while it was off.
func MarkMemoryRead() error {
	_, err := DB.Exec(`INSERT INTO chat_context (session_id, read_to)
		SELECT m.session_id, MAX(m.id) FROM messages m
		LEFT JOIN chat_context c ON c.session_id = m.session_id
		GROUP BY m.session_id
		HAVING MAX(m.id) > COALESCE(MAX(c.read_to), 0)
		ON CONFLICT(session_id) DO UPDATE SET read_to = excluded.read_to`)
	return err
}

// ChatsToRead returns chats with messages memory hasn't read, whose last
// message is before idleSince: not temporary chats, nor scheduled runs'.
func ChatsToRead(idleSince time.Time, limit int) []string {
	rows, err := DB.Query(`
		SELECT s.id FROM sessions s
		JOIN messages m ON m.session_id = s.id
		LEFT JOIN chat_context c ON c.session_id = s.id
		WHERE m.id > COALESCE(c.read_to, 0)
		  AND NOT (`+isTemporary+`)
		  AND s.id NOT IN (SELECT session_id FROM task_runs)
		GROUP BY s.id
		HAVING julianday(MAX(m.created_at)) < julianday(?)
		ORDER BY MAX(m.id)
		LIMIT ?`, idleSince.UTC().Format("2006-01-02 15:04:05"), limit)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}

// MemoryChange is one change memory made on its own.
type MemoryChange struct {
	ID         int64  `json:"id"`
	Action     string `json:"action"`
	EntryID    int64  `json:"entry_id"`
	ReplacedID int64  `json:"replaced_id,omitempty"`
	SessionID  string `json:"session_id,omitempty"`
	ChatTitle  string `json:"chat_title,omitempty"`
	Undone     bool   `json:"undone"`
	CreatedAt  string `json:"created_at"`
	// Batch groups the changes of one run that Undo takes back together,
	// such as learning from past chats.
	Batch string `json:"batch,omitempty"`
}

// AddMemoryChange records a change memory made on its own.
func AddMemoryChange(c MemoryChange) error {
	_, err := DB.Exec(`INSERT INTO memory_history (action, entry_id, replaced_id, session_id, chat_title, batch) VALUES (?, ?, ?, ?, ?, ?)`,
		c.Action, c.EntryID, c.ReplacedID, c.SessionID, c.ChatTitle, c.Batch)
	return err
}

const memoryChangeColumns = `id, action, entry_id, replaced_id, session_id, chat_title, undone,
	strftime('%Y-%m-%dT%H:%M:%SZ', created_at), batch`

func scanMemoryChange(row rowScanner) (*MemoryChange, error) {
	var c MemoryChange
	var undone int
	if err := row.Scan(&c.ID, &c.Action, &c.EntryID, &c.ReplacedID, &c.SessionID, &c.ChatTitle, &undone, &c.CreatedAt, &c.Batch); err != nil {
		return nil, err
	}
	c.Undone = undone != 0
	return &c, nil
}

func queryMemoryChanges(q string, args ...any) []MemoryChange {
	rows, err := DB.Query(q, args...)
	if err != nil {
		return []MemoryChange{}
	}
	defer rows.Close()
	out := []MemoryChange{}
	for rows.Next() {
		if c, err := scanMemoryChange(rows); err == nil {
			out = append(out, *c)
		}
	}
	return out
}

// CountLearned counts the notes learned in the background since since, in
// any state, so a dismissed or deleted one still counts: in one chat, or in
// all when sessionID is "". A learned note the user accepted or edited is
// theirs now, but came from a chat all the same; one they asked for has the
// turn it was asked in, which a learned one never has.
func CountLearned(sessionID string, since time.Time) int {
	q := `SELECT COUNT(*) FROM memory_entries WHERE session_id != '' AND turn_id = '' AND origin IN ('agent', 'user')
		AND julianday(created_at) >= julianday(?)`
	args := []any{since.UTC().Format("2006-01-02 15:04:05")}
	if sessionID != "" {
		q += ` AND session_id = ?`
		args = append(args, sessionID)
	}
	var n int
	DB.QueryRow(q, args...).Scan(&n)
	return n
}

// ListMemoryBatch returns the changes of one batch, oldest first.
func ListMemoryBatch(batch string) []MemoryChange {
	if batch == "" {
		return []MemoryChange{}
	}
	return queryMemoryChanges(`SELECT `+memoryChangeColumns+` FROM memory_history WHERE batch = ? ORDER BY id`, batch)
}

// MemoryImportChats returns the chats whose owner's messages since since
// memory marked read without reading, because they're from before memory
// read chats: within the chat's read_to, and with no record of their turn's
// tools (turns since have one, read or not). Not temporary chats, nor
// scheduled runs'. The chat least recently written in comes first.
func MemoryImportChats(since time.Time) []string {
	rows, err := DB.Query(`
		SELECT s.id FROM sessions s
		JOIN messages m ON m.session_id = s.id
		JOIN chat_context c ON c.session_id = s.id AND m.id <= c.read_to
		LEFT JOIN turn_tools t ON t.turn_id = m.turn_id AND m.turn_id != ''
		WHERE m.role = 'user' AND COALESCE(m.author_id, '') = '' AND t.turn_id IS NULL
		  AND julianday(m.created_at) >= julianday(?)
		  AND NOT (`+isTemporary+`)
		  AND s.id NOT IN (SELECT session_id FROM task_runs)
		GROUP BY s.id
		ORDER BY MAX(m.created_at), s.id`, since.UTC().Format("2006-01-02 15:04:05"))
	if err != nil {
		return []string{}
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}

// OwnerMessagesSince returns what the owner wrote since a time, newest
// first, at most limit messages: not guests' messages.
func OwnerMessagesSince(since time.Time, limit int) []string {
	rows, err := DB.Query(`SELECT content FROM messages
		WHERE role = 'user' AND COALESCE(author_id, '') = '' AND julianday(created_at) >= julianday(?)
		ORDER BY id DESC LIMIT ?`, since.UTC().Format("2006-01-02 15:04:05"), limit)
	if err != nil {
		return []string{}
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if rows.Scan(&s) == nil {
			out = append(out, s)
		}
	}
	return out
}

// ChatTitlesSince returns the names of the chats the owner wrote in since a
// time, the latest first, at most limit: not temporary chats or scheduled
// runs, nor chats without a name.
func ChatTitlesSince(since time.Time, limit int) []string {
	rows, err := DB.Query(`
		SELECT COALESCE(json_extract(s.config, '$.label'), '') AS title FROM sessions s
		JOIN messages m ON m.session_id = s.id
		WHERE m.role = 'user' AND COALESCE(m.author_id, '') = '' AND julianday(m.created_at) >= julianday(?)
		  AND NOT (`+isTemporary+`)
		  AND s.id NOT IN (SELECT session_id FROM task_runs)
		GROUP BY s.id
		HAVING title != ''
		ORDER BY julianday(MAX(m.created_at)) DESC, s.id
		LIMIT ?`, since.UTC().Format("2006-01-02 15:04:05"), limit)
	if err != nil {
		return []string{}
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if rows.Scan(&s) == nil {
			out = append(out, s)
		}
	}
	return out
}

// ListMemoryChanges returns the changes since a time, newest first.
func ListMemoryChanges(since time.Time) []MemoryChange {
	return queryMemoryChanges(`SELECT `+memoryChangeColumns+` FROM memory_history
		WHERE julianday(created_at) >= julianday(?) ORDER BY id DESC`, since.UTC().Format("2006-01-02 15:04:05"))
}

// GetMemoryChange returns one change, or nil.
func GetMemoryChange(id int64) *MemoryChange {
	c, err := scanMemoryChange(DB.QueryRow(`SELECT `+memoryChangeColumns+` FROM memory_history WHERE id = ?`, id))
	if err != nil {
		return nil
	}
	return c
}

// SetMemoryChangeUndone marks a change undone.
func SetMemoryChangeUndone(id int64) error {
	_, err := DB.Exec(`UPDATE memory_history SET undone = 1 WHERE id = ?`, id)
	return err
}

// PurgeMemoryHistory removes changes older than the cutoff.
func PurgeMemoryHistory(before time.Time) {
	DB.Exec(`DELETE FROM memory_history WHERE julianday(created_at) < julianday(?)`, before.UTC().Format("2006-01-02 15:04:05"))
}
