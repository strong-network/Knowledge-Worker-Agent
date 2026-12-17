// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package connectoraccess

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/entra"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/mcp"
)

// Stand-ins that tests replace.
var (
	remoteURL   = mcp.RemoteURL
	signInState = entra.Status
)

// agent365Host serves Microsoft's MCP servers for agents.
const agent365Host = "agent365.svc.cloud.microsoft"

// isMicrosoftServer tells the address of Microsoft's MCP server for agents
// called server, such as mcp_CalendarTools, whose tools KWA knows.
func isMicrosoftServer(raw, server string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Hostname(), agent365Host) {
		return false
	}
	return strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/servers/"+server)
}

// Microsoft returns the connector for Microsoft's MCP server called server
// that KWA can call itself: turned on, at Microsoft's address, in a
// Microsoft sign-in KWA holds that works. ok is false when there's none.
func Microsoft(server string) (name string, ok bool) {
	for _, c := range connectors() {
		if !c.Enabled {
			continue
		}
		if u, ok := remoteURL(c.Name); !ok || !isMicrosoftServer(u, server) {
			continue
		}
		if st, ok := signInState(c.Name); !ok || st.Failed != "" {
			continue
		}
		return c.Name, true
	}
	return "", false
}

// session speaks just enough MCP over streamable HTTP for Knowledge Worker
// Agent's own calls to a connector, with its own token: never the agent's.
type session struct {
	ctx        context.Context
	url, token string
	id         string
	next       int
}

// open initializes a session.
func open(ctx context.Context, url, token string) (*session, error) {
	s := &session{ctx: ctx, url: url, token: token}
	if _, err := s.call("initialize", map[string]any{
		"protocolVersion": protocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "knowledge-worker-agent", "version": "1"},
	}); err != nil {
		return nil, err
	}
	_, _ = s.send(0, "notifications/initialized", nil)
	return s, nil
}

// call sends a request and returns its result.
func (s *session) call(method string, params any) (json.RawMessage, error) {
	s.next++
	return s.send(s.next, method, params)
}

// send posts a message; an id of 0 makes it a notification, with no answer.
func (s *session) send(id int, method string, params any) (json.RawMessage, error) {
	msg := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		msg["params"] = params
	}
	if id > 0 {
		msg["id"] = id
	}
	body, _ := json.Marshal(msg)
	req, err := http.NewRequestWithContext(s.ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", protocolVersion)
	if s.id != "" {
		req.Header.Set("Mcp-Session-Id", s.id)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if v := resp.Header.Get("Mcp-Session-Id"); v != "" {
		s.id = v
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%s: HTTP %d", method, resp.StatusCode)
	}
	if id == 0 {
		return nil, nil
	}
	return rpcResult(raw, resp.Header.Get("Content-Type"), id)
}

// close ends the session on the server.
func (s *session) close() {
	if s.id == "" {
		return
	}
	if req, err := http.NewRequestWithContext(s.ctx, http.MethodDelete, s.url, nil); err == nil {
		req.Header.Set("Authorization", "Bearer "+s.token)
		req.Header.Set("Mcp-Session-Id", s.id)
		if resp, err := httpClient.Do(req); err == nil {
			resp.Body.Close()
		}
	}
}

// CallTool calls one of a connector's tools with Knowledge Worker Agent's own
// token for it, for work KWA does itself rather than the agent, such as
// adding a reminder to a calendar. It returns the tool's text, and failed
// when the tool answered that it failed.
func CallTool(ctx context.Context, name, tool string, args map[string]any) (text string, failed bool, err error) {
	url, token, ok := tokenFor(name)
	if !ok {
		return "", false, ErrNoToken
	}
	s, err := open(ctx, url, token)
	if err != nil {
		return "", false, err
	}
	defer s.close()
	res, err := s.call("tools/call", map[string]any{"name": tool, "arguments": args})
	if err != nil {
		return "", false, err
	}
	var r struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(res, &r); err != nil {
		return "", false, fmt.Errorf("tools/call: %w", err)
	}
	var parts []string
	for _, c := range r.Content {
		if c.Type == "text" {
			parts = append(parts, c.Text)
		}
	}
	return strings.Join(parts, "\n"), r.IsError, nil
}

// Capped reports whether the connector's configuration caps it at reading:
// nothing, not the agent nor Knowledge Worker Agent itself, may change
// anything through it.
func Capped(name string) bool {
	c, ok := find(name)
	return ok && c.capped()
}
