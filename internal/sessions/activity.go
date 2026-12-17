// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package sessions

import (
	"net/http"
	"strconv"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/chat"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
)

// chatActivity is what the chat list and the tabs show about a chat's state.
type chatActivity struct {
	SessionID string `json:"session_id"`
	// ActivityAt is the last activity in unix seconds; 0 when it's before since.
	ActivityAt int64 `json:"activity_at,omitempty"`
	// Replied says, with ActivityAt, that the assistant has replied in the
	// chat: one that's only been made has no result yet.
	Replied bool `json:"replied,omitempty"`
	Running bool `json:"running"`
	Waiting bool `json:"waiting"`
	// What a waiting chat waits for: the agent's first question, or the
	// connector to sign in to.
	Question string `json:"question,omitempty"`
	SignIn   string `json:"sign_in,omitempty"`
}

// HandleActivity serves GET /api/sessions/activity?since=<unix seconds>: the
// chats with activity since then, and every chat whose turn is running or
// waiting on the owner, with what it waits for. "now" is the since to send
// next. A chat's waiting state is kept in memory, so a server restart forgets
// it.
func HandleActivity(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	now := time.Now().Unix()
	byID := map[string]*chatActivity{}
	out := []*chatActivity{}
	for _, a := range db.ChatActivitySince(since) {
		row := &chatActivity{SessionID: a.SessionID, ActivityAt: a.At, Replied: a.Replied}
		byID[a.SessionID] = row
		out = append(out, row)
	}
	chat.Streams.Range(func(k, _ any) bool {
		id := k.(string)
		running := chat.IsStreaming(id)
		wait, waiting := chat.WaitingFor(id)
		if !running && !waiting {
			return true
		}
		row := byID[id]
		if row == nil {
			row = &chatActivity{SessionID: id}
			byID[id] = row
			out = append(out, row)
		}
		row.Running, row.Waiting = running, waiting
		row.Question, row.SignIn = wait.Question, wait.SignIn
		return true
	})
	writeJSON(w, http.StatusOK, map[string]any{"now": now, "sessions": out})
}
