// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/opencodev2"
)

// A shared chat is read by coworkers, and its agent shouldn't bring the owner's
// other chats or notes into it. So while a chat is shared, a guest's turn gets
// none of the recall server's tools, and the owner's turns can't search past
// chats or notes. The rules are the session's own, set before each turn:
// opencode checks them after the agent's, so they hold whatever agent the
// chat uses, and the session's forks and subagents inherit them.
//
// This keeps out the tools the agent reaches for when someone asks about
// earlier work. It isn't a boundary: a guest's prompt still runs the owner's
// agent with the owner's other tools.
//
// A scheduled run reads notes and reminders but doesn't change them: nobody
// asked it to, and a run repeats.

// recallTools matches every tool of the recall server, as opencode names them.
const recallTools = "recall_*"

// lookups are the recall server's tools that bring in past chats and notes.
var lookups = []string{"recall_recall_*", "recall_memory_search"}

// recallWrites are the recall server's tools that change something.
var recallWrites = []string{"recall_reminder_add", "recall_reminder_update", "recall_memory_remember", "recall_memory_forget"}

func denyAll(actions []string) []opencodev2.PermissionRule {
	out := []opencodev2.PermissionRule{}
	for _, a := range actions {
		out = append(out, opencodev2.PermissionRule{Action: a, Resource: "*", Effect: "deny"})
	}
	return out
}

// Stand-ins that tests replace.
var (
	sessionPermissions    = opencodev2.SessionPermissions
	setSessionPermissions = opencodev2.SetSessionPermissions
	createSession         = opencodev2.CreateSession
	forkSession           = opencodev2.ForkSession
)

// appliedRules remembers, per opencode session, the rules of KWA's that it
// has, so an unchanged chat costs no request.
var appliedRules sync.Map

// sessionRules are the rules of KWA's a chat's session needs for a turn.
func sessionRules(shared, unattended, guest bool) []opencodev2.PermissionRule {
	switch {
	case shared && guest:
		return denyAll([]string{recallTools})
	case shared:
		return denyAll(lookups)
	case unattended:
		return denyAll(recallWrites)
	}
	return nil
}

// kwaRule reports whether a session rule is one of KWA's.
func kwaRule(r opencodev2.PermissionRule) bool { return strings.HasPrefix(r.Action, "recall_") }

func fingerprint(rules []opencodev2.PermissionRule) string {
	if len(rules) == 0 {
		return ""
	}
	b, _ := json.Marshal(rules)
	return string(b)
}

// withRules returns the session's rules with KWA's replaced by want, after
// the others so they win.
func withRules(current, want []opencodev2.PermissionRule) []opencodev2.PermissionRule {
	out := []opencodev2.PermissionRule{}
	for _, r := range current {
		if !kwaRule(r) {
			out = append(out, r)
		}
	}
	return append(out, want...)
}

// prepareSession gives the chat's opencode session the rules its sharing, or
// a scheduled run, calls for, before a turn, and returns the session to run in
// and whether to fork. A chat that needs rules and has no session of its own
// gets one first, created or forked with the rules, since a session that
// `opencode run` creates has none. When rules can't be applied, the turn
// doesn't run.
func prepareSession(sessionID, ocSession string, fork bool, dir string, unattended, guest bool) (string, bool, error) {
	shared := db.IsSessionShared(sessionID)
	want := sessionRules(shared, unattended, guest)
	if len(want) == 0 && (ocSession == "" || fork) {
		return ocSession, fork, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if len(want) > 0 && (ocSession == "" || fork) {
		var id string
		var err error
		if fork {
			id, err = forkSession(ctx, ocSession)
			if err == nil {
				err = applyRules(ctx, id, want)
			}
		} else {
			id, err = createSession(ctx, dir, want)
			if err == nil {
				appliedRules.Store(id, fingerprint(want))
			}
		}
		if err != nil {
			return "", false, fmt.Errorf("session rules: %w", err)
		}
		if err := db.SetOpencodeSession(sessionID, id); err != nil {
			return "", false, fmt.Errorf("session rules: %w", err)
		}
		return id, false, nil
	}

	if v, ok := appliedRules.Load(ocSession); ok && v.(string) == fingerprint(want) {
		return ocSession, false, nil
	}
	if err := applyRules(ctx, ocSession, want); err != nil {
		if len(want) > 0 {
			return "", false, fmt.Errorf("session rules: %w", err)
		}
		// Recall stays off in a chat that was shared until the next turn
		// manages it: harmless, so the turn goes ahead.
		return ocSession, false, nil
	}
	return ocSession, false, nil
}

// applyRules makes KWA's rules on the session want, keeping the others.
func applyRules(ctx context.Context, ocSession string, want []opencodev2.PermissionRule) error {
	current, err := sessionPermissions(ctx, ocSession)
	if err != nil {
		return err
	}
	have := []opencodev2.PermissionRule{}
	for _, r := range current {
		if kwaRule(r) {
			have = append(have, r)
		}
	}
	if fingerprint(have) != fingerprint(want) {
		if err := setSessionPermissions(ctx, ocSession, withRules(current, want)); err != nil {
			return err
		}
	}
	appliedRules.Store(ocSession, fingerprint(want))
	return nil
}
