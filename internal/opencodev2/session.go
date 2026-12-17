// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package opencodev2

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

// PermissionRule is one rule of a session's own permissions. opencode checks
// them after the agent's, so a deny holds whatever the agent allows, and the
// session's forks and subagents inherit them. Action is a tool name or pattern
// ("recall_*"); the last rule that matches decides.
type PermissionRule struct {
	Action   string `json:"action"`
	Resource string `json:"resource"`
	Effect   string `json:"effect"`
}

func sessionPath(id string) string { return "/api/session/" + url.PathEscape(id) }

type sessionReply struct {
	Data struct {
		ID          string           `json:"id"`
		Permissions []PermissionRule `json:"permissions"`
	} `json:"data"`
}

// SessionPermissions returns the session's own permission rules.
func SessionPermissions(ctx context.Context, id string) ([]PermissionRule, error) {
	var resp sessionReply
	if err := Get(ctx, sessionPath(id), &resp); err != nil {
		return nil, err
	}
	return resp.Data.Permissions, nil
}

// SetSessionPermissions replaces the session's own permission rules.
func SetSessionPermissions(ctx context.Context, id string, rules []PermissionRule) error {
	if rules == nil {
		rules = []PermissionRule{}
	}
	base, password, err := Ensure(ctx)
	if err != nil {
		return err
	}
	return do(ctx, http.MethodPatch, base, password, sessionPath(id), map[string]any{"permissions": rules}, nil)
}

// CreateSession creates a session working in dir, with its own permission
// rules from the start, and returns its ID.
func CreateSession(ctx context.Context, dir string, rules []PermissionRule) (string, error) {
	if rules == nil {
		rules = []PermissionRule{}
	}
	var resp sessionReply
	body := map[string]any{"location": map[string]string{"directory": dir}, "permissions": rules}
	if err := Post(ctx, "/api/session", body, &resp); err != nil {
		return "", err
	}
	if resp.Data.ID == "" {
		return "", errors.New("opencode created a session without an ID")
	}
	return resp.Data.ID, nil
}

// ForkSession copies a session, its permission rules included, and returns the
// copy's ID.
func ForkSession(ctx context.Context, id string) (string, error) {
	var resp sessionReply
	if err := Post(ctx, sessionPath(id)+"/fork", map[string]any{}, &resp); err != nil {
		return "", err
	}
	if resp.Data.ID == "" {
		return "", errors.New("opencode forked a session without an ID")
	}
	return resp.Data.ID, nil
}

// compactionWindow is how far back LatestCompaction looks: a turn that
// compacts, then calls tools, leaves its compaction a few dozen entries back.
const compactionWindow = 60

// LatestCompaction returns the ID of the session's newest completed
// compaction among its recent history, or "" when there's none there. A
// failed compaction leaves the context as it was, so it doesn't count.
func LatestCompaction(ctx context.Context, id string) (string, error) {
	var resp struct {
		Data []struct {
			ID     string `json:"id"`
			Type   string `json:"type"`
			Status string `json:"status"`
		} `json:"data"`
	}
	if err := Get(ctx, sessionPath(id)+"/message?limit="+strconv.Itoa(compactionWindow), &resp); err != nil {
		return "", err
	}
	// Newest first.
	for _, m := range resp.Data {
		if m.Type == "compaction" && m.Status == "completed" {
			return m.ID, nil
		}
	}
	return "", nil
}
