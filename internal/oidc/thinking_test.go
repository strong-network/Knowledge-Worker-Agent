// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package oidc

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
)

const refusal = `{"type":"error","error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` +
	"`signature` in `thinking` block." + ` The block is bound to a different conversation."}}`

// chat is a request in a chat whose earlier turns hold thinking signed "old",
// in the shape opencode sends: tool steps, an instructions update, and the
// current turn's own thinking.
const chat = `{"model":"m","messages":[
 {"role":"user","content":"first"},
 {"role":"assistant","content":[{"type":"thinking","thinking":"","signature":"old-1"},{"type":"tool_use","id":"t1","name":"read","input":{"b":1,"a":2.50}}]},
 {"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"x <y> & z"}]},
 {"role":"assistant","content":[{"type":"redacted_thinking","data":"old-2"},{"type":"text","text":"done"}]},
 {"role":"assistant","content":[{"type":"thinking","thinking":"only this","signature":"old-3"}]},
 {"role":"system","content":"Instructions updated"},
 {"role":"user","content":"second"},
 {"role":"assistant","content":[{"type":"thinking","thinking":"","signature":"now"},{"type":"tool_use","id":"t2","name":"read","input":{}}]},
 {"role":"user","content":[{"type":"tool_result","tool_use_id":"t2","content":"ok"}]}
]}`

func TestWithoutThinkingDropsOnlyEarlierTurns(t *testing.T) {
	out, dropped, err := withoutThinking([]byte(chat), func(earlier bool, _ string) bool { return earlier })
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(dropped, []string{"old-1", "old-2", "old-3"}) {
		t.Errorf("dropped = %v", dropped)
	}
	s := string(out)
	for _, want := range []string{`"signature":"now"`, `"input":{"b":1,"a":2.50}`, `x <y> & z`, `"Instructions updated"`} {
		if !strings.Contains(s, want) {
			t.Errorf("lost %s: %s", want, s)
		}
	}
	if strings.Contains(s, "old-") {
		t.Errorf("earlier thinking kept: %s", s)
	}
	var req struct{ Messages []json.RawMessage }
	if err := json.Unmarshal(out, &req); err != nil || len(req.Messages) != 8 {
		t.Errorf("messages = %d (%v), want 8: the reply that was only thinking goes", len(req.Messages), err)
	}

	same, dropped, err := withoutThinking([]byte(chat), func(bool, string) bool { return false })
	if err != nil || dropped != nil || string(same) != chat {
		t.Errorf("with nothing to drop the body changed: %v %v", dropped, err)
	}
}

func TestRefusesThinkingReadsGzip(t *testing.T) {
	var z bytes.Buffer
	zw := gzip.NewWriter(&z)
	zw.Write([]byte(refusal))
	zw.Close()
	if !refusesThinking(z.Bytes(), http.Header{"Content-Encoding": {"gzip"}}) {
		t.Error("a gzipped refusal wasn't recognised")
	}
	if refusesThinking([]byte(`{"error":{"message":"Missing tier value"}}`), http.Header{}) {
		t.Error("another 400 was taken for a refusal")
	}
}

func TestProxyResendsWithoutRefusedThinking(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		switch {
		case strings.Contains(string(b), "tier"):
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"message":"Missing tier value"}}`)
		case strings.Contains(string(b), `"signature":"old`):
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, refusal)
		default:
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: ok\n\n")
		}
	}))
	defer upstream.Close()
	target, _ := url.Parse(upstream.URL)
	front := httptest.NewServer(&httputil.ReverseProxy{
		Rewrite:   func(r *httputil.ProxyRequest) { r.SetURL(target) },
		Transport: &thinkingRetry{next: http.DefaultTransport},
	})
	defer front.Close()

	send := func(body string) (int, string, []string) {
		mu.Lock()
		before := len(bodies)
		mu.Unlock()
		resp, err := http.Post(front.URL+"/v1/messages", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		got, _ := io.ReadAll(resp.Body)
		mu.Lock()
		defer mu.Unlock()
		return resp.StatusCode, string(got), slices.Clone(bodies[before:])
	}

	status, reply, seen := send(chat)
	if status != http.StatusOK || reply != "data: ok\n\n" || len(seen) != 2 {
		t.Fatalf("refused chat: status %d, reply %q, %d requests, want 200 after one retry", status, reply, len(seen))
	}
	if strings.Contains(seen[1], "old-") || !strings.Contains(seen[1], `"signature":"now"`) {
		t.Errorf("retry = %s", seen[1])
	}

	status, _, seen = send(chat)
	if status != http.StatusOK || len(seen) != 1 || strings.Contains(seen[0], "old-") {
		t.Errorf("the chat's next request: status %d, %d requests; the refused blocks should be left out up front", status, len(seen))
	}

	other := strings.Replace(chat, `"first"`, `"tier"`, 1)
	other = strings.ReplaceAll(other, `"old-`, `"other-`)
	status, reply, seen = send(other)
	if status != http.StatusBadRequest || reply != `{"error":{"message":"Missing tier value"}}` || len(seen) != 1 {
		t.Errorf("another 400: status %d, reply %q, %d requests; it should pass through", status, reply, len(seen))
	}

	current := `{"messages":[{"role":"user","content":"hi"},{"role":"assistant","content":[{"type":"thinking","signature":"old-now"},{"type":"tool_use","id":"t","name":"x","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":"r"}]}]}`
	status, _, seen = send(current)
	if status != http.StatusBadRequest || len(seen) != 1 {
		t.Errorf("refused thinking of the current turn: status %d, %d requests; it must be kept, so the refusal passes through", status, len(seen))
	}
}
