// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package connectoraccess

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/entra"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/layout"
)

// Tool is one tool a connector lists, as the server describes it.
type Tool struct {
	Name        string         `json:"name"`
	Title       string         `json:"title,omitempty"`
	Description string         `json:"description,omitempty"`
	Annotations map[string]any `json:"annotations,omitempty"`
}

type toolList struct {
	Listed time.Time `json:"listed"`
	Tools  []Tool    `json:"tools"`
}

// Stand-ins that tests replace.
var (
	tokenFor   = entra.Token
	httpClient = &http.Client{
		Timeout: 30 * time.Second,
		// The request carries the user's token: it goes to the connector's
		// address and nowhere a redirect points.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
)

var (
	toolsMu sync.Mutex
	// ErrNoToken is ListTools' answer for a connector KWA holds no token for.
	ErrNoToken = errors.New("Knowledge Worker Agent holds no sign-in for this connector")
)

func toolsDir() string { return filepath.Join(layout.System(), "connector-tools") }

func toolsPath(name string) (string, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	if !nameRe.MatchString(key) || strings.Contains(key, "..") {
		return "", false
	}
	return filepath.Join(toolsDir(), key+".json"), true
}

// savedTools returns the tools last listed for the connector, and when.
func savedTools(name string) ([]Tool, time.Time) {
	p, ok := toolsPath(name)
	if !ok {
		return nil, time.Time{}
	}
	toolsMu.Lock()
	defer toolsMu.Unlock()
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, time.Time{}
	}
	var l toolList
	if json.Unmarshal(b, &l) != nil {
		return nil, time.Time{}
	}
	return l.Tools, l.Listed
}

// ListTools asks the connector for its tools with Knowledge Worker Agent's
// token for it, and keeps the list. changed is true when the tools differ from
// the last list, which can change what the Access setting allows.
func ListTools(ctx context.Context, name string) (changed bool, err error) {
	p, ok := toolsPath(name)
	if !ok {
		return false, fmt.Errorf("connector name %q can't name a file", name)
	}
	url, token, ok := tokenFor(name)
	if !ok {
		return false, ErrNoToken
	}
	tools, err := listTools(ctx, url, token)
	if err != nil {
		return false, err
	}
	before, _ := savedTools(name)
	toolsMu.Lock()
	defer toolsMu.Unlock()
	if err := os.MkdirAll(toolsDir(), 0o700); err != nil {
		return false, err
	}
	b, _ := json.MarshalIndent(toolList{Listed: time.Now().UTC(), Tools: tools}, "", "  ")
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return false, err
	}
	if err := os.Rename(tmp, p); err != nil {
		return false, err
	}
	return !reflect.DeepEqual(before, tools), nil
}

// maxPages bounds how many pages of tools a server may answer with.
const maxPages = 20

// listTools lists a connector's tools: initialize, then tools/list, page by page.
func listTools(ctx context.Context, url, token string) ([]Tool, error) {
	s, err := open(ctx, url, token)
	if err != nil {
		return nil, err
	}
	defer s.close()
	var tools []Tool
	cursor := ""
	for page := 0; page < maxPages; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		res, err := s.call("tools/list", params)
		if err != nil {
			return nil, err
		}
		var r struct {
			Tools      []Tool `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if err := json.Unmarshal(res, &r); err != nil {
			return nil, fmt.Errorf("tools/list: %w", err)
		}
		tools = append(tools, r.Tools...)
		if cursor = r.NextCursor; cursor == "" {
			break
		}
	}
	return tools, nil
}

const protocolVersion = "2025-06-18"

// rpcResult finds the answer to request id in a JSON body or an event stream.
func rpcResult(raw []byte, contentType string, id int) (json.RawMessage, error) {
	type message struct {
		ID     *int            `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	answer := func(m message) (json.RawMessage, bool, error) {
		if m.ID == nil || *m.ID != id {
			return nil, false, nil
		}
		if m.Error != nil {
			return nil, true, errors.New(m.Error.Message)
		}
		return m.Result, true, nil
	}
	if !strings.Contains(contentType, "text/event-stream") {
		var m message
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		if r, ok, err := answer(m); ok {
			return r, err
		}
		return nil, errors.New("no answer")
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data:")
		if !ok {
			continue
		}
		var m message
		if json.Unmarshal([]byte(strings.TrimSpace(data)), &m) != nil {
			continue
		}
		if r, ok, err := answer(m); ok {
			return r, err
		}
	}
	return nil, errors.New("no answer")
}

// listAfterToken lists a connector's tools when it gets a new token, and
// applies the Access settings again when the rules opencode has are out of
// date: the tools changed, or the connector has just joined a sign-in.
func listAfterToken(server string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	changed, err := ListTools(ctx, server)
	if err != nil {
		log.Printf("[access] %s: list tools: %v", server, err)
	}
	if changed || stale() {
		applyLater()
	}
}
