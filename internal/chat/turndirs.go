// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"path/filepath"
	"sync"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/config"
)

// The folder each running turn works in. opencode runs a local connector,
// such as the recall server, once per folder, so a call from one names the
// chat by its folder.
var turnDirs sync.Map // session ID → *turnDir

type turnDir struct{ dir string }

// setTurnDir records a turn's folder, and returns what clears it: only its
// own entry, should the chat's next turn have started meanwhile.
func setTurnDir(sessionID, dir string) (clear func()) {
	e := &turnDir{filepath.Clean(dir)}
	turnDirs.Store(sessionID, e)
	return func() { turnDirs.CompareAndDelete(sessionID, e) }
}

// TurnIn returns the chat whose turn is running in dir, and the turn, when
// exactly one is: chats that share a folder, such as a project's, can't be
// told apart.
func TurnIn(dir string) (sessionID, turnID string) {
	dir = filepath.Clean(dir)
	found := 0
	turnDirs.Range(func(k, v any) bool {
		id := k.(string)
		if v.(*turnDir).dir != dir || !IsStreaming(id) {
			return true
		}
		found++
		sessionID = id
		if s := GetStream(id); s != nil {
			turnID = s.TurnID
		}
		return true
	})
	if found != 1 {
		return "", ""
	}
	return sessionID, turnID
}

// AppendToTurn adds a frame to a chat's running turn, for something KWA did
// on the turn's behalf. Nothing happens when no turn is running.
func AppendToTurn(sessionID string, frame map[string]any) {
	if s := GetStream(sessionID); s != nil && IsStreaming(sessionID) {
		s.Append(frame)
	}
}

// TurnContext returns what a chat's turn carries besides the preamble, such
// as the first turn's date and reminders and notes about the user, or "".
// ocSession is the opencode session the turn resumes, "" for a new one;
// prompt is what the user wrote. Set by the server at start.
var TurnContext = func(sessionID, ocSession, prompt string, cfg config.SessionConfig, guest, shared bool) string {
	return ""
}
