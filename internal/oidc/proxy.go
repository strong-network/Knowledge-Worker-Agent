// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package oidc

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

// proxy is one provider's listener on this machine. opencode sends it the
// provider's requests with the key it was handed; the proxy sends them on to
// the provider's address, with the sign-in's token instead of the key.
type proxy struct {
	provider string
	upstream *url.URL
	basePath string
	key      string
	origin   string
	srv      *http.Server
	rp       *httputil.ReverseProxy
}

type tokenKey struct{}

// startProxy listens on 127.0.0.1 at a port the system picks.
func startProxy(provider string, cfg Config, key string) (*proxy, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &proxy{
		provider: provider,
		upstream: cfg.Upstream,
		basePath: cfg.BasePath,
		key:      key,
		origin:   "http://" + ln.Addr().String(),
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	p.rp = &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(p.upstream)
			r.Out.Header.Del("X-Api-Key")
			r.Out.Header.Set("Authorization", "Bearer "+r.In.Context().Value(tokenKey{}).(string))
		},
		Transport: &thinkingRetry{next: transport},
		// Replies stream: each part goes to opencode as it arrives.
		FlushInterval: -1,
		ModifyResponse: func(resp *http.Response) error {
			if resp.StatusCode == http.StatusUnauthorized {
				nudge(p.provider)
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, context.Canceled) {
				return
			}
			log.Printf("[oidc] %s: proxy: %v", p.provider, err)
			writeAPIError(w, http.StatusBadGateway, "api_error", "Couldn't reach "+p.upstream.Host+": "+err.Error())
		},
	}
	p.srv = &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := p.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("[oidc] %s: proxy stopped: %v", provider, err)
		}
	}()
	return p, nil
}

func (p *proxy) close() { _ = p.srv.Close() }

func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !p.authorized(r) {
		writeAPIError(w, http.StatusUnauthorized, "authentication_error", "This address is only for opencode, with the key Knowledge Worker Agent gave it.")
		return
	}
	if p.basePath != "" && r.URL.Path != p.basePath && !strings.HasPrefix(r.URL.Path, p.basePath+"/") {
		writeAPIError(w, http.StatusNotFound, "not_found_error", "Not a path of this provider.")
		return
	}
	tok, err := token(r.Context(), p.provider)
	if err != nil {
		var sie signInError
		if !errors.As(err, &sie) {
			log.Printf("[oidc] %s: %v", p.provider, err)
			err = signInError{"Knowledge Worker Agent couldn't read your sign-in. Sign in again in Accounts & connections."}
		}
		writeAPIError(w, http.StatusUnauthorized, "authentication_error", err.Error())
		return
	}
	p.rp.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tokenKey{}, tok)))
}

// authorized reports whether the request carries the proxy's key, as an API
// key or a Bearer token, whichever the provider's client package sends.
func (p *proxy) authorized(r *http.Request) bool {
	got := r.Header.Get("X-Api-Key")
	if got == "" {
		got, _ = strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(p.key)) == 1
}

// writeAPIError answers in the shape Anthropic's and OpenAI's clients read an
// error's message from.
func writeAPIError(w http.ResponseWriter, status int, kind, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(map[string]any{
		"type":  "error",
		"error": map[string]string{"type": kind, "message": msg},
	})
}
