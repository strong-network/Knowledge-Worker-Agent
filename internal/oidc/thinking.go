// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package oidc

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"io"
	"log"
	"maps"
	"net/http"
	"strings"
	"sync"
)

// Anthropic's API binds a signed thinking block to the system prompt and tools
// it was made with, and refuses it once they differ, as they do in a chat that
// began under an earlier opencode. Thinking from earlier turns isn't needed to
// go on, so thinkingRetry sends such a request again without it, and remembers
// the refused blocks so the chat's later requests leave them out from the
// start. Every other request goes through as opencode sent it.
const (
	maxRetryBody = 32 << 20
	maxErrorBody = 64 << 10
	maxStale     = 4096
)

type thinkingRetry struct {
	next http.RoundTripper

	mu    sync.Mutex
	stale map[[sha256.Size]byte]bool
}

func (t *thinkingRetry) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/messages") ||
		req.Body == nil || req.Body == http.NoBody || req.ContentLength > maxRetryBody {
		return t.next.RoundTrip(req)
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, maxRetryBody+1))
	if err != nil {
		req.Body.Close()
		return nil, err
	}
	if len(body) > maxRetryBody {
		req.Body = readCloser{io.MultiReader(bytes.NewReader(body), req.Body), req.Body}
		return t.next.RoundTrip(req)
	}
	req.Body.Close()

	if t.anyStale() {
		if b, _, err := withoutThinking(body, func(_ bool, sig string) bool { return t.isStale(sig) }); err == nil {
			body = b
		}
	}
	resp, err := t.next.RoundTrip(withBody(req, body))
	if err != nil || resp.StatusCode != http.StatusBadRequest {
		return resp, err
	}
	msg, err := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody+1))
	resp.Body = readCloser{io.MultiReader(bytes.NewReader(msg), resp.Body), resp.Body}
	if err != nil || len(msg) > maxErrorBody || !refusesThinking(msg, resp.Header) {
		return resp, nil
	}
	retry, dropped, err := withoutThinking(body, func(earlier bool, _ string) bool { return earlier })
	if err != nil || len(dropped) == 0 {
		return resp, nil
	}
	resp.Body.Close()
	t.remember(dropped)
	log.Printf("[oidc] the provider refused thinking made with other instructions or tools; sending the request again without %d earlier thinking block(s)", len(dropped))
	return t.next.RoundTrip(withBody(req, retry))
}

func (t *thinkingRetry) anyStale() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.stale) > 0
}

func (t *thinkingRetry) isStale(sig string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return sig != "" && t.stale[sha256.Sum256([]byte(sig))]
}

func (t *thinkingRetry) remember(sigs []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stale == nil || len(t.stale)+len(sigs) > maxStale {
		t.stale = map[[sha256.Size]byte]bool{}
	}
	for _, s := range sigs {
		if s != "" {
			t.stale[sha256.Sum256([]byte(s))] = true
		}
	}
}

// refusesThinking reports whether a 400's body is the API refusing a thinking
// block's signature.
func refusesThinking(body []byte, h http.Header) bool {
	if strings.EqualFold(h.Get("Content-Encoding"), "gzip") {
		zr, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			return false
		}
		if body, err = io.ReadAll(io.LimitReader(zr, maxErrorBody)); err != nil {
			return false
		}
	}
	s := string(body)
	return strings.Contains(s, "`signature`") && strings.Contains(s, "thinking` block")
}

type contentBlock struct {
	Type      string `json:"type"`
	Signature string `json:"signature"`
	Data      string `json:"data"`
}

// withoutThinking returns a Messages API request body without the assistant
// thinking blocks drop picks, and their signatures. earlier says whether a
// block is from a turn before the last message the user wrote: the current
// turn's thinking must stay while its tool calls go on. Everything else is
// kept as it was sent; with nothing dropped, so is the body.
func withoutThinking(body []byte, drop func(earlier bool, sig string) bool) ([]byte, []string, error) {
	var req map[string]json.RawMessage
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, nil, err
	}
	var msgs []map[string]json.RawMessage
	if err := json.Unmarshal(req["messages"], &msgs); err != nil {
		return nil, nil, err
	}
	current := len(msgs)
	for i := len(msgs) - 1; i >= 0; i-- {
		if roleOf(msgs[i]) == "user" && !onlyToolResults(msgs[i]["content"]) {
			current = i
			break
		}
	}
	var dropped []string
	kept := make([]map[string]json.RawMessage, 0, len(msgs))
	for i, m := range msgs {
		var content []json.RawMessage
		if roleOf(m) != "assistant" || json.Unmarshal(m["content"], &content) != nil {
			kept = append(kept, m)
			continue
		}
		out := make([]json.RawMessage, 0, len(content))
		for _, c := range content {
			var b contentBlock
			_ = json.Unmarshal(c, &b)
			sig := b.Signature
			if b.Type == "redacted_thinking" {
				sig = b.Data
			}
			if (b.Type == "thinking" || b.Type == "redacted_thinking") && drop(i < current, sig) {
				dropped = append(dropped, sig)
				continue
			}
			out = append(out, c)
		}
		switch {
		case len(out) == len(content):
			kept = append(kept, m)
		case len(out) > 0:
			m = maps.Clone(m)
			m["content"] = encodeJSON(out)
			kept = append(kept, m)
		}
		// A reply that was only thinking goes; the API joins the turns around it.
	}
	if len(dropped) == 0 {
		return body, nil, nil
	}
	req["messages"] = encodeJSON(kept)
	return encodeJSON(req), dropped, nil
}

func roleOf(m map[string]json.RawMessage) string {
	var role string
	_ = json.Unmarshal(m["role"], &role)
	return role
}

func onlyToolResults(content json.RawMessage) bool {
	var blocks []contentBlock
	if json.Unmarshal(content, &blocks) != nil || len(blocks) == 0 {
		return false
	}
	for _, b := range blocks {
		if b.Type != "tool_result" {
			return false
		}
	}
	return true
}

func encodeJSON(v any) json.RawMessage {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}

func withBody(req *http.Request, body []byte) *http.Request {
	r := req.Clone(req.Context())
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
	return r
}

type readCloser struct {
	io.Reader
	io.Closer
}
